// Package urlinfo recognises and normalises the URLs Mediapump understands.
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

type Info struct {
	Kind       Kind
	URL        string
	VideoID    string
	PlaylistID string
	ChannelID  string
	Handle     string
	IsShort    bool
}

// Options controls optional extraction support. Generic URLs are disabled by
// default and are intended for labs and explicit development builds.
type Options struct {
	AllowGeneric bool
}

var (
	videoIDRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	listIDRE     = regexp.MustCompile(`^[A-Za-z0-9_-]{10,80}$`)
	channelIDRE  = regexp.MustCompile(`^UC[A-Za-z0-9_-]{20,}$`)
	handleRE     = regexp.MustCompile(`^@[A-Za-z0-9._-]{2,100}$`)
	legacyNameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	channelTabs  = map[string]bool{"videos": true, "shorts": true, "live": true, "streams": true, "playlists": true, "podcasts": true, "releases": true, "featured": true, "about": true}
)

// Detect recognises supported YouTube URLs and returns a canonical form.
func Detect(raw string) (Info, error) {
	return DetectWith(raw, Options{})
}

// DetectWith additionally recognises generic HTTP(S) URLs when allowed.
func DetectWith(raw string, opts Options) (Info, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return Info{}, errors.New("Paste a YouTube link to continue.")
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
	host = strings.TrimPrefix(host, "www.")
	host = strings.TrimPrefix(host, "m.")
	host = strings.TrimPrefix(host, "music.")
	switch host {
	case "youtube.com", "youtu.be", "youtube-nocookie.com":
	default:
		if opts.AllowGeneric {
			clean := *u
			clean.Fragment = ""
			return Info{Kind: KindGeneric, URL: clean.String()}, nil
		}
		return Info{}, errors.New("Mediapump currently supports YouTube links. Other sources are on the roadmap.")
	}
	segments := splitPath(u.Path)
	if host == "youtu.be" {
		if len(segments) != 1 || !videoIDRE.MatchString(segments[0]) {
			return Info{}, errors.New("That YouTube short link is missing a valid video ID.")
		}
		return videoInfo(segments[0], false), nil
	}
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
		return Info{Kind: KindChannel, URL: canonicalChannelPath("/"+segments[0]+"/"+segments[1], tab)}, nil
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
		if opts.AllowGeneric {
			clean := *u
			clean.Fragment = ""
			return Info{Kind: KindGeneric, URL: clean.String()}, nil
		}
		return Info{}, errors.New("That YouTube page isn't a downloadable video, playlist, or channel.")
	}
}

func videoInfo(id string, isShort bool) Info {
	u := "https://www.youtube.com/watch?v=" + url.QueryEscape(id)
	if isShort {
		u = "https://www.youtube.com/shorts/" + id
	}
	return Info{Kind: KindVideo, URL: u, VideoID: id, IsShort: isShort}
}

func playlistInfo(list string) (Info, error) {
	if !listIDRE.MatchString(list) {
		return Info{}, errors.New("That playlist link has an invalid list ID.")
	}
	return Info{Kind: KindPlaylist, URL: "https://www.youtube.com/playlist?list=" + url.QueryEscape(list), PlaylistID: list}, nil
}

func channelInfo(channelID, handle string, rest []string) (Info, error) {
	tab := firstTab(rest)
	var base string
	if handle != "" {
		base = "/" + handle
	} else {
		base = "/channel/" + channelID
	}
	return Info{Kind: KindChannel, URL: canonicalChannelPath(base, tab), ChannelID: channelID, Handle: handle}, nil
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
	return err == nil && info.Kind != KindGeneric
}

// IsPlaylistEntryShort reports whether a video URL points at a Short.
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
