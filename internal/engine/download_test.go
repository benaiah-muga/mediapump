package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestReserveOutputPathIsAtomic(t *testing.T) {
	dir := t.TempDir()
	const workers = 8
	paths := make(chan string, workers)
	locks := make(chan string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path, lock, err := reserveOutputPath(dir, "clip.mp4")
			if err != nil {
				t.Errorf("reserveOutputPath: %v", err)
				return
			}
			paths <- path
			locks <- lock
		}()
	}
	wg.Wait()
	close(paths)
	close(locks)
	seen := map[string]bool{}
	for path := range paths {
		if seen[path] {
			t.Errorf("reservation returned duplicate path %q", path)
		}
		seen[path] = true
	}
	if len(seen) != workers {
		t.Fatalf("reserved %d paths, want %d", len(seen), workers)
	}
	for lock := range locks {
		if _, err := os.Stat(lock); err != nil {
			t.Errorf("reservation lock %q missing: %v", lock, err)
		}
		_ = os.Remove(lock)
	}
}

func TestFailedDownloadKeepsPartialAndResumes(t *testing.T) {
	var rangeSeen atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodHead:
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "1000")
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			switch value := r.Header.Get("Range"); value {
			case "bytes=0-999":
				w.Header().Set("Content-Type", "video/mp4")
				w.Header().Set("Content-Length", "1000")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(strings.Repeat("x", 100)))
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
			case "bytes=100-999":
				rangeSeen.Store(true)
				w.Header().Set("Content-Type", "video/mp4")
				w.Header().Set("Content-Range", "bytes 100-999/1000")
				w.Header().Set("Content-Length", "900")
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write([]byte(strings.Repeat("y", 900)))
			default:
				http.Error(w, "unexpected range", http.StatusBadRequest)
			}
		default:
			http.Error(w, "unexpected method", http.StatusMethodNotAllowed)
		}
	}))
	defer server.Close()
	outDir := t.TempDir()
	spec := DownloadSpec{
		JobID: "resume-test", URL: server.URL + "/clip.mp4", OutputDir: outDir,
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request:        model.JobRequest{Quality: "best", Container: "original"},
	}
	if _, err := NewNative().Download(context.Background(), spec, nil); err == nil {
		t.Fatal("truncated fixture should fail")
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	var partPath string
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasSuffix(name, ".reserve") {
			t.Errorf("failed download left a reservation lock: %s", name)
		}
		if strings.HasPrefix(name, ".") && strings.HasSuffix(name, ".part") {
			partPath = filepath.Join(outDir, name)
		}
		if !strings.HasPrefix(name, ".") {
			t.Errorf("failed download left a final file: %s", name)
		}
	}
	if partPath == "" {
		t.Fatalf("failed download did not keep a .part for resume: %v", entries)
	}
	part, err := os.ReadFile(partPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(part) != 100 {
		t.Errorf("partial file is %d bytes, want 100", len(part))
	}
	if _, err := NewNative().Download(context.Background(), spec, nil); err != nil {
		t.Fatalf("resumed download failed: %v", err)
	}
	if !rangeSeen.Load() {
		t.Error("retry did not send a Range request to resume the partial file")
	}
	entries, err = os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || strings.HasPrefix(entries[0].Name(), ".") || !strings.HasSuffix(entries[0].Name(), ".mp4") {
		t.Errorf("successful resume output = %v, want one visible MP4", entries)
	}
}

func TestDownloadStreamUsesBoundedRanges(t *testing.T) {
	previous := downloadChunkSize
	downloadChunkSize = 4
	t.Cleanup(func() { downloadChunkSize = previous })
	data := []byte("0123456789")
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.Header.Get("Range")
		if value == "" || strings.HasSuffix(value, "-") {
			http.Error(w, "open-ended range rejected", http.StatusForbidden)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(value, "bytes=%d-%d", &start, &end); err != nil || start < 0 || end >= len(data) || start > end {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		mu.Lock()
		requests = append(requests, value)
		mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL, Filesize: int64(len(data)), HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "chunked.mp4"),
	}
	tracker := newProgressTracker(nil)
	if err := downloadStream(context.Background(), newHTTPClient(nil), stream, tracker, 0); err != nil {
		t.Fatalf("downloadStream: %v", err)
	}
	got, err := os.ReadFile(stream.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("downloaded %q, want %q", got, data)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"bytes=0-3", "bytes=4-7", "bytes=8-9"}
	if len(requests) != len(want) {
		t.Fatalf("ranges = %v, want %v", requests, want)
	}
	for i := range want {
		if requests[i] != want[i] {
			t.Errorf("range %d = %q, want %q", i, requests[i], want[i])
		}
	}
	if tracker.downloaded != int64(len(data)) {
		t.Errorf("tracker downloaded = %d, want %d", tracker.downloaded, len(data))
	}
}

