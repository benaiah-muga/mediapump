package convert

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
)

func (s *Service) run(ctx context.Context, conv model.Conversion, active *activeConversion) {
	settings, err := s.store.GetSettings()
	if err != nil {
		s.fail(ctx, conv, active, "Mediapump couldn't read its settings.", err.Error())
		return
	}
	started, err := s.store.StartConversion(conv.ID)
	if err != nil {
		s.log.Error("start conversion", "conversion", conv.ID, "err", err)
		return
	}
	if !started {
		return
	}
	s.publishConversion(conv.ID)
	source, err := s.store.GetLibraryFile(conv.SourceFileID)
	if err != nil {
		s.fail(ctx, conv, active, "The source file is no longer in the library.", err.Error())
		return
	}
	if source.Missing {
		s.fail(ctx, conv, active, "The source file is missing.", source.Path)
		return
	}
	if info, err := os.Stat(source.Path); err != nil || info.IsDir() {
		s.fail(ctx, conv, active, "The source file is no longer at its library location.", source.Path)
		return
	}
	spec, ok := targetSpecs[conv.TargetFormat]
	if !ok {
		s.fail(ctx, conv, active, "The target format isn't supported.", conv.TargetFormat)
		return
	}
	ffmpeg := engine.ResolveTool(settings.Engine.FFmpegPath, "ffmpeg")
	if ffmpeg == "" {
		s.fail(ctx, conv, active, "FFmpeg wasn't found.", "Install FFmpeg or set its path in Settings → Engine.")
		return
	}
	root := config.ExpandPath(settings.Downloads.Directory)
	outDir, err := organizer.SafeJoin(root, conv.OutputDir)
	if err != nil {
		s.fail(ctx, conv, active, "The output folder is invalid.", err.Error())
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		s.fail(ctx, conv, active, "Mediapump couldn't create the output folder.", err.Error())
		return
	}
	outPath := uniqueOutputPath(outDir, source.Path, spec.Ext)
	args, err := buildFFmpegArgs(source.Path, outPath, conv, spec, source)
	if err != nil {
		s.fail(ctx, conv, active, err.Error(), "")
		return
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(cctx, ffmpeg, args...)
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.fail(ctx, conv, active, "FFmpeg couldn't start.", err.Error())
		return
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		s.fail(ctx, conv, active, "FFmpeg couldn't start.", err.Error())
		return
	}
	duration := source.Duration
	lastWrite := time.Time{}
	var lastOut float64
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "out_time_us=") {
				if v, err := strconv.ParseFloat(strings.TrimPrefix(line, "out_time_us="), 64); err == nil && v >= 0 {
					lastOut = v / 1e6
				}
			} else if strings.HasPrefix(line, "progress=") && duration > 0 {
				now := time.Now()
				if now.Sub(lastWrite) < 450*time.Millisecond && strings.TrimPrefix(line, "progress=") != "end" {
					continue
				}
				lastWrite = now
				pct := lastOut / duration * 100
				if pct > 99.5 && strings.TrimPrefix(line, "progress=") != "end" {
					pct = 99.5
				}
				if pct < 0 {
					pct = 0
				}
				if err := s.store.UpdateConversionProgress(conv.ID, pct, ""); err == nil {
					s.publishConversion(conv.ID)
				}
			}
		}
	}()
	waitErr := cmd.Wait()
	<-scanDone
	if active.getReason() != "" || ctx.Err() != nil {
		_ = os.Remove(outPath)
		return
	}
	if waitErr != nil {
		errText := strings.TrimSpace(stderr.String())
		_ = os.Remove(outPath)
		if len(errText) > 4000 {
			errText = errText[len(errText)-4000:]
		}
		s.fail(ctx, conv, active, conversionMessage(errText), errText)
		return
	}
	if _, err := os.Stat(outPath); err != nil {
		s.fail(ctx, conv, active, "FFmpeg finished without creating an output file.", err.Error())
		return
	}
	// Finalize under the service lock so cancel/complete cannot race.
	s.mu.Lock()
	defer s.mu.Unlock()
	if active.getReason() != "" {
		_ = os.Remove(outPath)
		return
	}
	libFile, ierr := s.library.IngestConverted(ctx, *source, outPath, root)
	if ierr != nil {
		_ = s.store.FailConversion(conv.ID, "The file was converted, but Mediapump couldn't add it to the library. Run Reconcile in Storage Management.")
		if updated, err := s.store.GetConversion(conv.ID); err == nil {
			s.publish("conversion.updated", updated)
		}
		return
	}
	if err := s.store.CompleteConversion(conv.ID, outPath, libFile.ID); err != nil {
		s.log.Error("complete conversion", "conversion", conv.ID, "err", err)
		return
	}
	updated, _ := s.store.GetConversion(conv.ID)
	if updated != nil {
		s.publish("conversion.updated", updated)
	}
	s.publish("library.changed", map[string]any{"fileId": libFile.ID})
	if s.notify != nil {
		s.notify.Create("conversion_complete", "Conversion ready", fmt.Sprintf("%s is now available as %s.", source.Title, strings.ToUpper(conv.TargetFormat)), "/library?file="+libFile.ID)
	}
	s.Trigger()
}

