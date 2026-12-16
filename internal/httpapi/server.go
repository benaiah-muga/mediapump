// Package httpapi exposes Mediapump's versioned local REST API, SSE stream, and
// the embedded PWA. Browser sessions use a SameSite cookie; CLI/future remote
// clients can use the bearer token stored in the private data directory.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/files"
	"github.com/benaiah-muga/mediapump/internal/imageproxy"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/monitor"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/queue"
	"github.com/benaiah-muga/mediapump/internal/security"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/studio"
)

type Options struct {
	Store          *store.Store
	Paths          config.Paths
	Secrets        security.Secrets
	Provider       engine.Provider
	Access         *access.Manager
	Library        *library.Service
	Files          *files.Service
	Queue          *queue.Manager
	Monitor        *monitor.Service
	Studio         *studio.Service
	Notify         *notify.Service
	Catalog        *catalog.Service
	Bus            *events.Bus
	Images         *imageproxy.Cache
	Log            *slog.Logger
	Web            http.Handler
	AllowedOrigins []string
	AllowGeneric   bool
}

type Server struct {
	store          *store.Store
	paths          config.Paths
	secrets        security.Secrets
	provider       engine.Provider
	access         *access.Manager
	library        *library.Service
	files          *files.Service
	queue          *queue.Manager
	monitor        *monitor.Service
	studio         *studio.Service
	notify         *notify.Service
	catalog        *catalog.Service
	bus            *events.Bus
	images         *imageproxy.Cache
	log            *slog.Logger
	web            http.Handler
	allowedOrigins map[string]bool
	allowGeneric   bool
	startedAt      time.Time
	shutdown       chan struct{}
	shutdownOnce   sync.Once
}

func New(o Options) *Server {
	allowed := map[string]bool{}
	for _, origin := range o.AllowedOrigins {
		origin = strings.TrimRight(strings.TrimSpace(origin), "/")
		if origin != "" {
			allowed[origin] = true
		}
	}
	return &Server{
		store: o.Store, paths: o.Paths, secrets: o.Secrets, provider: o.Provider, access: o.Access,
		library: o.Library, files: o.Files, queue: o.Queue, monitor: o.Monitor, studio: o.Studio,
		notify: o.Notify, catalog: o.Catalog, bus: o.Bus, images: o.Images, log: o.Log, web: o.Web,
		allowedOrigins: allowed, allowGeneric: o.AllowGeneric, startedAt: time.Now(),
		shutdown: make(chan struct{}),
	}
}

// CloseStreams ends open SSE streams so a graceful HTTP shutdown can complete.
func (a *Server) CloseStreams() {
	a.shutdownOnce.Do(func() { close(a.shutdown) })
}

// Handler returns the complete daemon handler (API + PWA).
func (a *Server) Handler() http.Handler {
	outer := chi.NewRouter()
	outer.Use(a.recoverer)
	outer.Use(a.securityHeaders)
	outer.Use(a.hostGuard)
	outer.Use(a.originGuard)
	outer.Use(a.accessLog)
	outer.Mount("/api/v1", a.apiRouter())
	outer.NotFound(a.serveWeb)
	return outer
}