func TestDownloadStreamRecoversFromWrongContentRangeStart(t *testing.T) {
	previous := downloadChunkSize
	downloadChunkSize = 4
	t.Cleanup(func() { downloadChunkSize = previous })
	data := []byte("0123456789")
	var mu sync.Mutex
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var start, end int
		if _, err := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &start, &end); err != nil {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		mu.Lock()
		attempts++
		attempt := attempts
		mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		if attempt == 1 {
			// The first response claims to start where it was not requested.
			w.Header().Set("Content-Range", "bytes 2-5/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[2:6])
			return
		}
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL, Filesize: int64(len(data)), HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "mismatch.mp4"),
	}
	if err := downloadStream(context.Background(), newHTTPClient(nil), stream, newProgressTracker(nil), 0); err != nil {
		t.Fatalf("downloadStream: %v", err)
	}
	got, err := os.ReadFile(stream.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("downloaded %q, want %q", got, data)
	}
	mu.Lock()
	defer mu.Unlock()
	if attempts != 4 {
		t.Errorf("attempts = %d, want 4", attempts)
	}
}

func TestDownloadStreamRecoversFromUnexpected416(t *testing.T) {
	previous := downloadChunkSize
	downloadChunkSize = 4
	t.Cleanup(func() { downloadChunkSize = previous })
	data := []byte("0123456789")
	var mu sync.Mutex
	var requests []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		value := r.Header.Get("Range")
		mu.Lock()
		requests = append(requests, value)
		requestIndex := len(requests)
		mu.Unlock()
		if value == "bytes=4-7" && requestIndex == 1 {
			w.Header().Set("Content-Range", "bytes */10")
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		var start, end int
		if _, err := fmt.Sscanf(value, "bytes=%d-%d", &start, &end); err != nil {
			http.Error(w, "bad range", http.StatusRequestedRangeNotSatisfiable)
			return
		}
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
		w.WriteHeader(http.StatusPartialContent)
		_, _ = w.Write(data[start : end+1])
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL, Filesize: int64(len(data)), HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "restart.mp4"),
	}
	if err := os.WriteFile(stream.Path+".part", data[:4], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := downloadStream(context.Background(), newHTTPClient(nil), stream, newProgressTracker(nil), 0); err != nil {
		t.Fatalf("downloadStream: %v", err)
	}
	got, err := os.ReadFile(stream.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(data) {
		t.Errorf("downloaded %q, want %q", got, data)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []string{"bytes=4-7", "bytes=0-3", "bytes=4-7", "bytes=8-9"}
	if strings.Join(requests, ",") != strings.Join(want, ",") {
		t.Errorf("requests = %v, want %v", requests, want)
	}
}

func TestDownloadStreamRejectsFullResponseAfterRanges(t *testing.T) {
	previous := downloadChunkSize
	downloadChunkSize = 4
	t.Cleanup(func() { downloadChunkSize = previous })
	data := []byte("0123456789")
	var mu sync.Mutex
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		attempt := requests
		mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		if attempt == 1 {
			w.Header().Set("Content-Range", "bytes 0-3/10")
			w.Header().Set("Content-Length", "4")
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[:4])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL, Filesize: int64(len(data)), HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "stopped.mp4"),
	}
	err := downloadStream(context.Background(), newHTTPClient(nil), stream, newProgressTracker(nil), 0)
	if err == nil || !strings.Contains(err.Error(), "server stopped honoring byte ranges") {
		t.Fatalf("downloadStream error = %v, want range-honoring error", err)
	}
}

func TestCleanupPartialFilesRemovesOnlyJobTemps(t *testing.T) {
	dir := t.TempDir()
	token := tempJobToken("job-fixture", "https://example.com/video")
	names := []string{
		"." + token + "-video-18.mp4",
		"." + token + "-video-18.mp4.part",
		"." + token + "-sub-0.vtt",
		"keep.mp4",
		".unrelated",
	}
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := CleanupPartialFiles(dir, "job-fixture", "https://example.com/video"); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		_, err := os.Stat(filepath.Join(dir, name))
		removed := os.IsNotExist(err)
		shouldRemove := strings.HasPrefix(name, "."+token+"-")
		if removed != shouldRemove {
			t.Errorf("%s removed = %v, want %v", name, removed, shouldRemove)
		}
	}
	if err := CleanupPartialFiles(filepath.Join(dir, "missing"), "job-fixture", "https://example.com/video"); err != nil {
		t.Errorf("cleanup of missing output dir: %v", err)
	}
}

