// Package config owns Mediapump's user preferences and filesystem paths.
package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
)

const SettingsKey = "settings"

type Settings struct {
	Appearance    AppearanceSettings   `json:"appearance"`
	General       GeneralSettings      `json:"general"`
	Downloads     DownloadSettings     `json:"downloads"`
	Bandwidth     BandwidthSettings    `json:"bandwidth"`
	Notifications NotificationSettings `json:"notifications"`
	Access        AccessSettings       `json:"access"`
	Engine        EngineSettings       `json:"engine"`
	Converter     ConverterSettings    `json:"converter"`
	Shortcuts     []ShortcutBinding    `json:"shortcuts"`
}

type AppearanceSettings struct {
	Theme string `json:"theme"` // dark, light, system
}

type GeneralSettings struct {
	ClipboardWatch    bool `json:"clipboardWatch"`
	NativeFileActions bool `json:"nativeFileActions"`
}

type DownloadSettings struct {
	Directory           string   `json:"directory"`
	Organization        []string `json:"organization"`
	FilenameTemplate    string   `json:"filenameTemplate"`
	ConcurrentDownloads int      `json:"concurrentDownloads"`
	MaxAttempts         int      `json:"maxAttempts"`
	RetryBaseSeconds    int      `json:"retryBaseSeconds"`
	DefaultProfileID    string   `json:"defaultProfileId"`
	WriteThumbnail      bool     `json:"writeThumbnail"`
	EmbedThumbnail      bool     `json:"embedThumbnail"`
	EmbedMetadata       bool     `json:"embedMetadata"`
	WriteSubtitles      bool     `json:"writeSubtitles"`
	EmbedSubtitles      bool     `json:"embedSubtitles"`
	AutoSubtitles       bool     `json:"autoSubtitles"`
	SubtitleLanguages   string   `json:"subtitleLanguages"`
}

type RateWindow struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Days     []int  `json:"days"`  // 0 = Sunday
	Start    string `json:"start"` // HH:MM local time
	End      string `json:"end"`
	RateKbps int    `json:"rateKbps"`
}

type DownloadWindow struct {
	Enabled bool   `json:"enabled"`
	Days    []int  `json:"days"`
	Start   string `json:"start"`
	End     string `json:"end"`
}

type BandwidthSettings struct {
	MaxRateKbps    int            `json:"maxRateKbps"`
	RateWindows    []RateWindow   `json:"rateWindows"`
	DownloadWindow DownloadWindow `json:"downloadWindow"`
}

type NotificationSettings struct {
	Desktop            bool `json:"desktop"`
	Browser            bool `json:"browser"`
	DownloadComplete   bool `json:"downloadComplete"`
	DownloadFailed     bool `json:"downloadFailed"`
	NewUploads         bool `json:"newUploads"`
	PlaylistSync       bool `json:"playlistSync"`
	EngineErrors       bool `json:"engineErrors"`
	AccessIssues       bool `json:"accessIssues"`
	ConversionComplete bool `json:"conversionComplete"`
	ConversionFailed   bool `json:"conversionFailed"`
}

type AccessSettings struct {
	Mode           string `json:"mode"` // none, browser, file
	Browser        string `json:"browser"`
	BrowserProfile string `json:"browserProfile"`
}

type EngineSettings struct {
	FFmpegPath    string `json:"ffmpegPath"`
	FFprobePath   string `json:"ffprobePath"`
	ProcessorPath string `json:"processorPath"`
}

type ConverterSettings struct {
	OutputDirectory    string `json:"outputDirectory"`
	DefaultVideoFormat string `json:"defaultVideoFormat"`
	DefaultAudioFormat string `json:"defaultAudioFormat"`
	Concurrency        int    `json:"concurrency"`
}

type ShortcutBinding struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Keys  string `json:"keys"`
}

