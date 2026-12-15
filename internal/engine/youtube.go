package engine

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	yt "github.com/kkdai/youtube/v2"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

var ytInitialDataRE = regexp.MustCompile(`ytInitialData[^\n]{0,40}=\s*\{`)

// YouTube's Android and web players now give this client type prefix-limited
// googlevideo URLs unless the caller also has a PoToken. The visionOS player is
// the public JS-less client that returns full-range media URLs without one. It
// is not one of the kkdai library's built-in clients, so set it through the
// exported ClientInfo hook.
var youtubeClient = yt.ClientInfo{
	Name:        "VISIONOS",
	Version:     "1.02",
	Key:         "AIzaSyAO_FJ2SlqU8Q4STEHLGCilw_Y9_11qcW8",
	UserAgent:   "Mozilla/5.0 (Macintosh; Intel Mac OS X 15_7_3) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.0 Safari/605.1.15",
	DeviceModel: "RealityDevice17,1",
}

func init() {
	yt.DefaultClient = youtubeClient
}

var youtubeVideoLookup = func(ctx context.Context, client *yt.Client, rawURL string) (*yt.Video, error) {
	return client.GetVideoContext(ctx, rawURL)
}

func (n *Native) analyzeYouTube(ctx context.Context, info urlinfo.Info, opts AnalyzeOptions) (*analyzed, error) {
	client := newHTTPClient(opts.Cookies)
	clientYT := &yt.Client{HTTPClient: client}
	switch info.Kind {
	case urlinfo.KindVideo:
		video, err := youtubeVideoLookup(ctx, clientYT, info.URL)
		if err != nil {
			return nil, youtubeError(err)
		}
		a := &analyzed{Info: youtubeVideoInfo(video, info), client: client}
		a.Subtitles, a.Info.Subtitles, a.Info.AutoCaptions = youtubeCaptionTracks(video)
		return a, nil
	case urlinfo.KindPlaylist:
		playlist, err := clientYT.GetPlaylistContext(ctx, info.URL)
		if err != nil {
			return nil, youtubeError(err)
		}
		return &analyzed{Info: youtubePlaylistInfo(playlist, info, playlistLimit(opts)), client: client}, nil
	case urlinfo.KindChannel:
		return n.analyzeYouTubeChannel(ctx, info, opts, client)
	default:
		return nil, errors.New("that YouTube link isn't a downloadable video, playlist, or channel")
	}
}

func youtubeError(err error) error {
	switch {
	case errors.Is(err, yt.ErrBotCheck):
		return fmt.Errorf("YouTube asked for a sign-in check: %w", err)
	case errors.Is(err, yt.ErrRateLimited):
		return fmt.Errorf("YouTube rate limited the request: %w", err)
	case errors.Is(err, yt.ErrVideoPrivate):
		return fmt.Errorf("This video is private: %w", err)
	case errors.Is(err, yt.ErrLoginRequired):
		return fmt.Errorf("YouTube requires a signed-in account for this video: %w", err)
	case errors.Is(err, yt.ErrVideoIDMinLength), errors.Is(err, yt.ErrInvalidCharactersInVideoID):
		return fmt.Errorf("that YouTube video ID is invalid: %w", err)
	}
	var statusErr yt.ErrPlayabiltyStatus
	if errors.As(err, &statusErr) {
		reason := strings.TrimSpace(statusErr.Reason)
		if reason == "" {
			reason = statusErr.Status
		}
		return fmt.Errorf("YouTube couldn't play this video: %s", reason)
	}
	return fmt.Errorf("YouTube extraction failed: %w", err)
}

