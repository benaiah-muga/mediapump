// Package imageproxy fetches thumbnails from allowlisted media-platform image
// hosts so the PWA never has to make third-party requests. Responses are cached
// in the daemon data directory.
package imageproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var ErrNotAllowed = errors.New("image host is not allowlisted")

var allowedHosts = map[string]bool{
	"i.ytimg.com":               true,
	"i9.ytimg.com":              true,
	"img.youtube.com":           true,
	"yt3.ggpht.com":             true,
	"yt3.googleusercontent.com": true,
}

func hostAllowed(raw string) bool {
	host := strings.ToLower(strings.TrimSuffix(raw, "."))
	if allowedHosts[host] {
		return true
	}
	switch {
	case strings.HasSuffix(host, ".cdninstagram.com"):
		return true
	case strings.HasSuffix(host, ".tiktokcdn.com"), strings.HasSuffix(host, ".tiktokcdn-us.com"):
		return true
	case strings.HasSuffix(host, ".fbcdn.net") && (strings.HasPrefix(host, "scontent") || strings.HasPrefix(host, "instagram.")):
		return true
	}
	return false
}

type Cache struct {
	dir    string
	client *http.Client
}

func New(cacheDir string) *Cache {
	dir := filepath.Join(cacheDir, "thumbs")
	c := &Cache{dir: dir}
	c.client = &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			if req.URL.Scheme != "https" || !hostAllowed(req.URL.Hostname()) {
				return ErrNotAllowed
			}
			return nil
		},
	}
	return c
}

func validate(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, ErrNotAllowed
	}
	if u.User != nil {
		return nil, ErrNotAllowed
	}
	if !hostAllowed(u.Hostname()) {
		return nil, ErrNotAllowed
	}
	return u, nil
}

func (c *Cache) cachePath(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:])+".img")
}

// Fetch returns image bytes and content type, using the on-disk cache when present.
func (c *Cache) Fetch(ctx context.Context, raw string) ([]byte, string, error) {
	u, err := validate(raw)
	if err != nil {
		return nil, "", err
	}
	path := c.cachePath(raw)
	if b, err := os.ReadFile(path); err == nil && len(b) > 0 {
		return b, http.DetectContentType(b), nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mediapump/0.2 (local media manager)")
	req.Header.Set("Accept", "image/avif,image/webp,image/png,image/jpeg,image/*;q=0.8")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("thumbnail host returned HTTP %d", resp.StatusCode)
	}
	const maxBytes = 10 << 20
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) > maxBytes {
		return nil, "", errors.New("thumbnail is too large")
	}
	contentType := http.DetectContentType(data)
	if !strings.HasPrefix(contentType, "image/") {
		return nil, "", errors.New("response was not an image")
	}
	if err := os.MkdirAll(c.dir, 0o755); err != nil {
		return nil, "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return nil, "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return nil, "", err
	}
	return data, contentType, nil
}
