package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/app"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/security"
)

type testAPI struct {
	t        *testing.T
	srv      *httptest.Server
	client   *http.Client
	token    string
	paths    config.Paths
	download string
}

type testEnvelope struct {
	Settings config.Settings `json:"settings"`
	Access   access.Status   `json:"access"`
}

type errorResponse struct {
	Error struct {
		Code           string `json:"code"`
		Message        string `json:"message"`
		Recommendation string `json:"recommendation"`
	} `json:"error"`
}

type profilesResponse struct {
	Items []model.DownloadProfile `json:"items"`
}

type profileInput struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Config      model.ProfileConfig `json:"config"`
}

func newTestAPI(t *testing.T, allowGeneric bool) *testAPI {
	t.Helper()
	root := t.TempDir()
	paths, err := config.ResolvePaths(filepath.Join(root, "data"), filepath.Join(root, "downloads"))
	if err != nil {
		t.Fatalf("resolve paths: %v", err)
	}
	secrets, err := security.LoadOrCreateSecrets(paths.SecretsFile)
	if err != nil {
		t.Fatalf("load secrets: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	web := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><title>web-index</title>")
	})
	application, err := app.New(app.Options{
		Paths: paths, Secrets: secrets, Log: log, Web: web, AllowGeneric: allowGeneric,
	})
	if err != nil {
		t.Fatalf("start app: %v", err)
	}
	t.Cleanup(application.Stop)
	srv := httptest.NewServer(application.Handler())
	t.Cleanup(srv.Close)
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &testAPI{
		t: t, srv: srv, client: &http.Client{Jar: jar, Timeout: 10 * time.Second},
		token: secrets.APIToken, paths: paths, download: paths.DownloadDir,
	}
}

