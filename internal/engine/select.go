package engine

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/model"
)

// chosenMedia is the engine's internal plan. DirectURL values point at signed
// source streams and are never serialised to the browser.
type chosenMedia struct {
	Video        *model.Format
	Audio        *model.Format
	AudioOnly    bool
	VideoOnly    bool
	ExtractAudio bool
	Merge        bool
}

func chooseMedia(req model.JobRequest, info *model.MediaInfo) (chosenMedia, error) {
	if info == nil || len(info.Formats) == 0 {
		return chosenMedia{}, errors.New("no downloadable formats were found for this link")
	}
	formats := make([]*model.Format, 0, len(info.Formats))
	for i := range info.Formats {
		formats = append(formats, &info.Formats[i])
	}
	if req.AudioOnly {
		return chooseAudioOnly(req, formats)
	}

	explicit := findFormat(formats, req.FormatID)
	if req.VideoOnly {
		if explicit != nil && explicit.HasVideo {
			return chosenMedia{Video: explicit, VideoOnly: true}, nil
		}
		video := chooseVideo(req, formats)
		if video == nil {
			return chosenMedia{}, errors.New("no video stream matched the selected quality and codec")
		}
		return chosenMedia{Video: video, VideoOnly: true}, nil
	}

	if explicit != nil {
		switch {
		case explicit.HasVideo && explicit.HasAudio:
			return chosenMedia{Video: explicit}, nil
		case explicit.HasVideo:
			audio := chooseAudio(req, formats)
			if audio == nil {
				if muxed := chooseMuxed(req, formats); muxed != nil {
					return chosenMedia{Video: muxed}, nil
				}
			}
			return chosenMedia{Video: explicit, Audio: audio, Merge: audio != nil}, nil
		case explicit.HasAudio:
			video := chooseVideo(req, formats)
			if video == nil {
				return chosenMedia{}, errors.New("the selected audio format has no matching video stream")
			}
			return chosenMedia{Video: video, Audio: explicit, Merge: true}, nil
		}
	}

	// "Original" without an explicit format asks for a naturally muxed file.
	// Adaptive merging needs a container, so it falls through to the MKV path.
	if req.Container == "original" && bestQuality(req.Quality) {
		if muxed := chooseMuxed(req, formats); muxed != nil {
			return chosenMedia{Video: muxed}, nil
		}
	}

	video := chooseVideo(req, formats)
	if video == nil {
		return chosenMedia{}, errors.New("no video stream matched the selected quality and codec")
	}
	if video.HasAudio {
		return chosenMedia{Video: video}, nil
	}
	audio := chooseAudio(req, formats)
	if audio == nil {
		if muxed := chooseMuxed(req, formats); muxed != nil {
			return chosenMedia{Video: muxed}, nil
		}
	}
	return chosenMedia{Video: video, Audio: audio, Merge: audio != nil}, nil
}

func chooseAudioOnly(req model.JobRequest, formats []*model.Format) (chosenMedia, error) {
	if explicit := findFormat(formats, req.FormatID); explicit != nil && explicit.HasAudio {
		return chosenMedia{
			Audio: explicit, AudioOnly: true, ExtractAudio: explicit.HasVideo,
		}, nil
	}
	if audio := chooseAudio(req, formats); audio != nil {
		return chosenMedia{Audio: audio, AudioOnly: true}, nil
	}
	if muxed := chooseMuxed(req, formats); muxed != nil {
		return chosenMedia{Audio: muxed, AudioOnly: true, ExtractAudio: true}, nil
	}
	return chosenMedia{}, errors.New("no audio stream matched the selected codec")
}

func findFormat(formats []*model.Format, id string) *model.Format {
	if strings.TrimSpace(id) == "" {
		return nil
	}
	for _, f := range formats {
		if f != nil && f.ID == id {
			return f
		}
	}
	return nil
}

