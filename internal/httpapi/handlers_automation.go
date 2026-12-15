package httpapi

import (
	"net/http"
	"strings"
	"time"

	"github.com/benaiah/mediapump/internal/config"
	"github.com/benaiah/mediapump/internal/convert"
	"github.com/benaiah/mediapump/internal/engine"
	"github.com/benaiah/mediapump/internal/monitor"
)

func (a *Server) handleListPlaylists(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListPlaylists()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *Server) handleAddPlaylist(w http.ResponseWriter, r *http.Request) {
	var in monitor.PlaylistParams
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	pl, err := a.monitor.AddPlaylist(r.Context(), in)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, pl)
}

func (a *Server) handleGetPlaylist(w http.ResponseWriter, r *http.Request) {
	pl, err := a.store.GetPlaylist(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (a *Server) handleUpdatePlaylist(w http.ResponseWriter, r *http.Request) {
	var in monitor.PlaylistUpdate
	if err := readJSON(w, r, &in, 128<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	pl, err := a.monitor.UpdatePlaylistSettings(r.Context(), chiURLParam(r, "id"), in)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pl)
}

func (a *Server) handleDeletePlaylist(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := a.store.DeletePlaylist(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("playlist.updated", map[string]any{"id": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleSyncPlaylist(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	pl, err := a.store.GetPlaylist(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	downloadNew := pl.AutoDownloadNew
	if r.ContentLength != 0 {
		var in struct {
			DownloadNew *bool `json:"downloadNew"`
		}
		if err := readJSON(w, r, &in, 64<<10); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
			return
		}
		if in.DownloadNew != nil {
			downloadNew = *in.DownloadNew
		}
	}
	run, err := a.monitor.SyncPlaylist(r.Context(), id, "manual", downloadNew)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (a *Server) handleListChannels(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListChannels()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *Server) handleAddChannel(w http.ResponseWriter, r *http.Request) {
	var in monitor.ChannelParams
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	ch, err := a.monitor.AddChannel(r.Context(), in)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, ch)
}

func (a *Server) handleGetChannel(w http.ResponseWriter, r *http.Request) {
	ch, err := a.store.GetChannel(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ch)
}

func normalizeCheckInterval(v int) int {
	if v < 5 {
		return 5
	}
	if v > 7*24*60 {
		return 7 * 24 * 60
	}
	return v
}

func (a *Server) handleUpdateChannel(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	ch, err := a.store.GetChannel(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	var in struct {
		AutoDownload         *bool   `json:"autoDownload"`
		CheckIntervalMinutes *int    `json:"checkIntervalMinutes"`
		ProfileID            *string `json:"profileId"`
		Destination          *string `json:"destination"`
		IgnoreShorts         *bool   `json:"ignoreShorts"`
		MinDurationSeconds   *int    `json:"minDurationSeconds"`
		MaxDurationSeconds   *int    `json:"maxDurationSeconds"`
		SubtitlesMode        *string `json:"subtitlesMode"`
		SubtitleLanguages    *string `json:"subtitleLanguages"`
		Notify               *bool   `json:"notify"`
	}
	if err := readJSON(w, r, &in, 256<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	oldInterval := ch.CheckIntervalMinutes
	if in.AutoDownload != nil {
		ch.AutoDownload = *in.AutoDownload
	}
	if in.CheckIntervalMinutes != nil {
		ch.CheckIntervalMinutes = normalizeCheckInterval(*in.CheckIntervalMinutes)
	}
	if in.IgnoreShorts != nil {
		ch.IgnoreShorts = *in.IgnoreShorts
	}
	if in.Notify != nil {
		ch.Notify = *in.Notify
	}
	if in.MinDurationSeconds != nil {
		if *in.MinDurationSeconds < 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "Minimum duration cannot be negative.")
			return
		}
		ch.MinDurationSeconds = *in.MinDurationSeconds
	}
	if in.MaxDurationSeconds != nil {
		if *in.MaxDurationSeconds < 0 {
			writeError(w, http.StatusBadRequest, "validation_error", "Maximum duration cannot be negative.")
			return
		}
		ch.MaxDurationSeconds = *in.MaxDurationSeconds
	}
	if ch.MaxDurationSeconds > 0 && ch.MinDurationSeconds > ch.MaxDurationSeconds {
		writeError(w, http.StatusBadRequest, "validation_error", "Minimum duration must be less than or equal to the maximum.")
		return
	}
	if in.ProfileID != nil {
		pid := strings.TrimSpace(*in.ProfileID)
		if pid != "" {
			if _, err := a.store.GetProfile(pid); err != nil {
				writeError(w, http.StatusBadRequest, "validation_error", "Choose a valid download profile.")
				return
			}
		}
		ch.ProfileID = pid
	}
	if in.Destination != nil {
		dest := strings.TrimSpace(*in.Destination)
		if err := config.ValidateRelativeDir(dest); err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", "Destination: "+err.Error())
			return
		}
		ch.Destination = dest
	}
	if in.SubtitlesMode != nil {
		mode := strings.TrimSpace(*in.SubtitlesMode)
		switch mode {
		case "", "profile", "embed", "write", "none":
			if mode == "" {
				mode = "profile"
			}
			ch.SubtitlesMode = mode
		default:
			writeError(w, http.StatusBadRequest, "validation_error", "Subtitle mode must be profile, embed, write, or none.")
			return
		}
	}
	if in.SubtitleLanguages != nil {
		ch.SubtitleLanguages = strings.TrimSpace(*in.SubtitleLanguages)
		if len(ch.SubtitleLanguages) > 200 {
			writeError(w, http.StatusBadRequest, "validation_error", "Subtitle language list is too long.")
			return
		}
	}
	if ch.NextCheckAt == "" || oldInterval != ch.CheckIntervalMinutes {
		ch.NextCheckAt = time.Now().Add(time.Duration(ch.CheckIntervalMinutes) * time.Minute).UTC().Format(time.RFC3339)
	}
	updated, err := a.store.UpdateChannel(*ch)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("channel.updated", map[string]any{"id": id})
	writeJSON(w, http.StatusOK, updated)
}

func (a *Server) handleDeleteChannel(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := a.store.DeleteChannel(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("channel.updated", map[string]any{"id": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleCheckChannel(w http.ResponseWriter, r *http.Request) {
	run, err := a.monitor.CheckChannel(r.Context(), chiURLParam(r, "id"), "manual")
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (a *Server) handleListConversions(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListConversions(parseLimit(r, 50, 200))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "formats": convert.TargetFormats()})
}

func (a *Server) handleCreateConversion(w http.ResponseWriter, r *http.Request) {
	var in convert.Params
	if err := readJSON(w, r, &in, 128<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	conv, err := a.convert.Create(r.Context(), in)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, conv)
}

func (a *Server) handleGetConversion(w http.ResponseWriter, r *http.Request) {
	conv, err := a.store.GetConversion(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (a *Server) handleCancelConversion(w http.ResponseWriter, r *http.Request) {
	conv, err := a.convert.Cancel(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (a *Server) handleRetryConversion(w http.ResponseWriter, r *http.Request) {
	conv, err := a.convert.Retry(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conv)
}

func (a *Server) handleDeleteConversion(w http.ResponseWriter, r *http.Request) {
	if err := a.convert.Delete(chiURLParam(r, "id")); err != nil {
		a.handleServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) publishUnreadCount() {
	count, err := a.store.UnreadNotificationCount()
	if err == nil {
		a.bus.Publish("notifications.changed", map[string]any{"unreadCount": count})
	}
}

func (a *Server) handleListNotifications(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListNotifications(parseLimit(r, 50, 200), queryBool(r, "unreadOnly"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	count, _ := a.store.UnreadNotificationCount()
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "unreadCount": count})
}

func (a *Server) handleReadNotification(w http.ResponseWriter, r *http.Request) {
	if err := a.store.MarkNotificationRead(chiURLParam(r, "id")); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.publishUnreadCount()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *Server) handleReadAllNotifications(w http.ResponseWriter, r *http.Request) {
	if err := a.store.MarkAllNotificationsRead(); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.publishUnreadCount()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *Server) handleDeleteNotification(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteNotification(chiURLParam(r, "id")); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.publishUnreadCount()
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) enginePaths() (engine.ToolPaths, error) {
	settings, err := a.store.GetSettings()
	if err != nil {
		return engine.ToolPaths{}, err
	}
	return engine.ToolPaths{
		YtDlp: settings.Engine.YtDlpPath, FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath,
	}, nil
}

func (a *Server) handleEngineStatus(w http.ResponseWriter, r *http.Request) {
	paths, err := a.enginePaths()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	settings, _ := a.store.GetSettings()
	diagnostics := a.provider.Diagnostics(r.Context(), paths)
	writeJSON(w, http.StatusOK, map[string]any{
		"diagnostics": diagnostics, "provider": a.provider.Name(), "access": a.access.Status(settings.Access),
		"requirements": []string{"yt-dlp (video extraction and download)", "FFmpeg (merging, audio extraction, subtitles, conversion)", "FFprobe (media metadata)"},
	})
}

func (a *Server) handleEngineCheck(w http.ResponseWriter, r *http.Request) {
	a.handleEngineStatus(w, r)
}

func (a *Server) handleEngineUpdate(w http.ResponseWriter, r *http.Request) {
	paths, err := a.enginePaths()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	result := a.provider.Update(r.Context(), paths)
	fresh := a.provider.Diagnostics(r.Context(), paths)
	writeJSON(w, http.StatusOK, map[string]any{"result": result, "diagnostics": fresh})
}
