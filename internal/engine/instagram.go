package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

var instagramWebBase = "https://www.instagram.com"

func (n *Native) analyzeInstagram(ctx context.Context, info urlinfo.Info, opts AnalyzeOptions) (*analyzed, error) {
	if info.VideoID == "" {
		return nil, errors.New("Instagram didn't provide a post ID")
	}
	client := newHTTPClient(opts.Cookies)
	pageURL := instagramWebBase + "/p/" + info.VideoID + "/embed/captioned/"
	html, err := fetchText(ctx, client, pageURL, instagramEmbedHeaders(), 8<<20)
	if err != nil {
		return nil, fmt.Errorf("Instagram post failed: %w", err)
	}
	post, err := parseInstagramContext(html)
	if err != nil {
		return nil, fmt.Errorf("Instagram didn't expose this post. It may be private or require a signed-in browser. Import legitimate cookies in Settings -> Access and try again. (%w)", err)
	}
	media := post.ShortcodeMedia()
	if media == nil {
		return nil, errors.New("Instagram returned an incomplete post without media details")
	}
	if media.EdgeSidecarToChildren != nil && len(media.EdgeSidecarToChildren.Edges) > 0 {
		return nil, errors.New("Mediapump currently downloads Instagram videos and reels. Image and mixed carousels aren't supported yet.")
	}
	if !media.IsVideo {
		return nil, errors.New("Mediapump currently downloads Instagram videos and reels. Image-only posts aren't supported yet.")
	}
	if strings.TrimSpace(media.VideoURL) == "" {
		return nil, errors.New("Instagram didn't expose this reel's video stream. It may require a signed-in browser. Import legitimate cookies in Settings -> Access and try again.")
	}
	owner := media.Owner
	uploader := firstNonEmpty(strings.TrimSpace(owner.Username), strings.TrimSpace(owner.FullName))
	caption := instagramCaption(media)
	title := instagramTitle(caption, uploader)
	result := &model.MediaInfo{
		Type:        "video",
		ID:          firstNonEmpty(media.Shortcode, info.VideoID),
		URL:         info.URL,
		WebpageURL:  info.URL,
		Platform:    urlinfo.PlatformInstagram,
		Extractor:   "instagram",
		Title:       title,
		Description: caption,
		Uploader:    uploader,
		ChannelID:   owner.ID,
		Thumbnail:   firstNonEmpty(media.ThumbnailSrc, media.DisplayURL),
		Duration:    media.VideoDuration,
		ViewCount:   media.VideoViewCount,
		Formats:     instagramFormats(media),
	}
	if strings.TrimSpace(owner.Username) != "" {
		result.ChannelURL = "https://www.instagram.com/" + owner.Username + "/"
	}
	if media.TakenAtTimestamp > 0 {
		result.UploadDate = time.Unix(media.TakenAtTimestamp, 0).UTC().Format("2006-01-02")
	}
	return &analyzed{Info: result, client: client}, nil
}

func instagramEmbedHeaders() map[string]string {
	return map[string]string{
		"User-Agent":                browserUserAgent,
		"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,image/apng,*/*;q=0.8,application/signed-exchange;v=b3;q=0.7",
		"Accept-Language":           "en-GB,en;q=0.9",
		"Cache-Control":             "max-age=0",
		"Dnt":                       "1",
		"Priority":                  "u=0, i",
		"Sec-Ch-Ua":                 `"Chromium";v="124", "Google Chrome";v="124", "Not-A.Brand";v="99"`,
		"Sec-Ch-Ua-Mobile":          "?0",
		"Sec-Ch-Ua-Platform":        `"macOS"`,
		"Sec-Fetch-Dest":            "document",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-Site":            "none",
		"Sec-Fetch-User":            "?1",
		"Upgrade-Insecure-Requests": "1",
	}
}

