package access

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
)

const validCookies = "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1999999999\tSID\tabc123\n"

func TestClassifyFailures(t *testing.T) {
	tests := []struct {
		name         string
		output       string
		code         string
		retryable    bool
		needsAction  bool
		recommendSub string
	}{
		{"drm", "ERROR: This video is protected by DRM and cannot be downloaded", "drm", false, true, "won't bypass DRM"},
		{"members", "ERROR: Join this channel to get access to members-only content", "members_only", false, true, "cookies"},
		{"private", "ERROR: Private video. Sign in if you've been granted access", "private_video", false, true, "owner"},
		{"age", "ERROR: Sign in to confirm your age. This video may be inappropriate for some users.", "age_restricted", false, true, "does not bypass age checks"},
		{"bot", "ERROR: Sign in to confirm you're not a bot", "bot_check", true, true, "doesn't solve CAPTCHAs"},
		{"cookies", "ERROR: could not find cookies database; permission denied reading cookie database", "cookie_error", false, true, "cookies.txt"},
		{"login", "ERROR: Please log in to view this video", "login_required", false, true, "signed-in browser"},
		{"rate", "ERROR: HTTP Error 429: Too Many Requests", "rate_limited", true, false, "back off"},
		{"unavailable", "ERROR: Video unavailable. This video has been removed by the uploader", "unavailable", false, false, "Check the link"},
		{"sidecar thumbnail 404", "fetch thumbnail: cdn.example returned HTTP 404: gone", "sidecar_unavailable", false, false, "disable"},
		{"sidecar subtitle 403", "fetch subtitle en: cdn.example returned HTTP 403: denied", "sidecar_unavailable", true, true, "cookies"},
		{"sidecar subtitle stalled", "fetch subtitle en: request to https://cdn.example/sub.vtt timed out: context deadline exceeded", "sidecar_unavailable", true, false, "disable"},
		{"format", "ERROR: Requested format is not available", "format_unavailable", false, false, "another resolution"},
		{"subtitle missing", "requested subtitle languages weren't available for this media: fr", "format_unavailable", false, false, "subtitle"},
		{"subtitle embed unsupported", "subtitles can't be embedded in .mp3 files. Choose MP4, MKV, or WebM, or disable Embed subtitles.", "format_unavailable", false, false, "subtitle"},
		{"cover embed unsupported", "cover art can't be embedded in .webm files. Choose MP3, M4A, FLAC, MP4, or MKV, or disable Embed thumbnail.", "format_unavailable", false, false, "Embed thumbnail"},
		{"network", "ERROR: Unable to download webpage: connection refused", "network", true, false, "connection"},
		{"storage", "ERROR: No space left on device", "storage_full", false, true, "Free up space"},
		{"unsupported", "ERROR: Unsupported URL: https://example.com", "unsupported_url", false, false, "TikTok"},
		{"processing", "ERROR: ffmpeg exited with code 1 while merging formats", "processing_failed", false, true, "FFmpeg"},
		{"engine", "exec: ffmpeg: executable file not found in $PATH", "engine_missing", false, true, "Install FFmpeg"},
		{"engine missing native", "FFmpeg was not found. Install FFmpeg and FFprobe, then set their paths in Settings -> Engine or run mediapumpd doctor.", "engine_missing", false, true, "Install FFmpeg"},
		{"native 429", "cdn.example returned HTTP 429: slow down", "rate_limited", true, false, "back off"},
		{"native 503", "cdn.example returned HTTP 503: upstream unavailable", "network", true, false, "connection"},
		{"native 404", "cdn.example returned HTTP 404: gone", "unavailable", false, false, "Check the link"},
		{"native 403", "cdn.example returned HTTP 403: denied", "access_denied", true, true, "legitimate access"},
		{"unexpected eof", "download interrupted: unexpected EOF", "network", true, false, "connection"},
		{"truncated body", "download ended after 100 of 200 bytes", "network", true, false, "connection"},
		{"stalled body", "download stalled: no data received for 1m0s", "network", true, false, "connection"},
		{"range unavailable", "download range is no longer available", "network", true, false, "connection"},
		{"resume exhausted", "download could not be resumed", "network", true, false, "connection"},
		{"range changed", "download range changed while resuming", "network", true, false, "connection"},
		{"range ignored", "server stopped honoring byte ranges", "network", true, false, "connection"},
		{"empty range", "server returned no media for a byte range", "network", true, false, "connection"},
		{"deadline", "request to https://cdn.example/video timed out: context deadline exceeded", "network", true, false, "connection"},
		{"access", "ERROR: HTTP Error 403: Forbidden", "access_denied", true, true, "legitimate access"},
		{"process", "ERROR: process killed by signal: killed", "process_failed", true, false, "Retry"},
		{"tiktok verification", "TikTok returned a verification page instead of the video", "bot_check", true, true, "doesn't solve CAPTCHAs"},
		{"instagram image", "Mediapump currently downloads Instagram videos and reels. Image-only posts aren't supported yet.", "unsupported_url", false, false, "Image posts"},
		{"instagram private", "Instagram didn't expose this post. It may be private or require a signed-in browser.", "login_required", false, true, "signed-in browser"},
		{"instagram reel", "Instagram didn't expose this reel's video stream. It may require a signed-in browser. Import legitimate cookies in Settings -> Access and try again.", "login_required", false, true, "signed-in browser"},
		{"unknown", "something completely unexpected happened", "unknown", false, false, "Try again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failure := Classify("engine", "\x1b[31m"+tt.output+"\x1b[0m")
			if failure.Code != tt.code {
				t.Fatalf("code = %q, want %q (message: %s)", failure.Code, tt.code, failure.Message)
			}
			if failure.Retryable != tt.retryable {
				t.Errorf("Retryable = %v, want %v", failure.Retryable, tt.retryable)
			}
			if failure.NeedsAttention != tt.needsAction {
				t.Errorf("NeedsAttention = %v, want %v", failure.NeedsAttention, tt.needsAction)
			}
			if failure.Message == "" || failure.Recommendation == "" {
				t.Errorf("failure must carry a message and recommendation: %+v", failure)
			}
			if !strings.Contains(failure.Recommendation, tt.recommendSub) {
				t.Errorf("recommendation = %q, want substring %q", failure.Recommendation, tt.recommendSub)
			}
			if strings.Contains(failure.Detail, "\x1b") {
				t.Errorf("detail still contains ANSI escapes: %q", failure.Detail)
			}
		})
	}
}

func TestClassifyTruncatesDetail(t *testing.T) {
	failure := Classify("engine", strings.Repeat("x", 5000))
	if len(failure.Detail) > 2010 {
		t.Errorf("detail length = %d, want bounded output", len(failure.Detail))
	}
	if !strings.HasSuffix(failure.Detail, "...") {
		t.Errorf("truncated detail should end with an ellipsis")
	}
}

func TestCookieValidationAndUpload(t *testing.T) {
	if looksLikeNetscapeCookies([]byte("")) || looksLikeNetscapeCookies([]byte("# only comments\n")) {
		t.Error("empty/comment-only files must not pass validation")
	}
	if looksLikeNetscapeCookies([]byte("one\ttwo\tthree")) {
		t.Error("too few fields must not pass validation")
	}
	if !looksLikeNetscapeCookies([]byte(validCookies)) {
		t.Error("valid Netscape cookie line should pass validation")
	}

	file := filepath.Join(t.TempDir(), "private", "cookies.txt")
	manager := NewManager(file)
	if err := manager.Upload(strings.NewReader("not cookies at all")); !errors.Is(err, ErrCookieFileInvalid) {
		t.Fatalf("Upload invalid error = %v, want ErrCookieFileInvalid", err)
	}
	if err := manager.Upload(strings.NewReader(validCookies)); err != nil {
		t.Fatalf("Upload valid returned error: %v", err)
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("cookie file wasn't created: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("cookie file mode = %o, want 600", info.Mode().Perm())
	}
	status := manager.Status(config.AccessSettings{Mode: "file"})
	if !status.CookieFilePresent || status.CookieFileSize == 0 {
		t.Errorf("status = %+v, want present cookie file", status)
	}
	cookies, err := manager.Cookies(config.AccessSettings{Mode: "file"})
	if err != nil || len(cookies) != 1 || cookies[0].Name != "SID" || cookies[0].Value != "abc123" {
		t.Errorf("Cookies(file) = %v, %v", cookies, err)
	}
	if err := manager.DeleteCookieFile(); err != nil {
		t.Fatalf("DeleteCookieFile error: %v", err)
	}
	if status := manager.Status(config.AccessSettings{Mode: "file"}); status.CookieFilePresent {
		t.Error("cookie file should be gone after delete")
	}
	if _, err := manager.Cookies(config.AccessSettings{Mode: "file"}); !errors.Is(err, ErrCookieFileMissing) {
		t.Errorf("Cookies after delete error = %v, want ErrCookieFileMissing", err)
	}
}

func TestParseNetscapeCookies(t *testing.T) {
	data := "# Netscape HTTP Cookie File\n" +
		"#HttpOnly_.youtube.com\tTRUE\t/\tTRUE\t1999999999\tSID\tabc123\n" +
		".instagram.com\tTRUE\t/\tFALSE\t0\tcsrftoken\ttoken\n" +
		"# a comment\n" +
		".tiktok.com\tTRUE\t/\tFALSE\t1999999999\tmsToken\ttt-token\n"
	cookies, err := parseNetscapeCookies([]byte(data))
	if err != nil {
		t.Fatalf("parseNetscapeCookies error: %v", err)
	}
	if len(cookies) != 3 {
		t.Fatalf("got %d cookies, want 3", len(cookies))
	}
	if !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Domain != ".youtube.com" {
		t.Errorf("first cookie = %+v", cookies[0])
	}
	if !cookies[1].Expires.IsZero() || cookies[1].Secure {
		t.Errorf("second cookie expiry/secure = %+v", cookies[1])
	}
	if cookies[2].Secure {
		t.Errorf("third cookie should be insecure: %+v", cookies[2])
	}
	if _, err := parseNetscapeCookies([]byte("not a cookie file")); !errors.Is(err, ErrCookieFileInvalid) {
		t.Errorf("invalid cookie parse error = %v", err)
	}
}

func TestAccessModes(t *testing.T) {
	manager := NewManager(filepath.Join(t.TempDir(), "cookies.txt"))
	cookies, err := manager.Cookies(config.AccessSettings{Mode: "none"})
	if err != nil || len(cookies) != 0 {
		t.Errorf("Cookies(none) = %v, %v", cookies, err)
	}
	if _, err := manager.Cookies(config.AccessSettings{Mode: "browser"}); err == nil {
		t.Error("browser mode without a browser should fail")
	}
	if browser, ok := sweetcookieBrowser("firefox"); !ok || browser != "firefox" {
		t.Errorf("sweetcookieBrowser(firefox) = %q, %v", browser, ok)
	}
	if _, ok := sweetcookieBrowser("not-a-browser"); ok {
		t.Error("unknown browser should not map")
	}
	status := manager.Status(config.AccessSettings{Mode: "browser", Browser: "chrome"})
	if !strings.Contains(status.Message, "chrome") {
		t.Errorf("browser status message = %q", status.Message)
	}
}

func TestClassifyRedactsSignedURLs(t *testing.T) {
	raw := `Get "https://user:password@cdn.example/video.mp4?token=supersecret&expires=99": dial tcp: connection refused`
	failure := Classify("engine", raw)
	if strings.Contains(failure.Detail, "supersecret") || strings.Contains(failure.Detail, "password") || strings.Contains(failure.Detail, "expires=") {
		t.Errorf("failure detail leaked signed URL material: %s", failure.Detail)
	}
	if !strings.Contains(failure.Detail, "https://cdn.example/video.mp4") {
		t.Errorf("failure detail lost the safe media path: %s", failure.Detail)
	}
	if failure.Code != "network" || !failure.Retryable {
		t.Errorf("transport error classified as %+v, want retryable network", failure)
	}
}
