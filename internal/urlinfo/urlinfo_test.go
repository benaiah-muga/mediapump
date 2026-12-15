package urlinfo

import "testing"

func TestDetectSupportedYouTubeURLs(t *testing.T) {
	tests := []struct {
		name       string
		raw        string
		kind       Kind
		url        string
		videoID    string
		playlistID string
		channelID  string
		handle     string
		short      bool
		platform   string
	}{
		{
			name: "watch", raw: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ", platform: PlatformYouTube,
		},
		{
			name: "youtu.be short link", raw: "https://youtu.be/dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ", platform: PlatformYouTube,
		},
		{
			name: "shorts", raw: "https://youtube.com/shorts/dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/shorts/dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ", short: true, platform: PlatformYouTube,
		},
		{
			name: "playlist", raw: "https://www.youtube.com/playlist?list=PL1234567890",
			kind: KindPlaylist, url: "https://www.youtube.com/playlist?list=PL1234567890", playlistID: "PL1234567890", platform: PlatformYouTube,
		},
		{
			name: "watch with list", raw: "https://www.youtube.com/watch?list=PL1234567890",
			kind: KindPlaylist, url: "https://www.youtube.com/playlist?list=PL1234567890", playlistID: "PL1234567890", platform: PlatformYouTube,
		},
		{
			name: "channel handle", raw: "https://www.youtube.com/@MediaPump/videos",
			kind: KindChannel, url: "https://www.youtube.com/@MediaPump/videos", handle: "@MediaPump", platform: PlatformYouTube,
		},
		{
			name: "channel id", raw: "https://youtube.com/channel/UC12345678901234567890/featured",
			kind: KindChannel, url: "https://www.youtube.com/channel/UC12345678901234567890", channelID: "UC12345678901234567890", platform: PlatformYouTube,
		},
		{
			name: "legacy user", raw: "https://youtube.com/user/oldchannel",
			kind: KindChannel, url: "https://www.youtube.com/user/oldchannel", platform: PlatformYouTube,
		},
		{
			name: "no scheme defaults to https", raw: "youtube.com/watch?v=dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ", platform: PlatformYouTube,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := Detect(tt.raw)
			if err != nil {
				t.Fatalf("Detect(%q) returned error: %v", tt.raw, err)
			}
			if info.Kind != tt.kind {
				t.Errorf("Kind = %q, want %q", info.Kind, tt.kind)
			}
			if info.URL != tt.url {
				t.Errorf("URL = %q, want %q", info.URL, tt.url)
			}
			if info.VideoID != tt.videoID || info.PlaylistID != tt.playlistID || info.ChannelID != tt.channelID || info.Handle != tt.handle {
				t.Errorf("identifiers = %+v, want video=%q playlist=%q channel=%q handle=%q", info, tt.videoID, tt.playlistID, tt.channelID, tt.handle)
			}
			if info.IsShort != tt.short {
				t.Errorf("IsShort = %v, want %v", info.IsShort, tt.short)
			}
			if info.Platform != tt.platform {
				t.Errorf("Platform = %q, want %q", info.Platform, tt.platform)
			}
		})
	}
}

func TestDetectTikTokURLs(t *testing.T) {
	tests := []struct {
		name    string
		raw     string
		url     string
		videoID string
		short   bool
	}{
		{
			name: "long link", raw: "https://www.tiktok.com/@creator/video/7195741644585454894?is_from_webapp=1",
			url: "https://www.tiktok.com/@creator/video/7195741644585454894", videoID: "7195741644585454894",
		},
		{
			name: "short link", raw: "https://vt.tiktok.com/ZS123abc/",
			url: "https://vt.tiktok.com/ZS123abc/", short: true,
		},
		{
			name: "www t short link", raw: "https://www.tiktok.com/t/ZTRabc123/",
			url: "https://www.tiktok.com/t/ZTRabc123/", short: true,
		},
		{
			name: "mobile video", raw: "https://m.tiktok.com/v/7195741644585454894.html",
			url: "https://www.tiktok.com/@i/video/7195741644585454894", videoID: "7195741644585454894",
		},
		{
			name: "embed", raw: "https://www.tiktok.com/embed/v2/7195741644585454894",
			url: "https://www.tiktok.com/@i/video/7195741644585454894", videoID: "7195741644585454894",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info, err := Detect(tt.raw)
			if err != nil {
				t.Fatalf("Detect(%q) returned error: %v", tt.raw, err)
			}
			if info.Kind != KindVideo || info.Platform != PlatformTikTok {
				t.Fatalf("unexpected kind/platform: %+v", info)
			}
			if info.URL != tt.url || info.VideoID != tt.videoID || info.IsShort != tt.short {
				t.Errorf("info = %+v, want url=%q videoID=%q short=%v", info, tt.url, tt.videoID, tt.short)
			}
		})
	}
}

