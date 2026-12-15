package monitor

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/catalog"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/queue"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

var ErrChannelAlreadySaved = errors.New("that channel is already monitored")

type ChannelParams struct {
	URL                  string `json:"url"`
	AutoDownload         bool   `json:"autoDownload"`
	CheckIntervalMinutes int    `json:"checkIntervalMinutes"`
	ProfileID            string `json:"profileId"`
	Destination          string `json:"destination"`
	IgnoreShorts         bool   `json:"ignoreShorts"`
	MinDurationSeconds   int    `json:"minDurationSeconds"`
	MaxDurationSeconds   int    `json:"maxDurationSeconds"`
	SubtitlesMode        string `json:"subtitlesMode"`
	SubtitleLanguages    string `json:"subtitleLanguages"`
	Notify               bool   `json:"notify"`
}

func validSubtitlesMode(mode string) bool {
	switch mode {
	case "", "profile", "embed", "write", "none":
		return true
	default:
		return false
	}
}

// AddChannel starts monitoring a channel. Existing uploads are recorded but not
// treated as new, so auto-download only applies to future uploads.
func (s *Service) AddChannel(ctx context.Context, p ChannelParams) (*model.Channel, error) {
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
	if err := config.ValidateRelativeDir(p.Destination); err != nil {
		return nil, &ValidationError{Message: "Destination: " + err.Error()}
	}
	if p.MinDurationSeconds < 0 || p.MaxDurationSeconds < 0 {
		return nil, &ValidationError{Message: "Duration limits cannot be negative."}
	}
	if p.MaxDurationSeconds > 0 && p.MinDurationSeconds > p.MaxDurationSeconds {
		return nil, &ValidationError{Message: "Minimum duration must be less than or equal to the maximum."}
	}
	if !validSubtitlesMode(p.SubtitlesMode) {
		return nil, &ValidationError{Message: "Subtitle mode must be profile, embed, write, or none."}
	}
	interval := normalizeInterval(p.CheckIntervalMinutes)
	info, fail := s.catalog.Analyze(ctx, catalog.AnalyzeParams{URL: p.URL})
	if fail != nil {
		return nil, &FailureError{Failure: *fail}
	}
	if info.Type != "channel" {
		return nil, errors.New("that URL isn't a channel")
	}
	if _, err := s.store.ChannelByURL(info.URL); err == nil {
		return nil, ErrChannelAlreadySaved
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	now := nowString()
	mode := p.SubtitlesMode
	if mode == "" {
		mode = "profile"
	}
	ch := model.Channel{
		URL: info.URL, ChannelID: info.ChannelID, Name: info.Title, Thumbnail: info.Thumbnail,
		Description: info.Description, AutoDownload: p.AutoDownload, CheckIntervalMinutes: interval,
		ProfileID: profileID, Destination: strings.TrimSpace(p.Destination), IgnoreShorts: p.IgnoreShorts,
		MinDurationSeconds: p.MinDurationSeconds, MaxDurationSeconds: p.MaxDurationSeconds,
		SubtitlesMode: mode, SubtitleLanguages: p.SubtitleLanguages, Notify: p.Notify,
		LastCheckedAt: now, NextCheckAt: nextSyncTime(true, interval), LastCheckStatus: "initial",
	}
	videos := channelVideosFromEntries(info.Entries)
	created, err := s.store.CreateChannel(ch, videos)
	if err != nil {
		if store.IsUniqueViolation(err) {
			return nil, ErrChannelAlreadySaved
		}
		return nil, err
	}
	s.publish("channel.updated", map[string]any{"id": created.ID, "created": true})
	return created, nil
}

func channelVideosFromEntries(entries []model.PlaylistEntry) []model.ChannelVideo {
	videos := make([]model.ChannelVideo, 0, len(entries))
	for _, e := range entries {
		if e.URL == "" {
			continue
		}
		videos = append(videos, model.ChannelVideo{
			VideoID: firstNonEmpty(e.ID, e.URL), URL: e.URL, Title: e.Title, Thumbnail: e.Thumbnail,
			Duration: e.Duration, UploadDate: e.UploadDate, Position: e.Position, Downloaded: e.Downloaded,
		})
	}
	return videos
}

func (s *Service) checkChannelInternal(ctx context.Context, id, trigger string) (*model.SyncRun, error) {
	ch, err := s.store.GetChannel(id)
	if err != nil {
		return nil, err
	}
	prevStatus := ch.LastCheckStatus
	run, err := s.store.CreateSyncRun(model.SyncRun{
		TargetType: "channel", TargetID: ch.ID, TargetTitle: ch.Name, Trigger: trigger, Status: "running",
	})
	if err != nil {
		return nil, err
	}
	fail := func(failure access.Failure) (*model.SyncRun, error) {
		now := nowString()
		next := nextSyncTime(true, ch.CheckIntervalMinutes)
		_ = s.store.UpdateChannelCheckState(ch.ID, now, next, "failed", failure.Message)
		_ = s.store.FinishSyncRun(run.ID, "failed", 0, 0, failure.Message, failure.Detail)
		run.Status, run.FinishedAt, run.Error = "failed", now, failure.Message
		s.publishSync(run)
		s.publish("channel.updated", map[string]any{"id": ch.ID})
		if ch.Notify && prevStatus != "failed" {
			kind := "access_issue"
			if failure.Code == "engine_missing" {
				kind = "engine_error"
			}
			s.notify.Create(kind, "Channel check failed: "+ch.Name, failure.Message+" "+failure.Recommendation, "/channels")
		}
		return run, &FailureError{Failure: failure}
	}
	info, cfail := s.catalog.Analyze(ctx, catalog.AnalyzeParams{URL: ch.URL})
	if cfail != nil {
		return fail(*cfail)
	}
	now := nowString()
	if info.Title != "" && info.Title != ch.Name || info.Thumbnail != "" && info.Thumbnail != ch.Thumbnail {
		_ = s.store.UpdateChannelMeta(ch.ID, firstNonEmpty(info.ChannelID, ch.ChannelID), firstNonEmpty(info.Title, ch.Name), firstNonEmpty(info.Thumbnail, ch.Thumbnail), ch.Description)
		ch.Name = firstNonEmpty(info.Title, ch.Name)
		ch.Thumbnail = firstNonEmpty(info.Thumbnail, ch.Thumbnail)
		ch.ChannelID = firstNonEmpty(info.ChannelID, ch.ChannelID)
	}
	entryByKey := map[string]model.PlaylistEntry{}
	for _, e := range info.Entries {
		entryByKey[itemKey(e.ID, e.URL)] = e
	}
	newVideos, err := s.store.UpsertChannelVideos(ch.ID, channelVideosFromEntries(info.Entries))
	if err != nil {
		return nil, err
	}
	queued := 0
	var warnings []string
	if ch.AutoDownload && len(newVideos) > 0 {
		profile, perr := s.profileFor(ch.ProfileID)
		if perr != nil {
			warnings = append(warnings, "download profile not found")
		} else {
			for _, v := range newVideos {
				key := itemKey(v.VideoID, v.URL)
				e, ok := entryByKey[key]
				if !ok {
					e = model.PlaylistEntry{ID: v.VideoID, URL: v.URL, Title: v.Title, Uploader: ch.Name, Thumbnail: v.Thumbnail, Duration: v.Duration, UploadDate: v.UploadDate}
				}
				if e.Queued || e.Downloaded || v.Downloaded || !autoDownloadAllowed(*ch, e) {
					continue
				}
				jobReq := model.JobRequest{
					URL: e.URL, VideoID: firstNonEmpty(e.ID, v.VideoID), Title: e.Title, Uploader: ch.Name,
					Thumbnail: e.Thumbnail, Duration: e.Duration, UploadDate: e.UploadDate,
					ChannelVideoID: v.ID, ProfileID: profile.ID,
				}
				queue.ApplyProfileConfig(&jobReq, profile.Config)
				jobReq.ProfileID = profile.ID
				jobReq.ChannelVideoID = v.ID
				if ch.Destination != "" {
					jobReq.Destination = ch.Destination
				}
				applyChannelSubtitleOverrides(&jobReq, ch.SubtitlesMode, ch.SubtitleLanguages)
				if _, qerr := s.queue.Create(ctx, jobReq); qerr != nil {
					warnings = append(warnings, qerr.Error())
					continue
				}
				queued++
			}
		}
	}
	// Notification about new uploads (not every empty check).
	if ch.Notify && len(newVideos) > 0 {
		notified := newVideos
		if ch.IgnoreShorts {
			filtered := make([]model.ChannelVideo, 0, len(newVideos))
			for _, v := range newVideos {
				if !urlinfo.IsPlaylistEntryShort(v.URL) {
					filtered = append(filtered, v)
				}
			}
			notified = filtered
		}
		if len(notified) > 0 {
			title := "New upload from " + ch.Name
			if len(notified) != 1 {
				title = "New uploads from " + ch.Name
			}
			var titles []string
			for i, v := range notified {
				if i >= 3 {
					break
				}
				titles = append(titles, v.Title)
			}
			body := strings.Join(titles, " · ")
			if len(notified) > 3 {
				body += fmt.Sprintf(" and %d more", len(notified)-3)
			}
			if queued > 0 {
				body += fmt.Sprintf(": %d queued", queued)
			}
			s.notify.Create("new_upload", title, body, "/channels?channel="+ch.ID)
		}
	}
	next := nextSyncTime(true, ch.CheckIntervalMinutes)
	status := "success"
	errMsg := ""
	if len(warnings) > 0 {
		status = "success"
	}
	_ = s.store.UpdateChannelCheckState(ch.ID, now, next, status, errMsg)
	details := strings.Join(warnings, "; ")
	_ = s.store.FinishSyncRun(run.ID, "success", len(newVideos), queued, "", details)
	run.Status, run.FinishedAt, run.NewItems, run.Queued, run.Details = "success", now, len(newVideos), queued, details
	s.publishSync(run)
	s.publish("channel.updated", map[string]any{"id": ch.ID})
	return run, nil
}

func autoDownloadAllowed(ch model.Channel, e model.PlaylistEntry) bool {
	if e.IsLive {
		return false
	}
	if ch.IgnoreShorts && urlinfo.IsPlaylistEntryShort(e.URL) {
		return false
	}
	if e.Duration <= 0 {
		return ch.MinDurationSeconds == 0 && ch.MaxDurationSeconds == 0
	}
	if ch.MinDurationSeconds > 0 && e.Duration < float64(ch.MinDurationSeconds) {
		return false
	}
	if ch.MaxDurationSeconds > 0 && e.Duration > float64(ch.MaxDurationSeconds) {
		return false
	}
	return true
}

func applyChannelSubtitleOverrides(req *model.JobRequest, mode, langs string) {
	parsed := parseSubtitleLanguages(langs)
	switch mode {
	case "none":
		req.Subtitles = []string{}
		req.AutoSubtitles = false
		req.EmbedSubtitles = false
		req.WriteSubtitles = false
	case "embed":
		if len(parsed) > 0 {
			req.Subtitles = parsed
		} else if len(req.Subtitles) == 0 {
			req.Subtitles = []string{"en"}
		}
		req.EmbedSubtitles = true
		req.WriteSubtitles = false
	case "write":
		if len(parsed) > 0 {
			req.Subtitles = parsed
		} else if len(req.Subtitles) == 0 {
			req.Subtitles = []string{"en"}
		}
		req.WriteSubtitles = true
		req.EmbedSubtitles = false
	}
}

func parseSubtitleLanguages(s string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == ';' }) {
		part = strings.TrimSpace(part)
		if part == "" || len(part) > 40 || seen[part] {
			continue
		}
		seen[part] = true
		out = append(out, part)
	}
	return out
}
