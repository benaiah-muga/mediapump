package config

import (
	"strings"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func validProfileConfig() model.ProfileConfig {
	return model.ProfileConfig{
		Quality: "best", Container: "mkv", VideoCodec: "any", AudioFormat: "m4a", AudioBitrate: 192, AudioCodec: "any",
		Subtitles: []string{"en"}, EmbedMetadata: true, WriteThumbnail: true,
	}
}

func TestBuiltinProfilesValidate(t *testing.T) {
	seen := map[string]bool{}
	for _, builtin := range BuiltinProfiles() {
		if seen[builtin.ID] {
			t.Errorf("duplicate builtin profile ID %q", builtin.ID)
		}
		seen[builtin.ID] = true
		if strings.TrimSpace(builtin.Name) == "" || strings.TrimSpace(builtin.Description) == "" {
			t.Errorf("builtin %q needs a name and description", builtin.ID)
		}
		cfg := builtin.Config
		if err := ValidateProfileConfig(&cfg, builtin.Name); err != nil {
			t.Errorf("builtin %q failed validation: %v", builtin.ID, err)
		}
	}
	if !seen["best-quality"] || !seen["audio-only"] {
		t.Error("expected core builtin profiles to be present")
	}
}

func TestValidateProfileConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name   string
		nameIn string
		mutate func(*model.ProfileConfig)
		want   string
	}{
		{"empty name", "   ", func(c *model.ProfileConfig) {}, "profile name"},
		{"audio and video only", "Both", func(c *model.ProfileConfig) { c.AudioOnly = true; c.VideoOnly = true }, "audio-only and video-only"},
		{"quality too low", "Quality", func(c *model.ProfileConfig) { c.Quality = "100" }, "quality must be"},
		{"quality garbage", "Quality", func(c *model.ProfileConfig) { c.Quality = "ultra" }, "quality must be"},
		{"container", "Container", func(c *model.ProfileConfig) { c.Container = "avi" }, "container must be"},
		{"audio format", "Audio", func(c *model.ProfileConfig) { c.AudioFormat = "aiff" }, "audio format"},
		{"audio bitrate low", "Bitrate", func(c *model.ProfileConfig) { c.AudioBitrate = 16 }, "audio bitrate"},
		{"audio bitrate high", "Bitrate", func(c *model.ProfileConfig) { c.AudioBitrate = 600 }, "audio bitrate"},
		{"video codec", "Codec", func(c *model.ProfileConfig) { c.VideoCodec = "theora" }, "video codec"},
		{"audio codec", "AudioCodec", func(c *model.ProfileConfig) { c.AudioCodec = "vorbis" }, "audio codec"},
		{"filename template", "Naming", func(c *model.ProfileConfig) { c.FilenameTemplate = "../%(title)s.%(ext)s" }, "filename"},
		{"destination absolute", "Destination", func(c *model.ProfileConfig) { c.Destination = "/tmp/outside" }, "destination"},
		{"empty organization array", "Organization", func(c *model.ProfileConfig) { c.Organization = []string{} }, "folder rule"},
		{"unknown organization", "Organization", func(c *model.ProfileConfig) { c.Organization = []string{"moon"} }, "unknown folder rule"},
		{"smart size", "Smart", func(c *model.ProfileConfig) { c.Smart = &model.SmartRule{Enabled: true, MaxFilesizeMB: -1} }, "smart size limit"},
		{"smart height", "Smart", func(c *model.ProfileConfig) { c.Smart = &model.SmartRule{Enabled: true, MaxHeight: 100} }, "smart height limit"},
		{"smart codec", "Smart", func(c *model.ProfileConfig) {
			c.Smart = &model.SmartRule{Enabled: true, MaxHeight: 720, PreferredCodec: "wmv"}
		}, "preferred codec"},
		{"smart container", "Smart", func(c *model.ProfileConfig) {
			c.Smart = &model.SmartRule{Enabled: true, MaxHeight: 720, PreferredContainer: "avi"}
		}, "preferred container"},
		{"smart no limits", "Smart", func(c *model.ProfileConfig) { c.Smart = &model.SmartRule{Enabled: true} }, "needs a size or height limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validProfileConfig()
			tt.mutate(&cfg)
			err := ValidateProfileConfig(&cfg, tt.nameIn)
			if err == nil {
				t.Fatal("expected validation error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want substring %q", err.Error(), tt.want)
			}
		})
	}
}

func TestProfileConfigNormalizes(t *testing.T) {
	cfg := model.ProfileConfig{
		Quality: "", Container: "", VideoCodec: "", AudioFormat: "", AudioCodec: "", AudioBitrate: 0,
		Subtitles: []string{" en ", "EN", "en, de", "", "bad language"},
	}
	if err := ValidateProfileConfig(&cfg, "Normalize"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Quality != "best" || cfg.Container != "mp4" || cfg.VideoCodec != "any" || cfg.AudioFormat != "mp3" || cfg.AudioCodec != "any" || cfg.AudioBitrate != 192 {
		t.Errorf("normalized config = %+v", cfg)
	}
	got := strings.Join(cfg.Subtitles, "|")
	if got != "en|EN|de" {
		t.Errorf("subtitles = %q, want en|EN|de", got)
	}
	// A nil organization inherits the global folder rules. An explicitly empty
	// slice is rejected above; this is why the web client sends null for none.
	cfg.Organization = nil
	if cfg.Smart != nil {
		t.Errorf("unexpected smart rule: %+v", cfg.Smart)
	}
}
