package queue

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var (
	ErrJobActive    = errors.New("cancel an active job before removing it")
	ErrInvalidState = errors.New("the job is not in a state that allows that action")
)

type Dependencies struct {
	Store        *store.Store
	Provider     engine.Provider
	Access       *access.Manager
	Library      *library.Service
	Notify       *notify.Service
	Bus          *events.Bus
	Log          *slog.Logger
	AllowGeneric bool
}

type Manager struct {
	store        *store.Store
	provider     engine.Provider
	access       *access.Manager
	library      *library.Service
	notify       *notify.Service
	bus          *events.Bus
	log          *slog.Logger
	allowGeneric bool

	mu      sync.Mutex
	active  map[string]*activeJob
	paused  bool
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	trigger chan struct{}
	wg      sync.WaitGroup
}

type activeJob struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	reason string
}

func (a *activeJob) stop(reason string) {
	a.mu.Lock()
	if a.reason == "" {
		a.reason = reason
	}
	cancel := a.cancel
	a.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (a *activeJob) getReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reason
}

func NewManager(d Dependencies) *Manager {
	return &Manager{
		store: d.Store, provider: d.Provider, access: d.Access, library: d.Library, notify: d.Notify,
		bus: d.Bus, log: d.Log, allowGeneric: d.AllowGeneric, active: map[string]*activeJob{}, trigger: make(chan struct{}, 1),
	}
}

// Stats is the live queue snapshot shown in the UI.
type Stats struct {
	Queued         int     `json:"queued"`
	Analyzing      int     `json:"analyzing"`
	Downloading    int     `json:"downloading"`
	Processing     int     `json:"processing"`
	Paused         int     `json:"paused"`
	Completed      int     `json:"completed"`
	Failed         int     `json:"failed"`
	Cancelled      int     `json:"cancelled"`
	Active         int     `json:"active"`
	AggregateSpeed float64 `json:"aggregateSpeed"`
	Concurrency    int     `json:"concurrency"`
	QueuePaused    bool    `json:"queuePaused"`
}

// Start launches the scheduler loop. Call after RecoverJobs has requeued work.
func (m *Manager) Start(parent context.Context) {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.ctx, m.cancel = context.WithCancel(parent)
	m.started = true
	m.wg.Add(1)
	m.mu.Unlock()
	go m.loop()
	m.Trigger()
}

func (m *Manager) Trigger() {
	select {
	case m.trigger <- struct{}{}:
	default:
	}
}

func (m *Manager) loop() {
	defer m.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	m.fill()
	m.PublishStats()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.trigger:
		case <-ticker.C:
		}
		m.fill()
		m.PublishStats()
	}
}

func (m *Manager) fill() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.ctx == nil || m.ctx.Err() != nil || m.paused {
		return
	}
	settings, err := m.store.GetSettings()
	if err != nil {
		m.log.Error("load settings for queue", "err", err)
		return
	}
	if !settings.Bandwidth.DownloadAllowed(time.Now()) {
		return
	}
	free := settings.Downloads.ConcurrentDownloads - len(m.active)
	if free <= 0 {
		return
	}
	jobs, err := m.store.RunnableJobs(time.Now().UTC().Format(time.RFC3339), free+len(m.active))
	if err != nil {
		m.log.Error("load runnable jobs", "err", err)
		return
	}
	for i := range jobs {
		if free <= 0 {
			break
		}
		job := jobs[i]
		if _, busy := m.active[job.ID]; busy {
			continue
		}
		jobCtx, cancel := context.WithCancel(m.ctx)
		active := &activeJob{cancel: cancel}
		m.active[job.ID] = active
		free--
		m.wg.Add(1)
		go m.attempt(jobCtx, job, active)
	}
}

func (m *Manager) attempt(ctx context.Context, job model.Job, active *activeJob) {
	defer m.wg.Done()
	defer m.finishActive(job.ID)
	defer func() {
		if r := recover(); r != nil {
			m.log.Error("queue worker panic", "job", job.ID, "panic", r)
			if active.getReason() == "" {
				jobNow, _ := m.store.GetJob(job.ID)
				if jobNow != nil && !jobNow.Status.Terminal() {
					_, _ = m.store.FailJob(job.ID, "worker_panic", "The download worker stopped unexpectedly.",
						"worker panic", "Retry the download. If it happens again, check the daemon log.")
					m.publishJob(job.ID)
				}
			}
		}
	}()
	m.runJob(ctx, job, active)
}

func (m *Manager) finishActive(id string) {
	m.mu.Lock()
	delete(m.active, id)
	m.mu.Unlock()
	m.Trigger()
}

// TargetStatuses are the non-terminal states in which a job can be paused or cancelled.
func activeStatusStrings() []string {
	return []string{"analyzing", "downloading", "processing"}
}

func nonTerminalStatusStrings() []string {
	return []string{"queued", "paused", "analyzing", "downloading", "processing"}
}