func chooseVideo(req model.JobRequest, formats []*model.Format) *model.Format {
	capHeight := qualityHeight(req.Quality)
	candidates := filterVideo(formats, capHeight)
	aboveCap := false
	if len(candidates) == 0 && capHeight > 0 {
		candidates = videoFormatsAbove(formats, capHeight)
		aboveCap = len(candidates) > 0
	}
	if len(candidates) == 0 {
		return nil
	}
	pick := bestVideo
	if aboveCap {
		pick = closestAboveVideo
	}
	container := sourceContainerPreference(req.Container)
	codec := req.VideoCodec
	stages := []struct {
		container bool
		codec     bool
	}{
		{container != "", codec != "" && codec != "any"},
		{container != "", codec != "" && codec != "any"},
		{container != "", false},
		{false, codec != "" && codec != "any"},
		{false, false},
	}
	if container == "" && (codec == "" || codec == "any") {
		stages = stages[len(stages)-1:]
	} else if container == "" {
		stages = []struct {
			container bool
			codec     bool
		}{{false, true}, {false, false}}
	} else if codec == "" || codec == "any" {
		stages = []struct {
			container bool
			codec     bool
		}{{true, false}, {false, false}}
	}
	for _, stage := range stages {
		var filtered []*model.Format
		for _, f := range candidates {
			if stage.container && !containerMatches(f, container) {
				continue
			}
			if stage.codec && !videoCodecMatches(f.VideoCodec, codec) {
				continue
			}
			filtered = append(filtered, f)
		}
		if best := pick(filtered); best != nil {
			return best
		}
	}
	return nil
}

func videoFormatsAbove(formats []*model.Format, capHeight int) []*model.Format {
	var out []*model.Format
	for _, format := range formats {
		if format == nil || !format.HasVideo || storyboard(format) {
			continue
		}
		if effectiveHeight(format) > capHeight {
			out = append(out, format)
		}
	}
	return out
}

func closestAboveVideo(formats []*model.Format) *model.Format {
	if len(formats) == 0 {
		return nil
	}
	sort.SliceStable(formats, func(i, j int) bool {
		a, b := formats[i], formats[j]
		if ah, bh := effectiveHeight(a), effectiveHeight(b); ah != bh {
			return ah < bh
		}
		if a.FPS != b.FPS {
			return a.FPS > b.FPS
		}
		return videoBitrate(a) > videoBitrate(b)
	})
	return formats[0]
}

func chooseMuxed(req model.JobRequest, formats []*model.Format) *model.Format {
	capHeight := qualityHeight(req.Quality)
	candidates := filterVideo(formats, capHeight)
	var muxed []*model.Format
	for _, f := range candidates {
		if f.HasAudio {
			muxed = append(muxed, f)
		}
	}
	return pickVideoStage(req, muxed)
}

func chooseAudio(req model.JobRequest, formats []*model.Format) *model.Format {
	var candidates []*model.Format
	for _, f := range formats {
		if f != nil && f.HasAudio && !f.HasVideo {
			candidates = append(candidates, f)
		}
	}
	if len(candidates) == 0 {
		return nil
	}
	container := sourceContainerPreference(req.Container)
	codec := req.AudioCodec
	stages := []struct {
		container bool
		codec     bool
	}{
		{container != "", codec != "" && codec != "any"},
		{container != "", false},
		{false, codec != "" && codec != "any"},
		{false, false},
	}
	if container == "" && (codec == "" || codec == "any") {
		stages = stages[3:]
	} else if container == "" {
		stages = []struct {
			container bool
			codec     bool
		}{{false, true}, {false, false}}
	} else if codec == "" || codec == "any" {
		stages = []struct {
			container bool
			codec     bool
		}{{true, false}, {false, false}}
	}
	for _, stage := range stages {
		var filtered []*model.Format
		for _, f := range candidates {
			if stage.container && !audioContainerMatches(f, container) {
				continue
			}
			if stage.codec && !audioCodecMatches(f.AudioCodec, f.Ext, codec) {
				continue
			}
			filtered = append(filtered, f)
		}
		if best := bestAudio(filtered); best != nil {
			return best
		}
	}
	return nil
}

