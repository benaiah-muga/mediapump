// Package engine contains Mediapump's in-process extraction, selection,
// downloading, and media post-processing. No external downloader executable is
// required: platform extractors and the HTTP downloader live in this daemon.
package engine

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
)

// ToolPaths are optional FFmpeg overrides from Settings -> Engine. Extraction
// itself needs no configurable executable.
type ToolPaths struct {
	FFmpeg  string
	FFprobe string
}

type AnalyzeOptions struct {
	Flat          bool
	PlaylistLimit int
	Cookies       []*http.Cookie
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
	JobID          string
	URL            string
	OutputDir      string
	OutputTemplate string
	Request        model.JobRequest
	Cookies        []*http.Cookie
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

// Provider is the extraction-engine seam. Native is the production provider.
type Provider interface {
	Name() string
	Analyze(ctx context.Context, rawURL string, opts AnalyzeOptions) (*model.MediaInfo, error)
	Download(ctx context.Context, spec DownloadSpec, onProgress func(Progress)) (DownloadResult, error)
	Diagnostics(ctx context.Context, paths ToolPaths) Diagnostics
}

// ProviderError contains a bounded description of a failed extraction or
// download step for the access classifier.
type ProviderError struct {
	Tool   string
	Output string
	Err    error
}

func (e *ProviderError) Error() string {
	if e.Output != "" {
		return e.Output
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return "media operation failed"
}

func (e *ProviderError) Unwrap() error { return e.Err }

var ErrNotConfigured = errors.New("required media tool not found")

// ResolveTool resolves a configured executable or searches PATH.
func ResolveTool(configured, name string) string {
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
	return p
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// ResolvePaths fills in concrete FFmpeg and FFprobe executable paths.
func ResolvePaths(paths ToolPaths) ToolPaths {
	out := ToolPaths{FFmpeg: ResolveTool(paths.FFmpeg, "ffmpeg")}
	if strings.TrimSpace(paths.FFprobe) != "" {
		out.FFprobe = ResolveTool(paths.FFprobe, "ffprobe")
	} else if out.FFmpeg != "" {
		sibling := filepath.Join(filepath.Dir(out.FFmpeg), "ffprobe"+exeSuffix())
		if isExecutable(sibling) {
			out.FFprobe = sibling
		} else {
			out.FFprobe = ResolveTool("", "ffprobe")
		}
	} else {
		out.FFprobe = ResolveTool("", "ffprobe")
	}
	return out
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// commandContext helper used by FFmpeg and diagnostics.
func commandContext(ctx context.Context, bin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = sanitizedEnv()
	return cmd
}

func sanitizedEnv() []string {
	env := os.Environ()
	out := make([]string, 0, len(env)+1)
	for _, e := range env {
		if strings.HasPrefix(e, "NO_COLOR=") {
			continue
		}
		out = append(out, e)
	}
	return append(out, "NO_COLOR=1")
}

func tailString(b []byte, max int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > max {
		return s[len(s)-max:]
	}
	return s
}

// nowUTC is kept small so diagnostics tests can reason about timestamps.
func nowUTC() string { return time.Now().UTC().Format(time.RFC3339) }
