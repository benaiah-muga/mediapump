package store

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func TestStudioProjectVersioning(t *testing.T) {
	st := openTestStore(t)
	project, err := st.CreateStudioProject(model.StudioProject{
		Kind: "video", Name: "Demo timeline", Document: json.RawMessage(`{"clips":[{"fileId":"one"}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if project.Version != 1 {
		t.Fatalf("created version = %d, want 1", project.Version)
	}
	updated, err := st.UpdateStudioProject(project.ID, "Demo timeline v2", json.RawMessage(`{"clips":[{"fileId":"two"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != 2 || updated.Name != "Demo timeline v2" {
		t.Fatalf("updated project = %+v", updated)
	}
	versions, err := st.ListStudioProjectVersions(project.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 || versions[0].Version != 2 || versions[1].Version != 1 {
		t.Fatalf("versions = %+v", versions)
	}
	first, err := st.GetStudioProjectVersion(project.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if string(first.Document) != `{"clips":[{"fileId":"one"}]}` {
		t.Fatalf("version one document = %s", first.Document)
	}
	if _, err := st.UpdateStudioProject("missing", "Nope", json.RawMessage(`{}`)); !IsNotFound(err) {
		t.Fatalf("update missing project error = %v, want not found", err)
	}
	if err := st.DeleteStudioProject(project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetStudioProject(project.ID); !IsNotFound(err) {
		t.Fatalf("deleted project error = %v, want not found", err)
	}
}

func TestStudioConversionFieldsAndQueuePriority(t *testing.T) {
	st := openTestStore(t)
	first, err := st.CreateConversion(model.Conversion{
		SourceFileID: "source", SourcePath: "/tmp/source.png", SourceTitle: "Source", Operation: "image_batch",
		InputFiles: []string{"a", "b"}, Config: json.RawMessage(`{"outputFormat":"webp"}`),
		TargetFormat: "webp", TargetKind: "image", OutputRoot: "/tmp/custom", OutputDir: "Studio/Images",
		ProjectID: "project", Priority: 2, MaxAttempts: 4,
	})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetConversion(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Operation != "image_batch" || len(loaded.InputFiles) != 2 || loaded.OutputRoot != "/tmp/custom" || loaded.ProjectID != "project" || loaded.Priority != 2 || loaded.MaxAttempts != 4 {
		t.Fatalf("conversion fields were not persisted: %+v", loaded)
	}
	if string(loaded.Config) != `{"outputFormat":"webp"}` {
		t.Fatalf("config = %s", loaded.Config)
	}
	second, err := st.CreateConversion(model.Conversion{TargetFormat: "mp4", TargetKind: "video", Priority: 10})
	if err != nil {
		t.Fatal(err)
	}
	next, err := st.NextQueuedConversion()
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != second.ID {
		t.Fatalf("next queued = %s, want highest priority %s", next.ID, second.ID)
	}
	if err := st.ReorderConversions([]string{first.ID, second.ID}); err != nil {
		t.Fatal(err)
	}
	next, err = st.NextQueuedConversion()
	if err != nil {
		t.Fatal(err)
	}
	if next.ID != first.ID {
		t.Fatalf("next queued after reorder = %s, want %s", next.ID, first.ID)
	}
	if err := st.PauseConversion(second.ID); err != nil {
		t.Fatal(err)
	}
	paused, _ := st.GetConversion(second.ID)
	if paused.Status != "paused" {
		t.Fatalf("paused status = %s", paused.Status)
	}
	if err := st.ResumeConversion(second.ID); err != nil {
		t.Fatal(err)
	}
	resumed, _ := st.GetConversion(second.ID)
	if resumed.Status != "queued" {
		t.Fatalf("resumed status = %s", resumed.Status)
	}
	if err := st.CompleteConversionOutputs(second.ID, "/tmp/out.mp4", "file", []string{"/tmp/out.mp4"}); err != nil {
		t.Fatal(err)
	}
	completed, _ := st.GetConversion(second.ID)
	if completed.Status != "completed" || len(completed.OutputPaths) != 1 || completed.OutputFileID != "file" {
		t.Fatalf("completed conversion = %+v", completed)
	}
	if err := st.DeleteConversion(second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetConversion(second.ID); !IsNotFound(err) {
		t.Fatalf("deleted conversion error = %v, want not found", err)
	}
}
