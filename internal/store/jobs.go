package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const jobColumns = `id, url, video_id, type, title, uploader, thumbnail, duration, playlist_id, playlist_title,
	playlist_item_id, profile_id, request, status, queue_order, priority, progress, speed, eta, downloaded_bytes,
	total_bytes, stage, error_code, error_message, error_detail, recommendation, attempts, max_attempts,
	scheduled_at, started_at, finished_at, output_path, file_id, created_at, updated_at`

type JobFilter struct {
	Statuses []string
	Search   string
	Limit    int
	Offset   int
	Order    string
}

func scanJob(row rowScanner) (*model.Job, error) {
	j := &model.Job{}
	var rawReq, status string
	if err := row.Scan(&j.ID, &j.URL, &j.VideoID, &j.Type, &j.Title, &j.Uploader, &j.Thumbnail, &j.Duration,
		&j.PlaylistID, &j.PlaylistTitle, &j.PlaylistItemID, &j.ProfileID, &rawReq, &status, &j.QueueOrder,
		&j.Priority, &j.Progress, &j.Speed, &j.ETA, &j.DownloadedBytes, &j.TotalBytes, &j.Stage, &j.ErrorCode,
		&j.ErrorMessage, &j.ErrorDetail, &j.Recommendation, &j.Attempts, &j.MaxAttempts, &j.ScheduledAt,
		&j.StartedAt, &j.FinishedAt, &j.OutputPath, &j.FileID, &j.CreatedAt, &j.UpdatedAt); err != nil {
		return nil, err
	}
	j.Status = model.JobStatus(status)
	if err := json.Unmarshal([]byte(rawReq), &j.Request); err != nil {
		return nil, fmt.Errorf("job %s has invalid request data: %w", j.ID, err)
	}
	return j, nil
}

