package store

import (
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func (s *Store) CreateSyncRun(run model.SyncRun) (*model.SyncRun, error) {
	if run.ID == "" {
		run.ID = uuid.NewString()
	}
	if run.StartedAt == "" {
		run.StartedAt = now()
	}
	if run.Status == "" {
		run.Status = "running"
	}
	if run.Trigger == "" {
		run.Trigger = "manual"
	}
	_, err := s.db.Exec(`INSERT INTO sync_runs (id, target_type, target_id, target_title, trigger, status, started_at,
		finished_at, new_items, queued, error, details) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		run.ID, run.TargetType, run.TargetID, run.TargetTitle, run.Trigger, run.Status, run.StartedAt,
		run.FinishedAt, run.NewItems, run.Queued, run.Error, run.Details)
	if err != nil {
		return nil, err
	}
	return &run, nil
}

func (s *Store) FinishSyncRun(id, status string, newItems, queued int, errMsg, details string) error {
	_, err := s.db.Exec(`UPDATE sync_runs SET status=?, finished_at=?, new_items=?, queued=?, error=?, details=? WHERE id=?`,
		status, now(), newItems, queued, errMsg, details, id)
	return err
}

func (s *Store) ListSyncRuns(targetType, targetID string, limit int) ([]model.SyncRun, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.db.Query(`SELECT id, target_type, target_id, target_title, trigger, status, started_at,
		finished_at, new_items, queued, error, details FROM sync_runs
		WHERE target_type = ? AND target_id = ? ORDER BY started_at DESC LIMIT ?`, targetType, targetID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.SyncRun{}
	for rows.Next() {
		var r model.SyncRun
		if err := rows.Scan(&r.ID, &r.TargetType, &r.TargetID, &r.TargetTitle, &r.Trigger, &r.Status, &r.StartedAt,
			&r.FinishedAt, &r.NewItems, &r.Queued, &r.Error, &r.Details); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CreateNotification(n model.Notification) (*model.Notification, error) {
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.CreatedAt == "" {
		n.CreatedAt = now()
	}
	_, err := s.db.Exec(`INSERT INTO notifications (id, kind, title, body, link, read, created_at) VALUES (?,?,?,?,?,?,?)`,
		n.ID, n.Kind, n.Title, n.Body, n.Link, boolInt(n.Read), n.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &n, nil
}

func (s *Store) ListNotifications(limit int, unreadOnly bool) ([]model.Notification, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := `SELECT id, kind, title, body, link, read, created_at FROM notifications`
	if unreadOnly {
		query += " WHERE read = 0"
	}
	query += " ORDER BY created_at DESC LIMIT ?"
	rows, err := s.db.Query(query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Notification{}
	for rows.Next() {
		var n model.Notification
		var read int
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Link, &read, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.Read = read != 0
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) UnreadNotificationCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM notifications WHERE read = 0`).Scan(&n)
	return n, err
}

func (s *Store) MarkNotificationRead(id string) error {
	_, err := s.db.Exec(`UPDATE notifications SET read = 1 WHERE id = ?`, id)
	return err
}

func (s *Store) MarkAllNotificationsRead() error {
	_, err := s.db.Exec(`UPDATE notifications SET read = 1 WHERE read = 0`)
	return err
}

func (s *Store) DeleteNotification(id string) error {
	_, err := s.db.Exec(`DELETE FROM notifications WHERE id = ?`, id)
	return err
}

const conversionSelect = `id, source_file_id, source_path, source_title, target_format, target_kind, bitrate_kbps,
	max_height, mode, output_dir, output_path, output_file_id, status, progress, speed, error, created_at, started_at,
	finished_at, updated_at, operation, input_files, config, output_root, output_paths, project_id, stage, priority,
	attempts, max_attempts`

func scanConversion(row rowScanner) (*model.Conversion, error) {
	c := &model.Conversion{}
	var inputs, outputs, config string
	if err := row.Scan(&c.ID, &c.SourceFileID, &c.SourcePath, &c.SourceTitle, &c.TargetFormat, &c.TargetKind,
		&c.BitrateKbps, &c.MaxHeight, &c.Mode, &c.OutputDir, &c.OutputPath, &c.OutputFileID, &c.Status, &c.Progress,
		&c.Speed, &c.Error, &c.CreatedAt, &c.StartedAt, &c.FinishedAt, &c.UpdatedAt, &c.Operation, &inputs, &config,
		&c.OutputRoot, &outputs, &c.ProjectID, &c.Stage, &c.Priority, &c.Attempts, &c.MaxAttempts); err != nil {
		return nil, err
	}
	if inputs != "" && inputs != "null" {
		_ = json.Unmarshal([]byte(inputs), &c.InputFiles)
	}
	if outputs != "" && outputs != "null" {
		_ = json.Unmarshal([]byte(outputs), &c.OutputPaths)
	}
	if config != "" && config != "null" {
		c.Config = json.RawMessage(config)
	}
	return c, nil
}

func (s *Store) CreateConversion(c model.Conversion) (*model.Conversion, error) {
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	if c.Status == "" {
		c.Status = "queued"
	}
	if c.Mode == "" {
		c.Mode = "balanced"
	}
	if c.Operation == "" {
		c.Operation = "convert"
	}
	if c.MaxAttempts <= 0 {
		c.MaxAttempts = 3
	}
	if c.Config == nil {
		c.Config = json.RawMessage(`{}`)
	}
	inputs, _ := json.Marshal(c.InputFiles)
	outputs, _ := json.Marshal(c.OutputPaths)
	ts := now()
	c.CreatedAt, c.UpdatedAt = ts, ts
	_, err := s.db.Exec(`INSERT INTO conversions (id, source_file_id, source_path, source_title, target_format, target_kind,
		bitrate_kbps, max_height, mode, output_dir, output_path, output_file_id, status, progress, speed, error,
		created_at, started_at, finished_at, updated_at, operation, input_files, config, output_root, output_paths,
		project_id, stage, priority, attempts, max_attempts) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		c.ID, c.SourceFileID, c.SourcePath, c.SourceTitle, c.TargetFormat, c.TargetKind, c.BitrateKbps, c.MaxHeight,
		c.Mode, c.OutputDir, c.OutputPath, c.OutputFileID, c.Status, c.Progress, c.Speed, c.Error, c.CreatedAt,
		c.StartedAt, c.FinishedAt, c.UpdatedAt, c.Operation, string(inputs), string(c.Config), c.OutputRoot,
		string(outputs), c.ProjectID, c.Stage, c.Priority, c.Attempts, c.MaxAttempts)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) GetConversion(id string) (*model.Conversion, error) {
	return scanConversion(s.db.QueryRow(`SELECT `+conversionSelect+` FROM conversions WHERE id = ?`, id))
}

func (s *Store) ListConversions(limit int) ([]model.Conversion, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`SELECT `+conversionSelect+` FROM conversions ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Conversion{}
	for rows.Next() {
		c, err := scanConversion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) RecoverConversions() (int64, error) {
	res, err := s.db.Exec(`UPDATE conversions SET status='queued', speed='', updated_at=? WHERE status = 'running'`, now())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// NextQueuedConversion returns the oldest queued conversion.
func (s *Store) NextQueuedConversion() (*model.Conversion, error) {
	return s.NextQueuedConversionExcluding(nil)
}

// NextQueuedConversionExcluding returns the next queued job whose ID is not
// already active in the calling worker. Active IDs are excluded so a dispatch
// row cannot be selected twice before its worker claims it.
func (s *Store) NextQueuedConversionExcluding(exclude []string) (*model.Conversion, error) {
	query := `SELECT ` + conversionSelect + ` FROM conversions WHERE status = 'queued'`
	args := make([]any, 0, len(exclude))
	if len(exclude) > 0 {
		placeholders := make([]string, len(exclude))
		for i, id := range exclude {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query += ` AND id NOT IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY priority DESC, created_at ASC LIMIT 1`
	return scanConversion(s.db.QueryRow(query, args...))
}

func (s *Store) StartConversion(id string) (bool, error) {
	ts := now()
	res, err := s.db.Exec(`UPDATE conversions SET status='running', progress=0, speed='', error='', stage='', started_at=?, attempts=attempts+1, updated_at=? WHERE id=? AND status='queued'`, ts, ts, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (s *Store) UpdateConversionProgress(id string, progress float64, speed string) error {
	_, err := s.db.Exec(`UPDATE conversions SET progress=?, speed=?, updated_at=? WHERE id=?`, progress, speed, now(), id)
	return err
}

func (s *Store) UpdateConversionStage(id string, progress float64, speed, stage string) error {
	_, err := s.db.Exec(`UPDATE conversions SET progress=?, speed=?, stage=?, updated_at=? WHERE id=?`, progress, speed, stage, now(), id)
	return err
}

func (s *Store) CompleteConversion(id, outputPath, fileID string) error {
	return s.CompleteConversionOutputs(id, outputPath, fileID, nil)
}

func (s *Store) CompleteConversionOutputs(id, outputPath, fileID string, outputs []string) error {
	ts := now()
	if outputs == nil {
		outputs = []string{}
	}
	raw, _ := json.Marshal(outputs)
	_, err := s.db.Exec(`UPDATE conversions SET status='completed', progress=100, speed='', stage='', output_path=?, output_file_id=?,
		output_paths=?, finished_at=?, updated_at=? WHERE id=?`, outputPath, fileID, string(raw), ts, ts, id)
	return err
}

func (s *Store) FailConversion(id, errMsg string) error {
	ts := now()
	_, err := s.db.Exec(`UPDATE conversions SET status='failed', speed='', error=?, finished_at=?, updated_at=? WHERE id=?`, errMsg, ts, ts, id)
	return err
}

func (s *Store) SetConversionStatus(id, status, errMsg string) error {
	ts := now()
	_, err := s.db.Exec(`UPDATE conversions SET status=?, speed='', error=?, stage=CASE WHEN ? IN ('paused','queued') THEN '' ELSE stage END,
		finished_at=CASE WHEN ? IN ('completed','failed','cancelled') THEN ? ELSE finished_at END,
		updated_at=? WHERE id=?`, status, errMsg, status, status, ts, ts, id)
	return err
}

func (s *Store) PauseConversion(id string) error {
	_, err := s.db.Exec(`UPDATE conversions SET status='paused', speed='', updated_at=? WHERE id=? AND status IN ('queued','running')`, now(), id)
	return err
}

func (s *Store) ResumeConversion(id string) error {
	_, err := s.db.Exec(`UPDATE conversions SET status='queued', error='', stage='', finished_at='', updated_at=? WHERE id=? AND status='paused'`, now(), id)
	return err
}

func (s *Store) SetConversionPriority(id string, priority int) error {
	_, err := s.db.Exec(`UPDATE conversions SET priority=?, updated_at=? WHERE id=?`, priority, now(), id)
	return err
}

func (s *Store) ReorderConversions(ids []string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	for index, id := range ids {
		priority := len(ids) - index
		if _, err := tx.Exec(`UPDATE conversions SET priority=?, updated_at=? WHERE id=?`, priority, now(), id); err != nil {
			tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) ResetConversionForRetry(id string) error {
	_, err := s.db.Exec(`UPDATE conversions SET status='queued', progress=0, speed='', stage='', error='', output_path='', output_paths='[]', output_file_id='',
		attempts=0, started_at='', finished_at='', updated_at=? WHERE id=?`, now(), id)
	return err
}

func (s *Store) DeleteConversion(id string) error {
	res, err := s.db.Exec(`DELETE FROM conversions WHERE id = ? AND status IN ('completed','failed','cancelled','paused')`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}
