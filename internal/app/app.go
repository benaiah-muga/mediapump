// Package app wires Mediapump's daemon services together.
package app

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/convert"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/files"
	"github.com/benaiah-muga/mediapump/internal/httpapi"
	"github.com/benaiah-muga/mediapump/internal/imageproxy"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/monitor"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/queue"
	"github.com/benaiah-muga/mediapump/internal/security"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/webui"
)

type Options struct {
	Paths          config.Paths
	Secrets        security.Secrets
	Log            *slog.Logger
	Web            http.Handler
	AllowGeneric   bool
	AllowedOrigins []string
}

type App struct {
	Paths    config.Paths
	Secrets  security.Secrets
	Log      *slog.Logger
	Store    *store.Store
	Queue    *queue.Manager
	Monitor  *monitor.Service
	Convert  *convert.Service
	Notify   *notify.Service
	Access   *access.Manager
	Catalog  *catalog.Service
	Library  *library.Service
	Files    *files.Service
	Bus      *events.Bus
	Provider engine.Provider
	Server   *httpapi.Server

	healthCancel context.CancelFunc
	healthWG     sync.WaitGroup
	stopOnce     sync.Once
}

func New(o Options) (*App, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	defaults := config.DefaultSettings(o.Paths.DownloadDir)
	st, err := store.Open(o.Paths.DatabaseFile, defaults)
	if err != nil {
		return nil, err
	}
	provider := engine.NewNative()
	accessManager := access.NewManager(o.Paths.CookieFile)
	bus := events.NewBus()
	notifyService := notify.New(st, bus, o.Log)
	catalogService := catalog.New(st, provider, accessManager, o.Log)
	libraryService := library.New(st, o.Paths, o.Log)
	filesService := files.New(st, libraryService, o.Log)
	queueManager := queue.NewManager(queue.Dependencies{
		Store: st, Provider: provider, Access: accessManager, Library: libraryService, Notify: notifyService,
		Bus: bus, Log: o.Log, AllowGeneric: o.AllowGeneric,
	})
	convertService := convert.New(st, libraryService, notifyService, bus, o.Log)
	monitorService := monitor.New(st, catalogService, queueManager, notifyService, bus, o.Log)
	imageCache := imageproxy.New(o.Paths.CacheDir)
	web := o.Web
	if web == nil {
		web = webui.Handler(webui.Embedded())
	}
	apiServer := httpapi.New(httpapi.Options{
		Store: st, Paths: o.Paths, Secrets: o.Secrets, Provider: provider, Access: accessManager,
		Library: libraryService, Files: filesService, Queue: queueManager, Monitor: monitorService,
		Convert: convertService, Notify: notifyService, Catalog: catalogService, Bus: bus,
		Images: imageCache, Log: o.Log, Web: web, AllowedOrigins: o.AllowedOrigins, AllowGeneric: o.AllowGeneric,
	})
	return &App{
		Paths: o.Paths, Secrets: o.Secrets, Log: o.Log, Store: st, Queue: queueManager, Monitor: monitorService,
		Convert: convertService, Notify: notifyService, Access: accessManager, Catalog: catalogService,
		Library: libraryService, Files: filesService, Bus: bus, Provider: provider, Server: apiServer,
	}, nil
}

func (a *App) Handler() http.Handler { return a.Server.Handler() }

func (a *App) CloseStreams() {
	if a.Server != nil {
		a.Server.CloseStreams()
	}
}

// Start recovers interrupted work and launches the scheduler loops.
func (a *App) Start(ctx context.Context) {
	if n, err := a.Store.RecoverJobs(); err != nil {
		a.Log.Error("recover jobs", "err", err)
	} else if n > 0 {
		a.Log.Info("recovered interrupted downloads", "count", n)
	}
	if n, err := a.Store.RecoverConversions(); err != nil {
		a.Log.Error("recover conversions", "err", err)
	} else if n > 0 {
		a.Log.Info("requeued interrupted conversions", "count", n)
	}
	a.Queue.Start(ctx)
	a.Convert.Start(ctx)
	a.Monitor.Start(ctx)
	healthCtx, cancel := context.WithCancel(ctx)
	a.healthCancel = cancel
	a.healthWG.Add(1)
	go a.healthLoop(healthCtx)
}

// Stop drains background services and closes the database. The HTTP server must
// be shut down first by the caller.
func (a *App) Stop() {
	a.stopOnce.Do(func() {
		a.Server.CloseStreams()
		a.Monitor.Stop()
		a.Queue.Stop()
		a.Convert.Stop()
		if a.healthCancel != nil {
			a.healthCancel()
		}
		a.healthWG.Wait()
		if err := a.Store.Close(); err != nil {
			a.Log.Error("close database", "err", err)
		}
	})
}

func (a *App) healthLoop(ctx context.Context) {
	defer a.healthWG.Done()
	lastSignature := ""
	wasHealthy := true
	check := func() {
		settings, err := a.Store.GetSettings()
		if err != nil {
			return
		}
		diag := a.Provider.Diagnostics(ctx, engine.ToolPaths{
			FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath,
		})
		signature := diag.Engine.Version + "|" + diag.FFmpeg.Version + "|" + boolString(diag.Healthy)
		if signature != lastSignature {
			a.Log.Info("engine health", "healthy", diag.Healthy, "engine", diag.Engine.Version, "ffmpeg", diag.FFmpeg.Version)
			a.Bus.Publish("engine.status", map[string]any{
				"healthy": diag.Healthy, "engine": diag.Engine.Version, "ffmpeg": diag.FFmpeg.Version,
				"checkedAt": diag.CheckedAt,
			})
			if !diag.Healthy && wasHealthy && lastSignature != "" {
				reason := "FFmpeg or FFprobe isn't available anymore. Open Engine diagnostics to repair it."
				if !diag.FFmpeg.Available {
					reason = "FFmpeg isn't available anymore. Merging, conversion, and audio extraction will fail."
				}
				a.Notify.Create("engine_error", "Engine needs attention", reason, "/engine")
			}
			wasHealthy = diag.Healthy
			lastSignature = signature
		}
	}
	check()
	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			check()
		}
	}
}

func boolString(v bool) string {
	if v {
		return "healthy"
	}
	return "unhealthy"
}