func youtubeVideoInfo(video *yt.Video, info urlinfo.Info) *model.MediaInfo {
	uploadDate := ""
	if !video.PublishDate.IsZero() {
		uploadDate = video.PublishDate.UTC().Format("2006-01-02")
	}
	channelURL := ""
	if video.ChannelID != "" {
		channelURL = "https://www.youtube.com/channel/" + video.ChannelID
	}
	out := &model.MediaInfo{
		Type:          "video",
		ID:            video.ID,
		URL:           info.URL,
		WebpageURL:    info.URL,
		Platform:      urlinfo.PlatformYouTube,
		Extractor:     "youtube",
		Title:         video.Title,
		Description:   video.Description,
		Uploader:      video.Author,
		ChannelID:     video.ChannelID,
		ChannelURL:    channelURL,
		Thumbnail:     bestYTThumbnail(video.Thumbnails),
		Duration:      video.Duration.Seconds(),
		UploadDate:    uploadDate,
		ViewCount:     int64(video.Views),
		Formats:       youtubeFormats(video),
		IsLive:        false,
		Downloaded:    false,
		Queued:        false,
		PlaylistCount: 0,
	}
	if out.Thumbnail == "" && video.ID != "" {
		out.Thumbnail = "https://i.ytimg.com/vi/" + video.ID + "/hqdefault.jpg"
	}
	return out
}

func youtubeFormatHeaders(rawURL string) map[string]string {
	headers := map[string]string{"Referer": "https://www.youtube.com/"}
	agent := youtubeClient.UserAgent
	if parsed, err := url.Parse(rawURL); err == nil {
		switch strings.ToUpper(parsed.Query().Get("c")) {
		case "WEB":
			agent = yt.WebClient.UserAgent
		case "WEB_EMBEDDED_PLAYER":
			agent = yt.EmbeddedClient.UserAgent
		case "IOS":
			agent = yt.IOSClient.UserAgent
		case "ANDROID":
			agent = yt.AndroidClient.UserAgent
		case "ANDROID_VR":
			agent = yt.AndroidVRClient.UserAgent
		}
	}
	if agent != "" {
		headers["User-Agent"] = agent
	}
	return headers
}

func youtubeFormats(video *yt.Video) []model.Format {
	out := make([]model.Format, 0, len(video.Formats))
	seen := map[string]int{}
	for _, f := range video.Formats {
		if strings.TrimSpace(f.URL) == "" || strings.TrimSpace(f.MimeType) == "" {
			continue
		}
		mimeType, codecs := splitMime(f.MimeType)
		mediaType, subtype := splitMediaType(mimeType)
		if mediaType != "video" && mediaType != "audio" {
			continue
		}
		ext := safeMediaExt(subtype)
		if ext == "" {
			continue
		}
		container := ext
		if mediaType == "audio" && subtype == "mp4" {
			ext = "m4a"
		}
		hasVideo := mediaType == "video"
		hasAudio := mediaType == "audio" || f.AudioChannels > 0
		if !hasVideo && !hasAudio {
			continue
		}
		videoCodec, audioCodec := "", ""
		if hasVideo && len(codecs) > 0 {
			videoCodec = codecs[0]
		}
		if hasAudio {
			if mediaType == "audio" && len(codecs) > 0 {
				audioCodec = codecs[0]
			} else if len(codecs) > 1 {
				audioCodec = codecs[1]
			}
		}
		id := strconv.Itoa(f.ItagNo)
		if f.AudioTrack != nil && strings.TrimSpace(f.AudioTrack.ID) != "" {
			id += "-" + formatIDPart(f.AudioTrack.ID)
		}
		if count := seen[id]; count > 0 {
			seen[id] = count + 1
			id = fmt.Sprintf("%s-%d", id, count+1)
		} else {
			seen[id] = 1
		}
		bitrate := float64(f.Bitrate) / 1000
		format := model.Format{
			ID:             id,
			Ext:            ext,
			Container:      container,
			VideoCodec:     videoCodec,
			AudioCodec:     audioCodec,
			Width:          f.Width,
			Height:         f.Height,
			FPS:            float64(f.FPS),
			TotalBitrate:   bitrate,
			Filesize:       f.ContentLength,
			Protocol:       "https",
			Note:           f.QualityLabel,
			HasVideo:       hasVideo,
			HasAudio:       hasAudio,
			DirectURL:      f.URL,
			RequestHeaders: youtubeFormatHeaders(f.URL),
		}
		if hasVideo {
			format.VideoBitrate = bitrate
		}
		if !hasVideo && hasAudio {
			format.AudioBitrate = bitrate
		}
		if f.AudioTrack != nil {
			format.Language = f.AudioTrack.DisplayName
			if format.Language == "" {
				format.Language = f.AudioTrack.ID
			}
			format.AudioIsDefault = f.AudioTrack.AudioIsDefault
		}
		if format.Filesize == 0 && f.Bitrate > 0 && video.Duration > 0 {
			format.FilesizeApprox = int64(float64(f.Bitrate) * video.Duration.Seconds() / 8)
		}
		out = append(out, format)
	}
	return out
}

