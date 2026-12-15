// Package security holds daemon credentials and signed browser session helpers.
package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	SessionCookieName = "mp_session"
	SessionLifetime   = 30 * 24 * time.Hour
	CSRFHeader        = "X-Mediapump-CSRF"
)

// Secrets are generated once per data directory. The bearer token lets CLI tools
// and future remote clients call the API; the session key signs browser cookies.
type Secrets struct {
	APIToken   string `json:"apiToken"`
	SessionKey string `json:"sessionKey"`
	CreatedAt  string `json:"createdAt"`
}

// LoadOrCreateSecrets reads secrets.json or creates a fresh owner-only file.
func LoadOrCreateSecrets(path string) (Secrets, error) {
	if b, err := os.ReadFile(path); err == nil {
		var s Secrets
		if err := json.Unmarshal(b, &s); err == nil && len(s.APIToken) >= 32 && len(s.SessionKey) >= 32 {
			_ = os.Chmod(path, 0o600)
			return s, nil
		}
	}
	token, err := randomHex(32)
	if err != nil {
		return Secrets{}, err
	}
	sessionKey, err := randomHex(32)
	if err != nil {
		return Secrets{}, err
	}
	s := Secrets{APIToken: token, SessionKey: sessionKey, CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return Secrets{}, err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return Secrets{}, err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return Secrets{}, err
	}
	if err := os.Rename(tmp, path); err != nil {
		return Secrets{}, err
	}
	_ = os.Chmod(path, 0o600)
	return s, nil
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// BearerToken extracts a bearer token from an Authorization header.
func BearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) > len(prefix) && strings.EqualFold(header[:len(prefix)], prefix) {
		return strings.TrimSpace(header[len(prefix):])
	}
	return ""
}

// TokenMatches compares tokens in constant time.
func TokenMatches(candidate, expected string) bool {
	if candidate == "" || expected == "" || len(candidate) != len(expected) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(expected)) == 1
}

// NewSessionValue returns a signed, expiring session cookie value.
func NewSessionValue(sessionKey string, now time.Time, lifetime time.Duration) string {
	exp := now.Add(lifetime).Unix()
	payload := strconv.FormatInt(exp, 10)
	return payload + "." + sign(sessionKey, payload)
}

// ValidateSessionValue verifies the signature and expiry of a session value.
func ValidateSessionValue(sessionKey, value string, now time.Time) bool {
	payload, sig, ok := strings.Cut(value, ".")
	if !ok {
		return false
	}
	expected := sign(sessionKey, payload)
	if subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) != 1 {
		return false
	}
	exp, err := strconv.ParseInt(payload, 10, 64)
	if err != nil || now.Unix() >= exp {
		return false
	}
	return true
}

func sign(sessionKey, payload string) string {
	mac := hmac.New(sha256.New, []byte(sessionKey))
	mac.Write([]byte("mediapump-session:"))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// IsLoopbackHost reports whether a Host header names the local machine.
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(host)
	if h, _, err := splitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1" || strings.HasSuffix(host, ".localhost")
}

func splitHostPort(hostport string) (string, string, error) {
	if strings.HasPrefix(hostport, "[") {
		end := strings.LastIndex(hostport, "]")
		if end < 0 {
			return "", "", errors.New("invalid host")
		}
		return hostport[1:end], hostport[end+1:], nil
	}
	if i := strings.LastIndex(hostport, ":"); i >= 0 && strings.Count(hostport, ":") == 1 {
		return hostport[:i], hostport[i+1:], nil
	}
	return hostport, "", nil
}

// SameOrigin checks an Origin header against the request's own host.
func SameOrigin(origin, host string) bool {
	origin = strings.TrimSpace(origin)
	if origin == "" {
		return true
	}
	u, err := parseOrigin(origin)
	if err != nil {
		return false
	}
	return strings.EqualFold(u, host)
}

func parseOrigin(origin string) (string, error) {
	const prefix = "https://"
	rest := ""
	switch {
	case strings.HasPrefix(origin, prefix):
		rest = origin[len(prefix):]
	case strings.HasPrefix(origin, "http://"):
		rest = origin[len("http://"):]
	default:
		return "", errors.New("invalid origin")
	}
	if strings.ContainsAny(rest, "/?#@") {
		return "", errors.New("invalid origin")
	}
	return rest, nil
}

// SessionCookieOptions returns attributes shared by the API's Set-Cookie calls.
func SessionCookieOptions(secure bool) string {
	attrs := "; Path=/; HttpOnly; SameSite=Strict; Max-Age=" + strconv.Itoa(int(SessionLifetime.Seconds()))
	if secure {
		attrs += "; Secure"
	}
	return attrs
}

// ModeString makes it easy to log file modes without leaking data.
func ModeString(info os.FileInfo) string {
	if info == nil {
		return "missing"
	}
	return fmt.Sprintf("%04o", info.Mode().Perm())
}
