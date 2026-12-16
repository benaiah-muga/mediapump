package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func validSettings(t *testing.T) Settings {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "downloads")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return DefaultSettings(dir)
}

func TestDefaultSettingsAreValid(t *testing.T) {
	settings := validSettings(t)
	if err := ValidateAndNormalize(&settings); err != nil {
		t.Fatalf("default settings failed validation: %v", err)
	}
	if settings.Downloads.DefaultProfileID != "best-quality" || settings.Appearance.Theme != "dark" {
		t.Errorf("unexpected defaults: %+v", settings)
	}
	if len(settings.Shortcuts) != 3 {
		t.Errorf("default shortcuts = %d, want 3", len(settings.Shortcuts))
	}
	if len(settings.Downloads.Organization) == 0 {
		t.Error("default organization must not be empty")
	}
}

func TestValidateSettingsRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Settings)
		want   string
	}{
		{"theme", func(s *Settings) { s.Appearance.Theme = "sepia" }, "appearance.theme"},
		{"empty directory", func(s *Settings) { s.Downloads.Directory = "" }, "download directory cannot be empty"},
		{"relative directory", func(s *Settings) { s.Downloads.Directory = "relative" }, "absolute path"},
		{"filesystem root", func(s *Settings) { s.Downloads.Directory = string(filepath.Separator) }, "filesystem root"},
		{"concurrency low", func(s *Settings) { s.Downloads.ConcurrentDownloads = 0 }, "concurrent downloads"},
		{"concurrency high", func(s *Settings) { s.Downloads.ConcurrentDownloads = 17 }, "concurrent downloads"},
		{"attempts low", func(s *Settings) { s.Downloads.MaxAttempts = -1 }, "automatic retries"},
		{"attempts high", func(s *Settings) { s.Downloads.MaxAttempts = 11 }, "automatic retries"},
		{"retry base low", func(s *Settings) { s.Downloads.RetryBaseSeconds = 0 }, "retry delay"},
		{"retry base high", func(s *Settings) { s.Downloads.RetryBaseSeconds = 301 }, "retry delay"},
		{"empty organization", func(s *Settings) { s.Downloads.Organization = nil }, "folder rule"},
		{"unknown organization", func(s *Settings) { s.Downloads.Organization = []string{"unknown"} }, "unknown folder rule"},
		{"duplicate organization", func(s *Settings) { s.Downloads.Organization = []string{"platform", "platform"} }, "duplicate folder rule"},
		{"template no ext", func(s *Settings) { s.Downloads.FilenameTemplate = "%(title)s.mp4" }, "must end with"},
		{"template path separator", func(s *Settings) { s.Downloads.FilenameTemplate = "a/b.%(ext)s" }, "path separators"},
		{"template traversal", func(s *Settings) { s.Downloads.FilenameTemplate = "..%(title)s.%(ext)s" }, "unsafe"},
		{"max rate negative", func(s *Settings) { s.Bandwidth.MaxRateKbps = -1 }, "maximum download rate"},
		{"download window no days", func(s *Settings) {
			s.Bandwidth.DownloadWindow.Enabled = true
			s.Bandwidth.DownloadWindow.Days = nil
		}, "at least one day"},
		{"download window equal times", func(s *Settings) {
			s.Bandwidth.DownloadWindow.Enabled = true
			s.Bandwidth.DownloadWindow.Start = "12:00"
			s.Bandwidth.DownloadWindow.End = "12:00"
		}, "cannot be the same"},
		{"download window bad clock", func(s *Settings) {
			s.Bandwidth.DownloadWindow.Enabled = true
			s.Bandwidth.DownloadWindow.Start = "25:99"
		}, "HH:MM"},
		{"access mode", func(s *Settings) { s.Access.Mode = "magic" }, "access mode"},
		{"browser", func(s *Settings) { s.Access.Mode = "browser"; s.Access.Browser = "netescape" }, "supported browser"},
		{"browser profile", func(s *Settings) {
			s.Access.Mode = "browser"
			s.Access.Browser = "chrome"
			s.Access.BrowserProfile = "bad/name"
		}, "browser profile"},
		{"engine path newline", func(s *Settings) { s.Engine.FFmpegPath = "/tmp/ffmpeg\npath" }, "FFmpeg path"},
		{"processor path newline", func(s *Settings) { s.Engine.ProcessorPath = "/tmp/processor\npath" }, "Rust processor path"},
		{"converter absolute", func(s *Settings) { s.Converter.OutputDirectory = "/tmp/converted" }, "relative folder"},
		{"converter traversal", func(s *Settings) { s.Converter.OutputDirectory = "../converted" }, "parent-directory"},
		{"shortcut empty keys", func(s *Settings) { s.Shortcuts[0].Keys = "" }, "valid key combination"},
		{"shortcut duplicate id", func(s *Settings) { s.Shortcuts[1].ID = s.Shortcuts[0].ID }, "unique"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			settings := validSettings(t)
			tt.mutate(&settings)
			err := ValidateAndNormalize(&settings)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}

func TestValidateSettingsNormalizesValues(t *testing.T) {
	settings := validSettings(t)
	settings.Appearance.Theme = "system"
	settings.Downloads.DefaultProfileID = ""
	settings.Downloads.SubtitleLanguages = " en, EN, de , bad language, en "
	settings.Converter.OutputDirectory = ""
	settings.Converter.DefaultVideoFormat = "bad"
	settings.Converter.DefaultAudioFormat = "original"
	settings.Shortcuts = nil
	if err := ValidateAndNormalize(&settings); err != nil {
		t.Fatalf("validation failed: %v", err)
	}
	if settings.Downloads.DefaultProfileID != "best-quality" {
		t.Errorf("default profile = %q", settings.Downloads.DefaultProfileID)
	}
	if settings.Downloads.SubtitleLanguages != "en,EN,de" {
		t.Errorf("subtitle languages = %q", settings.Downloads.SubtitleLanguages)
	}
	if settings.Converter.OutputDirectory != "Converted" {
		t.Errorf("converter output = %q", settings.Converter.OutputDirectory)
	}
	if settings.Converter.DefaultVideoFormat != "mp4" || settings.Converter.DefaultAudioFormat != "mp3" {
		t.Errorf("converter formats = %q / %q", settings.Converter.DefaultVideoFormat, settings.Converter.DefaultAudioFormat)
	}
	if len(settings.Shortcuts) != 3 {
		t.Errorf("shortcuts were not restored: %+v", settings.Shortcuts)
	}
}

func TestRateWindowsAndDownloadWindow(t *testing.T) {
	now := time.Date(2026, 12, 15, 2, 30, 0, 0, time.Local)
	weekday := int(now.Weekday())
	bandwidth := BandwidthSettings{
		MaxRateKbps: 2000,
		RateWindows: []RateWindow{
			{ID: "night", Label: "Night", Days: []int{weekday}, Start: "01:00", End: "06:00", RateKbps: 500},
			{ID: "expensive", Label: "Expensive", Days: []int{weekday}, Start: "00:00", End: "23:59", RateKbps: 4000},
		},
	}
	if got := bandwidth.RateAt(now); got != 500 {
		t.Errorf("RateAt during windows = %d, want the lower policy cap 500", got)
	}
	if got := bandwidth.RateAt(now.Add(6 * time.Hour)); got != 2000 {
		t.Errorf("RateAt outside window = %d, want 2000", got)
	}
	unlimited := BandwidthSettings{
		MaxRateKbps: 0,
		RateWindows: []RateWindow{{ID: "night", Days: []int{weekday}, Start: "01:00", End: "06:00", RateKbps: 750}},
	}
	if got := unlimited.RateAt(now); got != 750 {
		t.Errorf("unlimited RateAt inside window = %d, want 750", got)
	}
	if got := unlimited.RateAt(now.Add(6 * time.Hour)); got != 0 {
		t.Errorf("unlimited RateAt outside window = %d, want 0", got)
	}

	window := DownloadWindow{Enabled: true, Days: []int{weekday}, Start: "22:00", End: "03:00"}
	if !windowContains(window.Days, window.Start, window.End, weekday, 23*60) {
		t.Error("overnight window should be open on its start day in the evening")
	}
	if !windowContains(window.Days, window.Start, window.End, (weekday+1)%7, 2*60) {
		t.Error("overnight window should be open the next morning after a matching start day")
	}
	if windowContains(window.Days, window.Start, window.End, weekday, 12*60) {
		t.Error("window should be closed at midday")
	}
	enabled := BandwidthSettings{DownloadWindow: window}
	late := time.Date(2026, 12, 15, 23, 0, 0, 0, time.Local)
	if !enabled.DownloadAllowed(late) {
		t.Error("DownloadAllowed should be true inside the window")
	}
}

func TestSanitizedForExportDoesNotMutateOrLeakAccess(t *testing.T) {
	settings := validSettings(t)
	settings.Access = AccessSettings{Mode: "browser", Browser: "chrome", BrowserProfile: "Work"}
	exported := SanitizedForExport(settings)
	if exported.Access.Mode != "none" || exported.Access.Browser != "" || exported.Access.BrowserProfile != "" {
		t.Errorf("exported access settings = %+v, want cleared", exported.Access)
	}
	if settings.Access.Mode != "browser" || settings.Access.Browser != "chrome" {
		t.Error("SanitizedForExport mutated its input")
	}
}
