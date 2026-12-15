package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	yt "github.com/kkdai/youtube/v2"

	"github.com/benaiah-muga/mediapump/internal/model"
)

func TestYouTubeMergePipelineFixture(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("ffmpeg is required for the merge pipeline test")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe is required for the merge pipeline test")
	}
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "video.mp4")
	audioPath := filepath.Join(dir, "audio.m4a")
	runFixtureTool(t, ffmpeg,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25", "-t", "1", "-an",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-movflags", "+faststart", videoPath,
	)
	runFixtureTool(t, ffmpeg,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000", "-t", "1", "-vn",
		"-c:a", "aac", "-b:a", "96k", "-movflags", "+faststart", audioPath,
	)
	if err := os.WriteFile(filepath.Join(dir, "captions.vtt"), []byte("WEBVTT\n\n00:00:00.000 --> 00:00:01.000\nMediapump caption fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runFixtureTool(t, ffmpeg,
		"-nostdin", "-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "color=c=red:s=320x180", "-frames:v", "1", "-q:v", "2", filepath.Join(dir, "thumb.jpg"),
	)
	videoStat, err := os.Stat(videoPath)
	if err != nil {
		t.Fatal(err)
	}
	audioStat, err := os.Stat(audioPath)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	defer server.Close()
	video := &yt.Video{
		ID: "dQw4w9WgXcQ", Title: "Merge fixture", Author: "Tester", Duration: time.Second,
		Formats: yt.FormatList{
			{ItagNo: 136, URL: server.URL + "/video.mp4", MimeType: `video/mp4; codecs="avc1.4D401F"`, Width: 640, Height: 360, FPS: 25, Bitrate: 800000, ContentLength: videoStat.Size()},
			{ItagNo: 140, URL: server.URL + "/audio.m4a", MimeType: `audio/mp4; codecs="mp4a.40.2"`, AudioChannels: 2, Bitrate: 128000, ContentLength: audioStat.Size()},
		},
		CaptionTracks: []yt.CaptionTrack{{
			LanguageCode: "en", BaseURL: server.URL + "/captions.vtt?fmt=srv3",
		}},
		Thumbnails: yt.Thumbnails{{URL: server.URL + "/thumb.jpg", Width: 320, Height: 180}},
	}
	previous := youtubeVideoLookup
	youtubeVideoLookup = func(context.Context, *yt.Client, string) (*yt.Video, error) { return video, nil }
	t.Cleanup(func() { youtubeVideoLookup = previous })

	provider := NewNative()
	input := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	info, err := provider.Analyze(context.Background(), input, AnalyzeOptions{})
	if err != nil {
		t.Fatalf("analyze YouTube fixture: %v", err)
	}
	if len(info.Formats) != 2 {
		t.Fatalf("YouTube formats = %+v", info.Formats)
	}
	result, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "youtube-merge-fixture", URL: input, OutputDir: t.TempDir(),
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request: model.JobRequest{
			Quality: "best", Container: "mp4", VideoCodec: "h264", AudioCodec: "m4a",
			Subtitles: []string{"en"}, EmbedSubtitles: true, WriteSubtitles: true, WriteInfoJSON: true,
		},
	}, nil)
	if err != nil {
		t.Fatalf("download and merge YouTube fixture: %v", err)
	}
	if !strings.HasSuffix(result.FilePath, ".mp4") {
		t.Errorf("merged output = %q", result.FilePath)
	}
	probe := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", result.FilePath)
	output, err := probe.CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe merged file: %v (%s)", err, output)
	}
	if !strings.Contains(string(output), "video") || !strings.Contains(string(output), "audio") || !strings.Contains(string(output), "subtitle") {
		t.Errorf("merged file streams = %q", output)
	}
	if len(result.SubtitlePaths) != 1 {
		t.Errorf("subtitle sidecar paths = %v, want one", result.SubtitlePaths)
	}
	for label, sidecar := range map[string]string{
		"info JSON": result.InfoJSONPath, "description": result.DescriptionPath,
	} {
		if sidecar == "" {
			t.Errorf("%s sidecar was not written", label)
		} else if _, err := os.Stat(sidecar); err != nil {
			t.Errorf("%s sidecar: %v", label, err)
		}
	}

	audioResult, err := provider.Download(context.Background(), DownloadSpec{
		JobID: "youtube-audio-fixture", URL: input, OutputDir: t.TempDir(),
		OutputTemplate: "%(title)s [%(id)s].%(ext)s",
		Request: model.JobRequest{
			AudioOnly: true, AudioFormat: "mp3", AudioBitrate: 96, Quality: "best",
			EmbedThumbnail: true, WriteThumbnail: true,
		},
	}, nil)
	if err != nil {
		t.Fatalf("download audio-only YouTube fixture: %v", err)
	}
	if !strings.HasSuffix(audioResult.FilePath, ".mp3") {
		t.Errorf("audio-only output = %q, want mp3", audioResult.FilePath)
	}
	audioProbe := exec.Command(ffprobe, "-v", "error", "-show_entries", "stream=codec_name,codec_type", "-of", "csv=p=0", audioResult.FilePath)
	audioOutput, err := audioProbe.CombinedOutput()
	if err != nil {
		t.Fatalf("ffprobe audio-only file: %v (%s)", err, audioOutput)
	}
	if !strings.Contains(string(audioOutput), "audio") || !strings.Contains(string(audioOutput), "mp3") {
		t.Errorf("audio-only file streams = %q", audioOutput)
	}
	if audioResult.ThumbnailPath == "" {
		t.Error("audio-only output did not keep the thumbnail sidecar")
	} else if _, err := os.Stat(audioResult.ThumbnailPath); err != nil {
		t.Errorf("thumbnail sidecar: %v", err)
	}
}

func runFixtureTool(t *testing.T, binary string, args ...string) {
	t.Helper()
	cmd := exec.Command(binary, args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s fixture failed: %v\n%s", filepath.Base(binary), err, output)
	}
}