func (s *Service) fail(ctx context.Context, conv model.Conversion, active *activeConversion, message, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if active.getReason() != "" {
		return
	}
	if err := s.store.FailConversion(conv.ID, message); err != nil {
		s.log.Error("fail conversion", "conversion", conv.ID, "err", err)
		return
	}
	updated, _ := s.store.GetConversion(conv.ID)
	if updated != nil {
		s.publish("conversion.updated", updated)
	}
	if s.notify != nil {
		s.notify.Create("conversion_failed", "Conversion failed", message, "/converter")
	}
	s.Trigger()
}

func conversionMessage(stderr string) string {
	lower := strings.ToLower(stderr)
	switch {
	case strings.Contains(lower, "no space left"):
		return "There isn't enough disk space to finish the conversion."
	case strings.Contains(lower, "no such file or directory"):
		return "The source file is missing."
	case strings.Contains(lower, "unknown encoder") || strings.Contains(lower, "does not support") || strings.Contains(lower, "not currently supported in container"):
		return "This FFmpeg build/codec combination isn't supported for the selected format. Try another output format or the Remux mode."
	case strings.Contains(lower, "invalid data found") || strings.Contains(lower, "error while decoding") || strings.Contains(lower, "decoding error"):
		return "FFmpeg couldn't decode part of this file. It may be damaged or use an unsupported codec."
	case strings.Contains(lower, "permission denied"):
		return "Mediapump doesn't have permission to write to the output folder."
	default:
		return "FFmpeg couldn't complete this conversion. Try another format, a different quality mode, or the Remux mode."
	}
}

func uniqueOutputPath(outDir, sourcePath, ext string) string {
	stem := strings.TrimSuffix(filepath.Base(sourcePath), filepath.Ext(sourcePath))
	stem = organizer.SafeSegment(stem+" (converted)", "Converted")
	base := filepath.Join(outDir, stem)
	candidate := base + "." + ext
	if _, err := os.Stat(candidate); os.IsNotExist(err) {
		return candidate
	}
	for i := 2; i < 10000; i++ {
		candidate = fmt.Sprintf("%s (%d).%s", base, i, ext)
		if _, err := os.Stat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d.%s", base, time.Now().UnixNano(), ext)
}

func buildFFmpegArgs(input, output string, conv model.Conversion, spec TargetSpec, source *model.LibraryFile) ([]string, error) {
	args := []string{"-hide_banner", "-loglevel", "error", "-y", "-progress", "pipe:1", "-nostats", "-i", input, "-map_metadata", "0"}
	if spec.Kind == "audio" {
		args = append(args, "-vn", "-map", "0:a:0")
		switch conv.TargetFormat {
		case "mp3":
			args = append(args, "-c:a", "libmp3lame", "-b:a", fmt.Sprintf("%dk", conv.BitrateKbps))
		case "m4a":
			args = append(args, "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", conv.BitrateKbps))
		case "opus":
			args = append(args, "-c:a", "libopus", "-b:a", fmt.Sprintf("%dk", conv.BitrateKbps))
		case "wav":
			args = append(args, "-c:a", "pcm_s16le")
		case "flac":
			args = append(args, "-c:a", "flac")
		default:
			return nil, fmt.Errorf("unsupported audio format %s", conv.TargetFormat)
		}
		return append(args, output), nil
	}
	args = append(args, "-map", "0:v:0?", "-map", "0:a:0?")
	if conv.Mode == "copy" {
		args = append(args, "-c", "copy")
	} else {
		effectiveHeight := conv.MaxHeight
		if effectiveHeight > 0 && source.Height > 0 && effectiveHeight >= source.Height {
			effectiveHeight = 0
		}
		if effectiveHeight > 0 {
			args = append(args, "-vf", fmt.Sprintf("scale=-2:%d", effectiveHeight))
		}
		crf := 22
		switch conv.Mode {
		case "high":
			crf = 18
		case "small":
			crf = 28
		}
		switch conv.TargetFormat {
		case "webm":
			if conv.Mode == "high" {
				crf = 28
			} else if conv.Mode == "small" {
				crf = 38
			} else {
				crf = 32
			}
			args = append(args, "-c:v", "libvpx-vp9", "-crf", strconv.Itoa(crf), "-b:v", "0",
				"-c:a", "libopus", "-b:a", fmt.Sprintf("%dk", conv.BitrateKbps))
		default:
			args = append(args, "-c:v", "libx264", "-preset", "medium", "-crf", strconv.Itoa(crf),
				"-pix_fmt", "yuv420p", "-c:a", "aac", "-b:a", fmt.Sprintf("%dk", conv.BitrateKbps))
		}
	}
	if conv.TargetFormat == "mp4" {
		args = append(args, "-movflags", "+faststart")
	}
	return append(args, output), nil
}