func splitMime(mimeType string) (string, []string) {
	parts := strings.Split(mimeType, ";")
	if len(parts) == 0 {
		return "", nil
	}
	mediaType := strings.TrimSpace(parts[0])
	var codecs []string
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		lower := strings.ToLower(part)
		if !strings.HasPrefix(lower, "codecs=") {
			continue
		}
		value := strings.TrimSpace(part[len("codecs="):])
		value = strings.Trim(value, `"'`)
		for _, codec := range strings.Split(value, ",") {
			codec = strings.TrimSpace(codec)
			if codec != "" {
				codecs = append(codecs, codec)
			}
		}
	}
	return mediaType, codecs
}

func splitMediaType(mimeType string) (string, string) {
	mediaType, subtype, ok := strings.Cut(strings.TrimSpace(mimeType), "/")
	if !ok {
		return "", ""
	}
	return strings.ToLower(mediaType), strings.ToLower(subtype)
}

func formatIDPart(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
		if b.Len() >= 32 {
			break
		}
	}
	out := strings.Trim(b.String(), "-.")
	if out == "" {
		return "audio"
	}
	return out
}

func bestYTThumbnail(thumbs yt.Thumbnails) string {
	best := ""
	var bestArea uint
	for _, t := range thumbs {
		if strings.TrimSpace(t.URL) == "" {
			continue
		}
		area := t.Width * t.Height
		if best == "" || area > bestArea {
			best, bestArea = t.URL, area
		}
	}
	return best
}

func bestYTThumbnailURL(thumbs []yt.Thumbnail) string {
	return bestYTThumbnail(yt.Thumbnails(thumbs))
}

func youtubeCaptionTracks(video *yt.Video) ([]subtitleTrack, []string, []string) {
	var tracks []subtitleTrack
	var manual, auto []string
	seenManual, seenAuto := map[string]bool{}, map[string]bool{}
	for _, caption := range video.CaptionTracks {
		lang := strings.TrimSpace(caption.LanguageCode)
		if lang == "" || strings.TrimSpace(caption.BaseURL) == "" {
			continue
		}
		isAuto := strings.EqualFold(caption.Kind, "asr")
		url := captionURL(caption.BaseURL)
		if url == "" {
			continue
		}
		tracks = append(tracks, subtitleTrack{Language: lang, Auto: isAuto, Format: "vtt", URL: url})
		if isAuto {
			if !seenAuto[lang] {
				seenAuto[lang] = true
				auto = append(auto, lang)
			}
		} else if !seenManual[lang] {
			seenManual[lang] = true
			manual = append(manual, lang)
		}
	}
	return tracks, manual, auto
}

func captionURL(raw string) string {
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		// Some legacy tracks contain literal whitespace or unescaped query
		// separators. Preserve the URL only when it parses as a safe HTTP(S) link.
		return ""
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	q := u.Query()
	q.Set("fmt", "vtt")
	u.RawQuery = q.Encode()
	return u.String()
}

