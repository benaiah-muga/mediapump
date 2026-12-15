// Package selector validates chosen format IDs and implements Smart Quality
// evaluation for the native engine.
package selector

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/model"
)

var formatIDRE = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

// ValidFormatID rejects injection attempts in a user-chosen source format ID.
func ValidFormatID(id string) bool {
	return id != "" && formatIDRE.MatchString(id)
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
				formatID: f.ID, height: effectiveHeight(f), fps: f.FPS, bitrate: f.TotalBitrate, size: size, sizeKnown: known,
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
				formatID: f.ID, height: effectiveHeight(f), fps: f.FPS, bitrate: f.TotalBitrate, size: size, sizeKnown: combinedKnown,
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

func audioQuality(f model.Format) float64 {
	if f.AudioBitrate > 0 {
		return f.AudioBitrate
	}
	return f.TotalBitrate
}

func effectiveHeight(f model.Format) int {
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

func describeFormat(f model.Format) string {
	parts := []string{}
	if height := effectiveHeight(f); height > 0 {
		parts = append(parts, fmt.Sprintf("%dp", height))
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
