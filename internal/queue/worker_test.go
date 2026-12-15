package queue

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

func TestRemoveDownloadResultStaysInsideOutputDir(t *testing.T) {
	outDir := t.TempDir()
	inside := filepath.Join(outDir, "clip.mp4")
	sidecar := filepath.Join(outDir, "clip.en.vtt")
	outside := filepath.Join(t.TempDir(), "secret.mp4")
	for _, path := range []string{inside, sidecar, outside} {
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	removeDownloadResult(outDir, engine.DownloadResult{
		FilePath: inside, SubtitlePaths: []string{sidecar}, ThumbnailPath: outside,
	})
	for _, path := range []string{inside, sidecar} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("cleanup left %s", path)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Errorf("cleanup touched a file outside the output directory: %v", err)
	}
}

func TestAttemptCleanupRunsOnlyAfterTerminalFailure(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "mediapump.db")
	st, err := store.Open(storePath, config.DefaultSettings(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	manager := &Manager{
		store:  st,
		access: &access.Manager{},
		log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	tests := []struct {
		name       string
		err        error
		reason     string
		attempts   int
		wantFailed bool
		wantClean  bool
	}{
		{name: "terminal", err: errors.New("cdn.example returned HTTP 404: gone"), wantFailed: true, wantClean: true},
		{name: "retryable", err: errors.New("cdn.example returned HTTP 503: upstream unavailable")},
		{name: "exhausted retryable", err: errors.New("cdn.example returned HTTP 503: upstream unavailable"), attempts: 3, wantFailed: true, wantClean: true},
		{name: "paused", err: errors.New("cdn.example returned HTTP 404: gone"), reason: "paused"},
		{name: "cancelled", err: context.Canceled},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			job, err := st.CreateJob(model.Job{URL: "https://example.com/" + tt.name, Title: tt.name})
			if err != nil {
				t.Fatal(err)
			}
			attempts := tt.attempts
			if attempts == 0 {
				attempts = 1
			}
			ok, err := st.StartJobAttempt(job.ID, model.JobDownloading, attempts)
			if err != nil || !ok {
				t.Fatalf("start attempt: ok=%v err=%v", ok, err)
			}
			job.Attempts = attempts
			job.Status = model.JobDownloading
			active := &activeJob{reason: tt.reason}
			cleaned := false
			manager.handleAttemptError(*job, active, "engine", tt.err, func() { cleaned = true })
			after, err := st.GetJob(job.ID)
			if err != nil {
				t.Fatal(err)
			}
			if tt.wantFailed && after.Status != model.JobFailed {
				t.Errorf("status = %s, want failed", after.Status)
			}
			if tt.wantClean != cleaned {
				t.Errorf("cleanup called = %v, want %v", cleaned, tt.wantClean)
			}
		})
	}
}
