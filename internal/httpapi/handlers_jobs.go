package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var validJobStatuses = map[string]bool{
	string(model.JobQueued): true, string(model.JobAnalyzing): true, string(model.JobDownloading): true,
	string(model.JobProcessing): true, string(model.JobPaused): true, string(model.JobCompleted): true,
	string(model.JobFailed): true, string(model.JobCancelled): true,
}

func parseStatusList(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "all" {
		return nil, nil
	}
	if raw == "terminal" {
		return []string{string(model.JobCompleted), string(model.JobFailed), string(model.JobCancelled)}, nil
	}
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !validJobStatuses[p] {
			return nil, errors.New("unknown job status")
		}
		out = append(out, p)
	}
	return out, nil
}

func (a *Server) handleListJobs(w http.ResponseWriter, r *http.Request) {
	statuses, err := parseStatusList(r.URL.Query().Get("status"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "Unknown job status filter.")
		return
	}
	limit := parseLimit(r, 200, 500)
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			offset = n
		}
	}
	order := r.URL.Query().Get("order")
	if order != "queue" && order != "updated" {
		order = ""
	}
	jobs, err := a.store.ListJobs(store.JobFilter{
		Statuses: statuses, Search: r.URL.Query().Get("q"), Limit: limit, Offset: offset, Order: order,
	})
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": jobs, "stats": a.queue.Stats()})
}

func (a *Server) handleCreateJob(w http.ResponseWriter, r *http.Request) {
	var req model.JobRequest
	if err := readJSON(w, r, &req, 2<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	job, err := a.queue.Create(r.Context(), req)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, job)
}

func (a *Server) handleCreateJobs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Jobs []model.JobRequest `json:"jobs"`
	}
	if err := readJSON(w, r, &in, 6<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(in.Jobs) == 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "Choose at least one video to download.")
		return
	}
	if len(in.Jobs) > 500 {
		writeError(w, http.StatusBadRequest, "validation_error", "A single batch can contain at most 500 videos.")
		return
	}
	result := a.queue.CreateBulk(r.Context(), in.Jobs)
	writeJSON(w, http.StatusOK, result)
}

func (a *Server) handleGetJob(w http.ResponseWriter, r *http.Request) {
	job, err := a.store.GetJob(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (a *Server) jobAction(w http.ResponseWriter, r *http.Request, action func(string) (*model.Job, error)) {
	job, err := action(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (a *Server) handlePauseJob(w http.ResponseWriter, r *http.Request) {
	a.jobAction(w, r, a.queue.Pause)
}

func (a *Server) handleCancelJob(w http.ResponseWriter, r *http.Request) {
	a.jobAction(w, r, a.queue.Cancel)
}

func (a *Server) handleResumeJob(w http.ResponseWriter, r *http.Request) {
	a.jobAction(w, r, a.queue.Resume)
}

func (a *Server) handleRetryJob(w http.ResponseWriter, r *http.Request) {
	a.jobAction(w, r, a.queue.Retry)
}

func (a *Server) handlePrioritizeJob(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := a.store.PrioritizeJob(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	job, err := a.store.GetJob(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("job.updated", job)
	a.queue.Trigger()
	writeJSON(w, http.StatusOK, job)
}

func (a *Server) handleScheduleJob(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	job, err := a.store.GetJob(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if job.Status != model.JobQueued && job.Status != model.JobPaused {
		writeError(w, http.StatusConflict, "invalid_state", "Only queued or paused jobs can be rescheduled.")
		return
	}
	var in struct {
		ScheduledAt string `json:"scheduledAt"`
		Priority    *int   `json:"priority"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	scheduled := strings.TrimSpace(in.ScheduledAt)
	if scheduled != "" {
		t, perr := time.Parse(time.RFC3339, scheduled)
		if perr != nil {
			t, perr = time.Parse(time.RFC3339Nano, scheduled)
		}
		if perr != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "Scheduled time must be a valid date and time.")
			return
		}
		if t.Before(time.Now().Add(-1 * time.Minute)) {
			writeError(w, http.StatusBadRequest, "validation_error", "Scheduled time must be in the future.")
			return
		}
		scheduled = t.UTC().Format(time.RFC3339)
	}
	if in.Priority != nil && (*in.Priority < 0 || *in.Priority > 10) {
		writeError(w, http.StatusBadRequest, "validation_error", "Priority must be between 0 and 10.")
		return
	}
	if err := a.store.SetJobSchedule(id, scheduled, in.Priority); err != nil {
		a.handleServiceError(w, err)
		return
	}
	updated, err := a.store.GetJob(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("job.updated", updated)
	a.queue.Trigger()
	writeJSON(w, http.StatusOK, updated)
}

func (a *Server) handleDeleteJob(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := a.queue.Remove(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleReorderJobs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(w, r, &in, 256<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(in.IDs) > 1000 {
		writeError(w, http.StatusBadRequest, "validation_error", "That's too many queue items to reorder at once.")
		return
	}
	if err := a.store.ReorderQueue(in.IDs); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.queue.Trigger()
	writeJSON(w, http.StatusOK, map[string]any{"reordered": len(in.IDs)})
}

func (a *Server) handleClearJobs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	st := strings.TrimSpace(in.Status)
	switch st {
	case "", string(model.JobCompleted), string(model.JobFailed), string(model.JobCancelled):
	default:
		writeError(w, http.StatusBadRequest, "validation_error", "Only completed, failed, or cancelled history can be cleared.")
		return
	}
	removed, err := a.store.DeleteTerminalJobs(st)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("jobs.cleared", map[string]any{"status": st, "removed": removed})
	a.queue.PublishStats()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (a *Server) handlePauseQueue(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.queue.PauseQueue())
}

func (a *Server) handleResumeQueue(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.queue.ResumeQueue())
}