var (
	orgTokens       = map[string]bool{"platform": true, "channel": true, "playlist": true, "category": true, "date": true, "format": true}
	validThemes     = map[string]bool{"dark": true, "light": true, "system": true}
	validBrowsers   = map[string]bool{"chrome": true, "chromium": true, "firefox": true, "edge": true, "brave": true, "opera": true, "vivaldi": true, "safari": true, "whale": true}
	validQuality    = map[string]bool{"best": true, "smart": true}
	validContainer  = map[string]bool{"original": true, "mp4": true, "webm": true, "mkv": true}
	validAudioFmt   = map[string]bool{"original": true, "mp3": true, "m4a": true, "wav": true, "flac": true, "opus": true}
	validCodecs     = map[string]bool{"any": true, "h264": true, "vp9": true, "av1": true}
	validAudioCodec = map[string]bool{"any": true, "m4a": true, "opus": true}
	shortcutKeyRE   = regexp.MustCompile(`^[A-Za-z0-9 +_,.-]{1,48}$`)
	profileNameRE   = regexp.MustCompile(`^[^\x00-\x1f]{1,64}$`)
)

// DefaultSettings returns a complete, valid dark-first configuration.
func DefaultSettings(downloadDir string) Settings {
	return Settings{
		Appearance: AppearanceSettings{Theme: "dark"},
		General: GeneralSettings{
			ClipboardWatch:    false,
			NativeFileActions: true,
		},
		Downloads: DownloadSettings{
			Directory:           downloadDir,
			Organization:        []string{"platform", "channel"},
			FilenameTemplate:    "%(title)s [%(id)s].%(ext)s",
			ConcurrentDownloads: 2,
			MaxAttempts:         3,
			RetryBaseSeconds:    5,
			DefaultProfileID:    "best-quality",
			WriteThumbnail:      true,
			EmbedThumbnail:      false,
			EmbedMetadata:       true,
			WriteSubtitles:      false,
			EmbedSubtitles:      false,
			AutoSubtitles:       false,
			SubtitleLanguages:   "en",
		},
		Bandwidth: BandwidthSettings{
			MaxRateKbps: 0,
			RateWindows: []RateWindow{},
			DownloadWindow: DownloadWindow{
				Enabled: false,
				Days:    []int{0, 1, 2, 3, 4, 5, 6},
				Start:   "00:00",
				End:     "23:59",
			},
		},
		Notifications: NotificationSettings{
			Desktop:            false,
			Browser:            false,
			DownloadComplete:   true,
			DownloadFailed:     true,
			NewUploads:         true,
			PlaylistSync:       true,
			EngineErrors:       true,
			AccessIssues:       true,
			ConversionComplete: true,
			ConversionFailed:   true,
		},
		Access: AccessSettings{Mode: "none"},
		Engine: EngineSettings{
			FFmpegPath:  os.Getenv("MEDIAPUMP_FFMPEG_PATH"),
			FFprobePath: os.Getenv("MEDIAPUMP_FFPROBE_PATH"),
		},
		Converter: ConverterSettings{
			OutputDirectory:    "Converted",
			DefaultVideoFormat: "mp4",
			DefaultAudioFormat: "mp3",
			Concurrency:        2,
		},
		Shortcuts: []ShortcutBinding{
			{ID: "commandPalette", Label: "Open command palette", Keys: "mod+k"},
			{ID: "focusUrl", Label: "Focus URL composer", Keys: "mod+shift+u"},
			{ID: "pauseQueue", Label: "Pause or resume the queue", Keys: "mod+shift+p"},
		},
	}
}

// ExpandPath expands a leading ~ and cleans the path.
func ExpandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			p = filepath.Join(home, p[2:])
		}
	}
	return filepath.Clean(p)
}