func parseInstagramContext(html string) (*instagramContext, error) {
	const marker = `"contextJSON":`
	offset := 0
	for {
		index := strings.Index(html[offset:], marker)
		if index < 0 {
			return nil, errors.New("no Instagram post context was present in the embed page")
		}
		rest := strings.TrimSpace(html[offset+index+len(marker):])
		if strings.HasPrefix(rest, `"`) {
			decoder := json.NewDecoder(strings.NewReader(rest))
			var raw string
			if err := decoder.Decode(&raw); err == nil && strings.Contains(raw, "shortcode_media") {
				var ctx instagramContext
				if err := json.Unmarshal([]byte(raw), &ctx); err == nil {
					return &ctx, nil
				}
			}
		}
		offset += index + len(marker)
	}
}

type instagramContext struct {
	GQLData struct {
		ShortcodeMedia    *instagramMedia `json:"shortcode_media"`
		XdtShortcodeMedia *instagramMedia `json:"xdt_shortcode_media"`
	} `json:"gql_data"`
}

func (c *instagramContext) ShortcodeMedia() *instagramMedia {
	if c == nil {
		return nil
	}
	if c.GQLData.ShortcodeMedia != nil {
		return c.GQLData.ShortcodeMedia
	}
	return c.GQLData.XdtShortcodeMedia
}

type instagramMedia struct {
	Typename              string          `json:"__typename"`
	ID                    string          `json:"id"`
	Shortcode             string          `json:"shortcode"`
	IsVideo               bool            `json:"is_video"`
	DisplayURL            string          `json:"display_url"`
	ThumbnailSrc          string          `json:"thumbnail_src"`
	VideoURL              string          `json:"video_url"`
	VideoDuration         float64         `json:"video_duration"`
	VideoViewCount        int64           `json:"video_view_count"`
	TakenAtTimestamp      int64           `json:"taken_at_timestamp"`
	Dimensions            instagramSize   `json:"dimensions"`
	Owner                 instagramOwner  `json:"owner"`
	EdgeSidecarToChildren *instagramEdges `json:"edge_sidecar_to_children"`
	EdgeMediaToCaption    instagramEdges  `json:"edge_media_to_caption"`
}

type instagramSize struct {
	Height int `json:"height"`
	Width  int `json:"width"`
}

type instagramOwner struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	FullName string `json:"full_name"`
}

type instagramEdges struct {
	Edges []struct {
		Node struct {
			Text string `json:"text"`
		} `json:"node"`
	} `json:"edges"`
}

type instagramCaptionNode struct {
	Text string `json:"text"`
}

func instagramCaption(media *instagramMedia) string {
	if media == nil {
		return ""
	}
	for _, edge := range media.EdgeMediaToCaption.Edges {
		if text := strings.TrimSpace(edge.Node.Text); text != "" {
			return text
		}
	}
	return ""
}

func instagramTitle(caption, uploader string) string {
	line := strings.TrimSpace(caption)
	if index := strings.IndexAny(line, "\r\n"); index >= 0 {
		line = strings.TrimSpace(line[:index])
	}
	if line == "" {
		if uploader != "" {
			return "Instagram video by @" + uploader
		}
		return "Instagram video"
	}
	runes := []rune(line)
	if len(runes) > 160 {
		line = strings.TrimSpace(string(runes[:160])) + "..."
	}
	return line
}

func instagramFormats(media *instagramMedia) []model.Format {
	if media == nil || strings.TrimSpace(media.VideoURL) == "" {
		return []model.Format{}
	}
	return []model.Format{{
		ID:             "instagram-video",
		Ext:            "mp4",
		Container:      "mp4",
		AudioCodec:     "aac",
		Width:          media.Dimensions.Width,
		Height:         media.Dimensions.Height,
		Protocol:       "https",
		HasVideo:       true,
		HasAudio:       true,
		DirectURL:      media.VideoURL,
		RequestHeaders: map[string]string{"Referer": "https://www.instagram.com/"},
	}}
}

func absoluteInstagramURL(base, ref string) string {
	u, err := url.Parse(base)
	if err != nil {
		return ref
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return u.ResolveReference(refURL).String()
}
