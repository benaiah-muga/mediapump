// Package engine isolates extraction engines behind a provider interface. The
// initial production provider is yt-dlp, invoked without a shell.
package engine

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/benaiah/mediapump/internal/model"
)

// ToolPaths are optional overrides from Settings → Engine.
type ToolPaths struct {
	YtDlp   string
	FFmpeg  string
	FFprobe string
}

type AnalyzeOptions struct {
	Flat          bool
	PlaylistLimit int
	Cookies       []string
	Paths         ToolPaths
}

type Progress struct {
	Percent         float64 `json:"percent"`
	DownloadedBytes int64   `json:"downloadedBytes"`
	TotalBytes      int64   `json:"totalBytes"`
	Speed           float64 `json:"speed"` // bytes per second
	ETA             int     `json:"eta"`   // seconds
	Stage           string  `json:"stage"`
}

type DownloadSpec struct {
	URL            string
	OutputDir      string
	OutputTemplate string
	SelectorArgs   []string
	Cookies        []string
	Paths          ToolPaths
	LimitRateKbps  int
	OnProgress     func(Progress)
}

type DownloadResult struct {
	FilePath        string
	ThumbnailPath   string
	SubtitlePaths   []string
	InfoJSONPath    string
	DescriptionPath string
	ProviderOutput  string
}

type ToolInfo struct {
	Name      string `json:"name"`
	Path      string `json:"path"`
	Version   string `json:"version"`
	Available bool   `json:"available"`
	Message   string `json:"message,omitempty"`
	Error     string `json:"error,omitempty"`
}

type Diagnostics struct {
	Engine    ToolInfo `json:"engine"`
	FFmpeg    ToolInfo `json:"ffmpeg"`
	FFprobe   ToolInfo `json:"ffprobe"`
	CheckedAt string   `json:"checkedAt"`
	Healthy   bool     `json:"healthy"`
}

type UpdateResult struct {
	Updated       bool   `json:"updated"`
	Before        string `json:"before"`
	After         string `json:"after"`
	Message       string `json:"message"`
	Output        string `json:"output,omitempty"`
	VersionBefore string `json:"versionBefore,omitempty"`
	VersionAfter  string `json:"versionAfter,omitempty"`
}

// Provider is the extraction-engine seam. Future engines can implement it
// without touching the queue, library, or API layers.
type Provider interface {
	Name() string
	Analyze(ctx context.Context, rawURL string, opts AnalyzeOptions) (*model.MediaInfo, error)
	Download(ctx context.Context, spec DownloadSpec, onProgress func(Progress)) (DownloadResult, error)
	Diagnostics(ctx context.Context, paths ToolPaths) Diagnostics
	Update(ctx context.Context, paths ToolPaths) UpdateResult
}

// YtDlp is the yt-dlp provider.
type YtDlp struct{}

func NewYtDlp() *YtDlp { return &YtDlp{} }

func (y *YtDlp) Name() string { return "yt-dlp" }

var ErrNotConfigured = errors.New("engine executable not found")

// ResolveTool locates an executable. For yt-dlp it prefers a user-level pip
// install over a snap build, because snaps often cannot read Mediapump's private
// data directory (cookie files) or temporary fixtures.
func ResolveTool(configured, name string, preferUserInstall bool) string {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		if p, err := exec.LookPath(configured); err == nil {
			return p
		}
		if isExecutable(configured) {
			return configured
		}
		return configured
	}
	p, _ := exec.LookPath(name)
	if preferUserInstall && runtime.GOOS != "windows" {
		if strings.HasPrefix(p, "/snap/") {
			if home, err := os.UserHomeDir(); err == nil {
				candidate := filepath.Join(home, ".local", "bin", name)
				if isExecutable(candidate) {
					return candidate
				}
			}
		}
	}
	return p
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ResolvePaths fills in concrete executable paths for a tool chain.
func ResolvePaths(paths ToolPaths) ToolPaths {
	out := ToolPaths{
		YtDlp:  ResolveTool(paths.YtDlp, "yt-dlp", true),
		FFmpeg: ResolveTool(paths.FFmpeg, "ffmpeg", false),
	}
	if strings.TrimSpace(paths.FFprobe) != "" {
		out.FFprobe = ResolveTool(paths.FFprobe, "ffprobe", false)
	} else if out.FFmpeg != "" {
		sibling := filepath.Join(filepath.Dir(out.FFmpeg), "ffprobe"+exeSuffix())
		if isExecutable(sibling) {
			out.FFprobe = sibling
		} else {
			out.FFprobe = ResolveTool("", "ffprobe", false)
		}
	} else {
		out.FFprobe = ResolveTool("", "ffprobe", false)
	}
	return out
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// CommandContext helper used by analyses and diagnostics.
func commandContext(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = sanitizedEnv()
	return cmd
}

func sanitizedEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(e, "PYTHONPATH=") || strings.HasPrefix(e, "YTDLP_") {
			continue
		}
		out = append(out, e)
	}
	out = append(out, "PYTHONUNBUFFERED=1", "NO_COLOR=1")
	return out
}

func tailString(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > max {
		return s[len(s)-max:]
	}
	return s
}