func TestDetectInstagramURLs(t *testing.T) {
	for _, raw := range []string{
		"https://www.instagram.com/p/CmCVWoIr9OH/?igsh=abc",
		"https://www.instagram.com/reel/DFQe23tOWKz/",
		"https://instagram.com/reels/DFQe23tOWKz/",
		"https://www.instagram.com/tv/CmCVWoIr9OH/",
	} {
		info, err := Detect(raw)
		if err != nil {
			t.Fatalf("Detect(%q) returned error: %v", raw, err)
		}
		if info.Kind != KindVideo || info.Platform != PlatformInstagram || info.VideoID == "" {
			t.Errorf("Detect(%q) = %+v", raw, info)
		}
		if info.URL != "https://www.instagram.com/p/"+info.VideoID+"/" {
			t.Errorf("Detect(%q) URL = %q", raw, info.URL)
		}
	}
}

func TestDetectGenericURLs(t *testing.T) {
	const raw = "http://127.0.0.1:18790/fixture.mp4#fragment"
	if _, err := Detect(raw); err == nil {
		t.Fatal("generic URL should be rejected without AllowGeneric")
	}
	info, err := DetectWith(raw, Options{AllowGeneric: true})
	if err != nil {
		t.Fatalf("DetectWith generic returned error: %v", err)
	}
	if info.Kind != KindGeneric {
		t.Errorf("Kind = %q, want %q", info.Kind, KindGeneric)
	}
	if info.Platform != "127.0.0.1" {
		t.Errorf("Platform = %q, want generic host", info.Platform)
	}
	// The source scheme must be preserved for generic URLs so local and
	// intentionally-configured HTTP servers remain reachable.
	if info.URL != "http://127.0.0.1:18790/fixture.mp4" {
		t.Errorf("URL = %q, want http URL with fragment removed", info.URL)
	}
	if got, err := DetectWith("https://example.com/file.webm#x", Options{AllowGeneric: true}); err != nil || got.URL != "https://example.com/file.webm" {
		t.Errorf("https generic = %+v, %v", got, err)
	}
}

func TestDetectRejectsInvalidLinks(t *testing.T) {
	cases := []string{
		"",
		"ftp://youtube.com/watch?v=dQw4w9WgXcQ",
		"https://user:pass@youtube.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com/watch",
		"https://youtube.com/watch?v=short",
		"https://youtube.com/playlist",
		"https://youtube.com/channel/notachannel",
		"https://example.com/video",
		"https://youtube.com/feed/subscriptions",
		"https://youtube.com/",
		"https://www.tiktok.com/@creator",
		"https://www.tiktok.com/@creator/video/not-a-number",
		"https://www.instagram.com/explore/",
		"https://www.instagram.com/stories/creator/123/",
	}
	for _, raw := range cases {
		if info, err := Detect(raw); err == nil {
			t.Errorf("Detect(%q) = %+v, want error", raw, info)
		}
	}
}

func TestDetectRejectsOversizedLink(t *testing.T) {
	long := "https://youtube.com/watch?v=dQw4w9WgXcQ&x=" + string(make([]byte, 2100))
	if _, err := Detect(long); err == nil {
		t.Fatal("expected oversized link error")
	}
}

func TestIsYouTubeAndPlaylistShortHelpers(t *testing.T) {
	if !IsYouTube("https://youtu.be/dQw4w9WgXcQ") {
		t.Error("youtu.be should be YouTube")
	}
	if IsYouTube("https://example.com/video") {
		t.Error("example.com should not be YouTube")
	}
	if !IsPlaylistEntryShort("https://www.youtube.com/shorts/dQw4w9WgXcQ") {
		t.Error("shorts URL should be detected")
	}
	if IsPlaylistEntryShort("https://www.youtube.com/watch?v=dQw4w9WgXcQ") {
		t.Error("regular watch URL is not a Short")
	}
}
