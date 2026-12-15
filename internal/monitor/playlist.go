package monitor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var ErrAlreadySaved = errors.New("that playlist is already saved")

type PlaylistParams struct {
	URL                 string `json:"url"`
	AutoSync            bool   `json:"autoSync"`
	SyncIntervalMinutes int    `json:"syncIntervalMinutes"`
	AutoDownloadNew     bool   `json:"autoDownloadNew"`
	ProfileID           string `json:"profileId"`
}

type PlaylistUpdate struct {
	AutoSync            *bool   `json:"autoSync"`
	SyncIntervalMinutes *int    `json:"syncIntervalMinutes"`
	AutoDownloadNew     *bool   `json:"autoDownloadNew"`
	ProfileID           *string `json:"profileId"`
}

// AddPlaylist saves a playlist snapshot so it can be browsed, downloaded, and synced.
func (s *Service) AddPlaylist(ctx context.Context, p PlaylistParams) (*model.Playlist, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	profileID := strings.TrimSpace(p.ProfileID)
	if profileID == "" {
		profileID = settings.Downloads.DefaultProfileID
	}
	if _, err := s.store.GetProfile(profileID); err != nil {
		return nil, &ValidationError{Message: "Choose a valid download profile."}
	}
	info, fail := s.catalog.Analyze(ctx, catalog.AnalyzeParams{URL: p.URL, ProfileID: profileID})
	if fail != nil {
		return nil, &FailureError{Failure: *fail}
	}
	if info.Type != "playlist" {
		return nil, errors.New("that URL isn't a playlist")
	}
	if _, err := s.store.PlaylistByURL(info.URL); err == nil {
		return nil, ErrAlreadySaved
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	interval := normalizeInterval(p.SyncIntervalMinutes)
	now := nowString()
	items := make([]model.PlaylistItem, 0, len(info.Entries))
	for _, e := range info.Entries {
		if e.URL == "" {
			continue
		}
		items = append(items, model.PlaylistItem{
			ID: uuid.NewString(), VideoID: firstNonEmpty(e.ID, e.URL), URL: e.URL, Title: e.Title,
			Uploader: e.Uploader, Thumbnail: e.Thumbnail, Duration: e.Duration, UploadDate: e.UploadDate,
			Position: e.Position, Downloaded: e.Downloaded, Available: true,
		})
	}
	pl := model.Playlist{
		URL: info.URL, Title: info.Title, Uploader: info.Uploader, Thumbnail: info.Thumbnail,
		Description: info.Description, ItemCount: len(items), AutoSync: p.AutoSync,
		SyncIntervalMinutes: interval, AutoDownloadNew: p.AutoDownloadNew, ProfileID: profileID,
		LastSyncedAt: now, NextSyncAt: nextSyncTime(p.AutoSync, interval), LastSyncStatus: "success",
	}
	created, err := s.store.CreatePlaylist(pl, items)
	if err != nil {
		if store.IsUniqueViolation(err) {
			return nil, ErrAlreadySaved
		}
		return nil, err
	}
	s.publish("playlist.updated", map[string]any{"id": created.ID, "created": true})
	return created, nil
}

// UpdatePlaylistSettings changes sync behavior and recomputes the next sync time.
func (s *Service) UpdatePlaylistSettings(ctx context.Context, id string, upd PlaylistUpdate) (*model.Playlist, error) {
	pl, err := s.store.GetPlaylist(id)
	if err != nil {
		return nil, err
	}
	oldInterval := pl.SyncIntervalMinutes
	if upd.SyncIntervalMinutes != nil {
		pl.SyncIntervalMinutes = normalizeInterval(*upd.SyncIntervalMinutes)
	}
	if upd.AutoSync != nil {
		pl.AutoSync = *upd.AutoSync
	}
	if upd.AutoDownloadNew != nil {
		pl.AutoDownloadNew = *upd.AutoDownloadNew
	}
	if upd.ProfileID != nil {
		pid := strings.TrimSpace(*upd.ProfileID)
		if pid != "" {
			if _, err := s.store.GetProfile(pid); err != nil {
				return nil, &ValidationError{Message: "Choose a valid download profile."}
			}
		}
		pl.ProfileID = pid
	}
	if !pl.AutoSync {
		pl.NextSyncAt = ""
	} else if pl.NextSyncAt == "" || oldInterval != pl.SyncIntervalMinutes {
		pl.NextSyncAt = nextSyncTime(true, pl.SyncIntervalMinutes)
	}
	saved, err := s.store.UpdatePlaylist(*pl)
	if err != nil {
		return nil, err
	}
	s.publish("playlist.updated", map[string]any{"id": id})
	return saved, nil
}

func (s *Service) syncPlaylistInternal(ctx context.Context, id, trigger string, downloadNew bool) (*model.SyncRun, error) {
	pl, err := s.store.GetPlaylist(id)
	if err != nil {
		return nil, err
	}
	prevStatus := pl.LastSyncStatus
	run, err := s.store.CreateSyncRun(model.SyncRun{
		TargetType: "playlist", TargetID: pl.ID, TargetTitle: pl.Title, Trigger: trigger, Status: "running",
	})
	if err != nil {
		return nil, err
	}
	fail := func(failure access.Failure) (*model.SyncRun, error) {
		now := nowString()
		pl.LastSyncedAt = now
		pl.NextSyncAt = nextSyncTime(pl.AutoSync, pl.SyncIntervalMinutes)
		pl.LastSyncStatus = "failed"
		pl.LastSyncError = failure.Message
		_, _ = s.store.UpdatePlaylist(*pl)
		_ = s.store.FinishSyncRun(run.ID, "failed", 0, 0, failure.Message, failure.Detail)
		run.Status, run.FinishedAt, run.Error = "failed", now, failure.Message
		s.publishSync(run)
		s.publish("playlist.updated", map[string]any{"id": id})
		if prevStatus != "failed" {
			s.notify.Create("playlist_sync", "Playlist sync failed: "+pl.Title, failure.Message+" "+failure.Recommendation, "/playlists")
		}
		return run, &FailureError{Failure: failure}
	}
	info, cfail := s.catalog.Analyze(ctx, catalog.AnalyzeParams{URL: pl.URL})
	if cfail != nil {
		return fail(*cfail)
	}
	existing, err := s.store.ListPlaylistItems(pl.ID)
	if err != nil {
		return nil, err
	}
	existingByKey := make(map[string]model.PlaylistItem, len(existing))
	for _, it := range existing {
		existingByKey[itemKey(it.VideoID, it.URL)] = it
	}
	currentKeys := map[string]bool{}
	updates := make([]model.PlaylistItem, 0)
	newItems := make([]model.PlaylistItem, 0)
	newEntries := map[string]model.PlaylistItem{}
	newEntryData := map[string]model.PlaylistEntry{}
	for _, e := range info.Entries {
		if e.URL == "" {
			continue
		}
		key := itemKey(e.ID, e.URL)
		if currentKeys[key] {
			continue
		}
		currentKeys[key] = true
		pos := e.Position
		if pos <= 0 {
			pos = len(currentKeys)
		}
		if old, ok := existingByKey[key]; ok {
			u := old
			u.URL, u.Title, u.Uploader, u.Thumbnail = e.URL, e.Title, e.Uploader, e.Thumbnail
			u.Duration, u.UploadDate, u.Position, u.Available = e.Duration, e.UploadDate, pos, true
			u.Downloaded = old.Downloaded || e.Downloaded
			updates = append(updates, u)
			newEntryData[key] = e
			continue
		}
		item := model.PlaylistItem{
			ID: uuid.NewString(), PlaylistID: pl.ID, VideoID: firstNonEmpty(e.ID, e.URL), URL: e.URL,
			Title: e.Title, Uploader: e.Uploader, Thumbnail: e.Thumbnail, Duration: e.Duration,
			UploadDate: e.UploadDate, Position: pos, Downloaded: e.Downloaded, Available: true,
		}
		newItems = append(newItems, item)
		newEntries[key] = item
		newEntryData[key] = e
	}
	removeIDs := []string{}
	for key, it := range existingByKey {
		if !currentKeys[key] {
			removeIDs = append(removeIDs, it.ID)
		}
	}
	if err := s.store.UpdatePlaylistItemsOrder(updates); err != nil {
		return nil, err
	}
	if len(newItems) > 0 {
		if err := s.store.InsertPlaylistItems(newItems); err != nil {
			return nil, err
		}
	}
	if len(removeIDs) > 0 {
		if _, err := s.store.DeletePlaylistItems(removeIDs); err != nil {
			return nil, err
		}
	}
	queued := 0
	var warnings []string
	if downloadNew {
		for key, item := range newEntries {
			e := newEntryData[key]
			if e.URL == "" || e.Downloaded || e.Queued || item.Downloaded {
				continue
			}
			jobReq := model.JobRequest{
				URL: e.URL, VideoID: e.ID, Title: e.Title, Uploader: e.Uploader, Thumbnail: e.Thumbnail,
				Duration: e.Duration, UploadDate: e.UploadDate, PlaylistID: pl.ID, PlaylistTitle: pl.Title,
				PlaylistItemID: item.ID, ProfileID: pl.ProfileID, ApplyProfile: true,
			}
			if _, qerr := s.queue.Create(ctx, jobReq); qerr != nil {
				warnings = append(warnings, qerr.Error())
				continue
			}
			queued++
		}
	}
	now := nowString()
	pl.Title, pl.Thumbnail, pl.Description = firstNonEmpty(info.Title, pl.Title), firstNonEmpty(info.Thumbnail, pl.Thumbnail), firstNonEmpty(info.Description, pl.Description)
	pl.ItemCount = len(currentKeys)
	pl.LastSyncedAt = now
	pl.NextSyncAt = nextSyncTime(pl.AutoSync, pl.SyncIntervalMinutes)
	pl.LastSyncStatus = "success"
	pl.LastSyncError = ""
	if _, err := s.store.UpdatePlaylist(*pl); err != nil {
		return nil, err
	}
	details := ""
	if len(warnings) > 0 {
		details = strings.Join(warnings, "; ")
	}
	_ = s.store.FinishSyncRun(run.ID, "success", len(newItems), queued, "", details)
	run.Status, run.FinishedAt, run.NewItems, run.Queued, run.Details = "success", now, len(newItems), queued, details
	s.publishSync(run)
	s.publish("playlist.updated", map[string]any{"id": id})
	if len(newItems) > 0 || queued > 0 {
		body := pluralize(len(newItems), "new video") + " found"
		if queued > 0 {
			body += ", " + pluralize(queued, "video") + " queued"
		}
		if len(warnings) > 0 {
			body += fmt.Sprintf(" (%d couldn't be queued)", len(warnings))
		}
		s.notify.Create("playlist_sync", "Playlist synced: "+pl.Title, body, "/playlists?playlist="+pl.ID)
	}
	return run, nil
}

func itemKey(videoID, url string) string {
	if strings.TrimSpace(videoID) != "" {
		return "v:" + videoID
	}
	return "u:" + url
}

func pluralize(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
