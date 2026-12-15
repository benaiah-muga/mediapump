// Package organizer builds safe, predictable output folders and filename templates.
package organizer

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/benaiah/mediapump/internal/config"
	"github.com/benaiah/mediapump/internal/model"
)

var reservedNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true, "COM1": true, "COM2": true, "COM3": true,
	"COM4": true, "COM5": true, "COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true, "LPT6": true,
	"LPT7": true, "LPT8": true, "LPT9": true,
}

// SafeSegment makes a folder name safe on Windows, macOS, and Linux.
func SafeSegment(in, fallback string) string {
	in = strings.TrimSpace(in)
	var b strings.Builder
	for _, r := range in {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' || unicode.IsControl(r) {
			b.WriteRune(' ')
			continue
		}
		b.WriteRune(r)
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.TrimRight(out, ". ")
	if out == "" || out == "." || out == ".." {
		out = fallback
	}
	if len([]rune(out)) > 100 {
		out = string([]rune(out)[:100])
		out = strings.TrimRight(out, ". ")
	}
	if reservedNames[strings.ToUpper(strings.SplitN(out, ".", 2)[0])] {
		out = "_" + out
	}
	if out == "" {
		out = fallback
	}
	return out
}

// PrepareFilenameTemplate ensures a template has an extension and a stable ID so
// that two videos with the same title never overwrite each other.
func PrepareFilenameTemplate(template string) (string, error) {
	t := strings.TrimSpace(template)
	if err := config.ValidateFilenameTemplate(t); err != nil {
		return "", err
	}
	if !strings.Contains(t, "%(id)s") {
		t = strings.TrimSuffix(t, ".%(ext)s") + " [%(id)s].%(ext)s"
	}
	return t, nil
}

// Platform returns a short platform folder for supported URLs.
func Platform(rawURL string) string {
	if isYouTube(rawURL) {
		return "YouTube"
	}
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		return SafeSegment(strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."), "Web")
	}
	return "Web"
}

func isYouTube(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	h = strings.TrimPrefix(h, "www.")
	h = strings.TrimPrefix(h, "m.")
	h = strings.TrimPrefix(h, "music.")
	return h == "youtube.com" || h == "youtu.be" || h == "youtube-nocookie.com"
}

// FolderParts resolves the configured organization rules into relative directories.
func FolderParts(req model.JobRequest, tokens []string, now time.Time) []string {
	var parts []string
	for _, token := range tokens {
		switch token {
		case "platform":
			parts = append(parts, Platform(req.URL))
		case "channel":
			if p := SafeSegment(req.Uploader, ""); p != "" {
				parts = append(parts, p)
			}
		case "category":
			if p := SafeSegment(req.Category, ""); p != "" {
				parts = append(parts, p)
			}
		case "playlist":
			if p := SafeSegment(req.PlaylistTitle, ""); p != "" {
				parts = append(parts, "Playlists", p)
			}
		case "date":
			parts = append(parts, now.Local().Format("2006-01-02"))
		case "format":
			if req.AudioOnly {
				parts = append(parts, "Audio")
				fmtName := strings.ToUpper(strings.TrimSpace(req.AudioFormat))
				if fmtName == "" || fmtName == "ORIGINAL" {
					fmtName = "ORIGINAL"
				}
				parts = append(parts, SafeSegment(fmtName, "Original"))
			} else {
				parts = append(parts, "Video")
			}
		}
	}
	return parts
}

// DestinationDir resolves the final absolute output directory and creates nothing.
func DestinationDir(root string, req model.JobRequest, tokens []string, now time.Time) (string, error) {
	root = config.ExpandPath(root)
	if !filepath.IsAbs(root) {
		return "", errors.New("download directory must be absolute")
	}
	parts := []string{root}
	if strings.TrimSpace(req.Destination) != "" {
		if err := config.ValidateRelativeDir(req.Destination); err != nil {
			return "", err
		}
		parts = append(parts, strings.Split(filepath.ToSlash(req.Destination), "/")...)
	}
	parts = append(parts, FolderParts(req, tokens, now)...)
	dir := filepath.Join(parts...)
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", errors.New("resolved folder escapes the download directory")
	}
	return dir, nil
}

// RelativeDisplay renders the destination relative to the download root for previews.
func RelativeDisplay(root, dir string) string {
	rel, err := filepath.Rel(root, dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return dir
	}
	if rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

// SafeJoin resolves a relative path under base and rejects traversal or escapes.
func SafeJoin(base, rel string) (string, error) {
	base = filepath.Clean(base)
	if strings.ContainsRune(rel, '\x00') {
		return "", errors.New("path contains a null byte")
	}
	rel = strings.TrimPrefix(strings.ReplaceAll(rel, "\\", "/"), "/")
	joined := filepath.Join(base, filepath.FromSlash(rel))
	r, err := filepath.Rel(base, joined)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path %q escapes its root", rel)
	}
	return joined, nil
}

// Within reports whether target is inside base (or equals it when allowEqual).
func Within(base, target string, allowEqual bool) bool {
	base = filepath.Clean(base)
	target = filepath.Clean(target)
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return allowEqual
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