func (a *Server) apiRouter() chi.Router {
	api := chi.NewRouter()
	api.NotFound(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "API route not found.")
	})
	api.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "That method isn't supported here.")
	})
	api.Get("/health", a.handleHealth)
	api.Post("/auth/session", a.handleAuthSession)
	api.Group(func(r chi.Router) {
		r.Use(a.requireAuth)
		r.Use(a.requireCSRF)
		r.Get("/events", a.handleEvents)
		r.Get("/daemon", a.handleDaemon)
		r.Get("/diagnostics", a.handleDiagnostics)

		r.Get("/settings", a.handleGetSettings)
		r.Put("/settings", a.handlePutSettings)
		r.Post("/settings/reset", a.handleResetSettings)
		r.Get("/access", a.handleAccessStatus)
		r.Post("/access/cookies", a.handleUploadCookies)
		r.Delete("/access/cookies", a.handleDeleteCookies)
		r.Get("/config/export", a.handleConfigExport)
		r.Post("/config/import", a.handleConfigImport)

		r.Get("/profiles", a.handleListProfiles)
		r.Post("/profiles", a.handleCreateProfile)
		r.Put("/profiles/{id}", a.handleUpdateProfile)
		r.Delete("/profiles/{id}", a.handleDeleteProfile)
		r.Post("/profiles/{id}/duplicate", a.handleDuplicateProfile)

		r.Get("/jobs", a.handleListJobs)
		r.Post("/jobs", a.handleCreateJob)
		r.Post("/jobs/bulk", a.handleCreateJobs)
		r.Post("/jobs/reorder", a.handleReorderJobs)
		r.Post("/jobs/clear", a.handleClearJobs)
		r.Get("/jobs/{id}", a.handleGetJob)
		r.Post("/jobs/{id}/pause", a.handlePauseJob)
		r.Post("/jobs/{id}/resume", a.handleResumeJob)
		r.Post("/jobs/{id}/cancel", a.handleCancelJob)
		r.Post("/jobs/{id}/retry", a.handleRetryJob)
		r.Post("/jobs/{id}/prioritize", a.handlePrioritizeJob)
		r.Post("/jobs/{id}/schedule", a.handleScheduleJob)
		r.Delete("/jobs/{id}", a.handleDeleteJob)
		r.Post("/queue/pause", a.handlePauseQueue)
		r.Post("/queue/resume", a.handleResumeQueue)

		r.Post("/analyze", a.handleAnalyze)
		r.Get("/image", a.handleImageProxy)

		r.Get("/library", a.handleListLibrary)
		r.Post("/library/reconcile", a.handleReconcileLibrary)
		r.Get("/library/{id}", a.handleGetLibraryFile)
		r.Patch("/library/{id}", a.handlePatchLibraryFile)
		r.Delete("/library/{id}", a.handleDeleteLibraryFile)
		r.Post("/library/{id}/watch", a.handleWatchProgress)
		r.Get("/library/{id}/thumbnail", a.handleLibraryThumbnail)
		r.Get("/library/{id}/stream", a.handleLibraryStream)
		r.Get("/library/{id}/subtitles/{index}", a.handleLibrarySubtitle)
		r.Delete("/library/{id}/subtitles/{index}", a.handleDeleteSubtitle)
		r.Get("/subtitles", a.handleListSubtitles)
		r.Post("/subtitles/scan", a.handleScanSubtitles)

		r.Get("/collections", a.handleListCollections)
		r.Post("/collections", a.handleCreateCollection)
		r.Put("/collections/{id}", a.handleUpdateCollection)
		r.Delete("/collections/{id}", a.handleDeleteCollection)
		r.Post("/collections/{id}/files", a.handleAddCollectionFiles)
		r.Delete("/collections/{id}/files", a.handleRemoveCollectionFiles)

		r.Get("/storage", a.handleStorage)

		r.Get("/files/roots", a.handleFileRoots)
		r.Get("/files/list", a.handleFileList)
		r.Get("/files/search", a.handleFileSearch)
		r.Post("/files/folder", a.handleFileFolder)
		r.Post("/files/rename", a.handleFileRename)
		r.Post("/files/move", a.handleFileMove)
		r.Post("/files/copy", a.handleFileCopy)
		r.Post("/files/delete", a.handleFileDelete)
		r.Post("/files/open", a.handleFileOpen)

		r.Get("/playlists", a.handleListPlaylists)
		r.Post("/playlists", a.handleAddPlaylist)
		r.Get("/playlists/{id}", a.handleGetPlaylist)
		r.Patch("/playlists/{id}", a.handleUpdatePlaylist)
		r.Delete("/playlists/{id}", a.handleDeletePlaylist)
		r.Post("/playlists/{id}/sync", a.handleSyncPlaylist)

		r.Get("/channels", a.handleListChannels)
		r.Post("/channels", a.handleAddChannel)
		r.Get("/channels/{id}", a.handleGetChannel)
		r.Patch("/channels/{id}", a.handleUpdateChannel)
		r.Delete("/channels/{id}", a.handleDeleteChannel)
		r.Post("/channels/{id}/check", a.handleCheckChannel)

		r.Get("/conversions", a.handleListConversions)
		r.Post("/conversions", a.handleCreateConversion)
		r.Get("/conversions/{id}", a.handleGetConversion)
		r.Post("/conversions/{id}/cancel", a.handleCancelConversion)
		r.Post("/conversions/{id}/retry", a.handleRetryConversion)
		r.Delete("/conversions/{id}", a.handleDeleteConversion)

		r.Get("/studio/jobs", a.handleListStudioJobs)
		r.Post("/studio/jobs", a.handleCreateStudioJob)
		r.Post("/studio/jobs/reorder", a.handleReorderStudioJobs)
		r.Get("/studio/jobs/{id}", a.handleGetStudioJob)
		r.Post("/studio/jobs/{id}/pause", a.handleStudioJobAction(a.studio.Pause))
		r.Post("/studio/jobs/{id}/resume", a.handleStudioJobAction(a.studio.Resume))
		r.Post("/studio/jobs/{id}/cancel", a.handleStudioJobAction(a.studio.Cancel))
		r.Post("/studio/jobs/{id}/retry", a.handleStudioJobAction(a.studio.Retry))
		r.Delete("/studio/jobs/{id}", a.handleDeleteStudioJob)
		r.Get("/studio/capabilities", a.handleStudioCapabilities)
		r.Post("/studio/waveform", a.handleStudioWaveform)
		r.Get("/studio/projects", a.handleListStudioProjects)
		r.Post("/studio/projects", a.handleCreateStudioProject)
		r.Get("/studio/projects/{id}", a.handleGetStudioProject)
		r.Put("/studio/projects/{id}", a.handleUpdateStudioProject)
		r.Delete("/studio/projects/{id}", a.handleDeleteStudioProject)
		r.Get("/studio/projects/{id}/versions", a.handleListStudioProjectVersions)
		r.Get("/studio/projects/{id}/versions/{version}", a.handleGetStudioProjectVersion)
		r.Post("/studio/import", a.handleStudioImport)

		r.Get("/notifications", a.handleListNotifications)
		r.Post("/notifications/read-all", a.handleReadAllNotifications)
		r.Post("/notifications/{id}/read", a.handleReadNotification)
		r.Delete("/notifications/{id}", a.handleDeleteNotification)

		r.Get("/engine/status", a.handleEngineStatus)
		r.Post("/engine/check", a.handleEngineCheck)
	})
	return api
}

