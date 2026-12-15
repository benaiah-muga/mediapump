// Package selector turns user intent into yt-dlp format selectors and FFmpeg
// post-processing flags. It also implements Smart Quality evaluation.
package selector

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/benaiah/mediapump/internal/model"
)

var formatIDRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// ValidFormatID rejects selector injection in a user-chosen source format ID.
func ValidFormatID(id string) bool {
	return id != "" && formatIDRE.MatchString(id)
}

// BuildResult is passed to the download engine.
type BuildResult struct {
	FormatSelector string
	PostArgs       []string
	ExplicitFormat bool
	Container      string
}

// Build produces a yt-dlp selector and post-processing flags.
func Build(req model.JobRequest) BuildResult {
	quality, maxHeight := parseQuality(req.Quality)
	container := req.Container
	if container == "" {
		container = "original"
	}
	if req.AudioOnly {
		return buildAudioOnly(req)
	}
	hasExplicit := req.FormatID != "" && ValidFormatID(req.FormatID)
	var selectorExpr string
	if hasExplicit {
		switch {
		case req.VideoOnly:
			selectorExpr = fmt.Sprintf("%s/bestvideo", req.FormatID)
		case req.FormatHasAudio && !req.FormatHasVideo:
			selectorExpr = fmt.Sprintf("%s/bestvideo+bestaudio/best", req.FormatID)
		case req.FormatHasAudio:
			selectorExpr = fmt.Sprintf("%s/best", req.FormatID)
		default:
			selectorExpr = fmt.Sprintf("%s+bestaudio/%s/bestvideo+bestaudio/best", req.FormatID, req.FormatID)
		}
	} else if req.VideoOnly {
		selectorExpr = videoOnlySelector(req, container, maxHeight)
	} else {
		selectorExpr = videoAudioSelector(req, container, quality, maxHeight)
	}
	args := []string{"--format", selectorExpr}
	hasMerge := !req.VideoOnly && !(hasExplicit && (req.FormatHasAudio || !req.FormatHasVideo))
	switch container {
	case "mp4", "webm", "mkv":
		if hasMerge {
			args = append(args, "--merge-output-format", container)
		}
		// A muxed source format (or a video-only fallback) may not be in the
		// requested container. Remuxing keeps the codecs and makes the file match
		// what the interface promised; if codecs are incompatible the failure is
		// explained and the user can choose Original or the converter.
		args = append(args, "--remux-video", container)
	}
	args = append(args, commonPostArgs(req)...)
	return BuildResult{FormatSelector: selectorExpr, PostArgs: args, ExplicitFormat: hasExplicit, Container: container}
}

func buildAudioOnly(req model.JobRequest) BuildResult {
	selectorExpr := "bestaudio/best"
	if req.FormatID != "" && ValidFormatID(req.FormatID) && !req.FormatHasVideo {
		selectorExpr = fmt.Sprintf("%s/bestaudio/best", req.FormatID)
	}
	args := []string{"--format", selectorExpr}
	format := strings.ToLower(req.AudioFormat)
	if format == "" {
		format = "mp3"
	}
	if format != "original" {
		args = append(args, "--extract-audio", "--audio-format", format)
		switch format {
		case "mp3", "m4a", "opus":
			if req.AudioBitrate > 0 {
				args = append(args, "--audio-quality", fmt.Sprintf("%dK", req.AudioBitrate))
			}
		}
	}
	args = append(args, commonPostArgs(req)...)
	return BuildResult{FormatSelector: selectorExpr, PostArgs: args, Container: format}
}

func commonPostArgs(req model.JobRequest) []string {
	var args []string
	if req.EmbedMetadata {
		args = append(args, "--embed-metadata")
	}
	if req.EmbedThumbnail || req.WriteThumbnail {
		args = append(args, "--convert-thumbnails", "jpg")
	}
	if req.EmbedThumbnail {
		args = append(args, "--embed-thumbnail")
	}
	if req.WriteThumbnail {
		args = append(args, "--write-thumbnail")
	}
	if req.WriteInfoJSON {
		args = append(args, "--write-info-json", "--write-description")
	}
	if len(req.Subtitles) > 0 {
		langs := sanitizeLanguages(req.Subtitles)
		if len(langs) > 0 {
			args = append(args, "--sub-langs", strings.Join(langs, ","), "--sub-format", "vtt/srt/best")
			if req.AutoSubtitles {
				args = append(args, "--write-auto-subs")
			}
			if req.WriteSubtitles {
				args = append(args, "--write-subs")
			}
			if req.EmbedSubtitles {
				args = append(args, "--embed-subs")
			}
		}
	}
	return args
}

