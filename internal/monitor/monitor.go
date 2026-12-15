// Package monitor runs playlist synchronization and channel monitoring. The
// daemon scheduler calls it on due timers, and the API calls the same operations
// for manual "Sync now" / "Check now" actions.
package monitor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/queue"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var ErrBusy = errors.New("a sync for this playlist or channel is already running")

// ValidationError is returned for invalid monitoring configuration.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

// FailureError carries a classified analysis failure to the API layer.
type FailureError struct {
	Failure access.Failure
}

func (e *FailureError) Error() string { return e.Failure.Message }

type Service struct {
	store   *store.Store
	catalog *catalog.Service
	queue   *queue.Manager
	notify  *notify.Service
	bus     *events.Bus
	log     *slog.Logger

	mu       sync.Mutex
	inflight map[string]bool
	started  bool
	ctx      context.Context
	cancel   context.CancelFunc
	wg       sync.WaitGroup
}

func New(st *store.Store, cat *catalog.Service, q *queue.Manager, n *notify.Service, bus *events.Bus, log *slog.Logger) *Service {
	return &Service{store: st, catalog: cat, queue: q, notify: n, bus: bus, log: log, inflight: map[string]bool{}}
}

func (s *Service) tryStart(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.inflight[key] {
		return false
	}
	s.inflight[key] = true
	return true
}

func (s *Service) end(key string) {
	s.mu.Lock()
	delete(s.inflight, key)
	s.mu.Unlock()
}

// Start begins the scheduler that checks due playlists and channels.
func (s *Service) Start(parent context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.ctx, s.cancel = context.WithCancel(parent)
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.loop()
}

func (s *Service) loop() {
	defer s.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	s.tick()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-ticker.C:
			s.tick()
		}
	}
}

func (s *Service) tick() {
	nowStr := time.Now().UTC().Format(time.RFC3339)
	playlists, err := s.store.ListDuePlaylists(nowStr)
	if err != nil {
		s.log.Error("list due playlists", "err", err)
	}
	for i := range playlists {
		pl := playlists[i]
		key := "playlist:" + pl.ID
		if !s.tryStart(key) {
			continue
		}
		s.wg.Add(1)
		go func(id string, downloadNew bool) {
			defer s.wg.Done()
			defer s.end(key)
			if _, err := s.syncPlaylistInternal(s.ctx, id, "auto", downloadNew); err != nil {
				s.log.Warn("automatic playlist sync failed", "playlist", id, "err", err)
			}
		}(pl.ID, pl.AutoDownloadNew)
	}
	channels, err := s.store.ListDueChannels(nowStr)
	if err != nil {
		s.log.Error("list due channels", "err", err)
	}
	for i := range channels {
		ch := channels[i]
		key := "channel:" + ch.ID
		if !s.tryStart(key) {
			continue
		}
		s.wg.Add(1)
		go func(id string) {
			defer s.wg.Done()
			defer s.end(key)
			if _, err := s.checkChannelInternal(s.ctx, id, "auto"); err != nil {
				s.log.Warn("automatic channel check failed", "channel", id, "err", err)
			}
		}(ch.ID)
	}
}

// Stop cancels in-flight syncs and waits for them to finish (bounded).
func (s *Service) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	cancel := s.cancel
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(25 * time.Second):
		s.log.Warn("monitor shutdown timed out")
	}
}

// SyncPlaylist performs a manual/explicit sync.
func (s *Service) SyncPlaylist(ctx context.Context, id, trigger string, downloadNew bool) (*model.SyncRun, error) {
	key := "playlist:" + id
	if !s.tryStart(key) {
		return nil, ErrBusy
	}
	defer s.end(key)
	return s.syncPlaylistInternal(ctx, id, trigger, downloadNew)
}

// CheckChannel performs a manual/explicit channel check.
func (s *Service) CheckChannel(ctx context.Context, id, trigger string) (*model.SyncRun, error) {
	key := "channel:" + id
	if !s.tryStart(key) {
		return nil, ErrBusy
	}
	defer s.end(key)
	return s.checkChannelInternal(ctx, id, trigger)
}

func (s *Service) publishSync(run *model.SyncRun) {
	if s.bus != nil && run != nil {
		s.bus.Publish("sync.finished", run)
	}
}

func (s *Service) publish(typ string, data any) {
	if s.bus != nil {
		s.bus.Publish(typ, data)
	}
}

func nowString() string { return time.Now().UTC().Format(time.RFC3339) }

func nextSyncTime(autoSync bool, intervalMinutes int) string {
	if !autoSync {
		return ""
	}
	if intervalMinutes < 5 {
		intervalMinutes = 5
	}
	return time.Now().Add(time.Duration(intervalMinutes) * time.Minute).UTC().Format(time.RFC3339)
}

func normalizeInterval(v int) int {
	if v <= 0 {
		return 360
	}
	if v < 5 {
		return 5
	}
	if v > 7*24*60 {
		return 7 * 24 * 60
	}
	return v
}

func (s *Service) profileFor(id string) (*model.DownloadProfile, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	if id == "" {
		id = settings.Downloads.DefaultProfileID
	}
	return s.store.GetProfile(id)
}
