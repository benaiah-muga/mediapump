package engine

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestTikTokFixtureAnalyzeAndDownload(t *testing.T) {
	mediaData := []byte(strings.Repeat("t", 1234))
	var (
		base       string
		mu         sync.Mutex
		userAgents []string
	)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/@i/video/") {
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, strings.ReplaceAll(tiktokDesktopFixture, "https://media.example", base))
			return
		}
		mu.Lock()
		userAgents = append(userAgents, r.Header.Get("User-Agent"))
		mu.Unlock()
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.Itoa(len(mediaData)))
		_, _ = w.Write(mediaData)
	}))
	defer server.Close()
	base = server.URL
	previous := tiktokWebBase
	tiktokWebBase = server.URL
	t.Cleanup(func() { tiktokWebBase = previous })

	provider := NewNative()
	input := "https://www.tiktok.com/@creator/video/7195741644585454894"
	info, err := provider.Analyze(context.Background(), input, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("analyze TikTok fixture: %v", err)
	}
	if info.Platform != "TikTok" || len(info.Formats) == 0 {
		t.Fatalf("TikTok info = %+v", info)
	}
	payload, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "/h264.mp4") || strings.Contains(string(payload), "/primary.mp4") {
		t.Errorf("TikTok direct media URLs leaked into public JSON: %s", payload)
	}

	result, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "tiktok-fixture", URL: input, OutputDir: t.TempDir(),
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request:        model.JobRequest{Quality: "best", Container: "original"},
	}, nil)
	if err != nil {
		t.Fatalf("download TikTok fixture: %v", err)
	}
	data, err := os.ReadFile(result.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(mediaData) {
		t.Errorf("downloaded %d bytes, want %d", len(data), len(mediaData))
	}
	mu.Lock()
	defer mu.Unlock()
	foundFirefox := false
	for _, ua := range userAgents {
		if strings.Contains(ua, "Firefox/128.0") {
			foundFirefox = true
		}
	}
	if !foundFirefox {
		t.Errorf("TikTok media request did not carry the page user agent: %v", userAgents)
	}
}

func TestTikTokImagePostsAreRejected(t *testing.T) {
	withVideo := strings.Replace(tiktokDesktopFixture, `"stats":{"playCount":2100000}`, `"stats":{"playCount":2100000},"imagePost":{"images":[{"id":"1"}]}`, 1)
	withoutVideo := strings.Replace(withVideo, `"playAddr":"https://media.example/primary.mp4"`, `"playAddr":""`, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if strings.Contains(r.URL.Path, "7195741644585454895") {
			_, _ = io.WriteString(w, withoutVideo)
			return
		}
		_, _ = io.WriteString(w, withVideo)
	}))
	defer server.Close()
	previous := tiktokWebBase
	tiktokWebBase = server.URL
	t.Cleanup(func() { tiktokWebBase = previous })

	provider := NewNative()
	for name, id := range map[string]string{
		"image post with media URL":    "7195741644585454894",
		"image post without media URL": "7195741644585454895",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := provider.Analyze(context.Background(), "https://www.tiktok.com/@creator/video/"+id, AnalyzeOptions{})
			if err == nil || !strings.Contains(err.Error(), "Photo carousel posts aren't supported") {
				t.Fatalf("Analyze returned %v, want an unsupported photo carousel error", err)
			}
		})
	}
}

func TestInstagramFixtureAnalyzeAndDownload(t *testing.T) {
	media := map[string]any{
		"__typename": "GraphVideo", "id": "1", "shortcode": "CmCVWoIr9OH", "is_video": true,
		"display_url": "https://media.example/display.jpg", "thumbnail_src": "https://media.example/thumb.jpg",
		"video_url": "https://media.example/reel.mp4", "video_duration": 4.5,
		"dimensions":       map[string]any{"height": 1280, "width": 720},
		"owner":            map[string]any{"id": "42", "username": "owner", "full_name": "Owner"},
		"video_view_count": 123,
		"edge_media_to_caption": map[string]any{"edges": []any{
			map[string]any{"node": map[string]any{"text": "Fixture caption"}},
		}},
	}
	raw, err := json.Marshal(map[string]any{"gql_data": map[string]any{"shortcode_media": media}})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	mediaData := []byte(strings.Repeat("i", 2048))
	var base string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/p/") {
			page := `<html><script>window.__data = {"isRichEmbed":false,"contextJSON":` + string(encoded) + `}</script></html>`
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, strings.ReplaceAll(page, "https://media.example", base))
			return
		}
		if strings.HasSuffix(r.URL.Path, "/reel.mp4") {
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", strconv.Itoa(len(mediaData)))
			_, _ = w.Write(mediaData)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	base = server.URL
	previous := instagramWebBase
	instagramWebBase = server.URL
	t.Cleanup(func() { instagramWebBase = previous })

	provider := NewNative()
	input := "https://www.instagram.com/p/CmCVWoIr9OH/"
	info, err := provider.Analyze(context.Background(), input, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("analyze Instagram fixture: %v", err)
	}
	if info.Platform != "Instagram" || len(info.Formats) != 1 {
		t.Fatalf("Instagram info = %+v", info)
	}
	payload, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "/reel.mp4") {
		t.Errorf("Instagram direct media URL leaked into public JSON: %s", payload)
	}

	result, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "instagram-fixture", URL: input, OutputDir: t.TempDir(),
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request:        model.JobRequest{Quality: "best", Container: "original"},
	}, nil)
	if err != nil {
		t.Fatalf("download Instagram fixture: %v", err)
	}
	data, err := os.ReadFile(result.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(mediaData) {
		t.Errorf("downloaded %d bytes, want %d", len(data), len(mediaData))
	}
}

func TestInstagramUnsupportedImagesAndCarousels(t *testing.T) {
	tests := []struct {
		name      string
		media     map[string]any
		wantError string
	}{
		{
			name: "image only",
			media: map[string]any{
				"__typename": "GraphImage", "id": "1", "shortcode": "CmCVImage001", "is_video": false,
				"display_url": "https://media.example/display.jpg", "owner": map[string]any{"id": "42", "username": "owner"},
			},
			wantError: "Image-only posts aren't supported",
		},
		{
			name: "mixed carousel",
			media: map[string]any{
				"__typename": "GraphSidecar", "id": "2", "shortcode": "CmCVCarousel", "is_video": false,
				"edge_sidecar_to_children": map[string]any{"edges": []any{
					map[string]any{"node": map[string]any{"__typename": "GraphVideo", "is_video": true, "video_url": "https://media.example/one.mp4"}},
					map[string]any{"node": map[string]any{"__typename": "GraphImage", "is_video": false}},
				}},
				"owner": map[string]any{"id": "42", "username": "owner"},
			},
			wantError: "mixed carousels aren't supported",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			raw, err := json.Marshal(map[string]any{"gql_data": map[string]any{"shortcode_media": tt.media}})
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := json.Marshal(string(raw))
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				_, _ = io.WriteString(w, `<html><script>window.__data = {"isRichEmbed":false,"contextJSON":`+string(encoded)+`}</script></html>`)
			}))
			defer server.Close()
			previous := instagramWebBase
			instagramWebBase = server.URL
			t.Cleanup(func() { instagramWebBase = previous })
			_, err = NewNative().Analyze(context.Background(), "https://www.instagram.com/p/"+tt.media["shortcode"].(string)+"/", AnalyzeOptions{})
			if err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Fatalf("Analyze returned %v, want %q", err, tt.wantError)
			}
		})
	}
}
