package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

var (
	ttRehydrationRE = regexp.MustCompile(`(?s)<script[^>]*id=["']__UNIVERSAL_DATA_FOR_REHYDRATION__["'][^>]*>(.*?)</script>`)
	ttAPIDataRE     = regexp.MustCompile(`(?s)<script[^>]*id=["']api-data["'][^>]*>(.*?)</script>`)
	ttVideoIDRE     = regexp.MustCompile(`/video/([0-9]{8,30})`)
	ttShareLinkRE   = regexp.MustCompile(`https://www\.tiktok\.com/[^"<>]*?/video/([0-9]{8,30})`)
	ttNumericIDRE   = regexp.MustCompile(`^[0-9]{8,30}$`)
	tiktokWebBase   = "https://www.tiktok.com"
	// TikTok serves different public page variants based on standard browser
	// identifiers. The extractor tries these variants and parses both the
	// desktop rehydration payload and the mobile api-data payload. It does not
	// solve verification challenges; a remaining challenge is reported and the
	// user is asked for legitimate browser cookies.
	tiktokUserAgents = []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:128.0) Gecko/20100101 Firefox/128.0",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.5 Mobile/15E148 Safari/604.1",
		"Mozilla/5.0 (Linux; Android 13; Pixel 7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/124.0.0.0 Mobile Safari/537.36",
		browserUserAgent,
	}
)

func (n *Native) analyzeTikTok(ctx context.Context, info urlinfo.Info, opts AnalyzeOptions) (*analyzed, error) {
	client := newHTTPClient(opts.Cookies)
	videoID := info.VideoID
	if videoID == "" || info.IsShort {
		resolved, err := resolveTikTokVideoID(ctx, client, info.URL)
		if err != nil {
			return nil, err
		}
		videoID = resolved
	}
	if videoID == "" {
		return nil, errors.New("TikTok didn't provide a video ID for that link")
	}
	pageURL := tiktokWebBase + "/@i/video/" + videoID
	var item *tiktokItem
	usedUA := ""
	var lastErr error
	for _, userAgent := range tiktokUserAgents {
		html, err := fetchText(ctx, client, pageURL, tiktokHeadersFor(userAgent), 12<<20)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("TikTok page failed: %w", err)
			continue
		}
		parsed, err := parseTikTokPage(html)
		if err != nil {
			return nil, err
		}
		if parsed != nil {
			item = parsed
			usedUA = userAgent
			break
		}
		lastErr = errors.New("TikTok returned a verification page instead of the video. Open the video in your browser, then import legitimate browser cookies in Settings -> Access and try again.")
	}
	if item == nil {
		if lastErr != nil {
			return nil, lastErr
		}
		return nil, errors.New("TikTok returned a verification page instead of the video")
	}
	if item.IsContentClassified {
		return nil, errors.New("TikTok marked this video as age-restricted. Mediapump does not bypass age checks.")
	}
	if item.ImagePost != nil && len(item.ImagePost.Images) > 0 {
		return nil, errors.New("Mediapump currently downloads TikTok videos. Photo carousel posts aren't supported yet.")
	}
	if strings.TrimSpace(item.Author.UniqueID) == "" {
		return nil, errors.New("TikTok returned an incomplete video without author details")
	}
	formats := tiktokFormats(*item, usedUA)
	if len(formats) == 0 {
		return nil, errors.New("TikTok didn't expose a downloadable video stream")
	}
	result := &model.MediaInfo{
		Type:        "video",
		ID:          firstNonEmpty(item.ID, videoID),
		URL:         info.URL,
		WebpageURL:  info.URL,
		Platform:    urlinfo.PlatformTikTok,
		Extractor:   "tiktok",
		Title:       firstNonEmpty(strings.TrimSpace(item.Desc), "TikTok video by @"+item.Author.UniqueID),
		Description: item.Desc,
		Uploader:    firstNonEmpty(item.Author.Nickname, "@"+item.Author.UniqueID),
		ChannelID:   firstNonEmpty(item.Author.ID, item.Author.UniqueID),
		ChannelURL:  "https://www.tiktok.com/@" + item.Author.UniqueID,
		Thumbnail:   firstNonEmpty(item.Video.Cover, item.Author.AvatarLarger, item.Author.AvatarMedium),
		Duration:    float64(item.Video.Duration),
		ViewCount:   int64(item.Stats.PlayCount),
		Formats:     formats,
	}
	if item.CreateTime > 0 {
		result.UploadDate = time.Unix(int64(item.CreateTime), 0).UTC().Format("2006-01-02")
	}
	a := &analyzed{Info: result, client: client}
	for _, caption := range item.Video.SubtitleInfos {
		lang := strings.TrimSpace(caption.LanguageCodeName)
		if lang == "" || strings.TrimSpace(caption.URL) == "" {
			continue
		}
		auto := strings.Contains(strings.ToLower(caption.Source), "asr") || strings.EqualFold(caption.Source, "auto")
		if auto {
			a.Info.AutoCaptions = appendUniqueString(a.Info.AutoCaptions, lang)
		} else {
			a.Info.Subtitles = appendUniqueString(a.Info.Subtitles, lang)
		}
		format := strings.ToLower(strings.TrimSpace(caption.Format))
		if format == "" {
			format = "vtt"
		}
		a.Subtitles = append(a.Subtitles, subtitleTrack{
			Language: lang, Auto: auto, Format: format, URL: caption.URL,
			Headers: map[string]string{"User-Agent": usedUA, "Referer": "https://www.tiktok.com/"},
		})
	}
	return a, nil
}

