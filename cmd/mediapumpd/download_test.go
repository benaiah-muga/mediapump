package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestDownloadFlagsCanFollowURL(t *testing.T) {
	opts, code := parseDownloadArgs([]string{
		"https://www.youtube.com/watch?v=aq-dKT1Qijk", "--profile", "mobile", "-F",
	})
	if code != 0 {
		t.Fatalf("parse exit = %d", code)
	}
	if len(opts.urls) != 1 || opts.urls[0] != "https://www.youtube.com/watch?v=aq-dKT1Qijk" {
		t.Fatalf("URLs = %v", opts.urls)
	}
	if opts.profile != "mobile" || !opts.listFormats {
		t.Fatalf("options = %+v", opts)
	}
}

func TestPrepareCLITemplateAddsMissingExtensionAndID(t *testing.T) {
	got, err := prepareCLITemplate("%(title)s")
	if err != nil {
		t.Fatal(err)
	}
	if got != "%(title)s [%(id)s].%(ext)s" {
		t.Errorf("template = %q", got)
	}
	got, err = prepareCLITemplate("%(title)s [%(id)s].%(ext)s")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(got, "%(id)s") != 1 {
		t.Errorf("template duplicated the ID: %q", got)
	}
	if _, err := prepareCLITemplate("%(title)s.%(ext)s/../bad"); err == nil {
		t.Error("unsafe template was accepted")
	}
}

func TestCLIJobIDIsStableAndOptionSensitive(t *testing.T) {
	req := model.JobRequest{
		ProfileID: "best-quality", Quality: "best", Container: "mkv", AudioFormat: "m4a",
		AudioBitrate: 192, FilenameTemplate: "%(title)s [%(id)s].%(ext)s",
	}
	first := cliJobID("https://www.youtube.com/watch?v=aq-dKT1Qijk", req, "/tmp/downloads")
	second := cliJobID("https://www.youtube.com/watch?v=aq-dKT1Qijk", req, "/tmp/downloads")
	if first != second {
		t.Fatalf("job ID is not stable: %q != %q", first, second)
	}
	changed := req
	changed.Quality = "480"
	if third := cliJobID("https://www.youtube.com/watch?v=aq-dKT1Qijk", changed, "/tmp/downloads"); third == first {
		t.Errorf("job ID ignored quality change: %q", third)
	}
}

func TestCLIURLDetectionAndBrowserSource(t *testing.T) {
	for _, input := range []string{"https://youtu.be/aq-dKT1Qijk", "youtu.be/aq-dKT1Qijk", "www.youtube.com/watch?v=aq-dKT1Qijk"} {
		if !isLikelyCLIURL(input) {
			t.Errorf("isLikelyCLIURL(%q) = false", input)
		}
	}
	if isLikelyCLIURL("install-service") {
		t.Error("command was mistaken for a URL")
	}
	browser, profile := splitBrowserSource("chrome:Default")
	if browser != "chrome" || profile != "Default" {
		t.Errorf("browser source = %q / %q", browser, profile)
	}
}

func TestCLIDownloadLockRejectsConcurrentSameJob(t *testing.T) {
	dir := t.TempDir()
	release, err := acquireCLILock(dir, "cli-shared")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := acquireCLILock(dir, "cli-shared"); !errors.Is(err, errCLIDownloadBusy) {
		t.Fatalf("second lock error = %v, want busy", err)
	}
	release()
	if _, err := os.Stat(filepath.Join(dir, ".mediapump-cli-shared.lock")); err != nil {
		t.Fatalf("lock file after release: %v", err)
	}
	releaseSecond, err := acquireCLILock(dir, "cli-shared")
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	releaseSecond()
}

type cliLibraryStub struct {
	calls int
	err   error
}

func (s *cliLibraryStub) IngestDownload(context.Context, model.Job, engine.DownloadResult) (*model.LibraryFile, error) {
	s.calls++
	return nil, s.err
}

