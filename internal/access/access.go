// Package access implements Mediapump's Adaptive Access & Reliability Manager:
// legitimate cookie sources, error explanation, and retry guidance.
package access

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/benaiah/mediapump/internal/config"
)

const maxCookieBytes = 5 << 20

var (
	ErrCookieFileMissing = errors.New("no cookie file has been uploaded yet")
	ErrCookieFileInvalid = errors.New("that file does not look like a Netscape-format cookies.txt export")
	ansiRE               = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
)

// Failure turns an extraction failure into plain language plus a legitimate next step.
type Failure struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Recommendation string `json:"recommendation"`
	Detail         string `json:"detail,omitempty"`
	Retryable      bool   `json:"retryable"`
	NeedsAttention bool   `json:"needsAttention"`
}

// Manager owns the private cookie file and access-related settings.
type Manager struct {
	cookieFile string
}

func NewManager(cookieFile string) *Manager {
	return &Manager{cookieFile: cookieFile}
}

// Status is safe to return to the browser; it never includes cookie contents.
type Status struct {
	Mode              string `json:"mode"`
	Browser           string `json:"browser,omitempty"`
	BrowserProfile    string `json:"browserProfile,omitempty"`
	CookieFilePresent bool   `json:"cookieFilePresent"`
	CookieFileSize    int64  `json:"cookieFileSize"`
	CookiePath        string `json:"cookiePath,omitempty"`
	Message           string `json:"message"`
}

func (m *Manager) Status(acc config.AccessSettings) Status {
	st := Status{Mode: acc.Mode, Browser: acc.Browser, BrowserProfile: acc.BrowserProfile}
	if info, err := os.Stat(m.cookieFile); err == nil {
		st.CookieFilePresent = true
		st.CookieFileSize = info.Size()
	}
	switch acc.Mode {
	case "browser":
		st.Message = fmt.Sprintf("Using cookies from %s as the signed-in account for extraction.", acc.Browser)
	case "file":
		if st.CookieFilePresent {
			st.Message = "Using the uploaded cookies.txt file for extraction."
		} else {
			st.Message = "Cookie file mode is selected, but no file has been uploaded yet."
		}
	default:
		st.Message = "No account cookies are used. Public content is downloaded without signing in."
	}
	return st
}

// Args returns yt-dlp arguments for the chosen legitimate cookie source.
func (m *Manager) Args(acc config.AccessSettings) ([]string, error) {
	switch acc.Mode {
	case "browser":
		if acc.Browser == "" {
			return nil, errors.New("no cookie browser selected")
		}
		spec := acc.Browser
		if acc.BrowserProfile != "" {
			spec += ":" + acc.BrowserProfile
		}
		return []string{"--cookies-from-browser", spec}, nil
	case "file":
		if _, err := os.Stat(m.cookieFile); err != nil {
			return nil, ErrCookieFileMissing
		}
		return []string{"--cookies", m.cookieFile}, nil
	default:
		return nil, nil
	}
}

// Upload validates and atomically stores a cookies.txt file with owner-only permissions.
func (m *Manager) Upload(r io.Reader) error {
	data, err := io.ReadAll(io.LimitReader(r, maxCookieBytes+1))
	if err != nil {
		return err
	}
	if len(data) > maxCookieBytes {
		return errors.New("cookie file is larger than 5 MB")
	}
	if !looksLikeNetscapeCookies(data) {
		return ErrCookieFileInvalid
	}
	if err := os.MkdirAll(filepath.Dir(m.cookieFile), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.cookieFile), ".cookies-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, m.cookieFile)
}