func youtubePlaylistInfo(playlist *yt.Playlist, info urlinfo.Info, limit int) *model.MediaInfo {
	entries := make([]model.PlaylistEntry, 0, len(playlist.Videos))
	if limit <= 0 {
		limit = 500
	}
	if limit > 5000 {
		limit = 5000
	}
	for i, entry := range playlist.Videos {
		if i >= limit || entry == nil {
			break
		}
		entries = append(entries, model.PlaylistEntry{
			ID:        entry.ID,
			URL:       "https://www.youtube.com/watch?v=" + url.QueryEscape(entry.ID),
			Title:     entry.Title,
			Uploader:  entry.Author,
			Thumbnail: bestYTThumbnail(entry.Thumbnails),
			Duration:  entry.Duration.Seconds(),
			Position:  i + 1,
		})
	}
	thumbnail := ""
	if len(entries) > 0 {
		thumbnail = entries[0].Thumbnail
	}
	if thumbnail == "" && playlist.ID != "" && len(playlist.Videos) > 0 && playlist.Videos[0] != nil {
		thumbnail = "https://i.ytimg.com/vi/" + playlist.Videos[0].ID + "/hqdefault.jpg"
	}
	return &model.MediaInfo{
		Type:          "playlist",
		ID:            playlist.ID,
		URL:           info.URL,
		WebpageURL:    info.URL,
		Platform:      urlinfo.PlatformYouTube,
		Extractor:     "youtube",
		Title:         playlist.Title,
		Description:   playlist.Description,
		Uploader:      playlist.Author,
		Thumbnail:     thumbnail,
		Entries:       entries,
		PlaylistCount: len(playlist.Videos),
		Formats:       []model.Format{},
	}
}

func (n *Native) analyzeYouTubeChannel(ctx context.Context, info urlinfo.Info, opts AnalyzeOptions, client *http.Client) (*analyzed, error) {
	pageURL := youtubeChannelVideosURL(info.URL)
	pageHTML, pageErr := fetchText(ctx, client, pageURL, platformHeaders(), 8<<20)
	var page *youtubeChannelPageData
	if pageErr == nil {
		page, pageErr = parseYouTubeChannelPage(pageHTML)
	}
	channelID := info.ChannelID
	if page != nil && page.ChannelID != "" {
		channelID = page.ChannelID
	}
	if channelID == "" {
		if pageErr != nil {
			return nil, fmt.Errorf("YouTube channel lookup failed: %w", pageErr)
		}
		return nil, errors.New("YouTube didn't disclose a channel ID for that page")
	}

	feed, feedErr := fetchYouTubeChannelFeed(ctx, client, channelID)
	if pageErr != nil && feedErr != nil && page == nil {
		return nil, fmt.Errorf("YouTube channel lookup failed: %w", pageErr)
	}

	result := &model.MediaInfo{
		Type:       "channel",
		ID:         channelID,
		URL:        info.URL,
		WebpageURL: info.URL,
		Platform:   urlinfo.PlatformYouTube,
		Extractor:  "youtube",
		ChannelID:  channelID,
		ChannelURL: "https://www.youtube.com/channel/" + channelID,
		Entries:    []model.PlaylistEntry{},
	}
	if page != nil {
		result.Title = page.Title
		result.Description = page.Description
		result.Thumbnail = page.Thumbnail
		if page.ChannelURL != "" {
			result.ChannelURL = page.ChannelURL
		}
	}
	if feed != nil {
		if result.Title == "" {
			result.Title = feed.Title
		}
		if result.Uploader == "" {
			result.Uploader = feed.Author.Name
		}
	}
	if result.Title == "" {
		result.Title = strings.TrimPrefix(info.Handle, "@")
	}
	if result.Uploader == "" {
		result.Uploader = result.Title
	}

	durations := map[string]float64{}
	pageVideos := []ytLockup{}
	if page != nil {
		pageVideos = page.Videos
		for _, v := range pageVideos {
			if v.Duration > 0 {
				durations[v.ID] = v.Duration
			}
		}
	}

	limit := playlistLimit(opts)
	if feed != nil && len(feed.Entries) > 0 {
		seen := map[string]bool{}
		for _, entry := range feed.Entries {
			if len(result.Entries) >= limit {
				break
			}
			videoID := feedVideoID(entry)
			if videoID == "" || seen[videoID] {
				continue
			}
			seen[videoID] = true
			link := feedEntryURL(entry, videoID)
			duration := durations[videoID]
			result.Entries = append(result.Entries, model.PlaylistEntry{
				ID:         videoID,
				URL:        link,
				Title:      strings.TrimSpace(entry.Title),
				Uploader:   firstNonEmpty(entry.Author.Name, result.Title),
				Thumbnail:  firstNonEmpty(feedEntryThumbnail(entry), "https://i.ytimg.com/vi/"+videoID+"/hqdefault.jpg"),
				Duration:   duration,
				UploadDate: feedDate(entry.Published),
				ViewCount:  feedViews(entry),
				Position:   len(result.Entries) + 1,
				IsLive:     strings.Contains(link, "/live/"),
			})
		}
		for _, video := range pageVideos {
			if len(result.Entries) >= limit {
				break
			}
			if video.ID == "" || seen[video.ID] {
				continue
			}
			seen[video.ID] = true
			result.Entries = append(result.Entries, model.PlaylistEntry{
				ID:        video.ID,
				URL:       "https://www.youtube.com/watch?v=" + url.QueryEscape(video.ID),
				Title:     video.Title,
				Uploader:  result.Title,
				Thumbnail: firstNonEmpty(video.Thumbnail, "https://i.ytimg.com/vi/"+video.ID+"/hqdefault.jpg"),
				Duration:  video.Duration,
				Position:  len(result.Entries) + 1,
			})
		}
	} else if len(pageVideos) > 0 {
		for _, video := range pageVideos {
			if len(result.Entries) >= limit {
				break
			}
			result.Entries = append(result.Entries, model.PlaylistEntry{
				ID:        video.ID,
				URL:       "https://www.youtube.com/watch?v=" + url.QueryEscape(video.ID),
				Title:     video.Title,
				Uploader:  result.Title,
				Thumbnail: firstNonEmpty(video.Thumbnail, "https://i.ytimg.com/vi/"+video.ID+"/hqdefault.jpg"),
				Duration:  video.Duration,
				Position:  len(result.Entries) + 1,
			})
		}
	}
	if len(result.Entries) == 0 && pageErr != nil && feedErr != nil {
		return nil, fmt.Errorf("YouTube channel lookup failed: %w", pageErr)
	}
	result.PlaylistCount = len(result.Entries)
	return &analyzed{Info: result, client: client}, nil
}