func TestCLILibraryIngestFailureIsReturned(t *testing.T) {
	root := t.TempDir()
	stub := &cliLibraryStub{err: errors.New("library unavailable")}
	runner := &downloadRunner{
		opts:     downloadOptions{quiet: true},
		settings: config.Settings{Downloads: config.DownloadSettings{Directory: root}},
		library:  stub, stdout: io.Discard, stderr: io.Discard,
	}
	result := engine.DownloadResult{FilePath: filepath.Join(root, "video.mp4")}
	if err := runner.successOutput(context.Background(), model.JobRequest{}, &model.MediaInfo{}, result); err == nil {
		t.Fatal("successOutput hid the library ingestion failure")
	}
	if stub.calls != 1 {
		t.Fatalf("library ingest calls = %d, want 1", stub.calls)
	}
}

func TestCLISafeTextStripsTerminalControls(t *testing.T) {
	got := cliSafeText("\x1b[31mBad\x1b[0m\nTitle\tHere\x00")
	if got != "Bad Title Here" {
		t.Errorf("sanitized = %q, want %q", got, "Bad Title Here")
	}
}

func TestApplyInfoKeepsChannelOutOfPlaylistFields(t *testing.T) {
	runner := &downloadRunner{opts: downloadOptions{}}
	req := model.JobRequest{Quality: "best"}
	info := &model.MediaInfo{Type: "video", URL: "https://example.com/watch?v=vid", ID: "vid", Title: "Title", Uploader: "Channel"}
	playlist := &model.MediaInfo{Type: "playlist", ID: "PL123", Title: "List"}
	if err := runner.applyInfo(&req, info, playlist); err != nil {
		t.Fatal(err)
	}
	if req.PlaylistID != "PL123" || req.PlaylistTitle != "List" || req.PlaylistItemID != "vid" {
		t.Fatalf("playlist fields = %q / %q / %q", req.PlaylistID, req.PlaylistTitle, req.PlaylistItemID)
	}
	channelReq := model.JobRequest{Quality: "best"}
	channel := &model.MediaInfo{Type: "channel", ID: "UC123", Title: "Channel"}
	if err := runner.applyInfo(&channelReq, info, channel); err != nil {
		t.Fatal(err)
	}
	if channelReq.PlaylistID != "" || channelReq.PlaylistTitle != "" {
		t.Fatalf("channel recorded as playlist: %q / %q", channelReq.PlaylistID, channelReq.PlaylistTitle)
	}
}

type cliAnalyzeStub struct {
	calls    int
	failures int
}

func (s *cliAnalyzeStub) Name() string { return "stub" }

func (s *cliAnalyzeStub) Analyze(_ context.Context, rawURL string, _ engine.AnalyzeOptions) (*model.MediaInfo, error) {
	s.calls++
	if s.calls <= s.failures {
		return nil, errors.New("request to https://www.youtube.com timed out")
	}
	return &model.MediaInfo{Type: "video", URL: rawURL, ID: "vid", Title: "Title"}, nil
}

func (s *cliAnalyzeStub) Download(context.Context, engine.DownloadSpec, func(engine.Progress)) (engine.DownloadResult, error) {
	return engine.DownloadResult{}, errors.New("not used")
}

func (s *cliAnalyzeStub) Diagnostics(context.Context, engine.ToolPaths) engine.Diagnostics {
	return engine.Diagnostics{}
}

func TestCLIAnalysisUsesRetryPolicy(t *testing.T) {
	stub := &cliAnalyzeStub{failures: 1}
	runner := &downloadRunner{
		opts:     downloadOptions{retries: 2},
		settings: config.Settings{Downloads: config.DownloadSettings{MaxAttempts: 1, RetryBaseSeconds: 1}},
		provider: stub, stdout: io.Discard, stderr: io.Discard,
	}
	info, err := runner.analyzeWithRetries(context.Background(), "https://www.youtube.com/watch?v=vid")
	if err != nil {
		t.Fatal(err)
	}
	if info == nil || stub.calls != 2 {
		t.Fatalf("info = %+v, calls = %d, want success after 2 attempts", info, stub.calls)
	}
}