func parseTikTokPage(html string) (*tiktokItem, error) {
	if match := ttRehydrationRE.FindStringSubmatch(html); len(match) == 2 {
		var root tiktokRehydration
		if err := json.Unmarshal([]byte(match[1]), &root); err != nil {
			return nil, fmt.Errorf("parse TikTok video data: %w", err)
		}
		if raw, ok := root.DefaultScope["webapp.video-detail"]; ok {
			var detail tiktokVideoDetail
			if err := json.Unmarshal(raw, &detail); err != nil {
				return nil, fmt.Errorf("parse TikTok video detail: %w", err)
			}
			item, err := tiktokItemFromDetail(detail)
			if err != nil || item != nil {
				return item, err
			}
		}
	}
	if match := ttAPIDataRE.FindStringSubmatch(html); len(match) == 2 {
		var root tiktokAPIData
		if err := json.Unmarshal([]byte(match[1]), &root); err != nil {
			return nil, fmt.Errorf("parse TikTok mobile data: %w", err)
		}
		item, err := tiktokItemFromDetail(root.VideoDetail)
		if err != nil || item != nil {
			return item, err
		}
	}
	return nil, nil
}

func tiktokItemFromDetail(detail tiktokVideoDetail) (*tiktokItem, error) {
	message := strings.TrimSpace(firstNonEmpty(detail.StatusMessage, detail.StatusMsg))
	if message != "" {
		return nil, fmt.Errorf("TikTok says this video isn't available: %s", message)
	}
	if detail.StatusCode != 0 {
		return nil, fmt.Errorf("TikTok returned status %d for that video", detail.StatusCode)
	}
	item := detail.ItemInfo.ItemStruct
	if strings.TrimSpace(item.ID) == "" && strings.TrimSpace(item.Author.UniqueID) == "" && strings.TrimSpace(item.Video.PlayAddr) == "" {
		return nil, nil
	}
	return &item, nil
}

func tiktokHeadersFor(userAgent string) map[string]string {
	return map[string]string{
		"User-Agent":                userAgent,
		"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
		"Accept-Language":           "en-US,en;q=0.9",
		"Cache-Control":             "max-age=0",
		"Upgrade-Insecure-Requests": "1",
		"Sec-Fetch-Dest":            "document",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-Site":            "same-origin",
		"Sec-Fetch-User":            "?1",
	}
}

