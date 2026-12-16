package studio

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

func newTestService(t *testing.T) (*Service, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return New(st, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil))), st
}

func addTestLibraryFile(t *testing.T, st *store.Store, name, kind string) *model.LibraryFile {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	file, err := st.CreateLibraryFile(model.LibraryFile{
		Kind: kind, Path: path, Root: dir, Title: name, Platform: "Local",
	})
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func TestCreateImageJobValidatesSourceAndDefaults(t *testing.T) {
	service, st := newTestService(t)
	image := addTestLibraryFile(t, st, "photo.png", "image")
	video := addTestLibraryFile(t, st, "clip.mp4", "video")
	job, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{image.ID},
		Config: json.RawMessage(`{"outputFormat":"webp","quality":82}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Operation != "image_edit" || job.TargetKind != "image" || job.TargetFormat != "webp" {
		t.Fatalf("job = %+v", job)
	}
	if job.OutputDir != "Studio/Images" || job.MaxAttempts != 3 {
		t.Fatalf("defaults = outputDir %q maxAttempts %d", job.OutputDir, job.MaxAttempts)
	}
	if job.SourceFileID != image.ID || len(job.InputFiles) != 1 {
		t.Fatalf("source linkage = %q %v", job.SourceFileID, job.InputFiles)
	}
	project, err := st.CreateStudioProject(model.StudioProject{Kind: "image", Name: "Linked", Document: json.RawMessage(`{}`)})
	if err != nil {
		t.Fatal(err)
	}
	linked, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{image.ID}, ProjectID: project.ID,
		Config: json.RawMessage(`{"outputFormat":"png"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if linked.ProjectID != project.ID {
		t.Fatalf("image job project link = %q, want %q", linked.ProjectID, project.ID)
	}
	if _, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{video.ID}, Config: json.RawMessage(`{"outputFormat":"png"}`),
	}); err == nil {
		t.Fatal("image edit accepted a video source")
	} else {
		var invalid *ValidationError
		if !errors.As(err, &invalid) {
			t.Fatalf("error = %T, want *ValidationError", err)
		}
	}
	if _, err := service.CreateJob(context.Background(), JobParams{Operation: "image_edit"}); err == nil {
		t.Fatal("image edit accepted an empty input list")
	}
	if _, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_batch", FileIDs: []string{image.ID},
		Config: json.RawMessage(`{"outputFormat":"png","nameSuffix":"../escape"}`),
	}); err == nil {
		t.Fatal("image batch accepted a path-like name suffix")
	}
	if _, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_gif_frames", FileIDs: []string{image.ID}, Config: json.RawMessage(`{"outputFormat":"png"}`),
	}); err == nil {
		t.Fatal("GIF frame extraction accepted a non-GIF image")
	}
}

