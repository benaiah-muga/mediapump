package engine

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	yt "github.com/kkdai/youtube/v2"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

func TestYouTubeFormatMapping(t *testing.T) {
	video := &yt.Video{
		ID: "dQw4w9WgXcQ", Title: "Demo", Author: "Channel", Duration: 60 * time.Second,
		Formats: yt.FormatList{
			{ItagNo: 137, URL: "https://media.example/137", MimeType: `video/mp4; codecs="avc1.640028"`, Width: 1920, Height: 1080, FPS: 30, Bitrate: 4000000, ContentLength: 3000},
			{ItagNo: 140, URL: "https://media.example/140", MimeType: `audio/mp4; codecs="mp4a.40.2"`, AudioChannels: 2, Bitrate: 128000, ContentLength: 1000},
			{ItagNo: 18, URL: "https://media.example/18", MimeType: `video/mp4; codecs="avc1.42001E, mp4a.40.2"`, Width: 640, Height: 360, AudioChannels: 2, Bitrate: 700000},
		},
	}
	info := youtubeVideoInfo(video, urlinfo.Info{URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"})
	if info.Platform != urlinfo.PlatformYouTube || info.ID != "dQw4w9WgXcQ" || len(info.Formats) != 3 {
		t.Fatalf("video info = %+v", info)
	}
	byID := map[string]model.Format{}
	for _, f := range info.Formats {
		byID[f.ID] = f
	}
	if f := byID["137"]; !f.HasVideo || f.HasAudio || f.VideoCodec != "avc1.640028" || f.Height != 1080 {
		t.Errorf("video-only format = %+v", f)
	}
	if f := byID["140"]; f.HasVideo || !f.HasAudio || f.Ext != "m4a" || f.Container != "mp4" {
		t.Errorf("audio-only format = %+v", f)
	}
	if f := byID["18"]; !f.HasVideo || !f.HasAudio || f.VideoCodec != "avc1.42001E" || f.AudioCodec != "mp4a.40.2" {
		t.Errorf("muxed format = %+v", f)
	}
	payload, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "media.example") {
		t.Errorf("signed media URLs leaked into public JSON: %s", payload)
	}
}

func TestYouTubeUsesFullRangeClient(t *testing.T) {
	if yt.DefaultClient.Name != "VISIONOS" || yt.DefaultClient.Version != "1.02" {
		t.Fatalf("YouTube client = %+v, want the visionOS client", yt.DefaultClient)
	}
	if yt.DefaultClient.Key == "" || yt.DefaultClient.UserAgent == "" || yt.DefaultClient.DeviceModel == "" {
		t.Fatalf("YouTube client is missing required player fields: %+v", yt.DefaultClient)
	}
	video := &yt.Video{Formats: yt.FormatList{
		{ItagNo: 135, URL: "https://media.example/video", MimeType: `video/mp4; codecs="avc1.4D401F"`, Width: 854, Height: 480, Bitrate: 650000},
	}}
	formats := youtubeFormats(video)
	if len(formats) != 1 {
		t.Fatalf("mapped formats = %+v", formats)
	}
	if got := formats[0].RequestHeaders["User-Agent"]; got != youtubeClient.UserAgent {
		t.Errorf("media request User-Agent = %q, want %q", got, youtubeClient.UserAgent)
	}
	if got := formats[0].RequestHeaders["Referer"]; got != "https://www.youtube.com/" {
		t.Errorf("media request Referer = %q", got)
	}
	embedded := youtubeFormats(&yt.Video{Formats: yt.FormatList{{
		ItagNo: 18, URL: "https://media.example/video?c=WEB_EMBEDDED_PLAYER",
		MimeType: `video/mp4; codecs="avc1.42001E, mp4a.40.2"`,
	}}})
	if got := embedded[0].RequestHeaders["User-Agent"]; got != yt.EmbeddedClient.UserAgent {
		t.Errorf("embedded media User-Agent = %q, want %q", got, yt.EmbeddedClient.UserAgent)
	}
}

func TestYouTubeRejectsUnsafeMimeSubtype(t *testing.T) {
	video := &yt.Video{ID: "abc", Formats: yt.FormatList{
		{ItagNo: 1, URL: "https://media.example/evil", MimeType: "video/../../evil"},
	}}
	info := youtubeVideoInfo(video, urlinfo.Info{URL: "https://www.youtube.com/watch?v=abcdefghijk"})
	if len(info.Formats) != 0 {
		t.Fatalf("unsafe MIME subtype produced formats: %+v", info.Formats)
	}
}

func TestYouTubeDefaultAudioTrack(t *testing.T) {
	audioTrackType := func(displayName, id string, isDefault bool) *struct {
		DisplayName    string `json:"displayName"`
		ID             string `json:"id"`
		AudioIsDefault bool   `json:"audioIsDefault"`
	} {
		return &struct {
			DisplayName    string `json:"displayName"`
			ID             string `json:"id"`
			AudioIsDefault bool   `json:"audioIsDefault"`
		}{DisplayName: displayName, ID: id, AudioIsDefault: isDefault}
	}
	video := &yt.Video{Formats: yt.FormatList{
		{ItagNo: 140, URL: "https://media.example/en", MimeType: `audio/mp4; codecs="mp4a.40.2"`, Bitrate: 128000, AudioTrack: audioTrackType("English original", "en", true)},
		{ItagNo: 140, URL: "https://media.example/es", MimeType: `audio/mp4; codecs="mp4a.40.2"`, Bitrate: 128000, AudioTrack: audioTrackType("Spanish", "es", false)},
	}}
	mapped := youtubeFormats(video)
	if len(mapped) != 2 || !mapped[0].AudioIsDefault || mapped[1].AudioIsDefault {
		t.Fatalf("mapped audio formats = %+v", mapped)
	}
	pointers := []*model.Format{&mapped[0], &mapped[1]}
	chosen := bestAudio(pointers)
	if chosen == nil || chosen.Language != "English original" || !chosen.AudioIsDefault {
		t.Fatalf("bestAudio = %+v, want the default English track", chosen)
	}
}

func TestYouTubeCaptionTracks(t *testing.T) {
	video := &yt.Video{CaptionTracks: []yt.CaptionTrack{
		{LanguageCode: "en", Kind: "", BaseURL: "https://www.youtube.com/api/timedtext?v=abc&fmt=srv3"},
		{LanguageCode: "en", Kind: "asr", BaseURL: "https://www.youtube.com/api/timedtext?v=abc&kind=asr&fmt=srv3"},
		{LanguageCode: "de", Kind: "", BaseURL: "https://www.youtube.com/api/timedtext?v=abc&lang=de&fmt=srv3"},
	}}
	tracks, manual, auto := youtubeCaptionTracks(video)
	if len(tracks) != 3 {
		t.Fatalf("tracks = %d", len(tracks))
	}
	if len(manual) != 2 || len(auto) != 1 {
		t.Errorf("captions manual=%v auto=%v", manual, auto)
	}
	for _, track := range tracks {
		if !strings.Contains(track.URL, "fmt=vtt") {
			t.Errorf("caption URL wasn't converted to VTT: %s", track.URL)
		}
	}
}

const tiktokDesktopFixture = `<html><body><script id="__UNIVERSAL_DATA_FOR_REHYDRATION__" type="application/json">{"__DEFAULT_SCOPE__":{"webapp.video-detail":{"statusCode":0,"statusMsg":"","itemInfo":{"itemStruct":{"id":"7195741644585454894","desc":"Fixture video","createTime":"1675389167","author":{"id":"1","uniqueId":"creator","nickname":"Creator"},"video":{"playAddr":"https://media.example/primary.mp4","cover":"https://media.example/cover.jpg","width":576,"height":1024,"duration":8,"bitrateInfo":[{"GearName":"normal_540_0","Bitrate":1500000,"CodecType":"h264","PlayAddr":{"DataSize":"1234","Width":576,"Height":1024,"UrlList":["https://media.example/h264.mp4"]}}]},"stats":{"playCount":2100000}}}}}}</script></body></html>`

const tiktokMobileFixture = `<html><body><script id="api-data" type="application/json">{"videoDetail":{"statusCode":0,"statusMessage":"","itemInfo":{"itemStruct":{"id":"7195741644585454894","desc":"Mobile fixture","createTime":"1675389167","author":{"id":"1","uniqueId":"creator","nickname":"Creator"},"video":{"playAddr":"https://media.example/mobile.mp4","cover":"https://media.example/cover.jpg","width":576,"height":1024,"duration":8},"stats":{"playCount":2100000}}}}}</script></body></html>`

func TestTikTokPageParsesBothLayouts(t *testing.T) {
	for name, fixture := range map[string]string{"desktop": tiktokDesktopFixture, "mobile": tiktokMobileFixture} {
		t.Run(name, func(t *testing.T) {
			item, err := parseTikTokPage(fixture)
			if err != nil {
				t.Fatalf("parseTikTokPage: %v", err)
			}
			if item == nil {
				t.Fatal("no TikTok video item was parsed")
			}
			if item.ID != "7195741644585454894" || item.Author.UniqueID != "creator" || int64(item.CreateTime) != 1675389167 {
				t.Errorf("parsed item = %+v", item)
			}
			formats := tiktokFormats(*item, browserUserAgent)
			if len(formats) == 0 || formats[0].DirectURL == "" || !formats[0].HasVideo || !formats[0].HasAudio {
				t.Errorf("TikTok formats = %+v", formats)
			}
		})
	}
	if item, err := parseTikTokPage(`<html><script id="x">hello</script></html>`); err != nil || item != nil {
		t.Errorf("non-TikTok page = %+v, %v, want nil,nil", item, err)
	}
	if _, err := parseTikTokPage(`<html><script id="api-data" type="application/json">{"videoDetail":{"statusMessage":"deleted","itemInfo":{"itemStruct":{}}}}</script></html>`); err == nil {
		t.Error("status message should produce an error")
	}
}

func TestResolveTikTokShortLink(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/short" {
			http.Redirect(w, r, "/@creator/video/7195741644585454894", http.StatusFound)
			return
		}
		http.NotFound(w, r)
	}))
	defer server.Close()
	id, err := resolveTikTokVideoID(context.Background(), newHTTPClient(nil), server.URL+"/short")
	if err != nil {
		t.Fatalf("resolveTikTokVideoID: %v", err)
	}
	if id != "7195741644585454894" {
		t.Errorf("resolved ID = %q", id)
	}
}

