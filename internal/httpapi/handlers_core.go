package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/imageproxy"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/security"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/version"
)

func (a *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "online", "name": model.AppName, "version": version.InfoForAPI(),
		"uptimeSeconds": int(time.Since(a.startedAt).Seconds()),
	})
}

func (a *Server) handleAuthSession(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(security.CSRFHeader) != "1" {
		writeError(w, http.StatusForbidden, "csrf_failed", "This request is missing Mediapump's local request marker.")
		return
	}
	now := time.Now()
	value := security.NewSessionValue(a.secrets.SessionKey, now, security.SessionLifetime)
	http.SetCookie(w, &http.Cookie{
		Name: security.SessionCookieName, Value: value, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil, MaxAge: int(security.SessionLifetime.Seconds()),
		Expires: now.Add(security.SessionLifetime),
	})
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true, "expiresAt": now.Add(security.SessionLifetime).UTC().Format(time.RFC3339),
	})
}

func (a *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unavailable", "Streaming isn't available on this connection.")
		return
	}
	ch, unsubscribe := a.bus.Subscribe()
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, "retry: 2000\n\n")
	if data, err := json.Marshal(map[string]any{"now": time.Now().UTC().Format(time.RFC3339), "version": version.Version}); err == nil {
		fmt.Fprintf(w, "event: hello\ndata: %s\n\n", data)
	}
	flusher.Flush()
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-a.shutdown:
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			data, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Type, data); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (a *Server) handleDaemon(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	queueStats := a.queue.Stats()
	accessStatus := a.access.Status(settings.Access)
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "online", "version": version.InfoForAPI(), "pid": os.Getpid(),
		"uptimeSeconds": int(time.Since(a.startedAt).Seconds()),
		"dataDir":       a.paths.DataDir, "downloadDir": settings.Downloads.Directory,
		"databasePath": a.paths.DatabaseFile, "logDirectory": a.paths.LogDir,
		"apiTokenFile": a.paths.SecretsFile, "queue": queueStats, "access": accessStatus,
		"allowGenericUrls": a.allowGeneric,
		"security": map[string]any{
			"bind": "loopback", "hostGuard": true, "originGuard": true, "csrf": "required for cookie mutations",
			"sessionCookie": "HttpOnly; SameSite=Strict", "sseConnections": a.bus.SubscriberCount(),
		},
		"service": map[string]any{
			"os": runtimeOS(), "autostartHint": "Run `mediapumpd install-service` to start the daemon at login.",
		},
	})
}

func (a *Server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	diagnostics := a.provider.Diagnostics(r.Context(), engine.ToolPaths{
		FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath,
	})
	counts, _ := a.store.JobStatusCounts()
	storage, _ := a.store.StorageBreakdown()
	failed, _ := a.store.ListJobs(store.JobFilter{Statuses: []string{string(model.JobFailed)}, Limit: 500})
	type failureSummary struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Count   int    `json:"count"`
	}
	failuresByCode := map[string]*failureSummary{}
	for _, job := range failed {
		code := job.ErrorCode
		if code == "" {
			code = "unknown"
		}
		if failuresByCode[code] == nil {
			failuresByCode[code] = &failureSummary{Code: code, Message: job.ErrorMessage}
		}
		failuresByCode[code].Count++
	}
	failureList := make([]failureSummary, 0, len(failuresByCode))
	for _, v := range failuresByCode {
		failureList = append(failureList, *v)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"generatedAt": time.Now().UTC().Format(time.RFC3339),
		"version":     version.InfoForAPI(),
		"daemon": map[string]any{
			"pid": os.Getpid(), "uptimeSeconds": int(time.Since(a.startedAt).Seconds()),
			"dataDir": a.paths.DataDir, "downloadDir": settings.Downloads.Directory,
		},
		"platform":       version.InfoForAPI().Platform,
		"engine":         diagnostics,
		"access":         a.access.Status(settings.Access),
		"queue":          a.queue.Stats(),
		"jobCounts":      counts,
		"recentFailures": failureList,
		"storage":        storage,
		"settings":       config.SanitizedForExport(settings),
		"notes":          []string{"No API tokens, session cookies, cookie files, or other secrets are included in this diagnostics snapshot."},
	})
}