func resolveTikTokVideoID(ctx context.Context, client *http.Client, raw string) (string, error) {
	var lastErr error
	for _, userAgent := range tiktokUserAgents {
		resp, err := doRequest(ctx, client, http.MethodGet, raw, tiktokHeadersFor(userAgent))
		if err != nil {
			lastErr = err
			continue
		}
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		finalURL := ""
		if resp.Request != nil && resp.Request.URL != nil {
			finalURL = resp.Request.URL.String()
		}
		statusCode := resp.StatusCode
		resp.Body.Close()
		if id := extractTikTokID(finalURL); id != "" {
			return id, nil
		}
		if id := extractTikTokID(string(body)); id != "" {
			return id, nil
		}
		if match := ttShareLinkRE.FindStringSubmatch(string(body)); len(match) > 1 {
			return match[1], nil
		}
		if statusCode < 200 || statusCode >= 300 {
			lastErr = fmt.Errorf("TikTok short link returned HTTP %d", statusCode)
		}
	}
	if lastErr != nil {
		return "", fmt.Errorf("TikTok short link failed: %w", lastErr)
	}
	return "", errors.New("TikTok didn't redirect that short link to a video")
}

func extractTikTokID(raw string) string {
	if match := ttVideoIDRE.FindStringSubmatch(raw); len(match) > 1 {
		return match[1]
	}
	if u, err := url.Parse(raw); err == nil {
		for _, segment := range strings.Split(strings.Trim(u.Path, "/"), "/") {
			segment = strings.TrimSuffix(segment, ".html")
			if ttNumericIDRE.MatchString(segment) {
				return segment
			}
		}
	}
	return ""
}

type tiktokRehydration struct {
	DefaultScope map[string]json.RawMessage `json:"__DEFAULT_SCOPE__"`
}

type tiktokVideoDetail struct {
	ItemInfo      tiktokItemInfo `json:"itemInfo"`
	StatusCode    int            `json:"statusCode"`
	StatusMsg     string         `json:"statusMsg"`
	StatusMessage string         `json:"statusMessage"`
}

type tiktokAPIData struct {
	VideoDetail tiktokVideoDetail `json:"videoDetail"`
}

type tiktokItemInfo struct {
	ItemStruct tiktokItem `json:"itemStruct"`
}

type tiktokItem struct {
	ID                  string           `json:"id"`
	Desc                string           `json:"desc"`
	CreateTime          flexibleInt64    `json:"createTime"`
	IsContentClassified bool             `json:"isContentClassified"`
	Author              tiktokAuthor     `json:"author"`
	Video               tiktokVideo      `json:"video"`
	Stats               tiktokStats      `json:"stats"`
	ImagePost           *tiktokImagePost `json:"imagePost"`
}

type tiktokAuthor struct {
	ID           string `json:"id"`
	UniqueID     string `json:"uniqueId"`
	Nickname     string `json:"nickname"`
	AvatarLarger string `json:"avatarLarger"`
	AvatarMedium string `json:"avatarMedium"`
}

type tiktokStats struct {
	PlayCount flexibleInt64 `json:"playCount"`
}

type tiktokVideo struct {
	PlayAddr      string              `json:"playAddr"`
	DownloadAddr  string              `json:"downloadAddr"`
	Cover         string              `json:"cover"`
	Width         int                 `json:"width"`
	Height        int                 `json:"height"`
	Duration      int                 `json:"duration"`
	Bitrate       int                 `json:"bitrate"`
	CodecType     string              `json:"codecType"`
	Format        string              `json:"format"`
	Definition    string              `json:"definition"`
	Size          flexibleString      `json:"size"`
	BitrateInfo   []tiktokBitrateInfo `json:"bitrateInfo"`
	SubtitleInfos []tiktokSubtitle    `json:"subtitleInfos"`
}

