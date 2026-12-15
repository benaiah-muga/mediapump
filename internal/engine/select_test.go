package engine

import (
	"testing"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func fixtureFormats() []model.Format {
	return []model.Format{
		{ID: "140", Ext: "m4a", Container: "mp4", AudioCodec: "mp4a.40.2", HasAudio: true, AudioBitrate: 128, TotalBitrate: 128},
		{ID: "251", Ext: "webm", Container: "webm", AudioCodec: "opus", HasAudio: true, AudioBitrate: 160, TotalBitrate: 160},
		{ID: "18", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.42001E", AudioCodec: "mp4a.40.2", Width: 640, Height: 360, FPS: 30, HasVideo: true, HasAudio: true, TotalBitrate: 700},
		{ID: "136", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.4D401F", Width: 1280, Height: 720, FPS: 30, HasVideo: true, HasAudio: false, TotalBitrate: 1500},
		{ID: "137", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.640028", Width: 1920, Height: 1080, FPS: 30, HasVideo: true, HasAudio: false, TotalBitrate: 4500},
		{ID: "248", Ext: "webm", Container: "webm", VideoCodec: "vp9", Width: 2560, Height: 1440, FPS: 30, HasVideo: true, HasAudio: false, TotalBitrate: 6000},
	}
}

func mediaInfoFor(formats []model.Format) *model.MediaInfo {
	return &model.MediaInfo{Type: "video", ID: "abc", Title: "Demo", Formats: formats}
}

func TestChooseMediaMobileProfile(t *testing.T) {
	req := model.JobRequest{Quality: "720", Container: "mp4", VideoCodec: "h264", AudioCodec: "m4a"}
	chosen, err := chooseMedia(req, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "136" {
		t.Fatalf("video = %+v, want 136", chosen.Video)
	}
	if chosen.Audio == nil || chosen.Audio.ID != "140" {
		t.Fatalf("audio = %+v, want 140", chosen.Audio)
	}
	ext, err := mediaTargetExt(req, chosen)
	if err != nil || ext != "mp4" {
		t.Fatalf("target ext = %q, %v", ext, err)
	}
}

func TestChooseMediaBestAndOriginal(t *testing.T) {
	best := model.JobRequest{Quality: "best", Container: "mkv"}
	chosen, err := chooseMedia(best, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "248" || chosen.Audio == nil || chosen.Audio.ID != "251" {
		t.Fatalf("best chosen = %+v", chosen)
	}
	ext, err := mediaTargetExt(best, chosen)
	if err != nil || ext != "mkv" {
		t.Errorf("best target ext = %q, %v", ext, err)
	}

	original := model.JobRequest{Quality: "best", Container: "original"}
	chosen, err = chooseMedia(original, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "18" || chosen.Audio != nil {
		t.Fatalf("original chosen = %+v, want best muxed format 18", chosen)
	}
	ext, err = mediaTargetExt(original, chosen)
	if err != nil || ext != "mp4" {
		t.Errorf("original target ext = %q, %v", ext, err)
	}
}

func TestChooseMediaExplicitAndAudioOnly(t *testing.T) {
	explicit := model.JobRequest{Quality: "best", Container: "mp4", FormatID: "137"}
	chosen, err := chooseMedia(explicit, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "137" || chosen.Audio == nil || chosen.Audio.ID != "140" {
		t.Fatalf("explicit chosen = %+v", chosen)
	}

	audioOnly := model.JobRequest{AudioOnly: true, AudioFormat: "mp3", AudioCodec: "m4a"}
	chosen, err = chooseMedia(audioOnly, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Audio == nil || chosen.Audio.ID != "140" || !chosen.AudioOnly {
		t.Fatalf("audio-only chosen = %+v", chosen)
	}
	ext, err := mediaTargetExt(audioOnly, chosen)
	if err != nil || ext != "mp3" {
		t.Errorf("audio target ext = %q, %v", ext, err)
	}

	fallback := model.JobRequest{AudioOnly: true, AudioFormat: "original"}
	chosen, err = chooseMedia(fallback, mediaInfoFor(jsonFormatsOnly()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Audio == nil || chosen.Audio.ID != "18" || !chosen.ExtractAudio {
		t.Fatalf("muxed audio fallback = %+v", chosen)
	}
}

func jsonFormatsOnly() []model.Format {
	return fixtureFormats()[2:3]
}

func TestChooseMediaPortraitCap(t *testing.T) {
	formats := []model.Format{
		{ID: "576", Ext: "mp4", Container: "mp4", VideoCodec: "h264", Width: 576, Height: 1024, HasVideo: true, HasAudio: true, TotalBitrate: 1500},
		{ID: "1080", Ext: "mp4", Container: "mp4", VideoCodec: "h265_hvc1", Width: 1080, Height: 1920, HasVideo: true, HasAudio: true, TotalBitrate: 3000},
	}
	req := model.JobRequest{Quality: "720", Container: "mp4", VideoCodec: "h264"}
	chosen, err := chooseMedia(req, mediaInfoFor(formats))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "576" {
		t.Fatalf("portrait choice = %+v, want 576x1024 stream", chosen.Video)
	}
}

func TestMediaExtensionsAreSanitized(t *testing.T) {
	for input, want := range map[string]string{
		"mp4": "mp4", ".M4A": "m4a", "webm-9": "webm-9", "": "", "../../evil": "", "mp4/evil": "", "m4a\x00": "",
	} {
		if got := safeMediaExt(input); got != want {
			t.Errorf("safeMediaExt(%q) = %q, want %q", input, got, want)
		}
	}
	chosen := chosenMedia{Video: &model.Format{Ext: "../../evil", Container: "../bad", HasVideo: true, HasAudio: true}}
	ext, err := mediaTargetExt(model.JobRequest{Quality: "best", Container: "original"}, chosen)
	if err != nil {
		t.Fatal(err)
	}
	if ext != "mp4" {
		t.Errorf("unsafe format extension became %q", ext)
	}
}

func TestChooseMediaFallsBackAboveImpossibleCap(t *testing.T) {
	req := model.JobRequest{Quality: "144", Container: "mp4"}
	chosen, err := chooseMedia(req, mediaInfoFor(fixtureFormats()))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "18" {
		t.Fatalf("fallback chosen = %+v, want closest source 18", chosen)
	}
	req = model.JobRequest{Quality: "720", VideoCodec: "av1"}
	if _, err := chooseMedia(req, mediaInfoFor(fixtureFormats()[0:1])); err == nil {
		t.Fatal("expected error when no video format exists")
	}
}

func TestChooseMediaPortraitSingleFormatFallback(t *testing.T) {
	formats := []model.Format{
		{ID: "reel", Ext: "mp4", Container: "mp4", VideoCodec: "avc1.640028", AudioCodec: "mp4a.40.2", Width: 1080, Height: 1920, HasVideo: true, HasAudio: true, TotalBitrate: 2500},
	}
	req := model.JobRequest{Quality: "720", Container: "mp4", VideoCodec: "h264", AudioCodec: "m4a"}
	chosen, err := chooseMedia(req, mediaInfoFor(formats))
	if err != nil {
		t.Fatal(err)
	}
	if chosen.Video == nil || chosen.Video.ID != "reel" {
		t.Fatalf("portrait fallback = %+v", chosen)
	}
	if effectiveHeight(chosen.Video) != 1080 {
		t.Errorf("effective height = %d, want 1080", effectiveHeight(chosen.Video))
	}
}

func TestRenderOutputFilename(t *testing.T) {
	info := &model.MediaInfo{
		Title: "A / bad: title", ID: "id-1", Uploader: "Creator/One", UploadDate: "2026-12-15",
		Duration: 125,
	}
	req := model.JobRequest{PlaylistTitle: "My: List"}
	name, err := renderOutputFilename("%(title)s [%(id)s] %(playlist)s %(unknown)s.%(ext)s", req, info, "mp4")
	if err != nil {
		t.Fatal(err)
	}
	if name != "A bad title [id-1] My List .mp4" {
		t.Errorf("rendered name = %q", name)
	}
	if got := subtitleSidecarPath("/tmp/media/"+"file.mp4", subtitleTrack{Language: "en-US", Auto: true}, "vtt"); got != "/tmp/media/file.en-us-orig.vtt" {
		t.Errorf("subtitle sidecar = %q", got)
	}
}