// ValidateAndNormalize validates settings and fixes representational issues.
func ValidateAndNormalize(s *Settings) error {
	if !validThemes[s.Appearance.Theme] {
		return errors.New("appearance.theme must be dark, light, or system")
	}
	if strings.TrimSpace(s.Downloads.Directory) == "" {
		return errors.New("download directory cannot be empty")
	}
	s.Downloads.Directory = ExpandPath(s.Downloads.Directory)
	if !filepath.IsAbs(s.Downloads.Directory) {
		return errors.New("download directory must be an absolute path")
	}
	if s.Downloads.Directory == string(filepath.Separator) {
		return errors.New("download directory cannot be the filesystem root")
	}
	if home, err := os.UserHomeDir(); err == nil && s.Downloads.Directory == home {
		return errors.New("download directory cannot be your home directory; choose a subfolder")
	}
	if s.Downloads.ConcurrentDownloads < 1 || s.Downloads.ConcurrentDownloads > 16 {
		return errors.New("concurrent downloads must be between 1 and 16")
	}
	if s.Downloads.MaxAttempts < 0 || s.Downloads.MaxAttempts > 10 {
		return errors.New("automatic retries must be between 0 and 10")
	}
	if s.Downloads.RetryBaseSeconds < 1 || s.Downloads.RetryBaseSeconds > 300 {
		return errors.New("retry delay must be between 1 and 300 seconds")
	}
	if err := validateOrganization(s.Downloads.Organization); err != nil {
		return fmt.Errorf("organization: %w", err)
	}
	if err := ValidateFilenameTemplate(s.Downloads.FilenameTemplate); err != nil {
		return err
	}
	if strings.TrimSpace(s.Downloads.DefaultProfileID) == "" {
		s.Downloads.DefaultProfileID = "best-quality"
	}
	s.Downloads.SubtitleLanguages = normalizeLanguages(s.Downloads.SubtitleLanguages)
	if s.Downloads.SubtitleLanguages == "" {
		s.Downloads.SubtitleLanguages = "en"
	}
	if s.Bandwidth.MaxRateKbps < 0 || s.Bandwidth.MaxRateKbps > 10_000_000 {
		return errors.New("maximum download rate must be between 0 (unlimited) and 10,000,000 kbps")
	}
	if len(s.Bandwidth.RateWindows) > 16 {
		return errors.New("at most 16 rate windows are supported")
	}
	seenWindows := map[string]bool{}
	for i := range s.Bandwidth.RateWindows {
		w := &s.Bandwidth.RateWindows[i]
		w.Label = strings.TrimSpace(w.Label)
		if w.Label == "" {
			w.Label = fmt.Sprintf("Window %d", i+1)
		}
		if len(w.Label) > 60 {
			return errors.New("rate window labels must be 60 characters or fewer")
		}
		if w.ID == "" {
			w.ID = fmt.Sprintf("window-%d", i+1)
		}
		if seenWindows[w.ID] {
			return errors.New("rate window IDs must be unique")
		}
		seenWindows[w.ID] = true
		if err := validateDays(w.Days); err != nil {
			return fmt.Errorf("rate window %q: %w", w.Label, err)
		}
		if err := validateClock(w.Start, w.End); err != nil {
			return fmt.Errorf("rate window %q: %w", w.Label, err)
		}
		if w.RateKbps < 64 || w.RateKbps > 10_000_000 {
			return fmt.Errorf("rate window %q: rate must be between 64 and 10,000,000 kbps", w.Label)
		}
	}
	if s.Bandwidth.DownloadWindow.Enabled {
		if err := validateDays(s.Bandwidth.DownloadWindow.Days); err != nil {
			return fmt.Errorf("download window: %w", err)
		}
		if err := validateClock(s.Bandwidth.DownloadWindow.Start, s.Bandwidth.DownloadWindow.End); err != nil {
			return fmt.Errorf("download window: %w", err)
		}
	}
	if s.Access.Mode == "" {
		s.Access.Mode = "none"
	}
	switch s.Access.Mode {
	case "none":
		s.Access.Browser = ""
		s.Access.BrowserProfile = ""
	case "browser":
		if !validBrowsers[s.Access.Browser] {
			return errors.New("choose a supported browser for cookie import")
		}
		s.Access.BrowserProfile = strings.TrimSpace(s.Access.BrowserProfile)
		if len(s.Access.BrowserProfile) > 64 || strings.ContainsAny(s.Access.BrowserProfile, `/\:`) || strings.ContainsAny(s.Access.BrowserProfile, "\x00\r\n") {
			return errors.New("browser profile must be a simple profile name (for example, Default)")
		}
	case "file":
		// The cookie file lives in the private data directory and is uploaded separately.
	default:
		return errors.New("access mode must be none, browser, or file")
	}
	if err := validateCommandPath(s.Engine.FFmpegPath, "FFmpeg path"); err != nil {
		return err
	}
	if err := validateCommandPath(s.Engine.FFprobePath, "FFprobe path"); err != nil {
		return err
	}
	if err := validateCommandPath(s.Engine.ProcessorPath, "Rust processor path"); err != nil {
		return err
	}
	if err := ValidateRelativeDir(s.Converter.OutputDirectory); err != nil {
		return fmt.Errorf("converter output directory: %w", err)
	}
	if s.Converter.OutputDirectory == "" {
		s.Converter.OutputDirectory = "Converted"
	}
	if s.Converter.Concurrency == 0 {
		s.Converter.Concurrency = 2
	}
	if s.Converter.Concurrency < 1 || s.Converter.Concurrency > 16 {
		return errors.New("converter concurrency must be between 1 and 16")
	}
	if !validContainer[s.Converter.DefaultVideoFormat] {
		s.Converter.DefaultVideoFormat = "mp4"
	}
	if !validAudioFmt[s.Converter.DefaultAudioFormat] || s.Converter.DefaultAudioFormat == "original" {
		s.Converter.DefaultAudioFormat = "mp3"
	}
	if len(s.Shortcuts) == 0 {
		s.Shortcuts = DefaultSettings(s.Downloads.Directory).Shortcuts
	}
	seenShortcuts := map[string]bool{}
	for i := range s.Shortcuts {
		sc := &s.Shortcuts[i]
		sc.ID = strings.TrimSpace(sc.ID)
		sc.Label = strings.TrimSpace(sc.Label)
		sc.Keys = strings.TrimSpace(sc.Keys)
		if sc.ID == "" || sc.Label == "" || !shortcutKeyRE.MatchString(sc.Keys) {
			return errors.New("shortcuts need an id, label, and a valid key combination")
		}
		if seenShortcuts[sc.ID] {
			return errors.New("shortcut IDs must be unique")
		}
		seenShortcuts[sc.ID] = true
	}
	return nil
}

