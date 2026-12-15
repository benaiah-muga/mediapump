package access

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/benaiah/mediapump/internal/config"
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
		{"format", "ERROR: Requested format is not available", "format_unavailable", false, false, "another resolution"},
		{"network", "ERROR: Unable to download webpage: connection refused", "network", true, false, "connection"},
		{"storage", "ERROR: No space left on device", "storage_full", false, true, "Free up space"},
		{"unsupported", "ERROR: Unsupported URL: https://example.com", "unsupported_url", false, false, "YouTube"},
		{"processing", "ERROR: ffmpeg exited with code 1 while merging formats", "processing_failed", false, true, "FFmpeg"},
		{"engine", "exec: yt-dlp: executable file not found in $PATH", "engine_missing", false, true, "Install yt-dlp"},
		{"access", "ERROR: HTTP Error 403: Forbidden", "access_denied", true, true, "legitimate access"},
		{"process", "ERROR: process killed by signal: killed", "process_failed", true, false, "Retry"},
		{"unknown", "something completely unexpected happened", "unknown", false, false, "Try again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			failure := Classify("yt-dlp", "\x1b[31m"+tt.output+"\x1b[0m")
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
	failure := Classify("yt-dlp", strings.Repeat("x", 5000))
	if len(failure.Detail) > 2010 {
		t.Errorf("detail length = %d, want bounded output", len(failure.Detail))
	}
	if !strings.HasSuffix(failure.Detail, "…") {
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
	args, err := manager.Args(config.AccessSettings{Mode: "file"})
	if err != nil || len(args) != 2 || args[0] != "--cookies" || args[1] != file {
		t.Errorf("Args(file) = %v, %v", args, err)
	}
	if err := manager.DeleteCookieFile(); err != nil {
		t.Fatalf("DeleteCookieFile error: %v", err)
	}
	if status := manager.Status(config.AccessSettings{Mode: "file"}); status.CookieFilePresent {
		t.Error("cookie file should be gone after delete")
	}
	if _, err := manager.Args(config.AccessSettings{Mode: "file"}); !errors.Is(err, ErrCookieFileMissing) {
		t.Errorf("Args after delete error = %v, want ErrCookieFileMissing", err)
	}
}

func TestAccessModes(t *testing.T) {
	manager := NewManager(filepath.Join(t.TempDir(), "cookies.txt"))
	args, err := manager.Args(config.AccessSettings{Mode: "none"})
	if err != nil || len(args) != 0 {
		t.Errorf("Args(none) = %v, %v", args, err)
	}
	args, err = manager.Args(config.AccessSettings{Mode: "browser", Browser: "firefox", BrowserProfile: "Work"})
	if err != nil || len(args) != 2 || args[0] != "--cookies-from-browser" || args[1] != "firefox:Work" {
		t.Errorf("Args(browser) = %v, %v", args, err)
	}
	if _, err := manager.Args(config.AccessSettings{Mode: "browser"}); err == nil {
		t.Error("browser mode without a browser should fail")
	}
	status := manager.Status(config.AccessSettings{Mode: "browser", Browser: "chrome"})
	if !strings.Contains(status.Message, "chrome") {
		t.Errorf("browser status message = %q", status.Message)
	}
}