func TestCreateProjectExportSnapshotsDocumentAndVersionedTimeline(t *testing.T) {
	service, st := newTestService(t)
	video := addTestLibraryFile(t, st, "clip.mp4", "video")
	project, err := st.CreateStudioProject(model.StudioProject{
		Kind: "video", Name: "Snapshot",
		Document: json.RawMessage(`{"clips":[{"id":"v1","fileId":"` + video.ID + `","sourceStart":0,"duration":2,"timelineStart":0,"speed":1,"volume":1,"muted":false,"fit":"contain"}],"audioTracks":[],"overlays":[],"subtitles":[]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	job, err := service.CreateJob(context.Background(), JobParams{
		Operation: "video_export", ProjectID: project.ID,
		Config: json.RawMessage(`{"export":{"targetFormat":"mp4","width":640,"height":360,"fps":25,"videoCodec":"h264","audioCodec":"aac","mode":"high"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if job.Operation != "video_export" || job.TargetKind != "video" || job.TargetFormat != "mp4" || job.ProjectID != project.ID {
		t.Fatalf("job = %+v", job)
	}
	if job.SourceFileID != video.ID || job.OutputDir != "Studio/Projects" {
		t.Fatalf("project source/output = %q %q", job.SourceFileID, job.OutputDir)
	}
	var snapshot map[string]json.RawMessage
	if err := json.Unmarshal(job.Config, &snapshot); err != nil {
		t.Fatal(err)
	}
	if len(snapshot["project"]) == 0 || len(snapshot["export"]) == 0 {
		t.Fatalf("config did not snapshot project and export: %s", job.Config)
	}
	audioProject, err := st.CreateStudioProject(model.StudioProject{Kind: "audio", Name: "Audio only", Document: json.RawMessage(`{"audioTracks":[]}`)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.CreateJob(context.Background(), JobParams{Operation: "video_export", ProjectID: audioProject.ID}); err == nil {
		t.Fatal("video export accepted an audio project")
	}
}

func TestCreateImageJobRejectsUneditableImageFormats(t *testing.T) {
	service, st := newTestService(t)
	svg := addTestLibraryFile(t, st, "vector.svg", "image")
	if _, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{svg.ID}, Config: json.RawMessage(`{"outputFormat":"png"}`),
	}); err == nil {
		t.Fatal("Image Studio accepted an SVG source")
	}
}

func newRunningService(t *testing.T, runner processorRunner) (*Service, *store.Store) {
	t.Helper()
	downloadDir := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(downloadDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEDIAPUMP_PROCESSOR_PATH", exe)
	settings, err := st.GetSettings()
	if err != nil {
		t.Fatal(err)
	}
	settings.Downloads.Directory = downloadDir
	settings.Engine.FFmpegPath = exe
	settings.Engine.FFprobePath = exe
	settings.Converter.Concurrency = 2
	if _, err := st.SaveSettings(settings); err != nil {
		t.Fatal(err)
	}
	service := New(st, nil, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	service.runProcess = runner
	return service, st
}

func waitForActiveEmpty(t *testing.T, service *Service) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		service.mu.Lock()
		empty := len(service.active) == 0
		service.mu.Unlock()
		if empty {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the processing worker did not stop")
}

func TestCompatibilityCreatePopulatesLegacyFields(t *testing.T) {
	service, st := newTestService(t)
	video := addTestLibraryFile(t, st, "clip.mp4", "video")
	audio, err := service.Create(context.Background(), Params{
		FileID: video.ID, TargetFormat: "mp3", BitrateKbps: 128, MaxHeight: 1080, OutputDirectory: "Converted",
	})
	if err != nil {
		t.Fatal(err)
	}
	if audio.Mode != "audio" || audio.BitrateKbps != 128 || audio.TargetKind != "audio" || audio.MaxHeight != 0 {
		t.Fatalf("audio compatibility fields = mode %q bitrate %d kind %q height %d", audio.Mode, audio.BitrateKbps, audio.TargetKind, audio.MaxHeight)
	}
	if len(audio.InputFiles) != 1 || audio.InputFiles[0] != video.ID {
		t.Fatalf("audio compatibility inputs = %v", audio.InputFiles)
	}
	videoJob, err := service.Create(context.Background(), Params{
		FileID: video.ID, TargetFormat: "mp4", Mode: "small", BitrateKbps: 160, MaxHeight: 0, OutputDirectory: "Converted",
	})
	if err != nil {
		t.Fatal(err)
	}
	if videoJob.Mode != "small" || videoJob.BitrateKbps != 160 || videoJob.MaxHeight != 720 {
		t.Fatalf("video compatibility fields = mode %q bitrate %d height %d", videoJob.Mode, videoJob.BitrateKbps, videoJob.MaxHeight)
	}
}

func TestRunningJobControlsCoordinateWithTheWorker(t *testing.T) {
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	service, st := newRunningService(t, func(ctx context.Context, _ string, _ processorRequest, _ func(processorEvent)) (*processorResult, error) {
		started <- struct{}{}
		select {
		case <-ctx.Done():
			// Simulate a process that takes a moment to stop after cancellation.
			<-release
			return nil, ctx.Err()
		case <-release:
			return nil, errors.New("simulated engine failure")
		}
	})
	image := addTestLibraryFile(t, st, "photo.png", "image")
	job, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{image.ID}, Config: json.RawMessage(`{"outputFormat":"png"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	service.Start(context.Background())
	defer service.Stop()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the worker did not start the job")
	}
	paused, err := service.Pause(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != "paused" {
		t.Fatalf("paused status = %s", paused.Status)
	}
	if _, err := service.Resume(job.ID); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("resume while the old worker is stopping = %v, want ErrInvalidState", err)
	}
	close(release)
	waitForActiveEmpty(t, service)
	resumed, err := service.Resume(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != "queued" {
		t.Fatalf("resumed status = %s", resumed.Status)
	}
	cancelled, err := service.Cancel(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != "cancelled" {
		t.Fatalf("cancelled status = %s", cancelled.Status)
	}
	waitForActiveEmpty(t, service)
	current, err := st.GetConversion(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != "cancelled" {
		t.Fatalf("job status after cancellation = %s", current.Status)
	}
}

func TestQueuedJobControls(t *testing.T) {
	service, st := newTestService(t)
	image := addTestLibraryFile(t, st, "photo.png", "image")
	job, err := service.CreateJob(context.Background(), JobParams{
		Operation: "image_edit", FileIDs: []string{image.ID}, Config: json.RawMessage(`{"outputFormat":"png"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	paused, err := service.Pause(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != "paused" {
		t.Fatalf("paused status = %s", paused.Status)
	}
	resumed, err := service.Resume(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != "queued" {
		t.Fatalf("resumed status = %s", resumed.Status)
	}
	cancelled, err := service.Cancel(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != "cancelled" {
		t.Fatalf("cancelled status = %s", cancelled.Status)
	}
	retried, err := service.Retry(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if retried.Status != "queued" || retried.Attempts != 0 {
		t.Fatalf("retried job = %+v", retried)
	}
	if _, err := service.Pause(job.ID); err != nil {
		t.Fatal(err)
	}
	if err := service.Delete(job.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetConversion(job.ID); !store.IsNotFound(err) {
		t.Fatalf("deleted job error = %v, want not found", err)
	}
}