type tiktokBitrateInfo struct {
	GearName  string `json:"GearName"`
	Bitrate   int    `json:"Bitrate"`
	CodecType string `json:"CodecType"`
	PlayAddr  struct {
		DataSize flexibleString `json:"DataSize"`
		Width    int            `json:"Width"`
		Height   int            `json:"Height"`
		UrlList  []string       `json:"UrlList"`
	} `json:"PlayAddr"`
}

type tiktokSubtitle struct {
	LanguageCodeName string `json:"LanguageCodeName"`
	Format           string `json:"Format"`
	URL              string `json:"Url"`
	Source           string `json:"Source"`
}

type tiktokImagePost struct {
	Images []json.RawMessage `json:"images"`
}

type flexibleString string

func (f *flexibleString) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*f = ""
		return nil
	}
	if len(data) > 0 && data[0] == '"' {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexibleString(s)
		return nil
	}
	*f = flexibleString(strings.TrimSpace(string(data)))
	return nil
}

type flexibleInt64 int64

func (f *flexibleInt64) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		*f = 0
		return nil
	}
	raw := strings.TrimSpace(string(data))
	if len(raw) > 1 && raw[0] == '"' && raw[len(raw)-1] == '"' {
		raw = strings.Trim(raw, `"`)
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		*f = 0
		return nil
	}
	*f = flexibleInt64(n)
	return nil
}

func tiktokFormats(item tiktokItem, userAgent string) []model.Format {
	seenURL := map[string]bool{}
	var out []model.Format
	appendFormat := func(id, rawURL, codec string, width, height, bitrate int, size int64) {
		if strings.TrimSpace(rawURL) == "" || seenURL[rawURL] {
			return
		}
		seenURL[rawURL] = true
		f := model.Format{
			ID:             id,
			Ext:            "mp4",
			Container:      "mp4",
			VideoCodec:     codec,
			AudioCodec:     "aac",
			Width:          width,
			Height:         height,
			TotalBitrate:   float64(bitrate) / 1000,
			VideoBitrate:   float64(bitrate) / 1000,
			Filesize:       size,
			Protocol:       "https",
			HasVideo:       true,
			HasAudio:       true,
			DirectURL:      rawURL,
			RequestHeaders: map[string]string{"Referer": "https://www.tiktok.com/", "User-Agent": userAgent},
		}
		if width == 0 {
			f.Width = item.Video.Width
		}
		if height == 0 {
			f.Height = item.Video.Height
		}
		if f.Filesize == 0 && bitrate > 0 && item.Video.Duration > 0 {
			f.FilesizeApprox = int64(float64(bitrate) * float64(item.Video.Duration) / 8)
		}
		out = append(out, f)
	}
	seenID := map[string]int{}
	nextID := func(base string) string {
		count := seenID[base]
		seenID[base] = count + 1
		if count == 0 {
			return base
		}
		return fmt.Sprintf("%s-%d", base, count+1)
	}
	for i, variant := range item.Video.BitrateInfo {
		if len(variant.PlayAddr.UrlList) == 0 {
			continue
		}
		gear := formatIDPart(variant.GearName)
		if gear == "audio" {
			gear = "variant" + strconv.Itoa(i+1)
		}
		codec := firstNonEmpty(variant.CodecType, item.Video.CodecType)
		size, _ := strconv.ParseInt(string(variant.PlayAddr.DataSize), 10, 64)
		appendFormat(nextID("tt-"+gear), variant.PlayAddr.UrlList[0], codec, variant.PlayAddr.Width, variant.PlayAddr.Height, variant.Bitrate, size)
	}
	primarySize, _ := strconv.ParseInt(string(item.Video.Size), 10, 64)
	appendFormat(nextID("tt-primary"), firstNonEmpty(item.Video.PlayAddr, item.Video.DownloadAddr), item.Video.CodecType, item.Video.Width, item.Video.Height, item.Video.Bitrate, primarySize)
	return out
}

func appendUniqueString(values []string, value string) []string {
	for _, existing := range values {
		if existing == value {
			return values
		}
	}
	return append(values, value)
}