func playlistLimit(opts AnalyzeOptions) int {
	limit := opts.PlaylistLimit
	if limit <= 0 {
		return 500
	}
	if limit > 5000 {
		return 5000
	}
	return limit
}

func youtubeChannelVideosURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	path := strings.TrimSuffix(u.Path, "/")
	for _, suffix := range []string{"/videos", "/shorts", "/live", "/streams", "/playlists", "/podcasts", "/releases", "/featured", "/about"} {
		if strings.HasSuffix(path, suffix) {
			path = strings.TrimSuffix(path, suffix)
			break
		}
	}
	u.Path = path + "/videos"
	u.RawQuery = ""
	u.Fragment = ""
	return u.String()
}

type youtubeChannelPageData struct {
	Title       string
	Description string
	ChannelID   string
	ChannelURL  string
	Thumbnail   string
	Videos      []ytLockup
}

type ytLockup struct {
	ID        string
	Title     string
	Thumbnail string
	Duration  float64
	Views     int64
}

func parseYouTubeChannelPage(html string) (*youtubeChannelPageData, error) {
	raw, err := extractYTInitialData(html)
	if err != nil {
		return nil, err
	}
	var root any
	if err := json.Unmarshal([]byte(raw), &root); err != nil {
		return nil, fmt.Errorf("parse YouTube channel page: %w", err)
	}
	rootMap, _ := root.(map[string]any)
	page := &youtubeChannelPageData{}
	if metadata := mapValue(rootMap, "metadata"); metadata != nil {
		if channel := mapValue(metadata, "channelMetadataRenderer"); channel != nil {
			page.Title = stringValue(channel, "title")
			page.Description = stringValue(channel, "description")
			page.ChannelID = stringValue(channel, "externalId")
			page.ChannelURL = firstNonEmpty(stringValue(channel, "channelUrl"), stringValue(channel, "vanityChannelUrl"))
			page.Thumbnail = bestThumbFromValue(channel["avatar"])
		}
	}
	if page.ChannelID == "" {
		page.ChannelID = firstStringMatch(html, regexp.MustCompile(`"channelId":"(UC[A-Za-z0-9_-]{20,})"`))
	}
	page.Videos = collectYouTubeChannelVideos(root)
	return page, nil
}