func sanitizeLanguages(in []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, l := range in {
		l = strings.TrimSpace(l)
		if l == "" || len(l) > 40 || strings.ContainsAny(l, " \t\r\n\x00,;") {
			continue
		}
		if !seen[l] {
			seen[l] = true
			out = append(out, l)
		}
	}
	return out
}

func videoAudioSelector(req model.JobRequest, container, quality string, maxHeight int) string {
	h := ""
	if maxHeight > 0 {
		h = fmt.Sprintf("[height<=%d]", maxHeight)
	}
	if container == "original" {
		if quality == "best" && maxHeight == 0 {
			return "best"
		}
		return fmt.Sprintf("best%s/best", h)
	}
	extF := ""
	audioF := ""
	switch container {
	case "mp4":
		extF = "[ext=mp4]"
		audioF = "[ext=m4a]"
	case "webm":
		extF = "[ext=webm]"
		audioF = "[ext=webm]"
	}
	audioCodec := ""
	switch req.AudioCodec {
	case "m4a":
		audioCodec = "[acodec^=aac]"
	case "opus":
		audioCodec = "[acodec^=opus]"
	}
	videoCodec := codecFilter(req.VideoCodec)
	chains := []string{}
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		for _, c := range chains {
			if c == s {
				return
			}
		}
		chains = append(chains, s)
	}
	// 1. Preferred codec, container, and audio codec.
	add("bestvideo" + h + extF + videoCodec + "+bestaudio" + audioF + audioCodec)
	// 2. Preferred container, requested codec relaxed.
	add("bestvideo" + h + extF + "+bestaudio" + audioF)
	// 3. Requested codec relaxed of container, best audio.
	add("bestvideo" + h + videoCodec + "+bestaudio")
	// 4. Any best video + audio in the preferred container.
	add("bestvideo" + h + "+bestaudio" + audioF)
	// 5. Any best video + best audio.
	add("bestvideo" + h + "+bestaudio")
	// 6. Muxed formats and final safety net.
	add("best" + h + extF)
	add("best" + h)
	add("best")
	return strings.Join(chains, "/")
}