func (m *Manager) Pause(id string) (*model.Job, error) {
	moved, err := m.store.TransitionJobStatus(id, []string{"queued", "analyzing", "downloading", "processing"}, model.JobPaused, "Paused", false)
	if err != nil {
		return nil, err
	}
	if !moved {
		job, err := m.store.GetJob(id)
		if err != nil {
			return nil, err
		}
		if job.Status == model.JobPaused {
			return job, nil
		}
		return job, ErrInvalidState
	}
	m.mu.Lock()
	if a := m.active[id]; a != nil {
		a.stop("pause")
	}
	m.mu.Unlock()
	job, err := m.store.GetJob(id)
	if err != nil {
		return nil, err
	}
	m.publish("job.updated", job)
	m.Trigger()
	return job, nil
}

func (m *Manager) Cancel(id string) (*model.Job, error) {
	moved, err := m.store.TransitionJobStatus(id, nonTerminalStatusStrings(), model.JobCancelled, "Cancelled", true)
	if err != nil {
		return nil, err
	}
	if !moved {
		job, err := m.store.GetJob(id)
		if err != nil {
			return nil, err
		}
		if job.Status == model.JobCancelled {
			return job, nil
		}
		return job, ErrInvalidState
	}
	m.mu.Lock()
	if a := m.active[id]; a != nil {
		a.stop("cancel")
	}
	m.mu.Unlock()
	job, err := m.store.GetJob(id)
	if err != nil {
		return nil, err
	}
	m.publish("job.updated", job)
	m.Trigger()
	return job, nil
}

func (m *Manager) Resume(id string) (*model.Job, error) {
	moved, err := m.store.TransitionJobStatus(id, []string{"paused"}, model.JobQueued, "Queued", false)
	if err != nil {
		return nil, err
	}
	if !moved {
		job, err := m.store.GetJob(id)
		if err != nil {
			return nil, err
		}
		return job, ErrInvalidState
	}
	job, err := m.store.GetJob(id)
	if err != nil {
		return nil, err
	}
	m.publish("job.updated", job)
	m.Trigger()
	return job, nil
}

func (m *Manager) Retry(id string) (*model.Job, error) {
	moved, err := m.store.ResetJobForRetry(id)
	if err != nil {
		return nil, err
	}
	if !moved {
		job, err := m.store.GetJob(id)
		if err != nil {
			return nil, err
		}
		return job, ErrInvalidState
	}
	job, err := m.store.GetJob(id)
	if err != nil {
		return nil, err
	}
	m.publish("job.updated", job)
	m.Trigger()
	return job, nil
}

func (m *Manager) Remove(id string) error {
	m.mu.Lock()
	if _, busy := m.active[id]; busy {
		m.mu.Unlock()
		return ErrJobActive
	}
	err := m.store.DeleteJob(id)
	m.mu.Unlock()
	if err != nil {
		return err
	}
	m.publish("job.removed", map[string]string{"id": id})
	m.Trigger()
	return nil
}

// PauseQueue stops new jobs from starting; active downloads keep running.
func (m *Manager) PauseQueue() Stats {
	m.mu.Lock()
	m.paused = true
	m.mu.Unlock()
	st := m.Stats()
	m.publish("queue.stats", st)
	return st
}

func (m *Manager) ResumeQueue() Stats {
	m.mu.Lock()
	m.paused = false
	m.mu.Unlock()
	m.Trigger()
	st := m.Stats()
	m.publish("queue.stats", st)
	return st
}

// Stop gracefully stops the scheduler and active attempts, then persists them as
// queued so the next daemon start recovers them.
func (m *Manager) Stop() {
	m.mu.Lock()
	if !m.started {
		m.mu.Unlock()
		return
	}
	m.started = false
	cancel := m.cancel
	actives := make([]*activeJob, 0, len(m.active))
	for _, a := range m.active {
		actives = append(actives, a)
	}
	m.mu.Unlock()
	for _, a := range actives {
		a.stop("shutdown")
	}
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(25 * time.Second):
		m.log.Warn("queue shutdown timed out waiting for active jobs")
	}
	if _, err := m.store.RecoverJobs(); err != nil {
		m.log.Error("requeue interrupted jobs on shutdown", "err", err)
	}
}

// QueuePaused reports the scheduler gate.
func (m *Manager) QueuePaused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

func (m *Manager) Stats() Stats {
	st := Stats{QueuePaused: m.QueuePaused()}
	counts, err := m.store.JobStatusCounts()
	if err == nil {
		st.Queued = counts[model.JobQueued]
		st.Analyzing = counts[model.JobAnalyzing]
		st.Downloading = counts[model.JobDownloading]
		st.Processing = counts[model.JobProcessing]
		st.Paused = counts[model.JobPaused]
		st.Completed = counts[model.JobCompleted]
		st.Failed = counts[model.JobFailed]
		st.Cancelled = counts[model.JobCancelled]
		st.Active = st.Analyzing + st.Downloading + st.Processing
	}
	if settings, err := m.store.GetSettings(); err == nil {
		st.Concurrency = settings.Downloads.ConcurrentDownloads
	}
	if speed, err := m.store.AggregateSpeed(); err == nil {
		st.AggregateSpeed = speed
	}
	return st
}

func (m *Manager) PublishStats() {
	m.publish("queue.stats", m.Stats())
}

func (m *Manager) publish(typ string, data any) {
	if m.bus != nil {
		m.bus.Publish(typ, data)
	}
}

func (m *Manager) publishJob(id string) {
	job, err := m.store.GetJob(id)
	if err != nil {
		return
	}
	m.publish("job.updated", job)
}
