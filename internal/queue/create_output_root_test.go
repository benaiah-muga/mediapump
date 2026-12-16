package queue

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

func newCreateTestManager(t *testing.T) (*Manager, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.EnsureBuiltinProfiles(); err != nil {
		t.Fatal(err)
	}
	return &Manager{store: st, allowGeneric: true, log: slog.New(slog.NewTextHandler(io.Discard, nil))}, st
}

func TestCreateStoresPerDownloadOutputRootAndFlatOutput(t *testing.T) {
	manager, _ := newCreateTestManager(t)
	customRoot := t.TempDir()
	job, err := manager.Create(context.Background(), model.JobRequest{
		URL: "https://example.com/video.mp4", ProfileID: "best-quality",
		OutputRoot: customRoot, FlatOutput: true, Destination: "Kept", Organization: []string{"platform", "channel"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Request.OutputRoot != customRoot {
		t.Fatalf("output root = %q, want %q", job.Request.OutputRoot, customRoot)
	}
	if !job.Request.FlatOutput {
		t.Fatal("flat output was not persisted")
	}
	if job.Request.Destination != "Kept" || len(job.Request.Organization) != 0 {
		t.Fatalf("flat output destination/organization = %q %v, want Kept and no organization rules", job.Request.Destination, job.Request.Organization)
	}
}

func TestCreateRejectsOutputRootThatIsAFile(t *testing.T) {
	manager, _ := newCreateTestManager(t)
	file := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := manager.Create(context.Background(), model.JobRequest{
		URL: "https://example.com/video.mp4", ProfileID: "best-quality", OutputRoot: file,
	})
	if err == nil {
		t.Fatal("expected a validation error for a file output root")
	}
	if _, ok := err.(*ValidationError); !ok {
		t.Fatalf("error = %T, want *ValidationError", err)
	}
}