func (a *Server) serveWeb(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		writeError(w, http.StatusNotFound, "not_found", "API route not found.")
		return
	}
	if a.web == nil {
		http.NotFound(w, r)
		return
	}
	a.web.ServeHTTP(w, r)
}

// Middleware -----------------------------------------------------------------

func (a *Server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				a.log.Error("http handler panic", "panic", rec, "path", r.URL.Path)
				writeError(w, http.StatusInternalServerError, "internal_error", "Something went wrong inside Mediapump.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; font-src 'self'; worker-src 'self'; manifest-src 'self'; object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

func (a *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), serial=(), bluetooth=(), local-network=(), loopback-network=()")
		next.ServeHTTP(w, r)
	})
}

func (a *Server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !security.IsLoopbackHost(r.Host) {
			writeError(w, http.StatusForbidden, "invalid_host", "Mediapump only accepts local requests. Open it using http://127.0.0.1 or http://localhost.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *Server) originGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := strings.TrimRight(strings.TrimSpace(r.Header.Get("Origin")), "/")
		if origin != "" {
			ok := security.SameOrigin(origin, r.Host)
			if !ok {
				for allowed := range a.allowedOrigins {
					if strings.EqualFold(origin, allowed) {
						ok = true
						break
					}
				}
			}
			if !ok {
				writeError(w, http.StatusForbidden, "invalid_origin", "This origin isn't allowed to talk to the local Mediapump daemon.")
				return
			}
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
				writeError(w, http.StatusForbidden, "invalid_origin", "Cross-site requests to the Mediapump daemon are blocked.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Flush() {
	if f, ok := s.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (a *Server) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: 200}
		next.ServeHTTP(rec, r)
		if !strings.HasPrefix(r.URL.Path, "/assets/") {
			a.log.Debug("http request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "duration", time.Since(start).String())
		}
	})
}

type contextKey string

const tokenAuthKey contextKey = "tokenAuth"

func (a *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if bearer := security.BearerToken(r.Header.Get("Authorization")); bearer != "" {
			if security.TokenMatches(bearer, a.secrets.APIToken) {
				ctx := context.WithValue(r.Context(), tokenAuthKey, true)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "The API token isn't valid.")
			return
		}
		cookie, err := r.Cookie(security.SessionCookieName)
		if err == nil && security.ValidateSessionValue(a.secrets.SessionKey, cookie.Value, time.Now()) {
			next.ServeHTTP(w, r)
			return
		}
		writeError(w, http.StatusUnauthorized, "unauthorized", "Connect to the Mediapump daemon to continue.")
	})
}

