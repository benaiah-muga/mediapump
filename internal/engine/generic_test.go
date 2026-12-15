package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

func genericFixtureServer(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/clip.mp4", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", "4")
		if r.Method != http.MethodHead {
			_, _ = w.Write([]byte("data"))
		}
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html><head><title>Page fallback</title><meta property="og:title" content="Test Clip"><meta property="og:description" content="A clip"><meta property="og:video" content="/clip.mp4"></head></html>`))
	})
	mux.HandleFunc("/thumb.jpg", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte{0xff, 0xd8, 0xff, 0xd9})
	})
	mux.HandleFunc("/empty", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>No media</title></head></html>`))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server
}

func TestAnalyzeGenericDirectMedia(t *testing.T) {
	server := genericFixtureServer(t)
	provider := NewNative()
	info, err := provider.Analyze(context.Background(), server.URL+"/clip.mp4", AnalyzeOptions{})
	if err != nil {
		t.Fatalf("Analyze direct media: %v", err)
	}
	if info.Platform != "127.0.0.1" {
		t.Errorf("platform = %q", info.Platform)
	}
	if len(info.Formats) != 1 || !info.Formats[0].HasVideo || !info.Formats[0].HasAudio || info.Formats[0].Ext != "mp4" {
		t.Fatalf("formats = %+v", info.Formats)
	}
	data, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "DirectURL") || strings.Contains(string(data), `/clip.mp4?`) {
		t.Errorf("internal direct URL leaked into public JSON: %s", data)
	}
}

func TestAnalyzeGenericOpenGraphPage(t *testing.T) {
	server := genericFixtureServer(t)
	provider := NewNative()
	info, err := provider.Analyze(context.Background(), server.URL+"/page", AnalyzeOptions{})
	if err != nil {
		t.Fatalf("Analyze page: %v", err)
	}
	if info.Title != "Test Clip" || info.Description != "A clip" {
		t.Errorf("page metadata = %q / %q", info.Title, info.Description)
	}
	if len(info.Formats) != 1 || info.Formats[0].DirectURL != server.URL+"/clip.mp4" {
		t.Fatalf("page media format = %+v, want direct clip URL", info.Formats)
	}
	if _, err := provider.Analyze(context.Background(), server.URL+"/empty", AnalyzeOptions{}); err == nil {
		t.Fatal("page without media should fail")
	}
}

func TestDownloadGenericDirect(t *testing.T) {
	server := genericFixtureServer(t)
	provider := NewNative()
	outDir := t.TempDir()
	req := model.JobRequest{Quality: "best", Container: "original"}
	result, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "test-job", URL: server.URL + "/clip.mp4", OutputDir: outDir,
		OutputTemplate: "%(title)s [%(id)s].%(ext)s", Request: req,
	}, nil)
	if err != nil {
		t.Fatalf("Download: %v", err)
	}
	data, err := os.ReadFile(result.FilePath)
	if err != nil {
		t.Fatalf("read download: %v", err)
	}
	if string(data) != "data" {
		t.Errorf("downloaded bytes = %q", data)
	}
	if !strings.HasSuffix(result.FilePath, ".mp4") {
		t.Errorf("output path = %q", result.FilePath)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || strings.HasSuffix(entry.Name(), ".part") || strings.HasSuffix(entry.Name(), ".reserve") {
			t.Errorf("successful download left temporary %q", entry.Name())
		}
	}
}

func TestDownloadGenericOpenGraphTitle(t *testing.T) {
	server := genericFixtureServer(t)
	provider := NewNative()
	outDir := t.TempDir()
	result, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "test-page-job", URL: server.URL + "/page", OutputDir: outDir,
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request:        model.JobRequest{Quality: "best", Container: "original"},
	}, nil)
	if err != nil {
		t.Fatalf("Download page: %v", err)
	}
	if !strings.Contains(result.FilePath, "Test Clip") {
		t.Errorf("output path = %q, want rendered title", result.FilePath)
	}
}

func TestPlatformForGenericLink(t *testing.T) {
	server := genericFixtureServer(t)
	platform := urlinfo.PlatformFor(server.URL + "/clip.mp4")
	if platform != "127.0.0.1" {
		t.Errorf("PlatformFor generic = %q", platform)
	}
}

func TestRenderOutputFilenameKeepsIDAfterMultiTokenTruncation(t *testing.T) {
	info := &model.MediaInfo{
		Title:    strings.Repeat("Long title ", 12),
		Uploader: strings.Repeat("Creator ", 15),
		ID:       "abcdefghijk",
	}
	name, err := renderOutputFilename("%(title)s %(uploader)s [%(id)s].%(ext)s", model.JobRequest{}, info, "mp4")
	if err != nil {
		t.Fatal(err)
	}
	if len(name) > maxFilenameBytes {
		t.Errorf("filename is %d bytes, above %d: %q", len(name), maxFilenameBytes, name)
	}
	if !strings.HasSuffix(name, " [abcdefghijk].mp4") {
		t.Errorf("multi-token truncation did not preserve the stable ID at the end: %q", name)
	}
	if strings.Count(name, "abcdefghijk") != 1 {
		t.Errorf("stable ID appears more than once: %q", name)
	}
}

func TestRenderOutputFilenameByteLimits(t *testing.T) {
	info := &model.MediaInfo{Title: strings.Repeat("映", 120), ID: "abcdefghijk"}
	name, err := renderOutputFilename("%(title)s [%(id)s].%(ext)s", model.JobRequest{}, info, "mp4")
	if err != nil {
		t.Fatal(err)
	}
	if len(name) > maxFilenameBytes {
		t.Errorf("filename is %d bytes, above %d", len(name), maxFilenameBytes)
	}
	if !strings.Contains(name, "abcdefghijk") {
		t.Errorf("long multibyte title dropped the stable ID: %q", name)
	}
	if !strings.HasSuffix(name, ".mp4") {
		t.Errorf("long multibyte title lost its extension: %q", name)
	}
	sidecar := subtitleSidecarPath(filepath.Join("/tmp", name), subtitleTrack{Language: strings.Repeat("x", 40)}, "vtt")
	if len(filepath.Base(sidecar)) > 255 {
		t.Errorf("subtitle sidecar name is %d bytes: %q", len(filepath.Base(sidecar)), sidecar)
	}
}