func TestDownloadStreamStopsStalledBody(t *testing.T) {
	previous := downloadIdleTimeout
	downloadIdleTimeout = 100 * time.Millisecond
	t.Cleanup(func() { downloadIdleTimeout = previous })
	done := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		w.Header().Set("Content-Type", "video/mp4")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL + "/stall.mp4", HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "stall.mp4"),
	}
	err := downloadStream(context.Background(), newHTTPClient(nil), stream, newProgressTracker(nil), 0)
	if err == nil || !strings.Contains(err.Error(), "download stalled") {
		t.Fatalf("downloadStream error = %v, want a stalled-download error", err)
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Error("stalled fixture handler did not observe the cancellation")
	}
}

func TestDownloadMediaMissingSubtitleIsAnError(t *testing.T) {
	outDir := t.TempDir()
	result := &analyzed{
		Info: &model.MediaInfo{
			Type: "video", ID: "fixture", Title: "Fixture", Platform: "Generic",
			Formats: []model.Format{{ID: "source", Ext: "mp4", Container: "mp4", HasVideo: true, HasAudio: true, Filesize: 4}},
		},
		client: newHTTPClient(nil),
	}
	_, err := NewNative().downloadMedia(context.Background(), DownloadSpec{
		JobID: "missing-sub", OutputDir: outDir, OutputTemplate: "%(title)s.%(ext)s",
		Request: model.JobRequest{Quality: "best", Container: "original", Subtitles: []string{"fr"}, WriteSubtitles: true},
	}, result, nil)
	if err == nil || !strings.Contains(err.Error(), "weren't available") {
		t.Fatalf("downloadMedia error = %v, want unavailable subtitle language", err)
	}
	entries, readErr := os.ReadDir(outDir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Errorf("missing subtitle left files: %v", entries)
	}
}

func TestDownloadMediaPropagatesSubtitleAndThumbnailFetchFailures(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/clip.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "4")
			_, _ = w.Write([]byte("data"))
		default:
			http.Error(w, "forbidden fixture", http.StatusForbidden)
		}
	}))
	defer server.Close()
	base := &model.MediaInfo{
		Type: "video", ID: "fixture", Title: "Fixture", Platform: "Generic",
		Formats: []model.Format{{ID: "source", Ext: "mp4", Container: "mp4", HasVideo: true, HasAudio: true, Filesize: 4, DirectURL: server.URL + "/clip.mp4"}},
	}
	tests := []struct {
		name      string
		request   model.JobRequest
		thumbnail string
		subtitles []subtitleTrack
		wantError string
	}{
		{
			name: "subtitle", request: model.JobRequest{Quality: "best", Container: "original", Subtitles: []string{"en"}, WriteSubtitles: true},
			subtitles: []subtitleTrack{{Language: "en", Format: "vtt", URL: server.URL + "/subs.vtt"}},
			wantError: "fetch subtitle",
		},
		{
			name: "thumbnail", request: model.JobRequest{Quality: "best", Container: "original", WriteThumbnail: true},
			thumbnail: server.URL + "/thumb.jpg", wantError: "fetch thumbnail",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outDir := t.TempDir()
			info := *base
			info.Thumbnail = tt.thumbnail
			result := &analyzed{Info: &info, Subtitles: tt.subtitles, client: newHTTPClient(nil)}
			_, err := NewNative().downloadMedia(context.Background(), DownloadSpec{
				JobID: "fetch-failure", URL: server.URL + "/clip.mp4", OutputDir: outDir,
				OutputTemplate: "%(title)s.%(ext)s", Request: tt.request,
			}, result, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("downloadMedia error = %v, want %q", err, tt.wantError)
			}
			entries, readErr := os.ReadDir(outDir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) == 0 {
				t.Fatal("failed optional fetch did not keep the downloaded source for resume")
			}
			for _, entry := range entries {
				if !strings.HasPrefix(entry.Name(), ".") {
					t.Errorf("failed optional fetch left final file %s", entry.Name())
				}
			}
			if err := CleanupPartialFiles(outDir, "fetch-failure", server.URL+"/clip.mp4"); err != nil {
				t.Fatal(err)
			}
			entries, readErr = os.ReadDir(outDir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Errorf("terminal cleanup left files: %v", entries)
			}
		})
	}
}

