package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	stdhtml "html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

var (
	metaTagRE = regexp.MustCompile(`(?is)<meta\s+[^>]*>`)
	attrRE    = regexp.MustCompile(`(?is)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*=\s*("([^"]*)"|'([^']*)'|([^\s"'>]+))`)
	titleRE   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	sourceRE  = regexp.MustCompile(`(?is)<(?:video|source)[^>]*\bsrc\s*=\s*["']([^"']+)["']`)
	mediaExts = map[string]bool{
		".mp4": true, ".m4v": true, ".mov": true, ".webm": true, ".mkv": true, ".avi": true,
		".mp3": true, ".m4a": true, ".aac": true, ".ogg": true, ".oga": true, ".opus": true, ".wav": true, ".flac": true,
	}
	hlsExts = map[string]bool{".m3u8": true, ".mpd": true}
)

func (n *Native) analyzeGeneric(ctx context.Context, info urlinfo.Info, opts AnalyzeOptions) (*analyzed, error) {
	client := newHTTPClient(opts.Cookies)
	headers := platformHeaders()
	headers["Accept"] = "*/*"
	rawURL := info.URL
	resp, err := doRequest(ctx, client, http.MethodHead, rawURL, headers)
	var headErr error
	if err != nil {
		headErr = err
	} else {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if format, ok := genericFormatFromResponse(resp, info, resp.Request.URL.String(), genericHeaders("")); ok {
				return &analyzed{Info: genericMediaInfo(info, format, nil), client: client}, nil
			}
		}
	}
	if err != nil {
		headErr = err
	}

	// HEAD is often forbidden by CDNs and simple file servers. A bounded GET is
	// used to learn the content type; for large media the body is closed
	// immediately after headers are available.
	resp, err = doRequest(ctx, client, http.MethodGet, rawURL, headers)
	if err != nil {
		if headErr != nil {
			return nil, fmt.Errorf("direct media lookup failed: %w", err)
		}
		return nil, fmt.Errorf("direct media lookup failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, statusError(resp, body)
	}
	contentType := mediaType(resp.Header.Get("Content-Type"))
	if isDirectMediaType(contentType, resp.Request.URL.Path) {
		if format, ok := genericFormatFromResponse(resp, info, resp.Request.URL.String(), genericHeaders("")); ok {
			return &analyzed{Info: genericMediaInfo(info, format, nil), client: client}, nil
		}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("read page metadata: %w", err)
	}
	pageURL := resp.Request.URL.String()
	meta := pageMetadata(string(body))
	candidates := genericPageMediaCandidates(meta, string(body), pageURL)
	if len(candidates) == 0 {
		return nil, errors.New("no direct media was found on that page. Generic URL mode supports direct media files and pages that expose a video through Open Graph metadata")
	}
	var (
		formatURL  string
		format     model.Format
		inspectErr error
	)
	for _, candidate := range candidates {
		formatURL, format, err = inspectDirectMedia(ctx, client, candidate, pageURL)
		if err == nil {
			break
		}
		inspectErr = err
	}
	if inspectErr != nil && format.DirectURL == "" {
		return nil, inspectErr
	}
	metaInfo := genericMediaInfo(info, format, meta)
	metaInfo.ID = "web-" + shortHash(info.URL)
	metaInfo.URL = info.URL
	metaInfo.WebpageURL = pageURL
	metaInfo.Title = firstNonEmpty(meta["og:title"], meta["twitter:title"], metaTitle(string(body)), titleFromURL(info.URL))
	metaInfo.Description = firstNonEmpty(meta["og:description"], meta["twitter:description"])
	metaInfo.Uploader = firstNonEmpty(meta["og:site_name"], meta["twitter:site"], hostFor(info.URL))
	metaInfo.Thumbnail = firstNonEmpty(meta["og:image"], meta["twitter:image"])
	if metaInfo.Thumbnail != "" {
		metaInfo.Thumbnail = resolveReference(pageURL, metaInfo.Thumbnail)
	}
	metaInfo.Platform = info.Platform
	metaInfo.Extractor = "generic"
	metaInfo.Type = "video"
	metaInfo.Formats = []model.Format{format}
	metaInfo.IsLive = false
	metaInfo.PlaylistCount = 0
	_ = formatURL
	return &analyzed{Info: metaInfo, client: client}, nil
}