type settingsEnvelope struct {
	Settings config.Settings `json:"settings"`
	Access   access.Status   `json:"access"`
}

func (a *Server) settingsEnvelope(settings config.Settings) settingsEnvelope {
	return settingsEnvelope{Settings: settings, Access: a.access.Status(settings.Access)}
}

func (a *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.settingsEnvelope(settings))
}

func (a *Server) handleAccessStatus(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, a.access.Status(settings.Access))
}

func (a *Server) saveSettingsChecked(w http.ResponseWriter, settings config.Settings) (config.Settings, bool) {
	if err := config.ValidateAndNormalize(&settings); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return config.Settings{}, false
	}
	if _, err := a.store.GetProfile(settings.Downloads.DefaultProfileID); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "The default download profile no longer exists. Choose another one.")
		return config.Settings{}, false
	}
	if settings.Access.Mode == "file" {
		if status := a.access.Status(settings.Access); !status.CookieFilePresent {
			writeError(w, http.StatusBadRequest, "validation_error", "Upload a cookies.txt file before selecting cookie file mode.")
			return config.Settings{}, false
		}
	}
	if err := os.MkdirAll(settings.Downloads.Directory, 0o755); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", "The download directory can't be created: "+err.Error())
		return config.Settings{}, false
	}
	saved, err := a.store.SaveSettings(settings)
	if err != nil {
		a.handleServiceError(w, err)
		return config.Settings{}, false
	}
	if a.bus != nil {
		a.bus.Publish("settings.updated", map[string]any{"changedAt": time.Now().UTC().Format(time.RFC3339)})
	}
	return saved, true
}

func (a *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var incoming config.Settings
	if err := readJSON(w, r, &incoming, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	saved, ok := a.saveSettingsChecked(w, incoming)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, a.settingsEnvelope(saved))
}

func (a *Server) handleResetSettings(w http.ResponseWriter, r *http.Request) {
	current, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	defaults := config.DefaultSettings(current.Downloads.Directory)
	defaults.Access = config.AccessSettings{Mode: "none"}
	defaults.Downloads.DefaultProfileID = "best-quality"
	saved, ok := a.saveSettingsChecked(w, defaults)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, a.settingsEnvelope(saved))
}

func (a *Server) handleUploadCookies(w http.ResponseWriter, r *http.Request) {
	var reader io.Reader
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "multipart/form-data") {
		r.Body = http.MaxBytesReader(w, r.Body, 7<<20)
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_upload", "The cookie upload is too large or malformed.")
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_upload", "Choose a cookies.txt file to upload.")
			return
		}
		defer file.Close()
		reader = file
	} else {
		r.Body = http.MaxBytesReader(w, r.Body, 6<<20)
		reader = r.Body
	}
	if err := a.access.Upload(reader); err != nil {
		if errors.Is(err, access.ErrCookieFileInvalid) {
			writeError(w, http.StatusBadRequest, "invalid_cookie_file", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "upload_failed", err.Error())
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	settings.Access.Mode = "file"
	saved, ok := a.saveSettingsChecked(w, settings)
	if !ok {
		return
	}
	if a.bus != nil {
		a.bus.Publish("access.updated", a.access.Status(saved.Access))
	}
	writeJSON(w, http.StatusOK, a.settingsEnvelope(saved))
}

func (a *Server) handleDeleteCookies(w http.ResponseWriter, r *http.Request) {
	if err := a.access.DeleteCookieFile(); err != nil {
		a.handleServiceError(w, err)
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if settings.Access.Mode == "file" {
		settings.Access.Mode = "none"
		if _, ok := a.saveSettingsChecked(w, settings); !ok {
			return
		}
	}
	settings, _ = a.store.GetSettings()
	writeJSON(w, http.StatusOK, a.settingsEnvelope(settings))
}

type profileInput struct {
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Config      model.ProfileConfig `json:"config"`
}

type duplicateProfileInput struct {
	Name string `json:"name"`
}

func validateProfileInput(in profileInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Description) > 600 {
		return errors.New("Profile descriptions must be 600 characters or fewer.")
	}
	if err := config.ValidateProfileConfig(&in.Config, in.Name); err != nil {
		return err
	}
	if in.Config.FilenameTemplate != "" {
		if err := config.ValidateFilenameTemplate(in.Config.FilenameTemplate); err != nil {
			return err
		}
	}
	return nil
}

func (a *Server) handleListProfiles(w http.ResponseWriter, r *http.Request) {
	profiles, err := a.store.ListProfiles()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": profiles})
}

func (a *Server) handleCreateProfile(w http.ResponseWriter, r *http.Request) {
	var in profileInput
	if err := readJSON(w, r, &in, 2<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := validateProfileInput(in); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	exists, err := a.store.ProfileNameExists(in.Name, "")
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "conflict", "A profile with that name already exists.")
		return
	}
	profile, err := a.store.CreateProfile(model.DownloadProfile{Name: in.Name, Description: in.Description, Config: in.Config})
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if a.bus != nil {
		a.bus.Publish("profiles.updated", map[string]any{"id": profile.ID})
	}
	writeJSON(w, http.StatusCreated, profile)
}

