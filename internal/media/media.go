// Package media contains FFprobe/FFmpeg helpers shared by ingest, conversion,
// and reconciliation.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"

	"github.com/benaiah-muga/mediapump/internal/engine"
)

type SubtitleStream struct {
	Index    int    `json:"index"`
	Codec    string `json:"codec"`
	Language string `json:"language"`
	Title    string `json:"title"`
}

type ProbeResult struct {
	Duration    float64          `json:"duration"`
	Width       int              `json:"width"`
	Height      int              `json:"height"`
	FPS         float64          `json:"fps"`
	VideoCodec  string           `json:"videoCodec"`
	AudioCodec  string           `json:"audioCodec"`
	Container   string           `json:"container"`
	FormatLabel string           `json:"formatLabel"`
	Size        int64            `json:"size"`
	Subtitles   []SubtitleStream `json:"subtitles"`
	HasVideo    bool             `json:"hasVideo"`
	HasAudio    bool             `json:"hasAudio"`
}

type ffprobeJSON struct {
	Streams []struct {
		Index        int    `json:"index"`
		CodecName    string `json:"codec_name"`
		CodecType    string `json:"codec_type"`
		Width        int    `json:"width"`
		Height       int    `json:"height"`
		AvgFrameRate string `json:"avg_frame_rate"`
		Duration     string `json:"duration"`
		Tags         struct {
			Language string `json:"language"`
			Title    string `json:"title"`
		} `json:"tags"`
	} `json:"streams"`
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
		Size       string `json:"size"`
		BitRate    string `json:"bit_rate"`
	} `json:"format"`
}

// Probe extracts technical metadata. A missing/absent FFprobe is reported as an error.
func Probe(ctx context.Context, ffprobePath, filePath string) (ProbeResult, error) {
	bin := engine.ResolveTool(ffprobePath, "ffprobe")
	if bin == "" {
		return ProbeResult{}, errors.New("ffprobe was not found")
	}
	cctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-v", "quiet", "-print_format", "json", "-show_format", "-show_streams", filePath)
	out, err := cmd.Output()
	if err != nil {
		return ProbeResult{}, fmt.Errorf("ffprobe failed: %w", err)
	}
	var raw ffprobeJSON
	if err := json.Unmarshal(out, &raw); err != nil {
		return ProbeResult{}, err
	}
	res := ProbeResult{
		Duration:  parseFloat(raw.Format.Duration),
		Size:      int64(parseFloat(raw.Format.Size)),
		Subtitles: []SubtitleStream{},
	}
	container := raw.Format.FormatName
	if i := strings.Index(container, ","); i >= 0 {
		container = container[:i]
	}
	res.Container = strings.TrimSpace(container)
	var vcodec, acodec string
	for _, st := range raw.Streams {
		switch st.CodecType {
		case "video":
			if res.HasVideo {
				continue
			}
			// Skip attached cover art when it's the only "video" stream.
			if strings.EqualFold(st.CodecName, "mjpeg") || strings.EqualFold(st.CodecName, "png") {
				continue
			}
			res.HasVideo = true
			res.Width, res.Height = st.Width, st.Height
			vcodec = st.CodecName
			res.FPS = parseRatio(st.AvgFrameRate)
			if res.Duration == 0 {
				res.Duration = parseFloat(st.Duration)
			}
		case "audio":
			if acodec == "" {
				res.HasAudio = true
				acodec = st.CodecName
			}
		case "subtitle":
			res.Subtitles = append(res.Subtitles, SubtitleStream{
				Index: st.Index, Codec: st.CodecName, Language: st.Tags.Language, Title: st.Tags.Title,
			})
		}
	}
	res.VideoCodec, res.AudioCodec = vcodec, acodec
	if res.Container == "" {
		res.Container = strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(filePath)), ".")
	labelContainer := res.Container
	if ext != "" {
		// ffprobe reports MP4-family files under the combined "mov,mp4,..." name.
		// The real file extension is what users recognize and what the library
		// stores as the container, so keep labels consistent with it.
		labelContainer = ext
	}
	if res.FormatLabel == "" {
		res.FormatLabel = formatLabel(vcodec, acodec, labelContainer)
	}
	if res.Size == 0 {
		if info, err := os.Stat(filePath); err == nil {
			res.Size = info.Size()
		}
	}
	return res, nil
}

func formatLabel(vcodec, acodec, container string) string {
	labels := []string{}
	if vcodec != "" {
		labels = append(labels, codecLabel(vcodec))
	}
	if acodec != "" {
		labels = append(labels, codecLabel(acodec))
	}
	if c := strings.ToUpper(container); c != "" {
		labels = append(labels, c)
	}
	return strings.Join(labels, " · ")
}

func codecLabel(c string) string {
	switch strings.ToLower(c) {
	case "h264":
		return "H.264"
	case "hevc", "h265":
		return "HEVC"
	case "vp9":
		return "VP9"
	case "vp8":
		return "VP8"
	case "av1":
		return "AV1"
	case "aac":
		return "AAC"
	case "mp3":
		return "MP3"
	case "opus":
		return "Opus"
	case "vorbis":
		return "Vorbis"
	case "flac":
		return "FLAC"
	case "pcm_s16le":
		return "PCM"
	default:
		return strings.ToUpper(c)
	}
}