func TestYouTubeChannelPageParsing(t *testing.T) {
	html := `<html><script>var ytInitialData = {"metadata":{"channelMetadataRenderer":{"title":"Fixture Channel","description":"Fixture description","externalId":"UC4QobU6STFB0P71PMvOGN5A","channelUrl":"https://www.youtube.com/channel/UC4QobU6STFB0P71PMvOGN5A"}},"contents":{"lockupViewModel":{"contentId":"jNQXAC9IVRw","contentType":"LOCKUP_CONTENT_TYPE_VIDEO","metadata":{"lockupMetadataViewModel":{"title":{"content":"Me at the zoo"}}}}}};</script></html>`
	page, err := parseYouTubeChannelPage(html)
	if err != nil {
		t.Fatalf("parseYouTubeChannelPage: %v", err)
	}
	if page.Title != "Fixture Channel" || page.ChannelID != "UC4QobU6STFB0P71PMvOGN5A" {
		t.Errorf("channel page metadata = %+v", page)
	}
	if len(page.Videos) != 1 || page.Videos[0].ID != "jNQXAC9IVRw" || page.Videos[0].Title != "Me at the zoo" {
		t.Errorf("channel page videos = %+v", page.Videos)
	}
}

func TestYouTubePlaylistMapping(t *testing.T) {
	playlist := &yt.Playlist{
		ID: "PLfixture", Title: "Fixture playlist", Description: "Fixture description", Author: "Fixture Channel",
		Videos: []*yt.PlaylistEntry{
			{ID: "jNQXAC9IVRw", Title: "Me at the zoo", Author: "Fixture Channel", Duration: time.Minute},
			{ID: "dQw4w9WgXcQ", Title: "Second entry", Author: "Fixture Channel", Duration: 2 * time.Minute},
		},
	}
	info := youtubePlaylistInfo(playlist, urlinfo.Info{URL: "https://www.youtube.com/playlist?list=PLfixture"}, 1)
	if info.Type != "playlist" || info.Title != "Fixture playlist" || info.PlaylistCount != 2 {
		t.Errorf("playlist info = %+v", info)
	}
	if len(info.Entries) != 1 || info.Entries[0].ID != "jNQXAC9IVRw" || info.Entries[0].Position != 1 {
		t.Errorf("playlist entries = %+v", info.Entries)
	}
}

