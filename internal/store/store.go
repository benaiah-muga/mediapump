// Package store is Mediapump's SQLite persistence layer.
package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
)

type Store struct {
	db       *sql.DB
	defaults config.Settings
	path     string
}

type migration struct {
	Version int
	Name    string
	SQL     string
}

var migrations = []migration{
	{Version: 1, Name: "initial schema", SQL: schemaV1},
	{Version: 2, Name: "media studio", SQL: schemaV2},
}

func Open(path string, defaults config.Settings) (*Store, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	q := u.Query()
	q.Add("_pragma", "busy_timeout(8000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(NORMAL)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, defaults: defaults, path: abs}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	if _, err := s.GetSettings(); err != nil {
		// Settings errors are surfaced to the caller; the daemon can still run
		// with defaults if the API handles this gracefully, but corruption should
		// not be silently overwritten.
		db.Close()
		return nil, err
	}
	row := s.db.QueryRow(`SELECT COUNT(*) FROM settings WHERE key = ?`, config.SettingsKey)
	var count int
	if err := row.Scan(&count); err != nil {
		db.Close()
		return nil, err
	}
	if count == 0 {
		if _, err := s.SaveSettings(defaults); err != nil {
			db.Close()
			return nil, err
		}
	}
	if err := s.EnsureBuiltinProfiles(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) DBPath() string { return s.path }

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY,
		name TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`); err != nil {
		return err
	}
	for _, m := range migrations {
		var exists int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.Version).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.SQL); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d (%s): %w", m.Version, m.Name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)`, m.Version, m.Name, now()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

func nowTime() time.Time { return time.Now().UTC() }

// IsNotFound reports whether an error is a missing-row error.
func IsNotFound(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// IsUniqueViolation reports whether SQLite rejected a duplicate unique value.
func IsUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "unique constraint") || strings.Contains(lower, "constraint failed: unique")
}

func (s *Store) GetSettings() (config.Settings, error) {
	var raw string
	err := s.db.QueryRow(`SELECT value FROM settings WHERE key = ?`, config.SettingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return s.defaults, nil
	}
	if err != nil {
		return config.Settings{}, err
	}
	cur := s.defaults
	if err := json.Unmarshal([]byte(raw), &cur); err != nil {
		return config.Settings{}, fmt.Errorf("stored settings are invalid: %w", err)
	}
	if err := config.ValidateAndNormalize(&cur); err != nil {
		return config.Settings{}, fmt.Errorf("stored settings need repair: %w", err)
	}
	return cur, nil
}