func pickVideoStage(req model.JobRequest, candidates []*model.Format) *model.Format {
	if len(candidates) == 0 {
		return nil
	}
	container := sourceContainerPreference(req.Container)
	codec := req.VideoCodec
	stages := []struct {
		container bool
		codec     bool
	}{
		{container != "", codec != "" && codec != "any"},
		{container != "", false},
		{false, codec != "" && codec != "any"},
		{false, false},
	}
	if container == "" && (codec == "" || codec == "any") {
		stages = stages[3:]
	} else if container == "" {
		stages = []struct {
			container bool
			codec     bool
		}{{false, true}, {false, false}}
	} else if codec == "" || codec == "any" {
		stages = []struct {
			container bool
			codec     bool
		}{{true, false}, {false, false}}
	}
	for _, stage := range stages {
		var filtered []*model.Format
		for _, f := range candidates {
			if stage.container && !containerMatches(f, container) {
				continue
			}
			if stage.codec && !videoCodecMatches(f.VideoCodec, codec) {
				continue
			}
			filtered = append(filtered, f)
		}
		if best := bestVideo(filtered); best != nil {
			return best
		}
	}
	return nil
}

func filterVideo(formats []*model.Format, capHeight int) []*model.Format {
	var candidates []*model.Format
	var taller int
	for _, f := range formats {
		if f == nil || !f.HasVideo || storyboard(f) {
			continue
		}
		if capHeight > 0 {
			if effectiveHeight(f) > capHeight {
				taller++
				continue
			}
		}
		candidates = append(candidates, f)
	}
	if len(candidates) == 0 && taller > 0 {
		return nil
	}
	return candidates
}

func bestVideo(formats []*model.Format) *model.Format {
	if len(formats) == 0 {
		return nil
	}
	sort.SliceStable(formats, func(i, j int) bool {
		a, b := formats[i], formats[j]
		if ah, bh := effectiveHeight(a), effectiveHeight(b); ah != bh {
			return ah > bh
		}
		if a.FPS != b.FPS {
			return a.FPS > b.FPS
		}
		ab, bb := videoBitrate(a), videoBitrate(b)
		if ab != bb {
			return ab > bb
		}
		if a.Filesize > 0 && b.Filesize > 0 && a.Filesize != b.Filesize {
			return a.Filesize > b.Filesize
		}
		// At equal quality, a video-only stream avoids carrying a duplicate
		// audio track when Mediapump is going to pair a dedicated audio stream.
		return !a.HasAudio && b.HasAudio
	})
	return formats[0]
}

func bestAudio(formats []*model.Format) *model.Format {
	if len(formats) == 0 {
		return nil
	}
	sort.SliceStable(formats, func(i, j int) bool {
		a, b := formats[i], formats[j]
		if a.AudioIsDefault != b.AudioIsDefault {
			return a.AudioIsDefault
		}
		ab, bb := audioBitrate(a), audioBitrate(b)
		if ab != bb {
			return ab > bb
		}
		if a.Language != b.Language {
			return a.Language < b.Language
		}
		return a.ID < b.ID
	})
	return formats[0]
}

func videoBitrate(f *model.Format) float64 {
	if f.VideoBitrate > 0 {
		return f.VideoBitrate
	}
	return f.TotalBitrate
}

func audioBitrate(f *model.Format) float64 {
	if f.AudioBitrate > 0 {
		return f.AudioBitrate
	}
	return f.TotalBitrate
}

func effectiveHeight(f *model.Format) int {
	if f == nil {
		return 0
	}
	if f.Width > 0 && f.Height > 0 {
		if f.Width < f.Height {
			return f.Width
		}
		return f.Height
	}
	if f.Height > 0 {
		return f.Height
	}
	return f.Width
}

func qualityHeight(q string) int {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" || q == "best" || q == "smart" {
		return 0
	}
	if h, err := strconv.Atoi(q); err == nil && h >= 144 && h <= 8640 {
		return h
	}
	return 0
}

func bestQuality(q string) bool {
	q = strings.ToLower(strings.TrimSpace(q))
	return q == "" || q == "best"
}