func genericFormatFromResponse(resp *http.Response, info urlinfo.Info, directURL string, headers map[string]string) (model.Format, bool) {
	contentType := mediaType(resp.Header.Get("Content-Type"))
	ext, hasVideo, hasAudio := mediaTypeInfo(contentType)
	if ext == "" {
		ext = mediaExtFromPath(resp.Request.URL.Path)
	}
	if ext == "" && directURL != "" {
		if u, err := url.Parse(directURL); err == nil {
			ext = mediaExtFromPath(u.Path)
		}
	}
	ext = safeMediaExt(ext)
	if ext == "" {
		return model.Format{}, false
	}
	if hlsExts["."+ext] || contentType == "application/vnd.apple.mpegurl" || contentType == "application/x-mpegurl" || contentType == "application/dash+xml" {
		return model.Format{}, false
	}
	size := resp.ContentLength
	if size < 0 {
		size = 0
	}
	if !hasVideo && !hasAudio {
		hasVideo, hasAudio = mediaFlagsForExt(ext)
	}
	format := model.Format{
		ID:             "source",
		Ext:            ext,
		Container:      ext,
		Protocol:       "https",
		Filesize:       size,
		HasVideo:       hasVideo,
		HasAudio:       hasAudio,
		DirectURL:      directURL,
		RequestHeaders: headers,
	}
	if u, err := url.Parse(directURL); err == nil {
		format.Protocol = strings.ToLower(u.Scheme)
	}
	return format, true
}

func genericMediaInfo(info urlinfo.Info, format model.Format, meta map[string]string) *model.MediaInfo {
	id := shortHash(info.URL)
	title := ""
	if meta == nil {
		meta = map[string]string{}
	}
	title = firstNonEmpty(meta["og:title"], meta["twitter:title"])
	if title == "" {
		title = titleFromURL(info.URL)
	}
	return &model.MediaInfo{
		Type:        "video",
		ID:          id,
		URL:         info.URL,
		WebpageURL:  info.URL,
		Platform:    info.Platform,
		Extractor:   "generic",
		Title:       title,
		Description: firstNonEmpty(meta["og:description"], meta["twitter:description"]),
		Uploader:    firstNonEmpty(meta["og:site_name"], meta["twitter:site"], hostFor(info.URL)),
		Thumbnail:   firstNonEmpty(meta["og:image"], meta["twitter:image"]),
		Formats:     []model.Format{format},
	}
}

func inspectDirectMedia(ctx context.Context, client *http.Client, rawURL, referer string) (string, model.Format, error) {
	headers := genericHeaders(referer)
	resp, err := doRequest(ctx, client, http.MethodHead, rawURL, headers)
	if err == nil {
		defer resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if format, ok := genericFormatFromResponse(resp, urlinfo.Info{URL: rawURL}, resp.Request.URL.String(), map[string]string{"Referer": referer}); ok {
				format.RequestHeaders = map[string]string{"Referer": referer}
				return resp.Request.URL.String(), format, nil
			}
		}
	}
	resp, err = doRequest(ctx, client, http.MethodGet, rawURL, headers)
	if err != nil {
		return "", model.Format{}, fmt.Errorf("media lookup failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", model.Format{}, statusError(resp, body)
	}
	format, ok := genericFormatFromResponse(resp, urlinfo.Info{URL: rawURL}, resp.Request.URL.String(), map[string]string{"Referer": referer})
	if !ok {
		return "", model.Format{}, errors.New("that page's video metadata doesn't point at a direct media file")
	}
	format.RequestHeaders = map[string]string{"Referer": referer}
	return resp.Request.URL.String(), format, nil
}

func isDirectMediaType(contentType, pathValue string) bool {
	if strings.HasPrefix(contentType, "video/") || strings.HasPrefix(contentType, "audio/") {
		return true
	}
	if contentType != "" && contentType != "application/octet-stream" {
		return false
	}
	return mediaExtFromPath(pathValue) != ""
}

func mediaType(value string) string {
	mt, _, err := mime.ParseMediaType(value)
	if err != nil {
		return strings.ToLower(strings.TrimSpace(strings.Split(value, ";")[0]))
	}
	return strings.ToLower(mt)
}

