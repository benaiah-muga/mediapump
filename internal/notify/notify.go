// Package notify creates persistent in-app notifications and best-effort native
// desktop notifications from the daemon (so alerts can work while the PWA is closed).
package notify

import (
	"context"
	"log/slog"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

type Service struct {
	store *store.Store
	bus   *events.Bus
	log   *slog.Logger
}

func New(st *store.Store, bus *events.Bus, log *slog.Logger) *Service {
	return &Service{store: st, bus: bus, log: log}
}

func (s *Service) settings() config.NotificationSettings {
	st, err := s.store.GetSettings()
	if err != nil {
		return config.DefaultSettings("").Notifications
	}
	return st.Notifications
}

// Create persists an in-app notification when its event class is enabled and
// triggers a native notification if configured. Unknown kinds always persist.
func (s *Service) Create(kind, title, body, link string) *model.Notification {
	cfg := s.settings()
	if !enabled(cfg, kind) {
		return nil
	}
	n, err := s.store.CreateNotification(model.Notification{Kind: kind, Title: title, Body: body, Link: link})
	if err != nil {
		s.log.Error("create notification", "err", err, "kind", kind)
		return nil
	}
	s.bus.Publish("notification.created", n)
	if cfg.Desktop {
		go sendDesktop(title, body)
	}
	return n
}

func enabled(cfg config.NotificationSettings, kind string) bool {
	switch kind {
	case "download_complete":
		return cfg.DownloadComplete
	case "download_failed":
		return cfg.DownloadFailed
	case "new_upload":
		return cfg.NewUploads
	case "playlist_sync":
		return cfg.PlaylistSync
	case "engine_error":
		return cfg.EngineErrors
	case "access_issue":
		return cfg.AccessIssues
	case "conversion_complete":
		return cfg.ConversionComplete
	case "conversion_failed":
		return cfg.ConversionFailed
	default:
		return true
	}
}

// SendDesktop is exposed for tests and CLI checks.
func SendDesktop(title, body string) bool { return sendDesktop(title, body) }

func sendDesktop(title, body string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("notify-send"); err != nil {
			return false
		}
		cmd := exec.CommandContext(ctx, "notify-send", "--app-name=Mediapump", "--icon=video-x-generic", clean(title), clean(body))
		return cmd.Run() == nil
	case "darwin":
		script := `display notification "` + appleEscape(body) + `" with title "` + appleEscape(title) + `"`
		cmd := exec.CommandContext(ctx, "osascript", "-e", script)
		return cmd.Run() == nil
	default:
		// Windows toast needs a registered AppUserModelID or a native companion;
		// the web UI still receives persistent notifications via the API.
		return false
	}
}

func clean(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	if len([]rune(s)) > 240 {
		s = string([]rune(s)[:240]) + "…"
	}
	return s
}

func appleEscape(s string) string {
	s = clean(s)
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return s
}
