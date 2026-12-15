package engine

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

func (y *YtDlp) Diagnostics(ctx context.Context, paths ToolPaths) Diagnostics {
	resolved := ResolvePaths(paths)
	now := contextNow(ctx)
	out := Diagnostics{CheckedAt: now}
	out.Engine = probeTool(ctx, "yt-dlp", resolved.YtDlp, []string{"--version"})
	out.FFmpeg = probeTool(ctx, "FFmpeg", resolved.FFmpeg, []string{"-version"})
	out.FFprobe = probeTool(ctx, "FFprobe", resolved.FFprobe, []string{"-version"})
	out.Healthy = out.Engine.Available && out.FFmpeg.Available
	if out.Engine.Available && !out.FFmpeg.Available {
		out.Engine.Message = "yt-dlp is ready, but FFmpeg is missing. Merging, audio extraction, and conversion will fail."
	} else if out.Engine.Available && out.FFmpeg.Available {
		out.Engine.Message = "Extraction engine is ready."
	} else if !out.Engine.Available {
		out.Engine.Message = "Install yt-dlp and set its path in Settings → Engine, then run diagnostics again."
	}
	return out
}

func probeTool(ctx context.Context, name, bin string, versionArgs []string) ToolInfo {
	info := ToolInfo{Name: name, Path: bin}
	if bin == "" {
		info.Error = "not found"
		return info
	}
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(tctx, bin, versionArgs...)
	cmd.Env = sanitizedEnv()
	out, err := cmd.CombinedOutput()
	text := cleanOutput(string(out))
	if err != nil {
		info.Error = strings.TrimSpace(text + " " + err.Error())
		return info
	}
	first := ""
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			first = strings.TrimSpace(line)
			break
		}
	}
	if first == "" {
		info.Error = "the tool returned no version information"
		return info
	}
	info.Available = true
	info.Version = first
	return info
}

func (y *YtDlp) Update(ctx context.Context, paths ToolPaths) UpdateResult {
	resolved := ResolvePaths(paths)
	res := UpdateResult{}
	if resolved.YtDlp == "" {
		res.Message = "yt-dlp wasn't found. Install it and set its path in Settings → Engine."
		return res
	}
	beforeInfo := probeTool(ctx, "yt-dlp", resolved.YtDlp, []string{"--version"})
	res.Before = beforeInfo.Version
	res.VersionBefore = beforeInfo.Version
	if !beforeInfo.Available {
		res.Message = "yt-dlp couldn't be started. Check its path in Settings → Engine."
		return res
	}
	uctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	cmd := exec.CommandContext(uctx, resolved.YtDlp, "-U")
	cmd.Env = sanitizedEnv()
	out, err := cmd.CombinedOutput()
	res.Output = truncateRunes(cleanOutput(string(out)), 2000)
	afterInfo := probeTool(ctx, "yt-dlp", resolved.YtDlp, []string{"--version"})
	res.After = afterInfo.Version
	res.VersionAfter = afterInfo.Version
	lower := strings.ToLower(outStr(out))
	if err == nil && afterInfo.Version != "" && afterInfo.Version != beforeInfo.Version {
		res.Updated = true
		res.Message = "yt-dlp updated from " + beforeInfo.Version + " to " + afterInfo.Version + "."
		return res
	}
	if err == nil {
		if strings.Contains(lower, "up to date") || strings.Contains(lower, "already up") {
			res.Message = "yt-dlp is already up to date (" + beforeInfo.Version + ")."
		} else {
			res.Message = "The update check finished. yt-dlp is still at " + beforeInfo.Version + "."
		}
		return res
	}
	if strings.Contains(lower, "pip") || strings.Contains(lower, "pypi") || strings.Contains(lower, "wheel") {
		res.Message = "This yt-dlp installation is managed by pip, so it can't update itself. Run `python3 -m pip install -U yt-dlp`, then check diagnostics again."
		return res
	}
	if strings.Contains(lower, "snap") || strings.Contains(lower, "package manager") {
		res.Message = "This yt-dlp build is managed by your package manager and can't update itself. Update it with that tool, or install a standalone build."
		return res
	}
	if uctx.Err() != nil {
		res.Message = "The update check timed out. Check your connection and try again."
		return res
	}
	res.Message = "yt-dlp couldn't update itself from here. If you installed it with a package manager, update it there; otherwise download the latest release."
	return res
}

func outStr(b []byte) string { return string(b) }

func contextNow(ctx context.Context) string {
	if ctx != nil {
		if deadline, ok := ctx.Deadline(); ok && time.Now().After(deadline) {
			return time.Now().UTC().Format(time.RFC3339)
		}
	}
	return time.Now().UTC().Format(time.RFC3339)
}
