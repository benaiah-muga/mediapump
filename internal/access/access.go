// Package access implements Mediapump's Adaptive Access & Reliability Manager:
// legitimate cookie sources, error explanation, and retry guidance.
package access

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/steipete/sweetcookie"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/redact"
)

const maxCookieBytes = 5 << 20

var (
	ErrCookieFileMissing = errors.New("no cookie file has been uploaded yet")
	ErrCookieFileInvalid = errors.New("that file does not look like a Netscape-format cookies.txt export")
	ansiRE               = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)
	nativeHTTPStatusRE   = regexp.MustCompile(`returned http ([0-9]{3})\b`)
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

// Cookies returns the request cookies for the selected legitimate source.
// Values stay in daemon memory and are never returned to the browser.
func (m *Manager) Cookies(acc config.AccessSettings) ([]*http.Cookie, error) {
	switch acc.Mode {
	case "browser":
		return browserCookies(acc)
	case "file":
		if _, err := os.Stat(m.cookieFile); err != nil {
			return nil, ErrCookieFileMissing
		}
		data, err := os.ReadFile(m.cookieFile)
		if err != nil {
			return nil, err
		}
		return parseNetscapeCookies(data)
	default:
		return nil, nil
	}
}

func parseNetscapeCookies(data []byte) ([]*http.Cookie, error) {
	if len(data) == 0 || strings.ContainsRune(string(data), '\x00') {
		return nil, ErrCookieFileInvalid
	}
	var out []*http.Cookie
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		httpOnly := false
		if strings.HasPrefix(line, "#HttpOnly_") {
			httpOnly = true
			line = strings.TrimPrefix(line, "#HttpOnly_")
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		domain := strings.TrimSpace(parts[0])
		if domain == "" {
			continue
		}
		name := parts[5]
		if name == "" {
			continue
		}
		pathValue := parts[2]
		if pathValue == "" {
			pathValue = "/"
		}
		secure := strings.EqualFold(strings.TrimSpace(parts[3]), "TRUE")
		var expires time.Time
		if value, err := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64); err == nil && value > 0 {
			expires = time.Unix(value, 0).UTC()
		}
		cookie := &http.Cookie{
			Name:     name,
			Value:    parts[6],
			Path:     pathValue,
			Domain:   domain,
			Secure:   secure,
			HttpOnly: httpOnly,
		}
		if !expires.IsZero() {
			cookie.Expires = expires
		}
		out = append(out, cookie)
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, ErrCookieFileInvalid
	}
	return out, nil
}

func browserCookies(acc config.AccessSettings) ([]*http.Cookie, error) {
	browser, ok := sweetcookieBrowser(acc.Browser)
	if !ok {
		return nil, fmt.Errorf("browser %q isn't supported for cookie access", acc.Browser)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	options := sweetcookie.Options{
		Origins:  supportedCookieOrigins(),
		Browsers: []sweetcookie.Browser{browser},
		Timeout:  15 * time.Second,
	}
	if profile := strings.TrimSpace(acc.BrowserProfile); profile != "" {
		options.Profiles = map[sweetcookie.Browser]string{browser: profile}
	}
	result, err := sweetcookie.Get(ctx, options)
	if err != nil {
		return nil, fmt.Errorf("read %s cookies: %w", acc.Browser, err)
	}
	if len(result.Cookies) == 0 && len(result.Warnings) > 0 {
		return nil, fmt.Errorf("read %s cookies: %s", acc.Browser, truncate(strings.Join(result.Warnings, "; "), 800))
	}
	out := make([]*http.Cookie, 0, len(result.Cookies))
	for _, cookie := range result.Cookies {
		value := &http.Cookie{
			Name:     cookie.Name,
			Value:    cookie.Value,
			Path:     cookie.Path,
			Domain:   cookie.Domain,
			Secure:   cookie.Secure,
			HttpOnly: cookie.HTTPOnly,
		}
		if value.Path == "" {
			value.Path = "/"
		}
		if cookie.Expires != nil {
			value.Expires = *cookie.Expires
		}
		out = append(out, value)
	}
	return out, nil
}

func sweetcookieBrowser(name string) (sweetcookie.Browser, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "chrome":
		return sweetcookie.BrowserChrome, true
	case "chromium":
		return sweetcookie.BrowserChromium, true
	case "firefox":
		return sweetcookie.BrowserFirefox, true
	case "edge":
		return sweetcookie.BrowserEdge, true
	case "brave":
		return sweetcookie.BrowserBrave, true
	case "opera":
		return sweetcookie.BrowserOpera, true
	case "vivaldi":
		return sweetcookie.BrowserVivaldi, true
	case "safari":
		return sweetcookie.BrowserSafari, true
	case "whale":
		return sweetcookie.BrowserWhale, true
	default:
		return "", false
	}
}