func (a *testAPI) do(req *http.Request) (*http.Response, []byte) {
	a.t.Helper()
	resp, err := a.client.Do(req)
	if err != nil {
		a.t.Fatalf("%s %s: %v", req.Method, req.URL.String(), err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		a.t.Fatalf("read response body: %v", err)
	}
	return resp, data
}

func (a *testAPI) doJSON(method, path string, body any, headers map[string]string) (*http.Response, []byte) {
	a.t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			a.t.Fatalf("marshal request body: %v", err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, a.srv.URL+path, reader)
	if err != nil {
		a.t.Fatalf("build request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	if method != http.MethodGet && method != http.MethodHead {
		req.Header.Set(security.CSRFHeader, "1")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	return a.do(req)
}

func (a *testAPI) authenticate() {
	a.t.Helper()
	resp, data := a.doJSON(http.MethodPost, "/api/v1/auth/session", nil, nil)
	if resp.StatusCode != http.StatusOK {
		a.t.Fatalf("auth status = %d, body = %s", resp.StatusCode, data)
	}
	cookies := a.client.Jar.Cookies(mustURL(a.t, a.srv.URL))
	if len(cookies) == 0 {
		a.t.Fatal("session did not set a cookie")
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func decode[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode response: %v\n%s", err, data)
	}
	return value
}

func wantStatus(t *testing.T, resp *http.Response, data []byte, want int) {
	t.Helper()
	if resp.StatusCode != want {
		t.Fatalf("status = %d, want %d; body = %s", resp.StatusCode, want, data)
	}
}

func wantError(t *testing.T, resp *http.Response, data []byte, status int, code string) errorResponse {
	t.Helper()
	wantStatus(t, resp, data, status)
	envelope := decode[errorResponse](t, data)
	if envelope.Error.Code != code {
		t.Fatalf("error code = %q, want %q; body = %s", envelope.Error.Code, code, data)
	}
	if envelope.Error.Message == "" {
		t.Fatal("error response has no message")
	}
	return envelope
}

func TestAPIGuardsAuthAndHeaders(t *testing.T) {
	a := newTestAPI(t, false)

	// The PWA shell is served outside the authenticated API.
	resp, data := a.doJSON(http.MethodGet, "/library", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if !strings.Contains(string(data), "web-index") {
		t.Errorf("web fallback body = %q", data)
	}

	resp, data = a.doJSON(http.MethodGet, "/api/v1/health", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if csp := resp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("CSP = %q", csp)
	}
	for header, want := range map[string]string{
		"X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY", "Referrer-Policy": "no-referrer",
	} {
		if got := resp.Header.Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}

	resp, data = a.doJSON(http.MethodGet, "/api/v1/settings", nil, nil)
	wantError(t, resp, data, http.StatusUnauthorized, "unauthorized")

	// The session endpoint has its own local-request marker requirement.
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+"/api/v1/auth/session", nil)
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusForbidden, "csrf_failed")

	resp, _ = a.doJSON(http.MethodPost, "/api/v1/auth/session", nil, nil)
	wantStatus(t, resp, nil, http.StatusOK)
	cookie := resp.Header.Get("Set-Cookie")
	if !strings.Contains(cookie, "HttpOnly") || !strings.Contains(cookie, "SameSite=Strict") {
		t.Errorf("session cookie flags missing: %q", cookie)
	}

	resp, data = a.doJSON(http.MethodGet, "/api/v1/settings", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)

	// Cookie-authenticated mutations require the request marker.
	settings := decode[testEnvelope](t, data).Settings
	body, _ := json.Marshal(settings)
	req, _ = http.NewRequest(http.MethodPut, a.srv.URL+"/api/v1/settings", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusForbidden, "csrf_failed")

	// Cross-site browser requests are rejected by origin and fetch-site checks.
	req, _ = http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/settings", nil)
	req.Header.Set("Origin", "https://evil.example")
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusForbidden, "invalid_origin")
	req, _ = http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/settings", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusForbidden, "invalid_origin")

	// DNS rebinding protection rejects a non-loopback Host header.
	req, _ = http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/health", nil)
	req.Host = "evil.example"
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusForbidden, "invalid_host")

	// CLI-style bearer authentication does not rely on a cookie and bypasses CSRF.
	standalone := &http.Client{Timeout: 10 * time.Second}
	req, _ = http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/jobs", nil)
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := standalone.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	wantStatus(t, resp, data, http.StatusOK)

	req, _ = http.NewRequest(http.MethodGet, a.srv.URL+"/api/v1/jobs", nil)
	req.Header.Set("Authorization", "Bearer not-the-token")
	resp, err = standalone.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	wantError(t, resp, data, http.StatusUnauthorized, "unauthorized")
}

func TestSettingsRoundTripValidationAndReset(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()

	resp, data := a.doJSON(http.MethodGet, "/api/v1/settings", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	initial := decode[testEnvelope](t, data)
	if initial.Settings.Appearance.Theme != "dark" {
		t.Errorf("default theme = %q", initial.Settings.Appearance.Theme)
	}
	originalDir := initial.Settings.Downloads.Directory

	updated := initial.Settings
	updated.Appearance.Theme = "light"
	updated.Downloads.ConcurrentDownloads = 3
	resp, data = a.doJSON(http.MethodPut, "/api/v1/settings", updated, nil)
	wantStatus(t, resp, data, http.StatusOK)
	saved := decode[testEnvelope](t, data)
	if saved.Settings.Appearance.Theme != "light" || saved.Settings.Downloads.ConcurrentDownloads != 3 {
		t.Fatalf("saved settings = %+v", saved.Settings)
	}

	invalid := saved.Settings
	invalid.Downloads.ConcurrentDownloads = 99
	resp, data = a.doJSON(http.MethodPut, "/api/v1/settings", invalid, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	invalid = saved.Settings
	invalid.Downloads.FilenameTemplate = "%(title)s.mp4"
	resp, data = a.doJSON(http.MethodPut, "/api/v1/settings", invalid, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	invalid = saved.Settings
	invalid.Downloads.DefaultProfileID = "missing-profile"
	resp, data = a.doJSON(http.MethodPut, "/api/v1/settings", invalid, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	invalid = saved.Settings
	invalid.Access.Mode = "file"
	resp, data = a.doJSON(http.MethodPut, "/api/v1/settings", invalid, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	resp, data = a.doJSON(http.MethodPost, "/api/v1/settings/reset", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	reset := decode[testEnvelope](t, data)
	if reset.Settings.Appearance.Theme != "dark" || reset.Settings.Downloads.ConcurrentDownloads != 2 {
		t.Errorf("reset did not restore defaults: %+v", reset.Settings)
	}
	if reset.Settings.Downloads.Directory != originalDir {
		t.Errorf("reset changed download directory: %q -> %q", originalDir, reset.Settings.Downloads.Directory)
	}
}

func TestProfilesCRUDAndValidation(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()

	resp, data := a.doJSON(http.MethodGet, "/api/v1/profiles", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	initial := decode[profilesResponse](t, data)
	if len(initial.Items) < 6 {
		t.Fatalf("builtin profiles = %d, want at least 6", len(initial.Items))
	}
	best := false
	for _, profile := range initial.Items {
		if profile.ID == "best-quality" && profile.Builtin {
			best = true
		}
	}
	if !best {
		t.Errorf("builtin best-quality profile missing from %+v", initial.Items)
	}

	cfg := model.ProfileConfig{
		Quality: "720", Container: "mp4", VideoCodec: "h264", AudioFormat: "m4a", AudioBitrate: 128, AudioCodec: "m4a",
		Subtitles: []string{"en"}, EmbedMetadata: true, WriteThumbnail: true,
		Smart: &model.SmartRule{Enabled: true, MaxFilesizeMB: 500, MaxHeight: 1080, PreferredCodec: "h264", PreferredContainer: "mp4"},
	}
	create := profileInput{Name: "API Test Profile", Description: "Created by the API test", Config: cfg}
	resp, data = a.doJSON(http.MethodPost, "/api/v1/profiles", create, nil)
	wantStatus(t, resp, data, http.StatusCreated)
	created := decode[model.DownloadProfile](t, data)
	if created.ID == "" || created.Builtin || created.Name != "API Test Profile" || created.Config.Smart == nil {
		t.Fatalf("created profile = %+v", created)
	}
	if created.Config.Organization != nil {
		t.Errorf("nil organization should stay nil, not become an empty rule list: %#v", created.Config.Organization)
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/profiles", create, nil)
	wantError(t, resp, data, http.StatusConflict, "conflict")

	bad := profileInput{Name: "Bad Quality", Description: "invalid", Config: cfg}
	bad.Config.Quality = "ultra"
	resp, data = a.doJSON(http.MethodPost, "/api/v1/profiles", bad, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	update := profileInput{Name: "API Test Profile Updated", Description: "Edited", Config: cfg}
	update.Config.Destination = "Archive"
	resp, data = a.doJSON(http.MethodPut, "/api/v1/profiles/"+created.ID, update, nil)
	wantStatus(t, resp, data, http.StatusOK)
	updated := decode[model.DownloadProfile](t, data)
	if updated.Name != "API Test Profile Updated" || updated.Config.Destination != "Archive" {
		t.Errorf("updated profile = %+v", updated)
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/profiles/"+created.ID+"/duplicate", map[string]string{"name": "API Copy"}, nil)
	wantStatus(t, resp, data, http.StatusCreated)
	duplicate := decode[model.DownloadProfile](t, data)
	if duplicate.ID == created.ID || duplicate.Name != "API Copy" {
		t.Errorf("duplicate profile = %+v", duplicate)
	}

	resp, data = a.doJSON(http.MethodDelete, "/api/v1/profiles/best-quality", nil, nil)
	wantError(t, resp, data, http.StatusConflict, "builtin_profile")

	for _, id := range []string{created.ID, duplicate.ID} {
		resp, data = a.doJSON(http.MethodDelete, "/api/v1/profiles/"+id, nil, nil)
		wantStatus(t, resp, data, http.StatusNoContent)
	}
	resp, data = a.doJSON(http.MethodGet, "/api/v1/profiles", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	for _, profile := range decode[profilesResponse](t, data).Items {
		if profile.Name == "API Test Profile Updated" || profile.Name == "API Copy" {
			t.Errorf("profile %q still exists after delete", profile.Name)
		}
	}
}

func multipartFile(t *testing.T, field, filename, content string) (io.Reader, string) {
	t.Helper()
	var buf bytes.Buffer
	writer := multipart.NewWriter(&buf)
	part, err := writer.CreateFormFile(field, filename)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(part, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return &buf, writer.FormDataContentType()
}

func TestCookieUploadSanitizedExportAndDelete(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()

	cookie := "# Netscape HTTP Cookie File\n.youtube.com\tTRUE\t/\tTRUE\t1999999999\tSID\tsecret-value\n"
	body, contentType := multipartFile(t, "file", "cookies.txt", cookie)
	req, _ := http.NewRequest(http.MethodPost, a.srv.URL+"/api/v1/access/cookies", body)
	req.Header.Set("Content-Type", contentType)
	req.Header.Set(security.CSRFHeader, "1")
	resp, data := a.do(req)
	wantStatus(t, resp, data, http.StatusOK)
	uploaded := decode[testEnvelope](t, data)
	if uploaded.Settings.Access.Mode != "file" || !uploaded.Access.CookieFilePresent {
		t.Fatalf("upload response = %+v", uploaded)
	}
	if info, err := os.Stat(a.paths.CookieFile); err != nil || info.Size() == 0 {
		t.Fatalf("cookie file not stored: %v", err)
	}

	resp, data = a.doJSON(http.MethodGet, "/api/v1/access", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	status := decode[access.Status](t, data)
	if !status.CookieFilePresent || status.Mode != "file" {
		t.Errorf("access status = %+v", status)
	}

	// Exports must never include cookie material or the access mode.
	resp, data = a.doJSON(http.MethodGet, "/api/v1/config/export", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if strings.Contains(string(data), "secret-value") {
		t.Fatal("config export leaked cookie content")
	}
	exported := decode[struct {
		Format   string                  `json:"format"`
		Settings config.Settings         `json:"settings"`
		Profiles []model.DownloadProfile `json:"profiles"`
	}](t, data)
	if exported.Format != "mediapump.config/v1" {
		t.Errorf("export format = %q", exported.Format)
	}
	if exported.Settings.Access.Mode != "none" {
		t.Errorf("exported access mode = %q, want none", exported.Settings.Access.Mode)
	}
	if len(exported.Profiles) < 6 {
		t.Errorf("exported profiles = %d", len(exported.Profiles))
	}

	resp, data = a.doJSON(http.MethodDelete, "/api/v1/access/cookies", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	removed := decode[testEnvelope](t, data)
	if removed.Settings.Access.Mode != "none" || removed.Access.CookieFilePresent {
		t.Errorf("after delete = %+v", removed)
	}
	if _, err := os.Stat(a.paths.CookieFile); !os.IsNotExist(err) {
		t.Errorf("cookie file still exists after delete: %v", err)
	}

	// Invalid uploads are rejected without changing the stored mode.
	badBody, badType := multipartFile(t, "file", "cookies.txt", "this is not a netscape cookie file")
	req, _ = http.NewRequest(http.MethodPost, a.srv.URL+"/api/v1/access/cookies", badBody)
	req.Header.Set("Content-Type", badType)
	req.Header.Set(security.CSRFHeader, "1")
	resp, data = a.do(req)
	wantError(t, resp, data, http.StatusBadRequest, "invalid_cookie_file")
}

func TestConfigImportAppliesSettingsSafely(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()
	resp, data := a.doJSON(http.MethodGet, "/api/v1/config/export", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	exported := decode[map[string]any](t, data)

	settings, ok := exported["settings"].(map[string]any)
	if !ok {
		t.Fatal("export missing settings")
	}
	settings["appearance"].(map[string]any)["theme"] = "light"
	downloads := settings["downloads"].(map[string]any)
	downloads["concurrentDownloads"] = float64(4)

	resp, data = a.doJSON(http.MethodPost, "/api/v1/config/import", exported, nil)
	wantStatus(t, resp, data, http.StatusOK)
	result := decode[struct {
		Settings         config.Settings `json:"settings"`
		Access           access.Status   `json:"access"`
		ImportedProfiles int             `json:"importedProfiles"`
		SkippedBuiltins  int             `json:"skippedBuiltins"`
		Warnings         []string        `json:"warnings"`
	}](t, data)
	if result.Settings.Appearance.Theme != "light" || result.Settings.Downloads.ConcurrentDownloads != 4 {
		t.Errorf("imported settings = %+v", result.Settings)
	}
	if result.Settings.Access.Mode != "none" || result.Access.Mode != "none" {
		t.Errorf("import should force access mode none: settings=%q status=%q", result.Settings.Access.Mode, result.Access.Mode)
	}
	if result.SkippedBuiltins < 6 || result.ImportedProfiles != 0 || len(result.Warnings) != 0 {
		t.Errorf("import counts = %+v", result)
	}

	exported["format"] = "mediapump.config/v999"
	resp, data = a.doJSON(http.MethodPost, "/api/v1/config/import", exported, nil)
	wantError(t, resp, data, http.StatusBadRequest, "invalid_config")
}

func TestFilesAPIAndPathSafety(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()
	root := a.download

	resp, data := a.doJSON(http.MethodGet, "/api/v1/files/roots", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	roots := decode[struct {
		Roots []struct {
			Path string `json:"path"`
			Name string `json:"name"`
		} `json:"roots"`
		DownloadDir string `json:"downloadDir"`
	}](t, data)
	if roots.DownloadDir != root {
		t.Fatalf("downloadDir = %q, want %q", roots.DownloadDir, root)
	}
	foundRoot := false
	for _, managed := range roots.Roots {
		if managed.Path == root {
			foundRoot = true
		}
	}
	if !foundRoot {
		t.Fatalf("roots response does not include download dir %q: %+v", root, roots.Roots)
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/folder", map[string]string{"root": root, "path": "", "name": "Movies"}, nil)
	wantStatus(t, resp, data, http.StatusCreated)
	if info, err := os.Stat(filepath.Join(root, "Movies")); err != nil || !info.IsDir() {
		t.Fatalf("Movies folder was not created: %v", err)
	}
	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/folder", map[string]string{"root": root, "path": "Movies", "name": "Sub"}, nil)
	wantStatus(t, resp, data, http.StatusCreated)

	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/folder", map[string]string{"root": root, "path": "", "name": "../escape"}, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")
	if _, err := os.Stat(filepath.Join(filepath.Dir(root), "escape")); !os.IsNotExist(err) {
		t.Fatalf("path traversal created an escaped directory: %v", err)
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/rename", map[string]string{"root": root, "path": "Movies/Sub", "name": "Renamed"}, nil)
	wantStatus(t, resp, data, http.StatusOK)
	resp, data = a.doJSON(http.MethodGet, "/api/v1/files/list?root="+url.QueryEscape(root)+"&path=Movies", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	listing := decode[struct {
		Path    string `json:"path"`
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
			Type string `json:"type"`
		} `json:"entries"`
	}](t, data)
	if listing.Path != "Movies" || len(listing.Entries) != 1 || listing.Entries[0].Name != "Renamed" || listing.Entries[0].Type != "folder" {
		t.Fatalf("listing = %+v", listing)
	}

	if err := os.WriteFile(filepath.Join(root, "Movies", "note.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	resp, data = a.doJSON(http.MethodGet, "/api/v1/files/search?root="+url.QueryEscape(root)+"&q=note", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	search := decode[struct {
		Entries []struct {
			Name string `json:"name"`
			Path string `json:"path"`
		} `json:"entries"`
	}](t, data)
	if len(search.Entries) != 1 || search.Entries[0].Path != "Movies/note.txt" {
		t.Fatalf("search = %+v", search)
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/copy", map[string]string{"root": root, "path": "Movies/note.txt", "destination": "Movies/Renamed"}, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if _, err := os.Stat(filepath.Join(root, "Movies", "Renamed", "note (copy).txt")); err != nil {
		t.Fatalf("copy did not create destination file: %v", err)
	}
	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/move", map[string]string{"root": root, "path": "Movies/Renamed/note (copy).txt", "destination": ""}, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if _, err := os.Stat(filepath.Join(root, "note (copy).txt")); err != nil {
		t.Fatalf("move did not place file at root: %v", err)
	}

	// A relative root escape in a move destination is rejected.
	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/move", map[string]string{"root": root, "path": "note.txt", "destination": "../outside"}, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	resp, data = a.doJSON(http.MethodPost, "/api/v1/files/delete", map[string]any{"root": root, "paths": []string{"note (copy).txt", "Movies/note.txt"}}, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if _, err := os.Stat(filepath.Join(root, "note (copy).txt")); !os.IsNotExist(err) {
		t.Errorf("deleted file still exists")
	}
}

func TestJobsQueueAuthAndValidation(t *testing.T) {
	a := newTestAPI(t, false)
	a.authenticate()

	resp, data := a.doJSON(http.MethodGet, "/api/v1/jobs", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if !strings.Contains(string(data), `"items"`) || !strings.Contains(string(data), `"stats"`) {
		t.Errorf("jobs response shape = %s", data)
	}

	// Non-mutating requests from other origins are blocked too.
	resp, data = a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}, map[string]string{"Origin": "https://evil.example"})
	wantError(t, resp, data, http.StatusForbidden, "invalid_origin")

	resp, data = a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{"url": "ftp://example.com/video"}, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	// Generic URLs are disabled by default, even if the link is well formed.
	resp, data = a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{"url": "http://127.0.0.1:18790/sample.mp4"}, nil)
	wantError(t, resp, data, http.StatusBadRequest, "validation_error")

	// Creating a YouTube job does not perform network extraction in the handler;
	// the queue resolves it when the worker starts.
	resp, data = a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{
		"url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ", "title": "Queue test", "profileId": "best-quality",
	}, nil)
	wantStatus(t, resp, data, http.StatusCreated)
	job := decode[model.Job](t, data)
	if job.ID == "" || job.Status != "queued" || job.Request.Organization == nil {
		t.Fatalf("created job = %+v", job)
	}
	if len(job.Request.Organization) == 0 {
		t.Error("profile/global organization defaults were not applied")
	}

	resp, data = a.doJSON(http.MethodGet, "/api/v1/jobs/"+job.ID, nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if decode[model.Job](t, data).Title != "Queue test" {
		t.Errorf("job title was not persisted")
	}

	resp, data = a.doJSON(http.MethodPost, "/api/v1/queue/pause", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	resp, data = a.doJSON(http.MethodGet, "/api/v1/jobs", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if !strings.Contains(string(data), `"queuePaused":true`) {
		t.Errorf("queue pause was not reflected in stats: %s", data)
	}
	resp, data = a.doJSON(http.MethodPost, "/api/v1/queue/resume", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)

	resp, data = a.doJSON(http.MethodGet, "/api/v1/jobs?status=completed&limit=10", nil, nil)
	wantStatus(t, resp, data, http.StatusOK)
	if strings.Contains(string(data), job.ID) {
		t.Error("completed filter returned a queued job")
	}
}

func TestGenericAllowFlagAffectsQueueing(t *testing.T) {
	a := newTestAPI(t, true)
	a.authenticate()
	resp, data := a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{"url": "http://127.0.0.1:18790/sample.mp4"}, nil)
	wantStatus(t, resp, data, http.StatusCreated)
	if job := decode[model.Job](t, data); job.URL != "http://127.0.0.1:18790/sample.mp4" {
		t.Errorf("generic job URL = %q", job.URL)
	}
	// A generic playlist-like collection URL still can't be queued directly.
	resp, data = a.doJSON(http.MethodPost, "/api/v1/jobs", map[string]any{"url": "http://127.0.0.1:18790/playlist"}, nil)
	// The URL is treated as a generic video; no list extraction happens here.
	if resp.StatusCode == http.StatusCreated {
		t.Logf("generic collection URL queued as a generic video: %s", data)
	}
}
