package selector

import (
	"strings"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestValidFormatID(t *testing.T) {
	if !ValidFormatID("137") {
		t.Error("plain numeric format IDs should be valid")
	}
	for _, bad := range []string{"", "137+best", "137/best", "137 --exec", "137;rm", strings.Repeat("1", 129)} {
		if ValidFormatID(bad) {
			t.Errorf("ValidFormatID(%q) = true, want false", bad)
		}
	}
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

func TestRecommendUsesShortSideForPortrait(t *testing.T) {
	formats := []model.Format{
		{ID: "vertical-576", Ext: "mp4", Container: "mp4", VideoCodec: "h264", Width: 576, Height: 1024, HasVideo: true, HasAudio: true, TotalBitrate: 1500, Filesize: 1024},
		{ID: "vertical-1080", Ext: "mp4", Container: "mp4", VideoCodec: "h264", Width: 1080, Height: 1920, HasVideo: true, HasAudio: true, TotalBitrate: 3000, Filesize: 2048},
	}
	pick, ok := Recommend(formats, model.SmartRule{Enabled: true, MaxHeight: 720})
	if !ok || pick.FormatID != "vertical-576" || pick.Height != 576 {
		t.Fatalf("portrait pick = %+v, ok=%v", pick, ok)
	}
}
