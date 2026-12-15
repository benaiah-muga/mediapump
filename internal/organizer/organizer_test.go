package organizer

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestSafeSegment(t *testing.T) {
	tests := []struct {
		in, fallback, want string
	}{
		{"TypeScript: The Good Parts", "x", "TypeScript The Good Parts"},
		{"  a/b\\c*d?e\"f<g>h|i  ", "x", "a b c d e f g h i"},
		{"CON", "x", "_CON"},
		{"", "Channel", "Channel"},
		{"...", "Channel", "Channel"},
		{"trailing. ", "Channel", "trailing"},
	}
	for _, tt := range tests {
		if got := SafeSegment(tt.in, tt.fallback); got != tt.want {
			t.Errorf("SafeSegment(%q, %q) = %q, want %q", tt.in, tt.fallback, got, tt.want)
		}
	}
	if got := SafeSegment(strings.Repeat("a", 200), "x"); len([]rune(got)) > 100 {
		t.Errorf("segment was not bounded: %d runes", len([]rune(got)))
	}
}

func TestPrepareFilenameTemplate(t *testing.T) {
	got, err := PrepareFilenameTemplate("%(title)s.%(ext)s")
	if err != nil {
		t.Fatalf("PrepareFilenameTemplate returned error: %v", err)
	}
	if got != "%(title)s [%(id)s].%(ext)s" {
		t.Errorf("template = %q", got)
	}
	withID, err := PrepareFilenameTemplate("%(title)s [%(id)s].%(ext)s")
	if err != nil || withID != "%(title)s [%(id)s].%(ext)s" {
		t.Errorf("ID template = %q, %v", withID, err)
	}
	for _, bad := range []string{"", "%(title)s.%(ext)s/evil.%(ext)s", "../%(title)s.%(ext)s", "%(title)s.mp4"} {
		if _, err := PrepareFilenameTemplate(bad); err == nil {
			t.Errorf("PrepareFilenameTemplate(%q) should fail", bad)
		}
	}
}

func TestPlatform(t *testing.T) {
	cases := map[string]string{
		"https://www.youtube.com/watch?v=abc":                       "YouTube",
		"https://youtu.be/abc":                                      "YouTube",
		"https://music.youtube.com/watch?v=abc":                     "YouTube",
		"https://www.tiktok.com/@creator/video/7195741644585454894": "TikTok",
		"https://www.instagram.com/p/CmCVWoIr9OH/":                  "Instagram",
		"https://www.example.com/video.mp4":                         "example.com",
		"not a url":                                                 "Web",
	}
	for input, want := range cases {
		if got := Platform(input); got != want {
			t.Errorf("Platform(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestFolderPartsAndDestinationDir(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.Local)
	req := model.JobRequest{
		URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ", Uploader: "Creator: One",
		Category: "Lectures", PlaylistTitle: "Course: 101", Destination: "Series/2026",
	}
	tokens := []string{"platform", "channel", "category", "playlist", "date", "format"}
	parts := FolderParts(req, tokens, now)
	want := []string{"YouTube", "Creator One", "Lectures", "Playlists", "Course 101", "2026-12-15", "Video"}
	if strings.Join(parts, "|") != strings.Join(want, "|") {
		t.Errorf("FolderParts = %v, want %v", parts, want)
	}
	dir, err := DestinationDir(root, req, tokens, now)
	if err != nil {
		t.Fatalf("DestinationDir returned error: %v", err)
	}
	if !Within(root, dir, false) {
		t.Errorf("destination %q escapes root %q", dir, root)
	}
	for _, piece := range append([]string{"Series", "2026"}, want...) {
		if !strings.Contains(filepath.ToSlash(dir), piece) {
			t.Errorf("destination %q is missing %q", dir, piece)
		}
	}
	if rel := RelativeDisplay(root, dir); !strings.HasPrefix(rel, "Series/2026/") {
		t.Errorf("RelativeDisplay = %q", rel)
	}
}

func TestDestinationDirRejectsEscapes(t *testing.T) {
	root := t.TempDir()
	if _, err := DestinationDir("relative/root", model.JobRequest{}, nil, time.Now()); err == nil {
		t.Error("relative download root should be rejected")
	}
	for _, destination := range []string{"../outside", "a/../../outside", "/absolute"} {
		if _, err := DestinationDir(root, model.JobRequest{Destination: destination}, nil, time.Now()); err == nil {
			t.Errorf("destination %q should be rejected", destination)
		}
	}
}

func TestSafeJoinAndWithin(t *testing.T) {
	base := t.TempDir()
	got, err := SafeJoin(base, "a/b/c.mp4")
	if err != nil {
		t.Fatalf("SafeJoin returned error: %v", err)
	}
	if got != filepath.Join(base, "a", "b", "c.mp4") {
		t.Errorf("SafeJoin = %q", got)
	}
	if _, err := SafeJoin(base, "../outside"); err == nil {
		t.Error("parent traversal should fail")
	}
	if _, err := SafeJoin(base, "/etc/passwd"); err != nil {
		// A leading slash is trimmed to a relative path by design.
		t.Errorf("leading slash should be treated as relative, got error: %v", err)
	}
	if !Within(base, filepath.Join(base, "x"), false) || Within(base, base, false) || !Within(base, base, true) || Within(base, filepath.Dir(base), true) {
		t.Error("Within returned unexpected containment result")
	}
}

func TestAudioOrganization(t *testing.T) {
	parts := FolderParts(model.JobRequest{AudioOnly: true, AudioFormat: "opus", Uploader: "U"}, []string{"format", "channel"}, time.Now())
	want := []string{"Audio", "OPUS", "U"}
	if strings.Join(parts, "|") != strings.Join(want, "|") {
		t.Errorf("audio FolderParts = %v, want %v", parts, want)
	}
}