func extractYTInitialData(html string) (string, error) {
	locs := ytInitialDataRE.FindAllStringIndex(html, -1)
	for _, loc := range locs {
		part := html[loc[0]:loc[1]]
		open := strings.Index(part, "{")
		if open < 0 {
			continue
		}
		start := loc[0] + open
		if text, ok := balancedJSON(html, start); ok {
			return text, nil
		}
	}
	return "", errors.New("YouTube didn't include its player data on that page")
}

func balancedJSON(s string, start int) (string, bool) {
	if start < 0 || start >= len(s) || s[start] != '{' {
		return "", false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

func collectYouTubeChannelVideos(root any) []ytLockup {
	var out []ytLockup
	seen := map[string]bool{}
	var walk func(any)
	walk = func(node any) {
		switch value := node.(type) {
		case map[string]any:
			if lockupMap, ok := value["lockupViewModel"].(map[string]any); ok {
				if video, ok := decodeLockup(lockupMap); ok && !seen[video.ID] {
					seen[video.ID] = true
					out = append(out, video)
				}
			}
			if renderer, ok := value["videoRenderer"].(map[string]any); ok {
				if video, ok := decodeVideoRenderer(renderer); ok && !seen[video.ID] {
					seen[video.ID] = true
					out = append(out, video)
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(root)
	return out
}

func decodeLockup(lockup map[string]any) (ytLockup, bool) {
	contentType := stringValue(lockup, "contentType")
	if contentType != "" && contentType != "LOCKUP_CONTENT_TYPE_VIDEO" {
		return ytLockup{}, false
	}
	id := stringValue(lockup, "contentId")
	if id == "" {
		return ytLockup{}, false
	}
	title := nestedString(lockup, "metadata", "lockupMetadataViewModel", "title", "content")
	duration := findDurationBadge(lockup)
	thumbnail := bestThumbFromValue(lockup["contentImage"])
	return ytLockup{ID: id, Title: title, Thumbnail: thumbnail, Duration: duration}, true
}

func decodeVideoRenderer(renderer map[string]any) (ytLockup, bool) {
	id := stringValue(renderer, "videoId")
	if id == "" {
		return ytLockup{}, false
	}
	title := nestedString(renderer, "title", "runs", "0", "text")
	if title == "" {
		title = nestedString(renderer, "title", "simpleText")
	}
	durationText := nestedString(renderer, "lengthText", "simpleText")
	duration, _ := parseClockDuration(durationText)
	return ytLockup{
		ID: id, Title: title, Thumbnail: bestThumbFromValue(renderer["thumbnail"]), Duration: duration,
	}, true
}

func findDurationBadge(node any) float64 {
	var found float64
	var walk func(any)
	walk = func(v any) {
		if found > 0 {
			return
		}
		switch value := v.(type) {
		case map[string]any:
			if badge, ok := value["thumbnailBadgeViewModel"].(map[string]any); ok {
				if seconds, ok := parseClockDuration(stringValue(badge, "text")); ok {
					found = seconds
					return
				}
			}
			for _, child := range value {
				walk(child)
			}
		case []any:
			for _, child := range value {
				walk(child)
			}
		}
	}
	walk(node)
	return found
}

func parseClockDuration(text string) (float64, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return 0, false
	}
	parts := strings.Split(text, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := 0.0
	for _, part := range parts {
		if part == "" {
			return 0, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n >= 60 && len(parts) > 1 && part != parts[0] {
			return 0, false
		}
		total = total*60 + float64(n)
	}
	return total, total > 0
}

type ytFeed struct {
	Title     string        `xml:"title"`
	ChannelID string        `xml:"channelId"`
	Author    ytFeedAuthor  `xml:"author"`
	Entries   []ytFeedEntry `xml:"entry"`
}

type ytFeedAuthor struct {
	Name string `xml:"name"`
}

type ytFeedEntry struct {
	ID        string       `xml:"id"`
	VideoID   string       `xml:"videoId"`
	ChannelID string       `xml:"channelId"`
	Title     string       `xml:"title"`
	Links     []ytFeedLink `xml:"link"`
	Author    ytFeedAuthor `xml:"author"`
	Published string       `xml:"published"`
	Group     ytFeedGroup  `xml:"group"`
}

type ytFeedLink struct {
	Rel  string `xml:"rel,attr"`
	Href string `xml:"href,attr"`
}

type ytFeedGroup struct {
	Thumbnails []ytFeedThumbnail `xml:"thumbnail"`
	Community  struct {
		Statistics struct {
			Views string `xml:"views,attr"`
		} `xml:"statistics"`
	} `xml:"community"`
}

type ytFeedThumbnail struct {
	URL string `xml:"url,attr"`
}

func fetchYouTubeChannelFeed(ctx context.Context, client *http.Client, channelID string) (*ytFeed, error) {
	raw := "https://www.youtube.com/feeds/videos.xml?channel_id=" + url.QueryEscape(channelID)
	body, err := fetchText(ctx, client, raw, platformHeaders(), 2<<20)
	if err != nil {
		return nil, err
	}
	var feed ytFeed
	if err := xml.Unmarshal([]byte(body), &feed); err != nil {
		return nil, fmt.Errorf("parse YouTube channel feed: %w", err)
	}
	return &feed, nil
}

func feedVideoID(entry ytFeedEntry) string {
	if id := strings.TrimSpace(entry.VideoID); id != "" {
		return id
	}
	const prefix = "yt:video:"
	if strings.HasPrefix(entry.ID, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(entry.ID, prefix))
	}
	return ""
}

func feedEntryURL(entry ytFeedEntry, videoID string) string {
	for _, link := range entry.Links {
		if link.Rel == "alternate" && strings.Contains(link.Href, "youtube.com") {
			return link.Href
		}
	}
	return "https://www.youtube.com/watch?v=" + url.QueryEscape(videoID)
}

func feedEntryThumbnail(entry ytFeedEntry) string {
	for _, thumb := range entry.Group.Thumbnails {
		if strings.TrimSpace(thumb.URL) != "" {
			return thumb.URL
		}
	}
	return ""
}

func feedViews(entry ytFeedEntry) int64 {
	views, _ := strconv.ParseInt(strings.TrimSpace(entry.Group.Community.Statistics.Views), 10, 64)
	return views
}

func feedDate(raw string) string {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		if len(raw) >= 10 {
			return raw[:10]
		}
		return ""
	}
	return t.UTC().Format("2006-01-02")
}

func mapValue(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	v, _ := m[key].(map[string]any)
	return v
}

func stringValue(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

func nestedValue(node any, keys ...string) (any, bool) {
	current := node
	for _, key := range keys {
		switch value := current.(type) {
		case map[string]any:
			next, ok := value[key]
			if !ok {
				return nil, false
			}
			current = next
		case []any:
			index, err := strconv.Atoi(key)
			if err != nil || index < 0 || index >= len(value) {
				return nil, false
			}
			current = value[index]
		default:
			return nil, false
		}
	}
	return current, true
}

func nestedString(node any, keys ...string) string {
	value, ok := nestedValue(node, keys...)
	if !ok {
		return ""
	}
	s, _ := value.(string)
	return s
}

func bestThumbFromValue(value any) string {
	var best string
	var bestArea float64
	var walk func(any)
	walk = func(v any) {
		switch node := v.(type) {
		case map[string]any:
			if rawURL, ok := node["url"].(string); ok && rawURL != "" {
				width, _ := numberValue(node["width"])
				height, _ := numberValue(node["height"])
				area := width * height
				if best == "" || area > bestArea {
					best, bestArea = rawURL, area
				}
			}
			for _, child := range node {
				walk(child)
			}
		case []any:
			for _, child := range node {
				walk(child)
			}
		}
	}
	walk(value)
	return best
}

func numberValue(value any) (float64, bool) {
	switch n := value.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func firstStringMatch(raw string, re *regexp.Regexp) string {
	match := re.FindStringSubmatch(raw)
	if len(match) > 1 {
		return match[1]
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
