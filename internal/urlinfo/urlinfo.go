// Package urlinfo recognises and normalises the links Mediapump supports.
package urlinfo

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
)

type Kind string

const (
	KindVideo    Kind = "video"
	KindPlaylist Kind = "playlist"
	KindChannel  Kind = "channel"
	KindGeneric  Kind = "generic"
)

const (
	PlatformYouTube   = "YouTube"
	PlatformTikTok    = "TikTok"
	PlatformInstagram = "Instagram"
	PlatformGeneric   = "Web"
)

type Info struct {
	Kind       Kind
	URL        string
	VideoID    string
	PlaylistID string
	ChannelID  string
	Handle     string
	IsShort    bool
	Platform   string
}

// Options controls optional extraction support. Generic URLs are disabled by
// default and are intended for explicit development or lab use.
type Options struct {
	AllowGeneric bool
}

var (
	videoIDRE     = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	listIDRE      = regexp.MustCompile(`^[A-Za-z0-9_-]{10,80}$`)
	channelIDRE   = regexp.MustCompile(`^UC[A-Za-z0-9_-]{20,}$`)
	handleRE      = regexp.MustCompile(`^@[A-Za-z0-9._-]{2,100}$`)
	legacyNameRE  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	tikTokIDRE    = regexp.MustCompile(`^[0-9]{8,30}$`)
	instagramIDRE = regexp.MustCompile(`^[A-Za-z0-9_-]{5,32}$`)
	channelTabs   = map[string]bool{"videos": true, "shorts": true, "live": true, "streams": true, "playlists": true, "podcasts": true, "releases": true, "featured": true, "about": true}
)

// Detect recognises supported URLs with generic media handling disabled.
func Detect(raw string) (Info, error) {
	return DetectWith(raw, Options{})
}

// DetectWith recognises YouTube, TikTok, and Instagram links. Generic HTTP(S)
// media URLs require an explicit AllowGeneric option.
func DetectWith(raw string, opts Options) (Info, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Info{}, errors.New("Paste a YouTube, TikTok, or Instagram link to continue.")
	}
	if len(raw) > 2048 {
		return Info{}, errors.New("That link is too long.")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return Info{}, errors.New("That doesn't look like a valid link.")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return Info{}, errors.New("Only http and https links are supported.")
	}
	if u.User != nil {
		return Info{}, errors.New("Links with embedded credentials are not supported.")
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	switch host {
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com", "youtube-nocookie.com", "www.youtube-nocookie.com":
		return detectYouTube(u)
	case "youtu.be", "www.youtu.be":
		segments := splitPath(u.Path)
		if len(segments) != 1 || !videoIDRE.MatchString(segments[0]) {
			return Info{}, errors.New("That YouTube short link is missing a valid video ID.")
		}
		return videoInfo(segments[0], false), nil
	case "tiktok.com", "www.tiktok.com", "m.tiktok.com", "vm.tiktok.com", "vt.tiktok.com":
		return detectTikTok(u, host)
	case "instagram.com", "www.instagram.com", "m.instagram.com", "instagr.am", "www.instagr.am", "m.instagr.am":
		return detectInstagram(u, host)
	default:
		if opts.AllowGeneric {
			clean := *u
			clean.Fragment = ""
			return Info{Kind: KindGeneric, URL: clean.String(), Platform: strings.TrimPrefix(host, "www.")}, nil
		}
		return Info{}, errors.New("Mediapump supports YouTube, TikTok, and Instagram links. Other sources are on the roadmap.")
	}
}