func supportedCookieOrigins() []string {
	return []string{
		"https://www.youtube.com/",
		"https://m.youtube.com/",
		"https://www.instagram.com/",
		"https://i.instagram.com/",
		"https://www.tiktok.com/",
		"https://m.tiktok.com/",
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
		if line == "" || (strings.HasPrefix(line, "#") && !strings.HasPrefix(line, "#HttpOnly_")) {
			continue
		}
		line = strings.TrimPrefix(line, "#HttpOnly_")
		parts := strings.Split(line, "\t")
		if len(parts) >= 7 && parts[0] != "" {
			return true
		}
	}
	return false
}

// Classify maps a provider or FFmpeg failure to a stable explanation and remedy.
// It intentionally never hides access failures or offers bypass instructions.
func (m *Manager) Classify(tool, raw string) Failure {
	return Classify(tool, raw)
}

// Classify is the pure classification entry point, usable from queue workers.
func Classify(tool, raw string) Failure {
	clean := strings.TrimSpace(redact.URLsInText(stripANSI(raw)))
	lower := strings.ToLower(clean)
	nativeStatus := 0
	if match := nativeHTTPStatusRE.FindStringSubmatch(lower); len(match) == 2 {
		nativeStatus, _ = strconv.Atoi(match[1])
	}
	detail := truncate(clean, 2000)
	base := Failure{
		Code: "unknown", Message: "The download didn't finish.",
		Recommendation: "Try again. If it keeps failing, open Engine diagnostics to check FFmpeg and FFprobe.",
		Detail:         detail, Retryable: false,
	}

	switch {
	case strings.Contains(lower, "fetch subtitle") || strings.Contains(lower, "fetch thumbnail"):
		auth := nativeStatus == http.StatusUnauthorized || nativeStatus == http.StatusForbidden
		retryable := auth || nativeStatus == http.StatusTooManyRequests || (nativeStatus >= 500 && nativeStatus <= 599) || containsAny(lower, "timed out", "timeout", "deadline exceeded", "connection reset", "connection refused", "connection timed out", "unexpected eof", "eof occurred", "download interrupted", "temporary failure in name resolution", "network is unreachable", "no route to host", "no data received for", "download stalled")
		return Failure{Code: "sidecar_unavailable", Message: "Mediapump couldn't fetch a requested subtitle or thumbnail, so the download didn't finish.", Recommendation: "Retry, choose another subtitle language, or disable the requested subtitle or thumbnail sidecar or embedding option. If the sidecar host requires access, import legitimate browser cookies.", Detail: detail, Retryable: retryable, NeedsAttention: auth}
	case strings.Contains(lower, "drm") || strings.Contains(lower, "digital rights management") || strings.Contains(lower, "protected by widevine"):
		return Failure{Code: "drm", Message: "This title is protected by DRM.", Recommendation: "Mediapump can't and won't bypass DRM. Try media you own or a source that permits downloads.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "members-only", "members only", "join this channel", "channel membership"):
		return Failure{Code: "members_only", Message: "This content is available to channel members only.", Recommendation: "Import cookies from a browser signed in with the account that has an active membership, or choose another video.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "private video", "this video is private", "private post"):
		return Failure{Code: "private_video", Message: "This video is private.", Recommendation: "Only the owner can download it. Ask the uploader for access, or check that your cookies belong to the right account.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "age-restricted", "age restricted", "confirm your age", "inappropriate for some users", "age checks"):
		return Failure{Code: "age_restricted", Message: "The platform requires a signed-in account to confirm your age for this item.", Recommendation: "Import cookies from a browser where you're signed in to an eligible account. Mediapump does not bypass age checks.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "not a bot", "confirm you're not a bot", "confirm you are not a bot", "sign in to confirm", "verification page", "verification check"):
		return Failure{Code: "bot_check", Message: "The platform asked for a browser verification check.", Recommendation: "Import legitimate cookies from a browser signed in to that platform, then try again. Mediapump doesn't solve CAPTCHAs or bypass authentication.", Detail: detail, Retryable: true, NeedsAttention: true}
	case containsAny(lower, "cookie", "keyring", "keychain") && containsAny(lower, "couldn't read", "failed", "permission denied", "not found", "no cookie"):
		return Failure{Code: "cookie_error", Message: "Mediapump couldn't read the selected browser cookies.", Recommendation: "Close the browser and retry, choose another browser or profile, or export a cookies.txt file from a signed-in session and upload it in Settings -> Access.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "login required", "sign in to see", "sign in to view", "requires authentication", "require a signed-in browser", "signed-in account", "please log in", "this video requires"):
		return Failure{Code: "login_required", Message: "This content needs a signed-in account.", Recommendation: "Import legitimate cookies from a signed-in browser, or download public content instead.", Detail: detail, Retryable: false, NeedsAttention: true}
	case nativeStatus == 429 || containsAny(lower, "http error 429", "returned http 429", "too many requests", "rate limit", "try again later", "rate limited"):
		return Failure{Code: "rate_limited", Message: "The platform is temporarily limiting requests from this connection.", Recommendation: "Mediapump will back off and retry automatically. Lower concurrency or set a speed limit in Settings -> Bandwidth if it keeps happening.", Detail: detail, Retryable: true, NeedsAttention: false}
	case nativeStatus == 404 || nativeStatus == 410 || nativeStatus == 451 || containsAny(lower, "video unavailable", "this video is unavailable", "isn't available", "removed by the uploader", "account associated with this video has been terminated", "copyright"):
		return Failure{Code: "unavailable", Message: "This media isn't available anymore.", Recommendation: "It may be removed, region-restricted, or made private. Check the link in a browser, or try another link.", Detail: detail, Retryable: false, NeedsAttention: false}
	case strings.Contains(lower, "subtitle") && containsAny(lower, "weren't available", "wasn't available", "not available", "can't be embedded", "cannot be embedded", "no subtitle"):
		return Failure{Code: "format_unavailable", Message: "A requested subtitle track couldn't be included.", Recommendation: "Choose another subtitle language or disable subtitle embedding and sidecar writing, then retry.", Detail: detail, Retryable: false, NeedsAttention: false}
	case strings.Contains(lower, "cover art") && containsAny(lower, "can't be embedded", "cannot be embedded"):
		return Failure{Code: "format_unavailable", Message: "Cover art can't be embedded in the selected container.", Recommendation: "Choose MP3, M4A, FLAC, MP4, or MKV, or disable Embed thumbnail.", Detail: detail, Retryable: false, NeedsAttention: false}
	case containsAny(lower, "requested format is not available", "no video formats found", "no formats found", "format is not available", "no downloadable formats", "format wasn't available", "no video stream matched", "no audio stream matched"):
		return Failure{Code: "format_unavailable", Message: "The chosen format wasn't available for this media.", Recommendation: "Choose Best available or another resolution. Mediapump automatically falls back to a compatible format when it can.", Detail: detail, Retryable: false, NeedsAttention: false}
	case containsAny(lower, "no direct media was found", "unsupported url", "isn't supported", "aren't supported", "photo carousel", "image-only", "image and mixed carousels"):
		return Failure{Code: "unsupported_url", Message: "This link or post type isn't supported yet.", Recommendation: "Use a YouTube video, playlist, channel, or Short; a TikTok video; an Instagram video post or reel; or an enabled direct media link. Image posts and carousels aren't supported.", Detail: detail, Retryable: false, NeedsAttention: false}
	case (nativeStatus >= 500 && nativeStatus <= 599) || containsAny(lower, "connection timed out", "timed out", "timeout", "deadline exceeded", "name resolution", "temporary failure in name resolution", "network is unreachable", "connection reset", "connection refused", "remote end closed", "tls", "ssl", "eof occurred", "unexpected eof", "download interrupted", "download ended after", "download stalled", "download range is no longer available", "download could not be resumed", "download range changed while resuming", "server stopped honoring byte ranges", "server returned no media for a byte range", "no data received for", "no route to host", "unable to download webpage", "failed to resolve"):
		return Failure{Code: "network", Message: "The network connection was interrupted.", Recommendation: "Check your connection and try again. Mediapump retries temporary network failures automatically with increasing delays.", Detail: detail, Retryable: true, NeedsAttention: false}
	case containsAny(lower, "no space left", "disk full", "quota exceeded", "not enough space"):
		return Failure{Code: "storage_full", Message: "The download ran out of disk space.", Recommendation: "Free up space in the download folder or choose another folder in Settings -> Downloads, then retry.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "ffmpeg was not found", "ffprobe was not found") || (containsAny(lower, "executable file not found", "no such file or directory") && (tool == "engine" || strings.Contains(lower, "ffmpeg") || strings.Contains(lower, "ffprobe"))):
		return Failure{Code: "engine_missing", Message: "A required media tool is missing.", Recommendation: "Install FFmpeg and FFprobe, then confirm their paths in Settings -> Engine or run `mediapumpd doctor`.", Detail: detail, Retryable: false, NeedsAttention: true}
	case containsAny(lower, "ffmpeg", "ffprobe", "postprocessing", "post-processing", "conversion failed", "merging formats"):
		return Failure{Code: "processing_failed", Message: "The media downloaded, but FFmpeg couldn't finish processing it.", Recommendation: "Open Engine diagnostics to confirm FFmpeg is installed and current, then retry. Choosing MKV or Original container often avoids container restrictions.", Detail: detail, Retryable: false, NeedsAttention: true}
	case nativeStatus == 401 || nativeStatus == 403 || containsAny(lower, "http error 403", "returned http 401", "returned http 403", "forbidden", "access denied", "sign in", "login"):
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
	return s[:max] + "..."
}