func mediaTypeInfo(contentType string) (string, bool, bool) {
	switch contentType {
	case "video/mp4":
		return "mp4", true, true
	case "video/webm":
		return "webm", true, true
	case "video/quicktime":
		return "mov", true, true
	case "video/x-matroska":
		return "mkv", true, true
	case "video/x-msvideo":
		return "avi", true, true
	case "audio/mpeg":
		return "mp3", false, true
	case "audio/mp4":
		return "m4a", false, true
	case "audio/x-m4a":
		return "m4a", false, true
	case "audio/webm":
		return "webm", false, true
	case "audio/ogg", "application/ogg":
		return "ogg", false, true
	case "audio/opus":
		return "opus", false, true
	case "audio/wav", "audio/x-wav":
		return "wav", false, true
	case "audio/flac", "audio/x-flac":
		return "flac", false, true
	}
	return "", false, false
}

func mediaExtFromPath(pathValue string) string {
	ext := strings.ToLower(path.Ext(pathValue))
	if !mediaExts[ext] {
		return ""
	}
	return strings.TrimPrefix(ext, ".")
}

func genericPageMediaCandidates(meta map[string]string, body, pageURL string) []string {
	var out []string
	for _, key := range []string{"og:video:secure_url", "og:video:url", "og:video", "twitter:player:stream"} {
		if value := strings.TrimSpace(meta[key]); value != "" {
			value = resolveReference(pageURL, value)
			if value != "" {
				out = append(out, value)
			}
		}
	}
	if match := sourceRE.FindStringSubmatch(body); len(match) > 1 {
		value := resolveReference(pageURL, stdhtml.UnescapeString(strings.TrimSpace(match[1])))
		if value != "" {
			out = append(out, value)
		}
	}
	return out
}

func pageMetadata(body string) map[string]string {
	out := map[string]string{}
	for _, tag := range metaTagRE.FindAllString(body, -1) {
		attrs := parseAttributes(tag)
		name := firstNonEmpty(attrs["property"], attrs["name"], attrs["itemprop"])
		content := attrs["content"]
		if name != "" && content != "" {
			out[strings.ToLower(name)] = content
		}
	}
	return out
}

func parseAttributes(tag string) map[string]string {
	out := map[string]string{}
	for _, match := range attrRE.FindAllStringSubmatch(tag, -1) {
		if len(match) < 6 {
			continue
		}
		value := firstNonEmpty(match[3], match[4], match[5])
		out[strings.ToLower(match[1])] = stdhtml.UnescapeString(value)
	}
	return out
}

func metaTitle(body string) string {
	match := titleRE.FindStringSubmatch(body)
	if len(match) > 1 {
		return strings.TrimSpace(stdhtml.UnescapeString(match[1]))
	}
	return ""
}

func resolveReference(base, ref string) string {
	if strings.TrimSpace(ref) == "" {
		return ""
	}
	baseURL, err := url.Parse(base)
	if err != nil {
		return ref
	}
	refURL, err := url.Parse(ref)
	if err != nil {
		return ref
	}
	return baseURL.ResolveReference(refURL).String()
}

func titleFromURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "Untitled media"
	}
	base := path.Base(strings.TrimSuffix(u.Path, "/"))
	base = strings.TrimSuffix(base, path.Ext(base))
	base = strings.ReplaceAll(stdhtml.UnescapeString(base), "+", " ")
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == "/" {
		return firstNonEmpty(hostFor(raw), "Untitled media")
	}
	return base
}

func hostFor(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:6])
}

func maxInt64(value, fallback int64) int64 {
	if value < 0 {
		return fallback
	}
	return value
}

func genericHeaders(referer string) map[string]string {
	headers := platformHeaders()
	headers["Accept"] = "*/*"
	if referer != "" {
		headers["Referer"] = referer
	}
	return headers
}

func mediaFlagsForExt(ext string) (bool, bool) {
	switch strings.ToLower(strings.TrimPrefix(ext, ".")) {
	case "mp3", "m4a", "aac", "ogg", "oga", "opus", "wav", "flac":
		return false, true
	default:
		return true, true
	}
}
