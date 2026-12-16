package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/process"
)

type postProcessorInput struct {
	PrimaryPath string
	AudioPath   string
	OutputPath  string
	OutputExt   string
	Request     model.JobRequest
	Info        *model.MediaInfo
	Chosen      chosenMedia
	Subtitles   []processedSubtitle
	EmbedSubs   bool
	ThumbPath   string
	EmbedThumb  bool
	ThumbMode   string
	ThumbExt    string
}

func runPostProcessor(ctx context.Context, ffmpegPath string, input postProcessorInput) error {
	args, err := buildFFmpegArgs(input)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	cmd.Env = sanitizedEnv()
	cmd.Stdout = io.Discard
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	process.Configure(cmd)
	cmd.Cancel = func() error {
		return process.Terminate(cmd, false)
	}
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return &ProviderError{Tool: "engine", Output: "FFmpeg could not start: " + err.Error(), Err: err}
	}
	if err := process.Attach(cmd); err != nil {
		_ = process.Terminate(cmd, true)
		_ = cmd.Wait()
		process.Release(cmd)
		return &ProviderError{Tool: "engine", Output: "FFmpeg could not be attached to a process job: " + err.Error(), Err: err}
	}
	err = cmd.Wait()
	process.Release(cmd)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = err.Error()
		}
		if len(detail) > 4000 {
			detail = detail[len(detail)-4000:]
		}
		return &ProviderError{Tool: "engine", Output: "FFmpeg post-processing failed: " + detail, Err: err}
	}
	if info, err := os.Stat(input.OutputPath); err != nil || info.Size() == 0 {
		if err == nil {
			err = errors.New("output file is empty")
		}
		return fmt.Errorf("FFmpeg finished without a usable output: %w", err)
	}
	return nil
}

