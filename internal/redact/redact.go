// Package redact removes credentials and signed query material from URLs before
// they appear in errors, logs, or durable job details.
package redact

import (
	"net/url"
	"regexp"
	"strings"
)

var urlRE = regexp.MustCompile(`(?i)https?://[^\s"'<>]+`)

// URLsInText replaces every HTTP(S) URL in text with a safe scheme, host, and
// path. Userinfo, query strings, and fragments are discarded.
func URLsInText(text string) string {
	return urlRE.ReplaceAllStringFunc(text, func(raw string) string {
		return URL(raw)
	})
}

// URL returns a safe form of one HTTP(S) URL. Invalid or non-HTTP URLs are
// replaced with a fixed marker so signed material can never pass through.
func URL(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "[redacted URL]"
	}
	u.User = nil
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}