func detectYouTube(u *url.URL) (Info, error) {
	segments := splitPath(u.Path)
	if len(segments) == 0 {
		return Info{}, errors.New("Use a link to a video, playlist, or channel.")
	}
	switch segments[0] {
	case "watch":
		v := u.Query().Get("v")
		if v == "" {
			if list := u.Query().Get("list"); list != "" {
				return playlistInfo(list)
			}
			return Info{}, errors.New("That watch link is missing its video ID.")
		}
		if !videoIDRE.MatchString(v) {
			return Info{}, errors.New("That watch link has an invalid video ID.")
		}
		return videoInfo(v, false), nil
	case "shorts", "embed", "live", "v", "e":
		if len(segments) < 2 || !videoIDRE.MatchString(segments[1]) {
			return Info{}, errors.New("That link is missing a valid video ID.")
		}
		return videoInfo(segments[1], segments[0] == "shorts"), nil
	case "playlist":
		list := u.Query().Get("list")
		if list == "" {
			return Info{}, errors.New("That playlist link is missing its list ID.")
		}
		return playlistInfo(list)
	case "channel":
		if len(segments) < 2 || !channelIDRE.MatchString(segments[1]) {
			return Info{}, errors.New("That channel link has an invalid channel ID.")
		}
		return channelInfo(segments[1], "", segments[2:])
	case "c", "user":
		if len(segments) < 2 || !legacyNameRE.MatchString(segments[1]) {
			return Info{}, errors.New("That channel link is incomplete.")
		}
		tab := firstTab(segments[2:])
		return Info{Kind: KindChannel, URL: canonicalChannelPath("/"+segments[0]+"/"+segments[1], tab), Platform: PlatformYouTube}, nil
	default:
		if strings.HasPrefix(segments[0], "@") {
			if !handleRE.MatchString(segments[0]) {
				return Info{}, errors.New("That channel handle is invalid.")
			}
			return channelInfo("", segments[0], segments[1:])
		}
		if segments[0] == "feed" || segments[0] == "results" {
			return Info{}, errors.New("That YouTube page isn't a downloadable video, playlist, or channel.")
		}
		return Info{}, errors.New("That YouTube page isn't a downloadable video, playlist, or channel.")
	}
}

func detectTikTok(u *url.URL, host string) (Info, error) {
	segments := splitPath(u.Path)
	if host == "vm.tiktok.com" || host == "vt.tiktok.com" {
		if len(segments) == 0 {
			return Info{}, errors.New("That TikTok short link is incomplete.")
		}
		clean := *u
		clean.Scheme = "https"
		clean.Host = host
		clean.Fragment = ""
		clean.RawQuery = ""
		return Info{Kind: KindVideo, URL: clean.String(), Platform: PlatformTikTok, IsShort: true}, nil
	}
	var id string
	switch {
	case len(segments) >= 3 && strings.HasPrefix(segments[0], "@") && segments[1] == "video":
		id = segments[2]
	case len(segments) >= 2 && segments[0] == "t":
		clean := *u
		clean.Scheme = "https"
		clean.Host = "www.tiktok.com"
		clean.Fragment = ""
		clean.RawQuery = ""
		return Info{Kind: KindVideo, URL: clean.String(), Platform: PlatformTikTok, IsShort: true}, nil
	case len(segments) >= 2 && segments[0] == "v":
		id = strings.TrimSuffix(segments[1], ".html")
	case len(segments) >= 3 && segments[0] == "embed" && segments[1] == "v2":
		id = segments[2]
	}
	if id != "" {
		if !tikTokIDRE.MatchString(id) {
			return Info{}, errors.New("That TikTok link has an invalid video ID.")
		}
		canonical := "https://www.tiktok.com/@i/video/" + id
		if len(segments) >= 3 && strings.HasPrefix(segments[0], "@") && segments[1] == "video" {
			clean := *u
			clean.Scheme = "https"
			clean.Host = "www.tiktok.com"
			clean.Fragment = ""
			clean.RawQuery = ""
			canonical = clean.String()
		}
		return Info{Kind: KindVideo, URL: canonical, VideoID: id, Platform: PlatformTikTok}, nil
	}
	if len(segments) == 0 {
		return Info{}, errors.New("Use a link to a TikTok video.")
	}
	if strings.HasPrefix(segments[0], "@") {
		return Info{}, errors.New("That is a TikTok profile. Use a link to a video instead.")
	}
	return Info{}, errors.New("That TikTok link doesn't contain a video ID.")
}

func detectInstagram(u *url.URL, host string) (Info, error) {
	segments := splitPath(u.Path)
	if len(segments) == 0 {
		return Info{}, errors.New("Use a link to an Instagram post or reel.")
	}
	var id string
	switch segments[0] {
	case "p", "reel", "reels", "tv":
		if len(segments) < 2 {
			return Info{}, errors.New("That Instagram link is missing its post ID.")
		}
		id = segments[1]
	default:
		return Info{}, errors.New("Use a link to an Instagram post or reel.")
	}
	if !instagramIDRE.MatchString(id) {
		return Info{}, errors.New("That Instagram link has an invalid post ID.")
	}
	_ = host
	return Info{
		Kind: KindVideo, URL: "https://www.instagram.com/p/" + id + "/",
		VideoID: id, Platform: PlatformInstagram,
	}, nil
}

