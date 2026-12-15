package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
	"github.com/benaiah-muga/mediapump/internal/version"
)

type subtitleTrack struct {
	Language string
	Auto     bool
	Format   string
	URL      string
	Headers  map[string]string
}

type analyzed struct {
	Info      *model.MediaInfo
	Subtitles []subtitleTrack
	client    *http.Client
}

// Native is Mediapump's in-process extraction and download provider.
type Native struct{}

func NewNative() *Native { return &Native{} }

func (n *Native) Name() string { return "native" }

// Analyze returns the public preview. Signed media URLs remain engine-internal.
func (n *Native) Analyze(ctx context.Context, rawURL string, opts AnalyzeOptions) (*model.MediaInfo, error) {
	analysisCtx, cancel := context.WithTimeout(ctx, analysisTimeout)
	defer cancel()
	result, err := n.resolve(analysisCtx, rawURL, opts)
	if err != nil {
		return nil, err
	}
	if result == nil || result.Info == nil {
		return nil, errors.New("the engine didn't find media at that link")
	}
	return result.Info, nil
}

var analysisTimeout = 120 * time.Second

// Download resolves fresh media URLs, downloads the selected streams, and runs
// FFmpeg post-processing in the daemon.
func (n *Native) Download(ctx context.Context, spec DownloadSpec, onProgress func(Progress)) (DownloadResult, error) {
	if strings.TrimSpace(spec.OutputDir) == "" {
		return DownloadResult{}, errors.New("download folder is empty")
	}
	resolveCtx, cancelResolve := context.WithTimeout(ctx, analysisTimeout)
	result, err := n.resolve(resolveCtx, spec.URL, AnalyzeOptions{Cookies: spec.Cookies, Paths: spec.Paths})
	cancelResolve()
	if err != nil {
		return DownloadResult{}, err
	}
	if result == nil || result.Info == nil {
		return DownloadResult{}, errors.New("the engine didn't find media at that link")
	}
	if result.Info.Type != "video" {
		return DownloadResult{}, fmt.Errorf("%s contains multiple videos. Choose a video from the preview instead of the collection URL.", result.Info.Platform)
	}
	return n.downloadMedia(ctx, spec, result, onProgress)
}

func (n *Native) resolve(ctx context.Context, rawURL string, opts AnalyzeOptions) (*analyzed, error) {
	if strings.TrimSpace(rawURL) == "" {
		return nil, errors.New("paste a media link to continue")
	}
	info, err := urlinfo.DetectWith(rawURL, urlinfo.Options{AllowGeneric: true})
	if err != nil {
		return nil, err
	}
	switch info.Platform {
	case urlinfo.PlatformYouTube:
		return n.analyzeYouTube(ctx, info, opts)
	case urlinfo.PlatformTikTok:
		return n.analyzeTikTok(ctx, info, opts)
	case urlinfo.PlatformInstagram:
		return n.analyzeInstagram(ctx, info, opts)
	default:
		if info.Kind != urlinfo.KindGeneric {
			return nil, fmt.Errorf("the native engine doesn't support %s links", info.Platform)
		}
		return n.analyzeGeneric(ctx, info, opts)
	}
}

func (n *Native) Diagnostics(ctx context.Context, paths ToolPaths) Diagnostics {
	resolved := ResolvePaths(paths)
	out := Diagnostics{
		CheckedAt: nowUTC(),
		Engine: ToolInfo{
			Name:      "Mediapump engine",
			Path:      "embedded",
			Version:   version.Version,
			Available: true,
			Message:   "In-process extraction for YouTube, TikTok, Instagram, and direct media links.",
		},
	}
	out.FFmpeg = probeTool(ctx, "FFmpeg", resolved.FFmpeg, "-version")
	out.FFprobe = probeTool(ctx, "FFprobe", resolved.FFprobe, "-version")
	out.Healthy = out.FFmpeg.Available && out.FFprobe.Available
	switch {
	case out.FFmpeg.Available && out.FFprobe.Available:
		out.Engine.Message = "Native engine ready. Extraction runs inside this daemon; FFmpeg and FFprobe handle processing and metadata."
	case !out.FFmpeg.Available && !out.FFprobe.Available:
		out.Engine.Message = "FFmpeg and FFprobe are missing. Merging, audio extraction, subtitles, and metadata will fail."
	case !out.FFmpeg.Available:
		out.Engine.Message = "FFmpeg is missing. Merging, audio extraction, and conversion will fail."
	default:
		out.Engine.Message = "FFprobe is missing. Media metadata and generated thumbnails will be limited."
	}
	return out
}

func probeTool(ctx context.Context, name, bin, versionArg string) ToolInfo {
	info := ToolInfo{Name: name, Path: bin}
	if bin == "" {
		info.Error = "not found"
		return info
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, versionArg)
	cmd.Env = sanitizedEnv()
	out, err := cmd.CombinedOutput()
	text := strings.TrimSpace(cleanOutput(string(out)))
	if err != nil {
		info.Error = strings.TrimSpace(text + " " + err.Error())
		return info
	}
	if text == "" {
		info.Error = "the tool returned no version information"
		return info
	}
	info.Available = true
	info.Version = strings.Split(text, "\n")[0]
	return info
}

func cleanOutput(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\x1b' {
			return -1
		}
		if r < 0x20 && r != '\n' && r != '\t' && r != '\r' {
			return ' '
		}
		return r
	}, s)
}
