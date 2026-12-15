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
	}{
		{
			name: "watch", raw: "https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=42s",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ",
		},
		{
			name: "youtu.be short link", raw: "https://youtu.be/dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ",
		},
		{
			name: "shorts", raw: "https://youtube.com/shorts/dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/shorts/dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ", short: true,
		},
		{
			name: "playlist", raw: "https://www.youtube.com/playlist?list=PL1234567890",
			kind: KindPlaylist, url: "https://www.youtube.com/playlist?list=PL1234567890", playlistID: "PL1234567890",
		},
		{
			name: "watch with list", raw: "https://www.youtube.com/watch?list=PL1234567890",
			kind: KindPlaylist, url: "https://www.youtube.com/playlist?list=PL1234567890", playlistID: "PL1234567890",
		},
		{
			name: "channel handle", raw: "https://www.youtube.com/@MediaPump/videos",
			kind: KindChannel, url: "https://www.youtube.com/@MediaPump/videos", handle: "@MediaPump",
		},
		{
			name: "channel id", raw: "https://youtube.com/channel/UC12345678901234567890/featured",
			kind: KindChannel, url: "https://www.youtube.com/channel/UC12345678901234567890", channelID: "UC12345678901234567890",
		},
		{
			name: "legacy user", raw: "https://youtube.com/user/oldchannel",
			kind: KindChannel, url: "https://www.youtube.com/user/oldchannel",
		},
		{
			name: "no scheme defaults to https", raw: "youtube.com/watch?v=dQw4w9WgXcQ",
			kind: KindVideo, url: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", videoID: "dQw4w9WgXcQ",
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
		})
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
