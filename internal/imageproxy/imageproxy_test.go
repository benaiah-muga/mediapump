package imageproxy

import "testing"

func TestHostAllowed(t *testing.T) {
	allowed := []string{
		"i.ytimg.com", "yt3.googleusercontent.com",
		"p16-common-sign.tiktokcdn.com", "p16-sign-sg.tiktokcdn-us.com",
		"scontent.cdninstagram.com", "scontent-lax3-1.cdninstagram.com",
		"scontent-lax3-1.xx.fbcdn.net", "instagram.fsnc1-1.fna.fbcdn.net",
	}
	for _, host := range allowed {
		if !hostAllowed(host) {
			t.Errorf("hostAllowed(%q) = false, want true", host)
		}
	}
	rejected := []string{
		"", "example.com", "tiktokcdn.com.evil.example", "cdninstagram.com.evil.example",
		"evilcdninstagram.com", "scontent.fbcdn.net.evil.example", "fbcdn.net",
		"www.tiktok.com", "www.instagram.com", "scontent-video.example",
	}
	for _, host := range rejected {
		if hostAllowed(host) {
			t.Errorf("hostAllowed(%q) = true, want false", host)
		}
	}
}

func TestValidateRequiresHTTPS(t *testing.T) {
	if _, err := validate("http://i.ytimg.com/vi/abc/hqdefault.jpg"); err == nil {
		t.Error("plain HTTP image URLs should be rejected")
	}
	if _, err := validate("https://i.ytimg.com/vi/abc/hqdefault.jpg"); err != nil {
		t.Errorf("allowed HTTPS image URL rejected: %v", err)
	}
	if _, err := validate("https://p16-sign.tiktokcdn.com/cover.jpg"); err != nil {
		t.Errorf("TikTok image URL rejected: %v", err)
	}
}