// DeleteCookieFile removes the stored cookie file.
func (m *Manager) DeleteCookieFile() error {
	err := os.Remove(m.cookieFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func looksLikeNetscapeCookies(data []byte) bool {
	if len(data) == 0 || strings.ContainsRune(string(data), '\x00') {
		return false
	}
	sc := bufio.NewScanner(strings.NewReader(string(data)))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(sc.Text(), "\t")
		if len(parts) >= 7 && parts[0] != "" {
			return true
		}
	}
	return false
}

// Classify maps raw yt-dlp/FFmpeg output to a stable explanation and remedy.
// It intentionally never hides access controls or offers circumvention.
func (m *Manager) Classify(tool, raw string) Failure {
	return Classify(tool, raw)
}

// Classify is the pure classification entry point, usable from queue workers.
func Classify(tool, raw string) Failure {
	clean := strings.TrimSpace(stripANSI(raw))
	lower := strings.ToLower(clean)
	detail := truncate(clean, 2000)
	base := Failure{Code: "unknown", Message: "The download didn't finish.", Recommendation: "Try again. If it keeps failing, open Engine diagnostics to check yt-dlp and FFmpeg.", Detail: detail, Retryable: false}

	switch {
	case strings.Contains(lower, "drm") || strings.Contains(lower, "digital rights management") || strings.Contains(lower, "protected by widevine"):
		return Failure{Code: "drm", Message: "This title is protected by DRM.", Recommendation: "Mediapump can't and won't bypass DRM. Try media you own or a source that permits downloads.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "members-only", "members only", "join this channel", "channel membership"):
		return Failure{Code: "members_only", Message: "This content is available to channel members only.", Recommendation: "Import cookies from a browser signed in with the account that has an active membership, or choose another video.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "private video", "this video is private"):
		return Failure{Code: "private_video", Message: "This video is private.", Recommendation: "Only the owner can download it. Ask the uploader for access, or check that your cookies belong to the right account.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "age-restricted", "age restricted", "confirm your age", "inappropriate for some users"):
		return Failure{Code: "age_restricted", Message: "YouTube requires a signed-in account to confirm your age for this video.", Recommendation: "Import cookies from a browser where you're signed in to an eligible account. Mediapump does not bypass age checks.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "not a bot", "confirm you're not a bot", "confirm you are not a bot", "sign in to confirm"):
		return Failure{Code: "bot_check", Message: "YouTube asked for a sign-in check before sharing this video.", Recommendation: "Import cookies from a browser where you're signed in, wait a few minutes, and try again. Mediapump doesn't solve CAPTCHAs or evade platform checks.", Detail: detail, Retryable: true, NeedsAttention: true}
	case containsAny(lower, "could not find", "failed to decrypt", "keyring", "keychain", "cookie database", "cookies-from-browser", "permission denied") && strings.Contains(lower, "cookie"):
		return Failure{Code: "cookie_error", Message: "Mediapump couldn't read the chosen browser cookies.", Recommendation: "Close the browser and retry, choose a different browser or profile, or export a cookies.txt file from a signed-in session and upload it in Settings → Access.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "login required", "sign in to see", "sign in to view", "requires authentication", "please log in", "this video requires"):
		return Failure{Code: "login_required", Message: "This content needs a signed-in account.", Recommendation: "Import legitimate cookies from a signed-in browser, or download public content instead.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "http error 429", "too many requests", "rate limit", "rate-limit", "try again later"):
		return Failure{Code: "rate_limited", Message: "YouTube is temporarily limiting requests from this connection.", Recommendation: "Mediapump will back off and retry automatically. Lower concurrency or set a speed limit in Settings → Bandwidth if it keeps happening.", Detail: detail, Retryable: true, NeedsAttention: false}
	case containsAny(lower, "video unavailable", "this video is unavailable", "removed by the uploader", "account associated with this video has been terminated", "copyright"):
		return Failure{Code: "unavailable", Message: "This video isn't available anymore.", Recommendation: "It may be removed, region-restricted, or made private. Check the link in a browser, or try another video.", Detail: detail, Retryable: false, NeedsAttention: false}
	case containsAny(lower, "requested format is not available", "no video formats found", "no formats found", "format is not available"):
		return Failure{Code: "format_unavailable", Message: "The chosen format wasn't available for this video.", Recommendation: "Choose Best available or another resolution. Mediapump automatically falls back to a compatible format when it can.", Detail: detail, Retryable: false, NeedsAttention: false}
	case containsAny(lower, "connection timed out", "timed out", "timeout", "name resolution", "temporary failure in name resolution", "network is unreachable", "connection reset", "connection refused", "remote end closed", "tls", "ssl", "eof occurred", "no route to host", "unable to download webpage", "failed to resolve"):
		return Failure{Code: "network", Message: "The network connection was interrupted.", Recommendation: "Check your connection and try again. Mediapump retries temporary network failures automatically with increasing delays.", Detail: detail, Retryable: true, NeedsAttention: false}
	case containsAny(lower, "no space left", "disk full", "quota exceeded", "not enough space"):
		return Failure{Code: "storage_full", Message: "The download ran out of disk space.", Recommendation: "Free up space in the download folder or choose another folder in Settings → Downloads, then retry.", Detail: detail, Retryable: false, NeedsAttention: true}
	case strings.Contains(lower, "unsupported url"):
		return Failure{Code: "unsupported_url", Message: "This link isn't supported by the extraction engine.", Recommendation: "Use a standard YouTube video, playlist, or channel link. Other sources are planned for a future release.", Detail: detail, Retryable: false}
	case containsAny(lower, "ffmpeg", "ffprobe", "postprocessing", "post-processing", "conversion failed", "merging formats"):
		return Failure{Code: "processing_failed", Message: "The media downloaded, but FFmpeg couldn't finish processing it.", Recommendation: "Open Engine diagnostics to confirm FFmpeg is installed and current, then retry. Choosing MKV or Original container often avoids container restrictions.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "executable file not found", "yt-dlp: not found", "no such file or directory") && (tool == "yt-dlp" || strings.Contains(lower, "yt-dlp") || strings.Contains(lower, "ffmpeg")):
		return Failure{Code: "engine_missing", Message: "A required media tool is missing.", Recommendation: "Install yt-dlp and FFmpeg, then confirm their paths in Settings → Engine or run `mediapumpd doctor`.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "http error 403", "forbidden", "access denied", "sign in", "login"):
		return Failure{Code: "access_denied", Message: "The platform denied access to this media.", Recommendation: "Check that the link works in your browser. If you have legitimate access, import cookies from that signed-in session and retry later. Do not attempt to bypass access controls.", Detail: detail, Retryable: true, NeedsAttention: true}
	case containsAny(lower, "exit status", "process killed", "signal: killed"):
		return Failure{Code: "process_failed", Message: "The download stopped before it finished.", Recommendation: "Retry the download. If this repeats, check Engine diagnostics and the daemon log.", Detail: detail, Retryable: true}
	default:
		return base
	}
}

func containsAny(s string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(s, n) {
			return true
		}
	}
	return false
}

func stripANSI(s string) string {
	return ansiRE.ReplaceAllString(s, "")
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "…"
}