func videoInfo(id string, isShort bool) Info {
	u := "https://www.youtube.com/watch?v=" + url.QueryEscape(id)
	if isShort {
		u = "https://www.youtube.com/shorts/" + id
	}
	return Info{Kind: KindVideo, URL: u, VideoID: id, IsShort: isShort, Platform: PlatformYouTube}
}

func playlistInfo(list string) (Info, error) {
	if !listIDRE.MatchString(list) {
		return Info{}, errors.New("That playlist link has an invalid list ID.")
	}
	return Info{Kind: KindPlaylist, URL: "https://www.youtube.com/playlist?list=" + url.QueryEscape(list), PlaylistID: list, Platform: PlatformYouTube}, nil
}

func channelInfo(channelID, handle string, rest []string) (Info, error) {
	tab := firstTab(rest)
	var base string
	if handle != "" {
		base = "/" + handle
	} else {
		base = "/channel/" + channelID
	}
	return Info{
		Kind: KindChannel, URL: canonicalChannelPath(base, tab), ChannelID: channelID, Handle: handle, Platform: PlatformYouTube,
	}, nil
}

func firstTab(rest []string) string {
	if len(rest) > 0 && channelTabs[rest[0]] && rest[0] != "featured" && rest[0] != "about" {
		return rest[0]
	}
	return ""
}

func canonicalChannelPath(base, tab string) string {
	if tab == "" {
		return "https://www.youtube.com" + base
	}
	return "https://www.youtube.com" + base + "/" + tab
}

func splitPath(p string) []string {
	var out []string
	for _, s := range strings.Split(p, "/") {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// IsYouTube reports whether a link resolves to YouTube's supported hosts.
func IsYouTube(raw string) bool {
	info, err := Detect(raw)
	return err == nil && info.Platform == PlatformYouTube
}

// PlatformFor returns the folder-safe platform label for a supported or generic
// link. Unsupported links return an empty string.
func PlatformFor(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "://") && trimmed != "" {
		trimmed = "https://" + trimmed
	}
	if u, err := url.Parse(trimmed); err == nil && u.Hostname() != "" {
		host := strings.ToLower(strings.TrimPrefix(strings.TrimSuffix(u.Hostname(), "."), "www."))
		switch {
		case host == "youtube.com", host == "m.youtube.com", host == "music.youtube.com", host == "youtube-nocookie.com", host == "youtu.be":
			return PlatformYouTube
		case host == "tiktok.com", host == "m.tiktok.com", host == "vm.tiktok.com", host == "vt.tiktok.com":
			return PlatformTikTok
		case host == "instagram.com", host == "m.instagram.com", host == "instagr.am", host == "m.instagr.am":
			return PlatformInstagram
		}
	}
	info, err := DetectWith(raw, Options{AllowGeneric: true})
	if err != nil {
		return ""
	}
	return info.Platform
}

// IsPlaylistEntryShort reports whether a video URL points at a YouTube Short.
func IsPlaylistEntryShort(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return len(splitPath(u.Path)) > 0 && splitPath(u.Path)[0] == "shorts"
}

// SplitURLs extracts candidate links from free-form paste input. Commas and
// semicolons are treated as separators; query strings remain intact.
func SplitURLs(input string) []string {
	fields := strings.FieldsFunc(input, func(r rune) bool {
		return r == '\n' || r == '\r' || r == '\t' || r == ' ' || r == ','
	})
	seen := map[string]bool{}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.TrimSpace(strings.Trim(f, "<>\"'"))
		f = strings.TrimRight(f, ".;)")
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, f)
	}
	return out
}

// NormalizeForDownload canonicalises a URL for a job. It tolerates URLs that
// were already normalised earlier in the pipeline.
func NormalizeForDownload(raw string, opts Options) (Info, error) {
	return DetectWith(raw, opts)
}