func (a *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	existing, err := a.store.GetProfile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	var in profileInput
	if err := readJSON(w, r, &in, 2<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if err := validateProfileInput(in); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	exists, err := a.store.ProfileNameExists(in.Name, id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if exists {
		writeError(w, http.StatusConflict, "conflict", "A profile with that name already exists.")
		return
	}
	existing.Name, existing.Description, existing.Config = in.Name, in.Description, in.Config
	profile, err := a.store.UpdateProfile(*existing)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if a.bus != nil {
		a.bus.Publish("profiles.updated", map[string]any{"id": profile.ID})
	}
	writeJSON(w, http.StatusOK, profile)
}

func (a *Server) handleDeleteProfile(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	profile, err := a.store.GetProfile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if profile.Builtin {
		writeError(w, http.StatusConflict, "builtin_profile", "Built-in profiles can be edited and duplicated, but not deleted.")
		return
	}
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if settings.Downloads.DefaultProfileID == id {
		settings.Downloads.DefaultProfileID = "best-quality"
		if _, err := a.store.GetProfile("best-quality"); err != nil {
			profiles, lerr := a.store.ListProfiles()
			if lerr != nil || len(profiles) == 0 {
				writeError(w, http.StatusConflict, "profile_in_use", "This profile is the default. Choose another default profile first.")
				return
			}
			settings.Downloads.DefaultProfileID = profiles[0].ID
		}
		if _, err := a.store.SaveSettings(settings); err != nil {
			a.handleServiceError(w, err)
			return
		}
	}
	if err := a.store.DeleteProfile(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	if a.bus != nil {
		a.bus.Publish("profiles.updated", map[string]any{"id": id, "deleted": true})
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleDuplicateProfile(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	original, err := a.store.GetProfile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	var in duplicateProfileInput
	if r.ContentLength != 0 {
		if err := readJSON(w, r, &in, 64<<10); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = original.Name + " (copy)"
	}
	base := name
	for i := 2; ; i++ {
		exists, err := a.store.ProfileNameExists(name, "")
		if err != nil {
			a.handleServiceError(w, err)
			return
		}
		if !exists {
			break
		}
		name = fmt.Sprintf("%s (%d)", base, i)
		if i > 1000 {
			writeError(w, http.StatusConflict, "conflict", "Couldn't find a free name for the copied profile.")
			return
		}
	}
	profile, err := a.store.CreateProfile(model.DownloadProfile{Name: name, Description: original.Description, Config: original.Config})
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if a.bus != nil {
		a.bus.Publish("profiles.updated", map[string]any{"id": profile.ID})
	}
	writeJSON(w, http.StatusCreated, profile)
}

func (a *Server) handleConfigExport(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	profiles, err := a.store.ListProfiles()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"format": "mediapump.config/v1", "exportedAt": time.Now().UTC().Format(time.RFC3339),
		"appVersion": version.Version, "settings": config.SanitizedForExport(settings), "profiles": profiles,
	})
}

func (a *Server) handleConfigImport(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	var envelope struct {
		Format     string                  `json:"format"`
		ExportedAt string                  `json:"exportedAt"`
		Settings   json.RawMessage         `json:"settings"`
		Profiles   []model.DownloadProfile `json:"profiles"`
	}
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&envelope); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", "That file isn't a valid Mediapump configuration export.")
		return
	}
	if envelope.Format != "mediapump.config/v1" {
		writeError(w, http.StatusBadRequest, "invalid_config", "Unsupported configuration format. Export a fresh config from this version of Mediapump.")
		return
	}
	current, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	settings := config.DefaultSettings(current.Downloads.Directory)
	if len(envelope.Settings) > 0 {
		if err := json.Unmarshal(envelope.Settings, &settings); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_config", "The settings section of that export couldn't be read.")
			return
		}
	}
	settings.Access = config.AccessSettings{Mode: "none"}
	if err := config.ValidateAndNormalize(&settings); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", "The settings section is invalid: "+err.Error())
		return
	}
	if _, err := a.store.GetProfile(settings.Downloads.DefaultProfileID); err != nil {
		settings.Downloads.DefaultProfileID = "best-quality"
	}
	if err := os.MkdirAll(settings.Downloads.Directory, 0o755); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_config", "The imported download directory can't be created: "+err.Error())
		return
	}
	if _, err := a.store.SaveSettings(settings); err != nil {
		a.handleServiceError(w, err)
		return
	}
	imported, skippedBuiltins := 0, 0
	warnings := []string{}
	for _, p := range envelope.Profiles {
		if p.Builtin {
			skippedBuiltins++
			continue
		}
		p.Name = strings.TrimSpace(p.Name)
		if p.Name == "" {
			warnings = append(warnings, "Skipped a profile with no name.")
			continue
		}
		if err := config.ValidateProfileConfig(&p.Config, p.Name); err != nil {
			warnings = append(warnings, fmt.Sprintf("Skipped %q: %v", p.Name, err))
			continue
		}
		name := p.Name
		for i := 2; ; i++ {
			exists, nerr := a.store.ProfileNameExists(name, "")
			if nerr != nil {
				warnings = append(warnings, fmt.Sprintf("Couldn't check profile name %q.", name))
				break
			}
			if !exists {
				if _, cerr := a.store.CreateProfile(model.DownloadProfile{Name: name, Description: p.Description, Config: p.Config}); cerr != nil {
					warnings = append(warnings, fmt.Sprintf("Couldn't import %q.", p.Name))
					break
				}
				imported++
				break
			}
			name = fmt.Sprintf("%s (imported%s)", p.Name, func() string {
				if i == 2 {
					return ""
				}
				return " " + strconv.Itoa(i)
			}())
			if i > 1000 {
				warnings = append(warnings, fmt.Sprintf("Couldn't find a free name for %q.", p.Name))
				break
			}
		}
	}
	if a.bus != nil {
		a.bus.Publish("settings.updated", map[string]any{"imported": true})
		a.bus.Publish("profiles.updated", map[string]any{"imported": true})
	}
	saved, _ := a.store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{
		"settings": a.settingsEnvelope(saved).Settings, "access": a.access.Status(saved.Access),
		"importedProfiles": imported, "skippedBuiltins": skippedBuiltins, "warnings": warnings,
	})
}

