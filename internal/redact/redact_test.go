package redact

import (
	"strings"
	"testing"
)

func TestURLDropsCredentialsAndSignedQuery(t *testing.T) {
	raw := "https://user:password@cdn.example/video.mp4?token=secret&expires=123#part"
	got := URL(raw)
	if got != "https://cdn.example/video.mp4" {
		t.Errorf("URL = %q", got)
	}
	for _, secret := range []string{"user", "password", "token", "secret", "expires", "123", "part"} {
		if strings.Contains(got, secret) {
			t.Errorf("redacted URL leaked %q: %s", secret, got)
		}
	}
}

func TestURLsInText(t *testing.T) {
	text := "request https://user:pass@cdn.example/file?token=secret failed (see https://other.example/path?key=value)."
	got := URLsInText(text)
	if strings.Contains(got, "secret") || strings.Contains(got, "password") || strings.Contains(got, "key=value") || strings.Contains(got, "token=") {
		t.Errorf("URLsInText leaked signed material: %s", got)
	}
	if !strings.Contains(got, "https://cdn.example/file") || !strings.Contains(got, "https://other.example/path") {
		t.Errorf("URLsInText removed safe context: %s", got)
	}
	if URL("not a url") != "[redacted URL]" || URL("ftp://host/file") != "[redacted URL]" {
		t.Error("invalid or non-HTTP URLs should be replaced")
	}
}