func TestInstagramContextParsing(t *testing.T) {
	media := map[string]any{
		"__typename": "GraphVideo", "id": "1", "shortcode": "CmCVWoIr9OH", "is_video": true,
		"display_url": "https://media.example/display.jpg", "thumbnail_src": "https://media.example/thumb.jpg",
		"video_url": "https://media.example/video.mp4", "video_duration": 4.5,
		"dimensions":            map[string]any{"height": 1280, "width": 720},
		"owner":                 map[string]any{"id": "42", "username": "owner", "full_name": "Owner"},
		"video_view_count":      123,
		"edge_media_to_caption": map[string]any{"edges": []any{map[string]any{"node": map[string]any{"text": "Fixture caption\nSecond line"}}}},
	}
	raw, err := json.Marshal(map[string]any{"gql_data": map[string]any{"shortcode_media": media}})
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(string(raw))
	if err != nil {
		t.Fatal(err)
	}
	html := `<html><script>window.__data = {"isRichEmbed":false,"contextJSON":` + string(encoded) + `}</script></html>`
	ctx, err := parseInstagramContext(html)
	if err != nil {
		t.Fatalf("parseInstagramContext: %v", err)
	}
	parsed := ctx.ShortcodeMedia()
	if parsed == nil || parsed.VideoURL != "https://media.example/video.mp4" || parsed.Owner.Username != "owner" {
		t.Fatalf("parsed Instagram media = %+v", parsed)
	}
	formats := instagramFormats(parsed)
	if len(formats) != 1 || formats[0].Width != 720 || formats[0].Height != 1280 || formats[0].DirectURL != "https://media.example/video.mp4" {
		t.Errorf("Instagram formats = %+v", formats)
	}
	if caption := instagramCaption(parsed); caption != "Fixture caption\nSecond line" {
		t.Errorf("caption = %q", caption)
	}
	if title := instagramTitle(instagramCaption(parsed), "owner"); title != "Fixture caption" {
		t.Errorf("title = %q", title)
	}
	if _, err := parseInstagramContext(`<html>no context</html>`); err == nil {
		t.Error("missing context should produce an error")
	}
}