func (a *Server) requireCSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Context().Value(tokenAuthKey) == true {
			next.ServeHTTP(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		if r.Header.Get(security.CSRFHeader) != "1" {
			writeError(w, http.StatusForbidden, "csrf_failed", "This request is missing Mediapump's local request marker.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Response helpers -----------------------------------------------------------

type apiError struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Recommendation string `json:"recommendation,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Retryable      bool   `json:"retryable,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": apiError{Code: code, Message: message}})
}

func writeFailure(w http.ResponseWriter, status int, failure access.Failure) {
	writeJSON(w, status, map[string]any{"error": apiError{
		Code: failure.Code, Message: failure.Message, Recommendation: failure.Recommendation,
		Detail: failure.Detail, Retryable: failure.Retryable,
	}})
}

func (a *Server) handleServiceError(w http.ResponseWriter, err error) {
	var qv *queue.ValidationError
	var mv *monitor.ValidationError
	var cv *studio.ValidationError
	var fv *files.ValidationError
	var mf *monitor.FailureError
	switch {
	case errors.As(err, &qv):
		writeError(w, http.StatusBadRequest, "validation_error", qv.Message)
	case errors.As(err, &mv):
		writeError(w, http.StatusBadRequest, "validation_error", mv.Message)
	case errors.As(err, &cv):
		writeError(w, http.StatusBadRequest, "validation_error", cv.Message)
	case errors.As(err, &fv):
		writeError(w, http.StatusBadRequest, "validation_error", fv.Message)
	case errors.As(err, &mf):
		writeFailure(w, http.StatusUnprocessableEntity, mf.Failure)
	case errors.Is(err, store.ErrBuiltinProfile):
		writeError(w, http.StatusConflict, "builtin_profile", err.Error())
	case errors.Is(err, queue.ErrInvalidState), errors.Is(err, queue.ErrJobActive), errors.Is(err, monitor.ErrBusy), errors.Is(err, studio.ErrInvalidState):
		writeError(w, http.StatusConflict, "invalid_state", err.Error())
	case errors.Is(err, monitor.ErrAlreadySaved), errors.Is(err, monitor.ErrChannelAlreadySaved):
		writeError(w, http.StatusConflict, "already_saved", err.Error())
	case store.IsUniqueViolation(err):
		writeError(w, http.StatusConflict, "conflict", "That name or link is already in use.")
	case store.IsNotFound(err):
		writeError(w, http.StatusNotFound, "not_found", "That item no longer exists.")
	default:
		a.log.Error("api error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "Mediapump couldn't complete that request.")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) error {
	if maxBytes <= 0 {
		maxBytes = 4 << 20
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	defer r.Body.Close()
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("Send a JSON request body.")
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			return errors.New("That request is too large.")
		}
		return errors.New("The request body isn't valid JSON for this endpoint.")
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("Send only one JSON value.")
	}
	return nil
}

func parseLimit(r *http.Request, def, maximum int) int {
	raw := r.URL.Query().Get("limit")
	if raw == "" {
		return def
	}
	var n int
	if _, err := fmt.Sscanf(raw, "%d", &n); err != nil {
		return def
	}
	if n <= 0 {
		return def
	}
	if n > maximum {
		return maximum
	}
	return n
}

func queryBool(r *http.Request, key string) bool {
	v := strings.ToLower(r.URL.Query().Get(key))
	return v == "1" || v == "true" || v == "yes"
}

func chiURLParam(r *http.Request, key string) string {
	return chi.URLParam(r, key)
}