func buildFFmpegArgs(input postProcessorInput) ([]string, error) {
	req := input.Request
	chosen := input.Chosen
	outputExt := strings.ToLower(strings.TrimPrefix(input.OutputExt, "."))
	if outputExt == "" {
		return nil, errors.New("output format is empty")
	}
	args := []string{"-hide_banner", "-nostdin", "-y", "-loglevel", "error"}
	audioIndex := -1
	inputCount := 1
	if input.PrimaryPath == "" {
		return nil, errors.New("primary media input is missing")
	}
	args = append(args, "-i", input.PrimaryPath)
	if !chosen.AudioOnly && input.AudioPath != "" {
		audioIndex = inputCount
		inputCount++
		args = append(args, "-i", input.AudioPath)
	}
	subtitleStart := inputCount
	embedSubtitles := input.EmbedSubs && subtitleEmbedCodec(outputExt) != "" && len(input.Subtitles) > 0
	if embedSubtitles {
		for _, subtitle := range input.Subtitles {
			if subtitle.Path == "" {
				return nil, errors.New("embedded subtitle input is missing")
			}
			args = append(args, "-i", subtitle.Path)
			inputCount++
		}
	}
	thumbIndex := -1
	useThumbnailInput := input.EmbedThumb && (input.ThumbMode == "audio-cover" || input.ThumbMode == "mp4-cover") && input.ThumbPath != ""
	if useThumbnailInput {
		thumbIndex = inputCount
		inputCount++
		args = append(args, "-i", input.ThumbPath)
	}

	if chosen.AudioOnly {
		args = append(args, "-map", "0:a:0")
	} else {
		args = append(args, "-map", "0:v:0")
		if !chosen.VideoOnly {
			if audioIndex >= 0 {
				args = append(args, "-map", fmt.Sprintf("%d:a:0", audioIndex))
			} else if chosen.Video != nil && chosen.Video.HasAudio {
				args = append(args, "-map", "0:a:0")
			}
		}
	}

	if embedSubtitles {
		for i := range input.Subtitles {
			args = append(args, "-map", fmt.Sprintf("%d:s:0", subtitleStart+i))
		}
	}
	if useThumbnailInput {
		args = append(args, "-map", fmt.Sprintf("%d:v:0", thumbIndex))
	}

	// Video and audio codecs. Cover art is the only video stream in audio-only
	// outputs; in video outputs it is the second video stream.
	if chosen.AudioOnly {
		if input.EmbedThumb && input.ThumbMode == "audio-cover" && thumbIndex >= 0 {
			args = append(args, "-c:v:0", "mjpeg", "-disposition:v:0", "attached_pic")
		} else if input.EmbedThumb && input.ThumbMode != "mkv-attach" {
			args = append(args, "-vn")
		} else {
			args = append(args, "-vn")
		}
	} else {
		args = append(args, "-c:v:0", "copy")
		if input.EmbedThumb && input.ThumbMode == "mp4-cover" && thumbIndex >= 0 {
			args = append(args, "-c:v:1", "mjpeg", "-disposition:v:1", "attached_pic")
		}
		if chosen.VideoOnly {
			args = append(args, "-an")
		}
	}

	audioMapped := chosen.AudioOnly || (!chosen.VideoOnly && (audioIndex >= 0 || (chosen.Video != nil && chosen.Video.HasAudio)))
	if audioMapped {
		if chosen.AudioOnly {
			targetFormat := strings.ToLower(strings.TrimSpace(req.AudioFormat))
			if targetFormat == "" {
				targetFormat = "mp3"
			}
			if targetFormat == "original" {
				args = append(args, "-c:a:0", "copy")
			} else {
				codec, lossless, ok := audioTargetCodec(targetFormat)
				if !ok {
					return nil, fmt.Errorf("audio target format %q isn't supported", targetFormat)
				}
				args = append(args, "-c:a:0", codec)
				if !lossless {
					bitrate := req.AudioBitrate
					if bitrate <= 0 {
						bitrate = 192
					}
					args = append(args, "-b:a", fmt.Sprintf("%dk", bitrate))
				}
			}
		} else {
			args = append(args, "-c:a:0", "copy")
		}
	}

	if embedSubtitles {
		args = append(args, "-c:s", subtitleEmbedCodec(outputExt))
		for i, subtitle := range input.Subtitles {
			language := sanitizeSubtitleLanguage(subtitle.Language)
			if language != "" {
				args = append(args, fmt.Sprintf("-metadata:s:s:%d", i), "language="+language)
			}
			title := subtitle.Language
			if subtitle.Auto {
				title = subtitle.Language + " (auto)"
			}
			if title != "" {
				args = append(args, fmt.Sprintf("-metadata:s:s:%d", i), "title="+title)
			}
		}
	}

	if input.EmbedThumb && input.ThumbMode == "mkv-attach" && input.ThumbPath != "" {
		args = append(args, "-attach", input.ThumbPath)
		imageType := "image/jpeg"
		switch strings.ToLower(input.ThumbExt) {
		case "png":
			imageType = "image/png"
		case "webp":
			imageType = "image/webp"
		}
		args = append(args, "-metadata:s:t:0", "mimetype="+imageType)
		args = append(args, "-metadata:s:t:0", "filename=cover."+firstNonEmpty(strings.ToLower(input.ThumbExt), "jpg"))
	}

	if req.EmbedMetadata {
		title := firstNonEmpty(req.Title, input.Info.Title)
		artist := firstNonEmpty(req.Uploader, input.Info.Uploader)
		if title != "" {
			args = append(args, "-metadata", "title="+title)
		}
		if artist != "" {
			args = append(args, "-metadata", "artist="+artist)
		}
		if input.Info.UploadDate != "" {
			args = append(args, "-metadata", "date="+input.Info.UploadDate)
		}
		if description := strings.TrimSpace(input.Info.Description); description != "" {
			runes := []rune(description)
			if len(runes) > 1500 {
				description = string(runes[:1500])
			}
			args = append(args, "-metadata", "comment="+description)
		}
	}

	if outputExt == "mp4" || outputExt == "m4v" {
		args = append(args, "-movflags", "+faststart")
	}
	return append(args, input.OutputPath), nil
}

func audioTargetCodec(format string) (codec string, lossless bool, ok bool) {
	switch format {
	case "mp3":
		return "libmp3lame", false, true
	case "m4a":
		return "aac", false, true
	case "opus":
		return "libopus", false, true
	case "wav":
		return "pcm_s16le", true, true
	case "flac":
		return "flac", true, true
	default:
		return "", false, false
	}
}