// SaveSettings validates and persists a complete settings document.
func (s *Store) SaveSettings(v config.Settings) (config.Settings, error) {
	if err := config.ValidateAndNormalize(&v); err != nil {
		return config.Settings{}, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return config.Settings{}, err
	}
	_, err = s.db.Exec(`INSERT INTO settings (key, value, updated_at) VALUES (?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		config.SettingsKey, string(b), now())
	if err != nil {
		return config.Settings{}, err
	}
	return v, nil
}

const schemaV1 = `
CREATE TABLE settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE jobs (
	id TEXT PRIMARY KEY,
	url TEXT NOT NULL,
	video_id TEXT NOT NULL DEFAULT '',
	type TEXT NOT NULL DEFAULT 'video',
	title TEXT NOT NULL DEFAULT '',
	uploader TEXT NOT NULL DEFAULT '',
	thumbnail TEXT NOT NULL DEFAULT '',
	duration REAL NOT NULL DEFAULT 0,
	playlist_id TEXT NOT NULL DEFAULT '',
	playlist_title TEXT NOT NULL DEFAULT '',
	playlist_item_id TEXT NOT NULL DEFAULT '',
	profile_id TEXT NOT NULL DEFAULT '',
	request TEXT NOT NULL,
	status TEXT NOT NULL,
	queue_order INTEGER NOT NULL DEFAULT 0,
	priority INTEGER NOT NULL DEFAULT 0,
	progress REAL NOT NULL DEFAULT 0,
	speed REAL NOT NULL DEFAULT 0,
	eta INTEGER NOT NULL DEFAULT 0,
	downloaded_bytes INTEGER NOT NULL DEFAULT 0,
	total_bytes INTEGER NOT NULL DEFAULT 0,
	stage TEXT NOT NULL DEFAULT '',
	error_code TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	error_detail TEXT NOT NULL DEFAULT '',
	recommendation TEXT NOT NULL DEFAULT '',
	attempts INTEGER NOT NULL DEFAULT 0,
	max_attempts INTEGER NOT NULL DEFAULT 3,
	scheduled_at TEXT NOT NULL DEFAULT '',
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	output_path TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX idx_jobs_status ON jobs(status, priority DESC, queue_order, created_at);
CREATE INDEX idx_jobs_created ON jobs(created_at);
CREATE INDEX idx_jobs_video ON jobs(video_id);
CREATE INDEX idx_jobs_playlist_item ON jobs(playlist_item_id);
CREATE INDEX idx_jobs_scheduled ON jobs(scheduled_at);

CREATE TABLE profiles (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL COLLATE NOCASE UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	builtin INTEGER NOT NULL DEFAULT 0,
	config TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE library_files (
	id TEXT PRIMARY KEY,
	job_id TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL UNIQUE,
	root TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	channel TEXT NOT NULL DEFAULT '',
	channel_id TEXT NOT NULL DEFAULT '',
	platform TEXT NOT NULL DEFAULT 'YouTube',
	duration REAL NOT NULL DEFAULT 0,
	width INTEGER NOT NULL DEFAULT 0,
	height INTEGER NOT NULL DEFAULT 0,
	fps REAL NOT NULL DEFAULT 0,
	video_codec TEXT NOT NULL DEFAULT '',
	audio_codec TEXT NOT NULL DEFAULT '',
	container TEXT NOT NULL DEFAULT '',
	format_label TEXT NOT NULL DEFAULT '',
	size INTEGER NOT NULL DEFAULT 0,
	fingerprint TEXT NOT NULL DEFAULT '',
	subtitle_files TEXT NOT NULL DEFAULT '[]',
	category TEXT NOT NULL DEFAULT '',
	tags TEXT NOT NULL DEFAULT '[]',
	playlist_id TEXT NOT NULL DEFAULT '',
	playlist_title TEXT NOT NULL DEFAULT '',
	source_url TEXT NOT NULL DEFAULT '',
	video_id TEXT NOT NULL DEFAULT '',
	upload_date TEXT NOT NULL DEFAULT '',
	favorite INTEGER NOT NULL DEFAULT 0,
	missing INTEGER NOT NULL DEFAULT 0,
	watched INTEGER NOT NULL DEFAULT 0,
	watch_position REAL NOT NULL DEFAULT 0,
	downloaded_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX idx_library_downloaded ON library_files(downloaded_at DESC);
CREATE INDEX idx_library_title ON library_files(title);
CREATE INDEX idx_library_channel ON library_files(channel);
CREATE INDEX idx_library_category ON library_files(category);
CREATE INDEX idx_library_fingerprint ON library_files(fingerprint);
CREATE INDEX idx_library_video ON library_files(video_id);
CREATE INDEX idx_library_missing ON library_files(missing);

CREATE TABLE collections (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL COLLATE NOCASE UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE collection_files (
	collection_id TEXT NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
	file_id TEXT NOT NULL REFERENCES library_files(id) ON DELETE CASCADE,
	added_at TEXT NOT NULL,
	PRIMARY KEY (collection_id, file_id)
);
CREATE INDEX idx_collection_files_file ON collection_files(file_id);

CREATE TABLE playlists (
	id TEXT PRIMARY KEY,
	url TEXT NOT NULL UNIQUE,
	title TEXT NOT NULL,
	uploader TEXT NOT NULL DEFAULT '',
	thumbnail TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	item_count INTEGER NOT NULL DEFAULT 0,
	auto_sync INTEGER NOT NULL DEFAULT 0,
	sync_interval_minutes INTEGER NOT NULL DEFAULT 360,
	auto_download_new INTEGER NOT NULL DEFAULT 0,
	profile_id TEXT NOT NULL DEFAULT '',
	last_synced_at TEXT NOT NULL DEFAULT '',
	next_sync_at TEXT NOT NULL DEFAULT '',
	last_sync_status TEXT NOT NULL DEFAULT '',
	last_sync_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);

CREATE TABLE playlist_items (
	id TEXT PRIMARY KEY,
	playlist_id TEXT NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
	video_id TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	uploader TEXT NOT NULL DEFAULT '',
	thumbnail TEXT NOT NULL DEFAULT '',
	duration REAL NOT NULL DEFAULT 0,
	upload_date TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	downloaded INTEGER NOT NULL DEFAULT 0,
	job_id TEXT NOT NULL DEFAULT '',
	available INTEGER NOT NULL DEFAULT 1,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(playlist_id, video_id)
);
CREATE INDEX idx_playlist_items_order ON playlist_items(playlist_id, position);
CREATE INDEX idx_playlist_items_video ON playlist_items(video_id);
CREATE INDEX idx_playlist_items_job ON playlist_items(job_id);

CREATE TABLE channels (
	id TEXT PRIMARY KEY,
	url TEXT NOT NULL UNIQUE,
	channel_id TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL,
	thumbnail TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	auto_download INTEGER NOT NULL DEFAULT 0,
	check_interval_minutes INTEGER NOT NULL DEFAULT 360,
	profile_id TEXT NOT NULL DEFAULT '',
	destination TEXT NOT NULL DEFAULT '',
	ignore_shorts INTEGER NOT NULL DEFAULT 0,
	min_duration_seconds INTEGER NOT NULL DEFAULT 0,
	max_duration_seconds INTEGER NOT NULL DEFAULT 0,
	subtitles_mode TEXT NOT NULL DEFAULT 'profile',
	subtitle_languages TEXT NOT NULL DEFAULT '',
	notify INTEGER NOT NULL DEFAULT 1,
	last_checked_at TEXT NOT NULL DEFAULT '',
	next_check_at TEXT NOT NULL DEFAULT '',
	last_check_status TEXT NOT NULL DEFAULT '',
	last_check_error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX idx_channels_next_check ON channels(next_check_at);

CREATE TABLE channel_videos (
	id TEXT PRIMARY KEY,
	channel_id TEXT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
	video_id TEXT NOT NULL DEFAULT '',
	url TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	thumbnail TEXT NOT NULL DEFAULT '',
	duration REAL NOT NULL DEFAULT 0,
	upload_date TEXT NOT NULL DEFAULT '',
	position INTEGER NOT NULL DEFAULT 0,
	downloaded INTEGER NOT NULL DEFAULT 0,
	job_id TEXT NOT NULL DEFAULT '',
	first_seen_at TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(channel_id, video_id)
);
CREATE INDEX idx_channel_videos_channel ON channel_videos(channel_id, position);
CREATE INDEX idx_channel_videos_job ON channel_videos(job_id);

CREATE TABLE sync_runs (
	id TEXT PRIMARY KEY,
	target_type TEXT NOT NULL,
	target_id TEXT NOT NULL,
	target_title TEXT NOT NULL DEFAULT '',
	trigger TEXT NOT NULL DEFAULT 'manual',
	status TEXT NOT NULL,
	started_at TEXT NOT NULL,
	finished_at TEXT NOT NULL DEFAULT '',
	new_items INTEGER NOT NULL DEFAULT 0,
	queued INTEGER NOT NULL DEFAULT 0,
	error TEXT NOT NULL DEFAULT '',
	details TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_sync_runs_target ON sync_runs(target_type, target_id, started_at DESC);

CREATE TABLE notifications (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	title TEXT NOT NULL,
	body TEXT NOT NULL DEFAULT '',
	link TEXT NOT NULL DEFAULT '',
	read INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL
);
CREATE INDEX idx_notifications_created ON notifications(created_at DESC);
CREATE INDEX idx_notifications_read ON notifications(read);

CREATE TABLE conversions (
	id TEXT PRIMARY KEY,
	source_file_id TEXT NOT NULL,
	source_path TEXT NOT NULL,
	source_title TEXT NOT NULL DEFAULT '',
	target_format TEXT NOT NULL,
	target_kind TEXT NOT NULL,
	bitrate_kbps INTEGER NOT NULL DEFAULT 0,
	max_height INTEGER NOT NULL DEFAULT 0,
	mode TEXT NOT NULL DEFAULT 'balanced',
	output_dir TEXT NOT NULL DEFAULT '',
	output_path TEXT NOT NULL DEFAULT '',
	output_file_id TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	progress REAL NOT NULL DEFAULT 0,
	speed TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	started_at TEXT NOT NULL DEFAULT '',
	finished_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL
);
CREATE INDEX idx_conversions_created ON conversions(created_at DESC);
CREATE INDEX idx_conversions_status ON conversions(status, created_at);
`

const schemaV2 = `
ALTER TABLE library_files ADD COLUMN kind TEXT NOT NULL DEFAULT '';
ALTER TABLE library_files ADD COLUMN source_file_id TEXT NOT NULL DEFAULT '';
ALTER TABLE library_files ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE conversions ADD COLUMN operation TEXT NOT NULL DEFAULT 'convert';
ALTER TABLE conversions ADD COLUMN input_files TEXT NOT NULL DEFAULT '[]';
ALTER TABLE conversions ADD COLUMN config TEXT NOT NULL DEFAULT '{}';
ALTER TABLE conversions ADD COLUMN output_root TEXT NOT NULL DEFAULT '';
ALTER TABLE conversions ADD COLUMN output_paths TEXT NOT NULL DEFAULT '[]';
ALTER TABLE conversions ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE conversions ADD COLUMN stage TEXT NOT NULL DEFAULT '';
ALTER TABLE conversions ADD COLUMN priority INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversions ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE conversions ADD COLUMN max_attempts INTEGER NOT NULL DEFAULT 3;
UPDATE library_files SET kind = CASE
	WHEN lower(container) IN ('jpg','jpeg','png','webp','avif','gif','bmp','tiff','tif','heic','heif','ico','svg')
		OR lower(path) LIKE '%.jpg' OR lower(path) LIKE '%.jpeg' OR lower(path) LIKE '%.png'
		OR lower(path) LIKE '%.webp' OR lower(path) LIKE '%.avif' OR lower(path) LIKE '%.gif'
		OR lower(path) LIKE '%.bmp' OR lower(path) LIKE '%.tiff' OR lower(path) LIKE '%.tif'
		OR lower(path) LIKE '%.heic' OR lower(path) LIKE '%.heif' OR lower(path) LIKE '%.ico'
		OR lower(path) LIKE '%.svg' THEN 'image'
	WHEN width = 0 AND height = 0 AND (
		lower(container) IN ('mp3','m4a','opus','flac','wav','ogg','aac','wma','aiff')
		OR lower(path) LIKE '%.mp3' OR lower(path) LIKE '%.m4a' OR lower(path) LIKE '%.opus'
		OR lower(path) LIKE '%.flac' OR lower(path) LIKE '%.wav' OR lower(path) LIKE '%.ogg'
		OR lower(path) LIKE '%.aac' OR lower(path) LIKE '%.wma' OR lower(path) LIKE '%.aiff'
	) THEN 'audio'
	ELSE 'video'
END WHERE kind = '';
UPDATE conversions SET input_files = json_array(source_file_id) WHERE input_files = '[]' AND source_file_id <> '';
UPDATE conversions SET output_paths = json_array(output_path) WHERE output_paths = '[]' AND output_path <> '';
UPDATE conversions SET config = json_object(
	'targetFormat', target_format,
	'mode', mode,
	'maxHeight', max_height,
	'audioBitrateKbps', bitrate_kbps
) WHERE config = '{}' AND operation = 'convert';
CREATE INDEX idx_conversions_priority ON conversions(status, priority DESC, created_at ASC);
CREATE TABLE studio_projects (
	id TEXT PRIMARY KEY,
	kind TEXT NOT NULL,
	name TEXT NOT NULL,
	version INTEGER NOT NULL DEFAULT 1,
	document TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX idx_studio_projects_kind ON studio_projects(kind, updated_at DESC);
CREATE TABLE studio_project_versions (
	project_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	document TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (project_id, version)
);
`

// EnsureBuiltinProfiles seeds shipped presets without overwriting user edits.
func (s *Store) EnsureBuiltinProfiles() error {
	for _, bp := range config.BuiltinProfiles() {
		cfg := bp.Config
		raw, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		_, err = s.db.Exec(`INSERT OR IGNORE INTO profiles (id, name, description, builtin, config, created_at, updated_at)
			VALUES (?, ?, ?, 1, ?, ?, ?)`, bp.ID, bp.Name, bp.Description, string(raw), now(), now())
		if err != nil {
			return err
		}
	}
	return nil
}

// ListProfileNames returns all profile names for duplicate-name checks.
func (s *Store) ProfileNameExists(name string, exceptID string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM profiles WHERE name = ? COLLATE NOCASE AND id != ?`, name, exceptID).Scan(&n)
	return n > 0, err
}

// Playlist exists check helper.
func (s *Store) PlaylistByURL(rawURL string) (*model.Playlist, error) {
	row := s.db.QueryRow(playlistSelect+` WHERE url = ?`, rawURL)
	return scanPlaylist(row, false)
}

// Channel exists check helper.
func (s *Store) ChannelByURL(rawURL string) (*model.Channel, error) {
	row := s.db.QueryRow(channelSelect+` WHERE url = ?`, rawURL)
	return scanChannel(row, false)
}