func TestNativeAnalysisAndDownloadResolutionAreTimeBounded(t *testing.T) {
	previous := analysisTimeout
	analysisTimeout = 150 * time.Millisecond
	t.Cleanup(func() { analysisTimeout = previous })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			http.Error(w, "no head", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()

	start := time.Now()
	if _, err := NewNative().Analyze(context.Background(), server.URL+"/stall", AnalyzeOptions{}); err == nil {
		t.Fatal("stalled analysis page should time out")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Analyze took %s to enforce its analysis timeout", elapsed)
	}

	outDir := t.TempDir()
	start = time.Now()
	_, err := NewNative().Download(context.Background(), DownloadSpec{
		JobID: "resolve-timeout", URL: server.URL + "/stall", OutputDir: outDir,
		OutputTemplate: "%(title)s.%(ext)s", Request: model.JobRequest{Quality: "best"},
	}, nil)
	if err == nil {
		t.Fatal("stalled download resolution should time out")
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("Download resolution took %s to enforce its analysis timeout", elapsed)
	}
	entries, readErr := os.ReadDir(outDir)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if len(entries) != 0 {
		t.Errorf("failed resolution left files: %v", entries)
	}
}

func TestSidecarFetchesAreTimeBounded(t *testing.T) {
	previous := sidecarFetchTimeout
	sidecarFetchTimeout = 100 * time.Millisecond
	t.Cleanup(func() { sidecarFetchTimeout = previous })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/clip.mp4" {
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", "4")
			_, _ = w.Write([]byte("data"))
			return
		}
		if strings.HasSuffix(r.URL.Path, ".vtt") {
			w.Header().Set("Content-Type", "text/vtt")
		} else {
			w.Header().Set("Content-Type", "image/jpeg")
		}
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	base := &model.MediaInfo{
		Type: "video", ID: "sidecar-timeout", Title: "Sidecar timeout", Platform: "Generic",
		Formats: []model.Format{{ID: "source", Ext: "mp4", Container: "mp4", HasVideo: true, HasAudio: true, Filesize: 4, DirectURL: server.URL + "/clip.mp4"}},
	}
	tests := []struct {
		name      string
		request   model.JobRequest
		thumbnail string
		subtitles []subtitleTrack
		wantError string
	}{
		{
			name: "subtitle", request: model.JobRequest{Quality: "best", Container: "original", Subtitles: []string{"en"}, WriteSubtitles: true},
			subtitles: []subtitleTrack{{Language: "en", Format: "vtt", URL: server.URL + "/sub.vtt"}}, wantError: "fetch subtitle",
		},
		{
			name: "thumbnail", request: model.JobRequest{Quality: "best", Container: "original", WriteThumbnail: true},
			thumbnail: server.URL + "/thumb.jpg", wantError: "fetch thumbnail",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			outDir := t.TempDir()
			info := *base
			info.Thumbnail = tt.thumbnail
			result := &analyzed{Info: &info, Subtitles: tt.subtitles, client: newHTTPClient(nil)}
			start := time.Now()
			_, err := NewNative().downloadMedia(context.Background(), DownloadSpec{
				JobID: "sidecar-timeout", URL: server.URL + "/clip.mp4", OutputDir: outDir,
				OutputTemplate: "%(title)s.%(ext)s", Request: tt.request,
			}, result, nil)
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("downloadMedia error = %v, want %q", err, tt.wantError)
			}
			if elapsed := time.Since(start); elapsed > 3*time.Second {
				t.Errorf("%s fetch took %s to enforce its timeout", tt.name, elapsed)
			}
			if err := CleanupPartialFiles(outDir, "sidecar-timeout", server.URL+"/clip.mp4"); err != nil {
				t.Fatal(err)
			}
			entries, readErr := os.ReadDir(outDir)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if len(entries) != 0 {
				t.Errorf("sidecar timeout left files after cleanup: %v", entries)
			}
		})
	}
}

func TestDownloadStreamBoundsErrorBodyRead(t *testing.T) {
	previous := downloadIdleTimeout
	downloadIdleTimeout = 100 * time.Millisecond
	t.Cleanup(func() { downloadIdleTimeout = previous })
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(http.StatusForbidden)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		<-r.Context().Done()
	}))
	defer server.Close()
	stream := &downloadSource{
		Format: &model.Format{DirectURL: server.URL + "/denied.mp4", HasVideo: true, HasAudio: true},
		Path:   filepath.Join(t.TempDir(), "denied.mp4"),
	}
	start := time.Now()
	err := downloadStream(context.Background(), newHTTPClient(nil), stream, newProgressTracker(nil), 0)
	if err == nil || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("downloadStream error = %v, want HTTP 403", err)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("downloadStream error body took %s to time out", elapsed)
	}
}
