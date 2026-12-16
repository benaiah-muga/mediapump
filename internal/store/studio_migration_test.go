package store

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
)

func TestV2MigrationBackfillsLegacyStudioMetadata(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "legacy.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at TEXT NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(schemaV1); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations (version, name, applied_at) VALUES (1, 'initial schema', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO library_files
		(id, path, root, title, width, height, video_codec, audio_codec, container, downloaded_at, created_at, updated_at)
		VALUES
		('legacy-image', '/media/photo.jpg', '/media', 'Photo', 640, 360, '', '', 'jpg', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
		('legacy-audio', '/media/song.mp3', '/media', 'Song', 0, 0, '', 'mp3', 'mp3', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
		('legacy-video', '/media/clip.mp4', '/media', 'Clip', 1280, 720, 'h264', 'aac', 'mp4', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversions
		(id, source_file_id, source_path, source_title, target_format, target_kind, bitrate_kbps, max_height, mode, output_dir, output_path, output_file_id, status, created_at, updated_at)
		VALUES ('legacy-conversion', 'legacy-video', '/media/clip.mp4', 'Clip', 'mp3', 'audio', 192, 0, 'audio', 'Converted', '/media/Converted/Clip.mp3', 'legacy-file', 'failed', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	st, err := Open(dbPath, config.DefaultSettings(filepath.Join(dir, "downloads")))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	for _, tc := range []struct {
		kind string
		want int
	}{{"image", 1}, {"audio", 1}, {"video", 1}} {
		items, total, err := st.ListLibrary(LibraryFilter{Kind: tc.kind, Limit: 10})
		if err != nil {
			t.Fatal(err)
		}
		if total != tc.want || len(items) != tc.want {
			t.Fatalf("kind %q returned %d items (total %d), want %d", tc.kind, len(items), total, tc.want)
		}
	}

	conversion, err := st.GetConversion("legacy-conversion")
	if err != nil {
		t.Fatal(err)
	}
	if len(conversion.InputFiles) != 1 || conversion.InputFiles[0] != "legacy-video" {
		t.Fatalf("legacy input files = %v", conversion.InputFiles)
	}
	if len(conversion.OutputPaths) != 1 || conversion.OutputPaths[0] != "/media/Converted/Clip.mp3" {
		t.Fatalf("legacy output paths = %v", conversion.OutputPaths)
	}
	var legacy ConfigProbe
	if err := json.Unmarshal(conversion.Config, &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.TargetFormat != "mp3" || legacy.Mode != "audio" || legacy.Bitrate != 192 {
		t.Fatalf("legacy config = %s", conversion.Config)
	}
}

type ConfigProbe struct {
	TargetFormat string  `json:"targetFormat"`
	Mode         string  `json:"mode"`
	Bitrate      float64 `json:"audioBitrateKbps"`
}