func parseRatio(v string) float64 {
	if v == "" || v == "0/0" {
		return 0
	}
	parts := strings.Split(v, "/")
	if len(parts) == 2 {
		n, err1 := strconv.ParseFloat(parts[0], 64)
		d, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && d != 0 {
			return n / d
		}
	}
	return parseFloat(v)
}

func parseFloat(v string) float64 {
	f, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
	return f
}

// Fingerprint computes a fast content identity from size plus the first and
// last 1 MiB. It catches duplicate files without hashing multi-gigabyte videos.
func Fingerprint(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	h := sha256.New()
	fmt.Fprintf(h, "size:%d\n", info.Size())
	const chunk = 1024 * 1024
	if info.Size() <= 2*chunk {
		if _, err := io.Copy(h, f); err != nil {
			return "", err
		}
	} else {
		buf := make([]byte, chunk)
		if _, err := io.ReadFull(f, buf); err != nil {
			return "", err
		}
		h.Write(buf)
		if _, err := f.Seek(-chunk, io.SeekEnd); err != nil {
			return "", err
		}
		if _, err := io.ReadFull(f, buf); err != nil {
			return "", err
		}
		h.Write(buf)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// GenerateVideoThumbnail uses FFmpeg to capture a frame as a 640px-ish JPEG.
func GenerateVideoThumbnail(ctx context.Context, ffmpegPath, input, output string, duration float64) error {
	bin := engine.ResolveTool(ffmpegPath, "ffmpeg")
	if bin == "" {
		return errors.New("ffmpeg was not found")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	seek := 5.0
	if duration > 0 {
		seek = duration * 0.1
		if seek < 1 {
			seek = 1
		}
		if seek > 30 {
			seek = 30
		}
		if duration <= 2 {
			seek = 0
		}
	}
	tmp := output + ".tmp.jpg"
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-hide_banner", "-loglevel", "error", "-y",
		"-ss", fmt.Sprintf("%.2f", seek), "-i", input, "-frames:v", "1",
		"-vf", "scale='min(720,iw)':-2", "-q:v", "4", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("thumbnail: %s", msg)
		}
		return fmt.Errorf("thumbnail: %w", err)
	}
	return os.Rename(tmp, output)
}

var imageExtensions = map[string]bool{
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".avif": true, ".gif": true,
	".bmp": true, ".tiff": true, ".tif": true, ".heic": true, ".heif": true, ".ico": true, ".svg": true,
}

// IsImagePath reports whether a path has a supported still-image extension.
func IsImagePath(path string) bool {
	return imageExtensions[strings.ToLower(filepath.Ext(path))]
}

// ProbeImage extracts still-image dimensions. It uses Go's native decoders
// first and falls back to FFprobe for formats such as AVIF or HEIC.
func ProbeImage(ctx context.Context, ffprobePath, filePath string) (ProbeResult, error) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(filePath), "."))
	res := ProbeResult{Container: ext, FormatLabel: strings.ToUpper(ext)}
	if info, err := os.Stat(filePath); err == nil {
		res.Size = info.Size()
	}
	if f, err := os.Open(filePath); err == nil {
		cfg, _, decodeErr := image.DecodeConfig(f)
		_ = f.Close()
		if decodeErr == nil && cfg.Width > 0 && cfg.Height > 0 {
			res.Width, res.Height = cfg.Width, cfg.Height
			return res, nil
		}
	}
	bin := engine.ResolveTool(ffprobePath, "ffprobe")
	if bin == "" {
		return res, errors.New("image dimensions could not be read and ffprobe was not found")
	}
	cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height", "-of", "csv=p=0", filePath)
	out, err := cmd.Output()
	if err != nil {
		return res, fmt.Errorf("probe image: %w", err)
	}
	parts := strings.Split(strings.TrimSpace(string(out)), ",")
	if len(parts) >= 2 {
		res.Width, _ = strconv.Atoi(strings.TrimSpace(parts[0]))
		res.Height, _ = strconv.Atoi(strings.TrimSpace(parts[1]))
	}
	if res.Width <= 0 || res.Height <= 0 {
		return res, errors.New("image dimensions were not available")
	}
	return res, nil
}

// GenerateImageThumbnail renders a still image to a cached JPEG preview.
func GenerateImageThumbnail(ctx context.Context, ffmpegPath, input, output string) error {
	bin := engine.ResolveTool(ffmpegPath, "ffmpeg")
	if bin == "" {
		return errors.New("ffmpeg was not found")
	}
	if err := os.MkdirAll(filepath.Dir(output), 0o755); err != nil {
		return err
	}
	tmp := output + ".tmp.jpg"
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, bin, "-hide_banner", "-loglevel", "error", "-y",
		"-i", input, "-frames:v", "1", "-vf", "scale='min(720,iw)':-2", "-q:v", "4", tmp)
	if out, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		msg := strings.TrimSpace(string(out))
		if msg != "" {
			return fmt.Errorf("image thumbnail: %s", msg)
		}
		return fmt.Errorf("image thumbnail: %w", err)
	}
	return os.Rename(tmp, output)
}