// ValidateFilenameTemplate checks the output template used for filenames.
func ValidateFilenameTemplate(t string) error {
	t = strings.TrimSpace(t)
	if t == "" {
		return errors.New("filename template cannot be empty")
	}
	if len(t) > 200 {
		return errors.New("filename template must be 200 characters or fewer")
	}
	if strings.ContainsAny(t, `/\`) {
		return errors.New("filename template cannot contain path separators; use organization folders instead")
	}
	if strings.Contains(t, "..") || strings.ContainsAny(t, "\x00\r\n") {
		return errors.New("filename template contains unsafe characters")
	}
	if !strings.HasSuffix(t, ".%(ext)s") {
		return errors.New("filename template must end with .%(ext)s so the media keeps its extension")
	}
	return nil
}

// ValidateRelativeDir validates a portable relative sub-directory.
func ValidateRelativeDir(p string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil
	}
	if filepath.IsAbs(p) || strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || strings.Contains(p, "\x00") {
		return errors.New("must be a relative folder")
	}
	cleaned := filepath.Clean(filepath.FromSlash(p))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return errors.New("cannot contain parent-directory segments")
	}
	if len(p) > 200 {
		return errors.New("folder is too long")
	}
	return nil
}

// ValidateProfileConfig checks quality and output choices before saving a profile.
func ValidateProfileConfig(c *model.ProfileConfig, name string) error {
	if !profileNameRE.MatchString(strings.TrimSpace(name)) {
		return errors.New("profile name must be 1–64 printable characters")
	}
	if c.AudioOnly && c.VideoOnly {
		return errors.New("a profile cannot be audio-only and video-only at once")
	}
	if c.Quality == "" {
		c.Quality = "best"
	}
	if c.Container == "" {
		c.Container = "mp4"
	}
	if c.VideoCodec == "" {
		c.VideoCodec = "any"
	}
	if c.AudioFormat == "" {
		c.AudioFormat = "mp3"
	}
	if c.AudioCodec == "" {
		c.AudioCodec = "any"
	}
	if c.Quality != "best" && c.Quality != "smart" {
		h := 0
		if _, err := fmt.Sscanf(c.Quality, "%d", &h); err != nil || h < 144 || h > 8640 {
			return errors.New("quality must be best, smart, or a height between 144 and 8640")
		}
	}
	if !validContainer[c.Container] {
		return errors.New("container must be original, mp4, webm, or mkv")
	}
	if !validAudioFmt[c.AudioFormat] {
		return errors.New("audio format must be original, mp3, m4a, wav, flac, or opus")
	}
	if c.AudioBitrate != 0 && (c.AudioBitrate < 32 || c.AudioBitrate > 512) {
		return errors.New("audio bitrate must be between 32 and 512 kbps, or 0 for default")
	}
	if !validCodecs[c.VideoCodec] {
		return errors.New("video codec must be any, h264, vp9, or av1")
	}
	if !validAudioCodec[c.AudioCodec] {
		return errors.New("audio codec must be any, m4a, or opus")
	}
	if c.AudioBitrate == 0 {
		c.AudioBitrate = 192
	}
	if c.VideoCodec == "" {
		c.VideoCodec = "any"
	}
	if c.AudioCodec == "" {
		c.AudioCodec = "any"
	}
	if c.AudioFormat == "" {
		c.AudioFormat = "mp3"
	}
	if c.Container == "" {
		c.Container = "mp4"
	}
	c.Subtitles = splitLanguages(c.Subtitles)
	if c.FilenameTemplate != "" {
		if err := ValidateFilenameTemplate(c.FilenameTemplate); err != nil {
			return err
		}
	}
	if err := ValidateRelativeDir(c.Destination); err != nil {
		return fmt.Errorf("destination: %w", err)
	}
	if c.Organization != nil {
		if err := validateOrganization(c.Organization); err != nil {
			return err
		}
	}
	if c.Smart != nil {
		if c.Smart.MaxFilesizeMB < 0 || c.Smart.MaxFilesizeMB > 1_000_000 {
			return errors.New("smart size limit must be between 0 and 1,000,000 MB")
		}
		if c.Smart.MaxHeight != 0 && (c.Smart.MaxHeight < 144 || c.Smart.MaxHeight > 8640) {
			return errors.New("smart height limit must be 0 or between 144 and 8640")
		}
		if c.Smart.PreferredCodec == "" {
			c.Smart.PreferredCodec = "any"
		}
		if !validCodecs[c.Smart.PreferredCodec] {
			return errors.New("smart preferred codec must be any, h264, vp9, or av1")
		}
		if c.Smart.PreferredContainer == "" {
			c.Smart.PreferredContainer = c.Container
		}
		if !validContainer[c.Smart.PreferredContainer] {
			return errors.New("smart preferred container must be original, mp4, webm, or mkv")
		}
		if c.Smart.Enabled && c.Smart.MaxFilesizeMB == 0 && c.Smart.MaxHeight == 0 {
			return errors.New("smart selection needs a size or height limit")
		}
	}
	return nil
}

func validateOrganization(tokens []string) error {
	if len(tokens) == 0 {
		return errors.New("choose at least one folder rule")
	}
	seen := map[string]bool{}
	for _, t := range tokens {
		if !orgTokens[t] {
			return fmt.Errorf("unknown folder rule %q", t)
		}
		if seen[t] {
			return fmt.Errorf("duplicate folder rule %q", t)
		}
		seen[t] = true
	}
	return nil
}

func validateDays(days []int) error {
	if len(days) == 0 {
		return errors.New("choose at least one day")
	}
	seen := map[int]bool{}
	for _, d := range days {
		if d < 0 || d > 6 {
			return errors.New("days must be between 0 (Sunday) and 6 (Saturday)")
		}
		if seen[d] {
			return errors.New("days must be unique")
		}
		seen[d] = true
	}
	return nil
}

func validateClock(start, end string) error {
	if _, err := parseClock(start); err != nil {
		return errors.New("start time must use HH:MM (24-hour)")
	}
	if _, err := parseClock(end); err != nil {
		return errors.New("end time must use HH:MM (24-hour)")
	}
	if start == end {
		return errors.New("start and end times cannot be the same")
	}
	return nil
}

func parseClock(v string) (int, error) {
	if len(v) != 5 || v[2] != ':' {
		return 0, errors.New("invalid clock")
	}
	var h, m int
	if _, err := fmt.Sscanf(v, "%02d:%02d", &h, &m); err != nil {
		return 0, err
	}
	if h < 0 || h > 23 || m < 0 || m > 59 {
		return 0, errors.New("invalid clock")
	}
	return h*60 + m, nil
}

func validateCommandPath(p, label string) error {
	p = strings.TrimSpace(p)
	if p == "" {
		return nil
	}
	if len(p) > 500 || strings.ContainsAny(p, "\x00\r\n") {
		return fmt.Errorf("%s is invalid", label)
	}
	return nil
}

func normalizeLanguages(langs string) string {
	var seen map[string]bool = map[string]bool{}
	var out []string
	for _, l := range splitLanguages(strings.Split(langs, ",")) {
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return strings.Join(out, ",")
}

func splitLanguages(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, group := range in {
		for _, raw := range strings.Split(group, ",") {
			l := strings.TrimSpace(raw)
			if l == "" {
				continue
			}
			if len(l) > 40 || strings.ContainsAny(l, " \t\r\n\x00") {
				continue
			}
			if !seen[l] {
				seen[l] = true
				out = append(out, l)
			}
		}
	}
	return out
}

// SanitizedForExport returns a copy safe to share: cookie configuration is removed.
func SanitizedForExport(s Settings) Settings {
	out := s
	out.Access = AccessSettings{Mode: "none"}
	return out
}

// RateAt returns the effective kbps cap at a local time, honoring rate windows.
func (b BandwidthSettings) RateAt(now time.Time) int {
	rate := b.MaxRateKbps
	day := int(now.Weekday())
	minute := now.Hour()*60 + now.Minute()
	for _, w := range b.RateWindows {
		if windowContains(w.Days, w.Start, w.End, day, minute) {
			if rate == 0 || w.RateKbps < rate {
				rate = w.RateKbps
			}
		}
	}
	return rate
}

// DownloadAllowed reports whether new jobs may start in the configured window.
func (b BandwidthSettings) DownloadAllowed(now time.Time) bool {
	if !b.DownloadWindow.Enabled {
		return true
	}
	day := int(now.Weekday())
	minute := now.Hour()*60 + now.Minute()
	return windowContains(b.DownloadWindow.Days, b.DownloadWindow.Start, b.DownloadWindow.End, day, minute)
}

func windowContains(days []int, start, end string, day, minute int) bool {
	s, err1 := parseClock(start)
	e, err2 := parseClock(end)
	if err1 != nil || err2 != nil {
		return false
	}
	allowedDay := map[int]bool{}
	for _, d := range days {
		allowedDay[d] = true
	}
	if s < e {
		return allowedDay[day] && minute >= s && minute < e
	}
	// Overnight window: evening belongs to today, early morning to yesterday's start.
	if minute >= s {
		return allowedDay[day]
	}
	if minute < e {
		return allowedDay[(day+6)%7]
	}
	return false
}