func (a *Server) handleAnalyze(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL       string `json:"url"`
		ProfileID string `json:"profileId"`
	}
	if err := readJSON(w, r, &in, 1<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	info, failure := a.catalog.Analyze(r.Context(), catalog.AnalyzeParams{URL: in.URL, AllowGeneric: a.allowGeneric, ProfileID: in.ProfileID})
	if failure != nil {
		status := http.StatusUnprocessableEntity
		if failure.Code == "invalid_url" {
			status = http.StatusBadRequest
		}
		writeFailure(w, status, *failure)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (a *Server) handleImageProxy(w http.ResponseWriter, r *http.Request) {
	if a.images == nil {
		writeError(w, http.StatusNotImplemented, "image_proxy_disabled", "Thumbnail proxy is unavailable.")
		return
	}
	raw := r.URL.Query().Get("url")
	if raw == "" {
		writeError(w, http.StatusBadRequest, "missing_url", "Missing image URL.")
		return
	}
	data, contentType, err := a.images.Fetch(r.Context(), raw)
	if err != nil {
		if errors.Is(err, imageproxy.ErrNotAllowed) {
			writeError(w, http.StatusBadRequest, "invalid_image_url", "Only supported platform thumbnail and avatar hosts are allowed.")
			return
		}
		writeError(w, http.StatusBadGateway, "image_unavailable", "The thumbnail couldn't be loaded.")
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func runtimeOS() string {
	return runtime.GOOS
}