func videoOnlySelector(req model.JobRequest, container string, maxHeight int) string {
	h := ""
	if maxHeight > 0 {
		h = fmt.Sprintf("[height<=%d]", maxHeight)
	}
	if container == "original" {
		return "bestvideo" + h + "/bestvideo"
	}
	extF := ""
	if container == "mp4" {
		extF = "[ext=mp4]"
	} else if container == "webm" {
		extF = "[ext=webm]"
	}
	videoCodec := codecFilter(req.VideoCodec)
	chains := []string{
		"bestvideo" + h + extF + videoCodec,
		"bestvideo" + h + extF,
		"bestvideo" + h,
		"bestvideo",
	}
	var out []string
	seen := map[string]bool{}
	for _, c := range chains {
		if c != "" && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return strings.Join(out, "/")
}

func codecFilter(codec string) string {
	switch codec {
	case "h264":
		return "[vcodec^=avc1]"
	case "vp9":
		return "[vcodec^=vp9]"
	case "av1":
		return "[vcodec^=av01]"
	default:
		return ""
	}
}

func parseQuality(q string) (string, int) {
	q = strings.ToLower(strings.TrimSpace(q))
	if q == "" {
		return "best", 0
	}
	if q == "best" || q == "smart" {
		return q, 0
	}
	if h, err := strconv.Atoi(q); err == nil && h >= 144 && h <= 8640 {
		return q, h
	}
	return "best", 0
}

// Pick is the output of Smart Quality evaluation.
type Pick struct {
	FormatID           string
	Height             int
	FPS                float64
	EstimatedSize      int64
	SizeKnown          bool
	Label              string
	HasAudio           bool
	Explanation        string
	RequiresConversion bool
	UnderCap           bool
}

type smartCandidate struct {
	formatID  string
	height    int
	fps       float64
	bitrate   float64
	size      int64
	sizeKnown bool
	label     string
	hasAudio  bool
	container string
	codec     string
}

// Recommend evaluates source formats against a Smart Quality rule and returns
// the highest-quality viable choice. If nothing fits the size cap it returns the
// smallest sensible fallback with UnderCap=false.
func Recommend(formats []model.Format, rule model.SmartRule) (Pick, bool) {
	var candidates []smartCandidate
	var audio *model.Format
	for i := range formats {
		f := formats[i]
		if !f.HasVideo || isStoryboard(f) {
			continue
		}
		if f.HasAudio {
			size, known := formatSize(f)
			candidates = append(candidates, smartCandidate{
				formatID: f.ID, height: f.Height, fps: f.FPS, bitrate: f.TotalBitrate, size: size, sizeKnown: known,
				label: describeFormat(f), hasAudio: true, container: f.Container, codec: f.VideoCodec,
			})
			continue
		}
	}
	for i := range formats {
		f := formats[i]
		if f.HasAudio && !f.HasVideo && !isStoryboard(f) {
			if audio == nil || audioQuality(f) > audioQuality(*audio) {
				cp := f
				audio = &cp
			}
		}
	}
	if audio != nil {
		for i := range formats {
			f := formats[i]
			if !f.HasVideo || f.HasAudio || isStoryboard(f) {
				continue
			}
			vSize, vKnown := formatSize(f)
			aSize, aKnown := formatSize(*audio)
			combinedKnown := vKnown && aKnown
			size := int64(0)
			if combinedKnown {
				size = vSize + aSize
			}
			candidates = append(candidates, smartCandidate{
				formatID: f.ID, height: f.Height, fps: f.FPS, bitrate: f.TotalBitrate, size: size, sizeKnown: combinedKnown,
				label: describeFormat(f) + " + " + describeFormat(*audio), hasAudio: false, container: f.Container, codec: f.VideoCodec,
			})
		}
	}
	if len(candidates) == 0 {
		return Pick{}, false
	}
	limitBytes := int64(rule.MaxFilesizeMB) * 1024 * 1024
	eligible := func(c smartCandidate) bool {
		if rule.MaxHeight > 0 && c.height > rule.MaxHeight {
			return false
		}
		if rule.MaxFilesizeMB > 0 {
			if !c.sizeKnown || c.size > limitBytes {
				return false
			}
		}
		return true
	}
	less := func(a, b smartCandidate) bool {
		if a.height != b.height {
			return a.height < b.height
		}
		if a.fps != b.fps {
			return a.fps < b.fps
		}
		if a.bitrate != b.bitrate {
			return a.bitrate < b.bitrate
		}
		if a.sizeKnown != b.sizeKnown {
			return !a.sizeKnown
		}
		return a.size < b.size
	}
	var fitting []smartCandidate
	for _, c := range candidates {
		if eligible(c) {
			fitting = append(fitting, c)
		}
	}
	underCap := true
	if len(fitting) == 0 {
		// Fall back to the smallest resolvable option, staying under the height
		// preference when possible. This is reported honestly to the caller.
		underCap = false
		for _, c := range candidates {
			if rule.MaxHeight > 0 && c.height > rule.MaxHeight {
				continue
			}
			if len(fitting) == 0 || less(c, fitting[0]) {
				fitting = []smartCandidate{c}
			}
		}
		if len(fitting) == 0 {
			for _, c := range candidates {
				if len(fitting) == 0 || less(c, fitting[0]) {
					fitting = []smartCandidate{c}
				}
			}
		}
	}
	sort.SliceStable(fitting, func(i, j int) bool {
		a, b := fitting[i], fitting[j]
		// Preferred codec/container win ties before generic quality ordering.
		aPref := smartPreference(a, rule)
		bPref := smartPreference(b, rule)
		if aPref != bPref {
			return aPref > bPref
		}
		return less(b, a)
	})
	chosen := fitting[0]
	targetContainer := rule.PreferredContainer
	requires := false
	if targetContainer != "" && targetContainer != "original" && chosen.container != "" {
		requires = !strings.EqualFold(chosen.container, targetContainer)
	}
	explanation := "Highest-quality source that fits your Smart rule."
	if !underCap {
		switch {
		case rule.MaxFilesizeMB > 0:
			explanation = fmt.Sprintf("No format fit under %d MB, so Mediapump chose the smallest viable option instead.", rule.MaxFilesizeMB)
		case rule.MaxHeight > 0:
			explanation = fmt.Sprintf("No source format was at or below %dp, so Mediapump chose the smallest viable option instead.", rule.MaxHeight)
		default:
			explanation = "No format matched the Smart rule, so Mediapump chose a compatible fallback."
		}
	}
	return Pick{
		FormatID: chosen.formatID, Height: chosen.height, FPS: chosen.fps, EstimatedSize: chosen.size, SizeKnown: chosen.sizeKnown,
		Label: chosen.label, HasAudio: chosen.hasAudio, Explanation: explanation, RequiresConversion: requires, UnderCap: underCap,
	}, true
}

func smartPreference(c smartCandidate, rule model.SmartRule) int {
	score := 0
	if rule.PreferredCodec != "" && rule.PreferredCodec != "any" && codecMatches(c.codec, rule.PreferredCodec) {
		score += 2
	}
	if rule.PreferredContainer != "" && rule.PreferredContainer != "original" &&
		strings.EqualFold(c.container, rule.PreferredContainer) {
		score += 2
	}
	return score
}

func codecMatches(vcodec, wanted string) bool {
	switch wanted {
	case "h264":
		return strings.HasPrefix(vcodec, "avc1") || strings.Contains(vcodec, "h264")
	case "vp9":
		return strings.HasPrefix(vcodec, "vp9") || strings.HasPrefix(vcodec, "vp09")
	case "av1":
		return strings.HasPrefix(vcodec, "av01")
	}
	return true
}

func isStoryboard(f model.Format) bool {
	return strings.EqualFold(f.Ext, "mhtml") || strings.Contains(strings.ToLower(f.Note), "storyboard") || strings.HasPrefix(f.ID, "sb")
}

func formatSize(f model.Format) (int64, bool) {
	if f.Filesize > 0 {
		return f.Filesize, true
	}
	if f.FilesizeApprox > 0 {
		return f.FilesizeApprox, true
	}
	return 0, false
}

func formatSizeInfo(f model.Format) (int64, bool) { return formatSize(f) }

func audioQuality(f model.Format) float64 {
	if f.AudioBitrate > 0 {
		return f.AudioBitrate
	}
	return f.TotalBitrate
}

func describeFormat(f model.Format) string {
	parts := []string{}
	if f.Height > 0 {
		parts = append(parts, fmt.Sprintf("%dp", f.Height))
	}
	if f.Ext != "" {
		parts = append(parts, strings.ToUpper(f.Ext))
	}
	if f.VideoCodec != "" && f.VideoCodec != "none" {
		parts = append(parts, shortCodec(f.VideoCodec))
	}
	if f.AudioCodec != "" && f.AudioCodec != "none" {
		parts = append(parts, shortCodec(f.AudioCodec))
	}
	if len(parts) == 0 {
		return f.ID
	}
	return strings.Join(parts, " ")
}

func shortCodec(codec string) string {
	codec = strings.ToLower(codec)
	switch {
	case strings.HasPrefix(codec, "avc1") || strings.HasPrefix(codec, "h264"):
		return "H.264"
	case strings.HasPrefix(codec, "vp9") || strings.HasPrefix(codec, "vp09"):
		return "VP9"
	case strings.HasPrefix(codec, "vp8"):
		return "VP8"
	case strings.HasPrefix(codec, "av01"):
		return "AV1"
	case strings.HasPrefix(codec, "mp4a") || strings.HasPrefix(codec, "aac"):
		return "AAC"
	case strings.HasPrefix(codec, "opus"):
		return "Opus"
	case strings.HasPrefix(codec, "vorbis"):
		return "Vorbis"
	default:
		return codec
	}
}

// DescribeFormat is the exported label used by API smart picks.
func DescribeFormat(f model.Format) string { return describeFormat(f) }

// EstimatedMuxedSize returns a known size for a format, if available.
func EstimatedMuxedSize(f model.Format) (int64, bool) { return formatSizeInfo(f) }