func sourceContainerPreference(container string) string {
	switch strings.ToLower(strings.TrimSpace(container)) {
	case "mp4", "webm":
		return strings.ToLower(strings.TrimSpace(container))
	default:
		return ""
	}
}

func containerMatches(f *model.Format, container string) bool {
	ext := strings.ToLower(strings.TrimPrefix(f.Ext, "."))
	cont := strings.ToLower(strings.TrimPrefix(f.Container, "."))
	switch container {
	case "mp4":
		return cont == "mp4" || ext == "mp4"
	case "webm":
		return cont == "webm" || ext == "webm"
	}
	return true
}

func audioContainerMatches(f *model.Format, container string) bool {
	ext := strings.ToLower(strings.TrimPrefix(f.Ext, "."))
	cont := strings.ToLower(strings.TrimPrefix(f.Container, "."))
	switch container {
	case "mp4":
		return cont == "mp4" || ext == "m4a" || ext == "mp4"
	case "webm":
		return cont == "webm" || ext == "webm"
	}
	return true
}

func videoCodecMatches(videoCodec, wanted string) bool {
	videoCodec = strings.ToLower(videoCodec)
	switch strings.ToLower(wanted) {
	case "", "any":
		return true
	case "h264":
		return strings.Contains(videoCodec, "avc1") || strings.Contains(videoCodec, "h264")
	case "vp9":
		return strings.Contains(videoCodec, "vp9") || strings.Contains(videoCodec, "vp09")
	case "av1":
		return strings.Contains(videoCodec, "av01") || strings.Contains(videoCodec, "av1")
	default:
		return true
	}
}

func audioCodecMatches(audioCodec, ext, wanted string) bool {
	audioCodec = strings.ToLower(audioCodec)
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	switch strings.ToLower(wanted) {
	case "", "any":
		return true
	case "m4a":
		return strings.Contains(audioCodec, "mp4a") || strings.Contains(audioCodec, "aac") || strings.Contains(audioCodec, "m4a") || ext == "m4a"
	case "opus":
		return strings.Contains(audioCodec, "opus") || ext == "opus"
	default:
		return true
	}
}

func storyboard(f *model.Format) bool {
	return strings.EqualFold(f.Ext, "mhtml") || strings.Contains(strings.ToLower(f.Note), "storyboard") || strings.HasPrefix(f.ID, "sb")
}

func mediaTargetExt(req model.JobRequest, chosen chosenMedia) (string, error) {
	if req.AudioOnly {
		format := strings.ToLower(strings.TrimSpace(req.AudioFormat))
		if format == "" {
			format = "mp3"
		}
		if format != "original" {
			safe := safeMediaExt(format)
			if safe == "" {
				return "", fmt.Errorf("unsupported audio format %q", req.AudioFormat)
			}
			return safe, nil
		}
		source := chosen.Audio
		if source == nil {
			return "", errors.New("no audio source was selected")
		}
		if source.HasVideo {
			if audioCodecMatches(source.AudioCodec, source.Ext, "opus") {
				return "webm", nil
			}
			return "m4a", nil
		}
		if ext := safeMediaExt(source.Ext); ext != "" {
			return ext, nil
		}
		return "m4a", nil
	}
	container := strings.ToLower(strings.TrimSpace(req.Container))
	switch container {
	case "mp4", "webm", "mkv":
		return container, nil
	case "", "original":
		if chosen.Audio != nil {
			return "mkv", nil
		}
		if chosen.Video == nil {
			return "", errors.New("no video source was selected")
		}
		if ext := safeMediaExt(chosen.Video.Ext); ext != "" {
			return ext, nil
		}
		if ext := safeMediaExt(chosen.Video.Container); ext != "" {
			return ext, nil
		}
		return "mp4", nil
	default:
		return "", fmt.Errorf("unsupported container %q", req.Container)
	}
}

var mediaExtRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,9}$`)

func safeMediaExt(raw string) string {
	ext := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "."))
	if !mediaExtRE.MatchString(ext) {
		return ""
	}
	return ext
}