func (s *Store) CreateJob(j model.Job) (*model.Job, error) {
	if j.ID == "" {
		j.ID = uuid.NewString()
	}
	if j.Request.URL != "" {
		j.URL = j.Request.URL
	}
	if j.URL == "" {
		return nil, errors.New("job URL is required")
	}
	if j.Type == "" {
		j.Type = "video"
	}
	if j.Status == "" {
		j.Status = model.JobQueued
	}
	if j.MaxAttempts == 0 {
		j.MaxAttempts = 3
	}
	if j.Title == "" {
		j.Title = j.Request.Title
	}
	if j.Uploader == "" {
		j.Uploader = j.Request.Uploader
	}
	if j.VideoID == "" {
		j.VideoID = j.Request.VideoID
	}
	if j.Thumbnail == "" {
		j.Thumbnail = j.Request.Thumbnail
	}
	if j.PlaylistID == "" {
		j.PlaylistID = j.Request.PlaylistID
	}
	if j.PlaylistTitle == "" {
		j.PlaylistTitle = j.Request.PlaylistTitle
	}
	if j.PlaylistItemID == "" {
		j.PlaylistItemID = j.Request.PlaylistItemID
	}
	if j.ProfileID == "" {
		j.ProfileID = j.Request.ProfileID
	}
	j.Request.VideoID, j.Request.Title, j.Request.Uploader, j.Request.Thumbnail = j.VideoID, j.Title, j.Uploader, j.Thumbnail
	raw, err := json.Marshal(j.Request)
	if err != nil {
		return nil, err
	}
	ts := now()
	j.CreatedAt, j.UpdatedAt = ts, ts
	j.ErrorCode, j.ErrorMessage, j.ErrorDetail, j.Recommendation = "", "", "", ""
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := tx.QueryRow(`SELECT COALESCE(MAX(queue_order), 0) + 1 FROM jobs WHERE status IN ('queued','paused')`).Scan(&j.QueueOrder); err != nil {
		return nil, err
	}
	_, err = tx.Exec(`INSERT INTO jobs (`+jobColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.ID, j.URL, j.VideoID, j.Type, j.Title, j.Uploader, j.Thumbnail, j.Duration, j.PlaylistID, j.PlaylistTitle,
		j.PlaylistItemID, j.ProfileID, string(raw), string(j.Status), j.QueueOrder, j.Priority, j.Progress, j.Speed,
		j.ETA, j.DownloadedBytes, j.TotalBytes, j.Stage, j.ErrorCode, j.ErrorMessage, j.ErrorDetail, j.Recommendation,
		j.Attempts, j.MaxAttempts, j.ScheduledAt, j.StartedAt, j.FinishedAt, j.OutputPath, j.FileID, j.CreatedAt, j.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &j, nil
}

func (s *Store) GetJob(id string) (*model.Job, error) {
	return scanJob(s.db.QueryRow(`SELECT `+jobColumns+` FROM jobs WHERE id = ?`, id))
}

func (s *Store) ListJobs(f JobFilter) ([]model.Job, error) {
	var where []string
	var args []any
	if len(f.Statuses) > 0 {
		ph := make([]string, len(f.Statuses))
		for i, st := range f.Statuses {
			ph[i] = "?"
			args = append(args, st)
		}
		where = append(where, "status IN ("+strings.Join(ph, ",")+")")
	}
	if q := strings.TrimSpace(f.Search); q != "" {
		pattern := "%" + escapeLike(q) + "%"
		where = append(where, `(title LIKE ? ESCAPE '\' OR uploader LIKE ? ESCAPE '\' OR url LIKE ? ESCAPE '\')`)
		args = append(args, pattern, pattern, pattern)
	}
	query := `SELECT ` + jobColumns + ` FROM jobs`
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	switch f.Order {
	case "queue":
		query += " ORDER BY priority DESC, queue_order ASC, created_at ASC"
	case "updated":
		query += " ORDER BY updated_at DESC"
	default:
		query += " ORDER BY created_at DESC, id DESC"
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	if limit > 1000 {
		limit = 1000
	}
	query += " LIMIT ? OFFSET ?"
	args = append(args, limit, maxIntStore(f.Offset, 0))
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// RunnableJobs returns queued, due jobs in priority/queue order.
func (s *Store) RunnableJobs(nowStr string, limit int) ([]model.Job, error) {
	if limit <= 0 {
		limit = 16
	}
	rows, err := s.db.Query(`SELECT `+jobColumns+` FROM jobs
		WHERE status = 'queued' AND (scheduled_at = '' OR scheduled_at <= ?)
		ORDER BY priority DESC, queue_order ASC, created_at ASC LIMIT ?`, nowStr, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// RecoverJobs requeues jobs interrupted by a daemon restart.
func (s *Store) RecoverJobs() (int64, error) {
	res, err := s.db.Exec(`UPDATE jobs SET status = 'queued',
		stage = 'Recovered after daemon restart', speed = 0, eta = 0, scheduled_at = '',
		attempts = CASE WHEN attempts >= max_attempts AND attempts > 0 THEN attempts - 1 ELSE attempts END,
		updated_at = ?
		WHERE status IN ('analyzing','downloading','processing')`, now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// StartJobAttempt moves a queued job into its active attempt state. It returns
// false when the job was paused, cancelled, or deleted before the attempt began.
func (s *Store) StartJobAttempt(id string, status model.JobStatus, attempts int) (bool, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE jobs SET status = ?, started_at = CASE WHEN started_at = '' THEN ? ELSE started_at END,
		attempts = ?, progress = 0, speed = 0, eta = 0, downloaded_bytes = 0, total_bytes = 0,
		stage = ?, error_code = '', error_message = '', error_detail = '', recommendation = '',
		finished_at = '', output_path = '', file_id = '', scheduled_at = '', updated_at = ?
		WHERE id = ? AND status = 'queued'`, string(status), ts, attempts, stageFor(status), ts, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func stageFor(status model.JobStatus) string {
	if status == model.JobAnalyzing {
		return "Analyzing"
	}
	return "Starting download"
}

type JobProgress struct {
	Progress        float64
	DownloadedBytes int64
	TotalBytes      int64
	Speed           float64
	ETA             int
	Stage           string
}

func (s *Store) UpdateJobProgress(id string, p JobProgress) (bool, error) {
	stage := p.Stage
	if stage == "" {
		stage = "Downloading"
	}
	res, err := s.db.Exec(`UPDATE jobs SET progress = ?, downloaded_bytes = ?, total_bytes = ?, speed = ?, eta = ?, stage = ?, updated_at = ?
		WHERE id = ? AND status IN ('analyzing','downloading','processing')`,
		p.Progress, p.DownloadedBytes, p.TotalBytes, p.Speed, p.ETA, stage, now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) SetJobStage(id, stage string) error {
	_, err := s.db.Exec(`UPDATE jobs SET stage = ?, updated_at = ? WHERE id = ?`, stage, now(), id)
	return err
}

// UpdateJobResolved fills metadata discovered while an attempt is analyzing.
func (s *Store) UpdateJobResolved(id, title, uploader, videoID, thumbnail string, duration float64, req model.JobRequest) error {
	raw, err := json.Marshal(req)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`UPDATE jobs SET title = ?, uploader = ?, video_id = ?, thumbnail = ?, duration = ?, request = ?, updated_at = ? WHERE id = ?`,
		title, uploader, videoID, thumbnail, duration, string(raw), now(), id)
	return err
}

func (s *Store) SetJobStatus(id string, status model.JobStatus, stage string) error {
	_, err := s.db.Exec(`UPDATE jobs SET status = ?, speed = 0, eta = 0, stage = ?, updated_at = ? WHERE id = ?`,
		string(status), stage, now(), id)
	return err
}

// TransitionJobStatus performs a guarded state change. It returns false when
// another actor (the user or a worker) already moved the job to another state.
func (s *Store) TransitionJobStatus(id string, from []string, to model.JobStatus, stage string, terminal bool) (bool, error) {
	if len(from) == 0 {
		return false, errors.New("no source statuses")
	}
	ph := placeholders(len(from))
	args := []any{string(to), stage, now()}
	set := `status = ?, speed = 0, eta = 0, stage = ?, updated_at = ?`
	if terminal {
		set += `, finished_at = '` + now() + `'`
	}
	args = append(args, id)
	for _, st := range from {
		args = append(args, st)
	}
	res, err := s.db.Exec(`UPDATE jobs SET `+set+` WHERE id = ? AND status IN (`+ph+`)`, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ScheduleJobRetry returns a temporary failure to the queue with a future due time.
// It returns false if the job is no longer active (for example, paused).
func (s *Store) ScheduleJobRetry(id, code, message, detail, recommendation, dueAt string) (bool, error) {
	res, err := s.db.Exec(`UPDATE jobs SET status = 'queued', speed = 0, eta = 0, stage = 'Retry scheduled',
		error_code = ?, error_message = ?, error_detail = ?, recommendation = ?, scheduled_at = ?, updated_at = ?
		WHERE id = ? AND status IN ('analyzing','downloading','processing')`, code, message, detail, recommendation, dueAt, now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) FailJob(id, code, message, detail, recommendation string) (bool, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE jobs SET status = 'failed', speed = 0, eta = 0, stage = 'Failed',
		error_code = ?, error_message = ?, error_detail = ?, recommendation = ?, finished_at = ?, updated_at = ?
		WHERE id = ? AND status IN ('analyzing','downloading','processing')`, code, message, detail, recommendation, ts, ts, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CompleteJob marks a job complete and updates linked playlist/channel records.
func (s *Store) CompleteJob(id, outputPath, fileID string) (bool, error) {
	ts := now()
	tx, err := s.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE jobs SET status = 'completed', progress = 100, speed = 0, eta = 0, stage = 'Completed',
		downloaded_bytes = CASE WHEN total_bytes > 0 THEN total_bytes ELSE downloaded_bytes END,
		error_code = '', error_message = '', error_detail = '', recommendation = '', finished_at = ?, updated_at = ?,
		output_path = ?, file_id = ?, scheduled_at = '' WHERE id = ? AND status IN ('analyzing','downloading','processing')`,
		ts, ts, outputPath, fileID, id)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	if _, err := tx.Exec(`UPDATE playlist_items SET downloaded = 1, updated_at = ? WHERE job_id = ?`, ts, id); err != nil {
		return false, err
	}
	if _, err := tx.Exec(`UPDATE channel_videos SET downloaded = 1, updated_at = ? WHERE job_id = ?`, ts, id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) RequeuePaused(id string) error {
	_, err := s.db.Exec(`UPDATE jobs SET status = 'queued', speed = 0, eta = 0, stage = 'Queued', updated_at = ? WHERE id = ?`, now(), id)
	return err
}

func (s *Store) ResetJobForRetry(id string) (bool, error) {
	res, err := s.db.Exec(`UPDATE jobs SET status = 'queued', attempts = 0, progress = 0, speed = 0, eta = 0,
		downloaded_bytes = 0, total_bytes = 0, stage = 'Queued for retry', scheduled_at = '', started_at = '',
		finished_at = '', error_code = '', error_message = '', error_detail = '', recommendation = '', updated_at = ?
		WHERE id = ? AND status IN ('failed','cancelled')`, now(), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SetJobSchedule updates a job's due time and priority.
func (s *Store) SetJobSchedule(id, scheduledAt string, priority *int) error {
	if priority != nil {
		_, err := s.db.Exec(`UPDATE jobs SET scheduled_at = ?, priority = ?, updated_at = ? WHERE id = ?`, scheduledAt, *priority, now(), id)
		return err
	}
	_, err := s.db.Exec(`UPDATE jobs SET scheduled_at = ?, updated_at = ? WHERE id = ?`, scheduledAt, now(), id)
	return err
}

// PrioritizeJob gives a job a higher priority and puts it at the front of its tier.
func (s *Store) PrioritizeJob(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var priority, queueOrder int
	if err := tx.QueryRow(`SELECT priority, queue_order FROM jobs WHERE id = ?`, id).Scan(&priority, &queueOrder); err != nil {
		return err
	}
	var minOrder int
	if err := tx.QueryRow(`SELECT COALESCE(MIN(queue_order), 0) FROM jobs WHERE status IN ('queued','paused')`).Scan(&minOrder); err != nil {
		return err
	}
	_, err = tx.Exec(`UPDATE jobs SET priority = ?, queue_order = ?, updated_at = ? WHERE id = ?`, priority+1, minOrder-1, now(), id)
	if err != nil {
		return err
	}
	return tx.Commit()
}

// ReorderQueue persists the user's queue order for the given job IDs.
func (s *Store) ReorderQueue(ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE jobs SET queue_order = ?, updated_at = ? WHERE id = ? AND status = 'queued'`, i, now(), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteJob(id string) error {
	res, err := s.db.Exec(`DELETE FROM jobs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// DeleteTerminalJobs removes terminal jobs, optionally limited to one status.
func (s *Store) DeleteTerminalJobs(status string) (int64, error) {
	if status != "" {
		res, err := s.db.Exec(`DELETE FROM jobs WHERE status = ? AND status IN ('completed','failed','cancelled')`, status)
		if err != nil {
			return 0, err
		}
		return res.RowsAffected()
	}
	res, err := s.db.Exec(`DELETE FROM jobs WHERE status IN ('completed','failed','cancelled')`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// JobStatusCounts returns counts for every known status.
func (s *Store) JobStatusCounts() (map[model.JobStatus]int, error) {
	counts := map[model.JobStatus]int{
		model.JobQueued: 0, model.JobAnalyzing: 0, model.JobDownloading: 0, model.JobProcessing: 0,
		model.JobPaused: 0, model.JobCompleted: 0, model.JobFailed: 0, model.JobCancelled: 0,
	}
	rows, err := s.db.Query(`SELECT status, COUNT(*) FROM jobs GROUP BY status`)
	if err != nil {
		return counts, err
	}
	defer rows.Close()
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return counts, err
		}
		counts[model.JobStatus(status)] = n
	}
	return counts, rows.Err()
}

// AggregateSpeed returns the sum of active download speeds in bytes/second.
func (s *Store) AggregateSpeed() (float64, error) {
	var speed float64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(speed), 0) FROM jobs WHERE status IN ('downloading','processing')`).Scan(&speed)
	return speed, err
}

// VideoState reports whether a video is already downloaded or queued.
type VideoState struct {
	Downloaded bool
	Queued     bool
}

func (s *Store) VideoStates(videoIDs []string) (map[string]VideoState, error) {
	out := map[string]VideoState{}
	ids := uniqueNonEmpty(videoIDs)
	if len(ids) == 0 {
		return out, nil
	}
	ph := placeholders(len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	libRows, err := s.db.Query(`SELECT DISTINCT video_id FROM library_files WHERE missing = 0 AND video_id IN (`+ph+`)`, args...)
	if err != nil {
		return out, err
	}
	for libRows.Next() {
		var id string
		if err := libRows.Scan(&id); err != nil {
			libRows.Close()
			return out, err
		}
		st := out[id]
		st.Downloaded = true
		out[id] = st
	}
	libRows.Close()
	if err := libRows.Err(); err != nil {
		return out, err
	}
	jobRows, err := s.db.Query(`SELECT DISTINCT video_id FROM jobs WHERE video_id IN (`+ph+`) AND status IN ('queued','analyzing','downloading','processing','paused')`, args...)
	if err != nil {
		return out, err
	}
	defer jobRows.Close()
	for jobRows.Next() {
		var id string
		if err := jobRows.Scan(&id); err != nil {
			return out, err
		}
		st := out[id]
		st.Queued = true
		out[id] = st
	}
	return out, jobRows.Err()
}

// ClearFinishedForVideo removes terminal job records for a video that is being
// queued again, keeping the queue focused.
func (s *Store) ClearFinishedForVideo(videoID string) (int64, error) {
	if videoID == "" {
		return 0, nil
	}
	res, err := s.db.Exec(`DELETE FROM jobs WHERE video_id = ? AND status IN ('completed','failed','cancelled')`, videoID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func placeholders(n int) string {
	if n <= 0 {
		return ""
	}
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

func uniqueNonEmpty(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

func maxIntStore(a, b int) int {
	if a > b {
		return a
	}
	return b
}
