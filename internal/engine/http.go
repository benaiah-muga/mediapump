package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/redact"
)

// browserUserAgent is a stable, current Chromium user agent. Several public
// media pages return a browser-shaped HTML document only when a conventional
// desktop user agent is present. It is not used to bypass authentication.
const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/138.0.0.0 Safari/537.36"

func newHTTPClient(cookies []*http.Cookie) *http.Client {
	jar, _ := cookiejar.New(nil)
	if jar != nil {
		seedCookies(jar, cookies)
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = 30 * time.Second
	transport.TLSHandshakeTimeout = 15 * time.Second
	transport.ExpectContinueTimeout = 2 * time.Second
	return &http.Client{Jar: jar, Transport: transport}
}

func seedCookies(jar http.CookieJar, cookies []*http.Cookie) {
	for _, c := range cookies {
		if c == nil || c.Name == "" || c.Domain == "" {
			continue
		}
		cc := *c
		if cc.Path == "" {
			cc.Path = "/"
		}
		host := strings.TrimPrefix(cc.Domain, ".")
		if host == "" {
			continue
		}
		jar.SetCookies(&url.URL{Scheme: "https", Host: host, Path: "/"}, []*http.Cookie{&cc})
	}
}

func platformHeaders() map[string]string {
	return map[string]string{
		"User-Agent":                browserUserAgent,
		"Accept":                    "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8",
		"Accept-Language":           "en-US,en;q=0.9",
		"Cache-Control":             "max-age=0",
		"Upgrade-Insecure-Requests": "1",
	}
}

func requestHeaders(extra map[string]string) map[string]string {
	headers := platformHeaders()
	for k, v := range extra {
		headers[k] = v
	}
	return headers
}

func doRequest(ctx context.Context, client *http.Client, method, rawURL string, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, sanitizeRequestError(rawURL, err)
	}
	return resp, nil
}

func sanitizeRequestError(rawURL string, err error) error {
	safeURL := redact.URL(rawURL)
	if errors.Is(err, context.Canceled) {
		return context.Canceled
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("request to %s timed out: %w", safeURL, context.DeadlineExceeded)
	}
	var transportErr *url.Error
	if errors.As(err, &transportErr) {
		detail := redact.URLsInText(strings.TrimSpace(transportErr.Err.Error()))
		if detail == "" {
			detail = "request failed"
		}
		return fmt.Errorf("%s %s: %s", transportErr.Op, safeURL, detail)
	}
	detail := strings.TrimSpace(redact.URLsInText(err.Error()))
	if detail == "" {
		detail = "request failed"
	}
	return fmt.Errorf("request to %s failed: %s", safeURL, detail)
}

func fetchText(ctx context.Context, client *http.Client, rawURL string, headers map[string]string, limit int64) (string, error) {
	resp, err := doRequest(ctx, client, http.MethodGet, rawURL, headers)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", statusError(resp, body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if int64(len(data)) > limit {
		return "", fmt.Errorf("%s returned a page larger than %d bytes", safeHost(rawURL), limit)
	}
	return string(data), nil
}

func statusError(resp *http.Response, body []byte) error {
	detail := strings.TrimSpace(redact.URLsInText(string(body)))
	if len(detail) > 300 {
		detail = detail[:300]
	}
	detail = strings.Join(strings.Fields(detail), " ")
	if detail == "" {
		return fmt.Errorf("%s returned HTTP %d", safeHost(resp.Request.URL.String()), resp.StatusCode)
	}
	return fmt.Errorf("%s returned HTTP %d: %s", safeHost(resp.Request.URL.String()), resp.StatusCode, detail)
}

func safeHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "remote server"
	}
	return u.Host
}

func statusIs(resp *http.Response, code int) bool { return resp.StatusCode == code }

func isContextErr(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
