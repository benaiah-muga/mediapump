package selector

import (
	"strings"
	"testing"

	"github.com/benaiah/mediapump/internal/model"
)

func hasArg(args []string, values ...string) bool {
	for i := 0; i+len(values) <= len(args); i++ {
		match := true
		for j := range values {
			if args[i+j] != values[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func TestBuildAudioOnly(t *testing.T) {
	result := Build(model.JobRequest{
		Quality: "best", AudioOnly: true, AudioFormat: "mp3", AudioBitrate: 192,
		EmbedMetadata: true, WriteSubtitles: true, Subtitles: []string{"en", "bad language", "de"},
	})
	if result.FormatSelector != "bestaudio/best" {
		t.Errorf("selector = %q", result.FormatSelector)
	}
	if result.Container != "mp3" {
		t.Errorf("container = %q, want mp3", result.Container)
	}
	if !hasArg(result.PostArgs, "--extract-audio", "--audio-format", "mp3") {
		t.Errorf("missing audio extraction args: %v", result.PostArgs)
	}
	if !hasArg(result.PostArgs, "--audio-quality", "192K") {
		t.Errorf("missing audio quality args: %v", result.PostArgs)
	}
	if !hasArg(result.PostArgs, "--sub-langs", "en,de") {
		t.Errorf("subtitle languages were not sanitized: %v", result.PostArgs)
	}
	if strings.Contains(strings.Join(result.PostArgs, " "), "bad language") {
		t.Errorf("unsafe subtitle language leaked into args: %v", result.PostArgs)
	}
	if !contains(result.PostArgs, "--embed-metadata") {
		t.Errorf("missing metadata flag: %v", result.PostArgs)
	}
}

func TestBuildVideoQualityAndContainer(t *testing.T) {
	result := Build(model.JobRequest{
		Quality: "720", Container: "mp4", VideoCodec: "h264", AudioCodec: "m4a",
	})
	for _, want := range []string{
		"bestvideo[height<=720][ext=mp4][vcodec^=avc1]+bestaudio[ext=m4a][acodec^=aac]",
		"bestvideo[height<=720][ext=mp4]+bestaudio[ext=m4a]",
		"best[height<=720]",
	} {
		if !strings.Contains(result.FormatSelector, want) {
			t.Errorf("selector missing %q: %s", want, result.FormatSelector)
		}
	}
	if result.ExplicitFormat {
		t.Error("expected implicit quality selector")
	}
	if !hasArg(result.PostArgs, "--merge-output-format", "mp4") || !contains(result.PostArgs, "--remux-video") {
		t.Errorf("missing merge/remux args: %v", result.PostArgs)
	}
}

func TestBuildVideoOnlyAndOriginalContainer(t *testing.T) {
	result := Build(model.JobRequest{Quality: "1080", Container: "mp4", VideoOnly: true, VideoCodec: "vp9"})
	if !strings.HasPrefix(result.FormatSelector, "bestvideo[height<=1080][ext=mp4][vcodec^=vp9]") {
		t.Errorf("video-only selector = %q", result.FormatSelector)
	}
	if hasArg(result.PostArgs, "--merge-output-format", "original") {
		t.Errorf("original container should not add merge flags: %v", result.PostArgs)
	}
	if result.Container != "mp4" {
		t.Errorf("container = %q", result.Container)
	}
	original := Build(model.JobRequest{Quality: "1080", Container: "original", VideoOnly: true, VideoCodec: "vp9"})
	if original.FormatSelector != "bestvideo[height<=1080]/bestvideo" {
		t.Errorf("original-container video-only selector = %q", original.FormatSelector)
	}
}

func TestBuildRejectsSelectorInjection(t *testing.T) {
	if ValidFormatID("137") != true {
		t.Error("plain numeric format IDs should be valid")
	}
	for _, bad := range []string{"", "137+best", "137/best", "137 --exec", "137;rm", strings.Repeat("1", 129)} {
		if ValidFormatID(bad) {
			t.Errorf("ValidFormatID(%q) = true, want false", bad)
		}
	}
	result := Build(model.JobRequest{FormatID: "137+best", FormatHasVideo: true, Quality: "best", Container: "mp4"})
	if result.ExplicitFormat || strings.Contains(result.FormatSelector, "137+best") {
		t.Errorf("unsafe format ID was used: explicit=%v selector=%q", result.ExplicitFormat, result.FormatSelector)
	}
	explicit := Build(model.JobRequest{FormatID: "137", FormatHasVideo: true, FormatHasAudio: false, Quality: "best", Container: "mp4"})
	if !explicit.ExplicitFormat || !strings.HasPrefix(explicit.FormatSelector, "137+bestaudio/137/") {
		t.Errorf("explicit selector = %+v", explicit)
	}
}

func TestBuildPostProcessingFlags(t *testing.T) {
	result := Build(model.JobRequest{
		AudioOnly: true, AudioFormat: "flac", Quality: "best",
		EmbedThumbnail: true, WriteThumbnail: true, WriteInfoJSON: true,
		Subtitles: []string{"en"}, AutoSubtitles: true, EmbedSubtitles: true, WriteSubtitles: true,
	})
	for _, flag := range []string{"--convert-thumbnails", "--embed-thumbnail", "--write-thumbnail", "--write-info-json", "--write-description", "--write-auto-subs", "--write-subs", "--embed-subs"} {
		if !contains(result.PostArgs, flag) {
			t.Errorf("missing %s in %v", flag, result.PostArgs)
		}
	}
	if hasArg(result.PostArgs, "--audio-quality", "192K") {
		t.Errorf("flac should not receive a lossy bitrate flag: %v", result.PostArgs)
	}
}

func contains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func testFormats() []model.Format {
	const mb = 1024 * 1024
	return []model.Format{
		{ID: "140", Ext: "m4a", Container: "m4a", AudioCodec: "mp4a.40.2", HasAudio: true, AudioBitrate: 128, TotalBitrate: 128, Filesize: 5 * mb},
		{ID: "22", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.64001F", AudioCodec: "mp4a.40.2", Height: 720, FPS: 30, HasVideo: true, HasAudio: true, TotalBitrate: 1500, Filesize: 50 * mb},
		{ID: "137", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.640028", AudioCodec: "none", Height: 1080, FPS: 30, HasVideo: true, HasAudio: false, TotalBitrate: 4500, Filesize: 90 * mb},
		{ID: "248", Ext: "webm", Container: "webm", VideoCodec: "vp9", AudioCodec: "none", Height: 1440, FPS: 30, HasVideo: true, HasAudio: false, TotalBitrate: 6000, Filesize: 120 * mb},
		{ID: "sb0", Ext: "mhtml", Note: "storyboard", Height: 1080, HasVideo: true, HasAudio: false, Filesize: mb},
	}
}

func TestRecommendSmartFitsRules(t *testing.T) {
	rule := model.SmartRule{Enabled: true, MaxHeight: 1080, PreferredCodec: "h264", PreferredContainer: "mp4"}
	pick, ok := Recommend(testFormats(), rule)
	if !ok {
		t.Fatal("Recommend returned no pick")
	}
	if pick.FormatID != "137" || !pick.UnderCap {
		t.Errorf("pick = %+v, want 137 under cap", pick)
	}
	if pick.Height != 1080 || pick.EstimatedSize <= 0 || pick.Label == "" {
		t.Errorf("pick metadata = %+v", pick)
	}
	if !strings.Contains(pick.Label, "+") {
		t.Errorf("video-only smart pick should describe merged audio, label=%q", pick.Label)
	}
	if pick.HasAudio {
		t.Errorf("video-only source format should report HasAudio=false for the source stream, got %+v", pick)
	}
}

func TestRecommendMaxFileSizeAndFallback(t *testing.T) {
	rule := model.SmartRule{Enabled: true, MaxFilesizeMB: 100}
	pick, ok := Recommend(testFormats(), rule)
	if !ok || pick.FormatID != "137" || !pick.UnderCap {
		t.Fatalf("100 MB rule pick = %+v ok=%v, want 137 under cap", pick, ok)
	}

	tooSmall := model.SmartRule{Enabled: true, MaxFilesizeMB: 40}
	pick, ok = Recommend(testFormats(), tooSmall)
	if !ok {
		t.Fatal("fallback should still return a pick")
	}
	if pick.UnderCap {
		t.Error("fallback should report UnderCap=false")
	}
	if pick.FormatID != "22" {
		t.Errorf("fallback format = %q, want smallest viable 22", pick.FormatID)
	}
	if !strings.Contains(pick.Explanation, "40 MB") {
		t.Errorf("explanation = %q", pick.Explanation)
	}
}

func TestRecommendPrefersCodecAndContainer(t *testing.T) {
	rule := model.SmartRule{Enabled: true, MaxFilesizeMB: 130, PreferredCodec: "vp9"}
	pick, ok := Recommend(testFormats(), rule)
	if !ok || pick.FormatID != "248" {
		t.Fatalf("vp9 preference pick = %+v ok=%v, want 248", pick, ok)
	}
}

func TestRecommendSizeCapExcludesUnknownSizes(t *testing.T) {
	formats := []model.Format{
		{ID: "v1", Ext: "mp4", HasVideo: true, HasAudio: false, Height: 2160, Filesize: 0},
		{ID: "v2", Ext: "mp4", HasVideo: true, HasAudio: false, Height: 1080, Filesize: 1024},
		{ID: "a1", Ext: "m4a", HasAudio: true, Filesize: 1024},
	}
	pick, ok := Recommend(formats, model.SmartRule{Enabled: true, MaxFilesizeMB: 1})
	if !ok {
		t.Fatal("Recommend should return a fallback")
	}
	if pick.FormatID != "v2" || !pick.UnderCap {
		t.Errorf("pick = %+v, want known-size v2 under cap", pick)
	}
	if pick.EstimatedSize != 2048 {
		t.Errorf("size = %d, want 2048", pick.EstimatedSize)
	}
	if _, ok := Recommend(nil, model.SmartRule{Enabled: true}); ok {
		t.Error("empty formats should not yield a pick")
	}
}
