package queue

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/selector"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

// ValidationError is returned when a job request cannot be accepted.
type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func validation(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

// ApplyProfileConfig copies a profile's format choices into a request.
func ApplyProfileConfig(req *model.JobRequest, cfg model.ProfileConfig) {
	req.AudioOnly = cfg.AudioOnly
	req.VideoOnly = cfg.VideoOnly
	req.Quality = cfg.Quality
	req.Container = cfg.Container
	req.VideoCodec = cfg.VideoCodec
	req.AudioFormat = cfg.AudioFormat
	req.AudioBitrate = cfg.AudioBitrate
	req.AudioCodec = cfg.AudioCodec
	req.Subtitles = append([]string{}, cfg.Subtitles...)
	req.AutoSubtitles = cfg.AutoSubtitles
	req.EmbedSubtitles = cfg.EmbedSubtitles
	req.WriteSubtitles = cfg.WriteSubtitles
	req.EmbedThumbnail = cfg.EmbedThumbnail
	req.EmbedMetadata = cfg.EmbedMetadata
	req.WriteThumbnail = cfg.WriteThumbnail
	req.WriteInfoJSON = cfg.WriteInfoJSON
	req.FilenameTemplate = cfg.FilenameTemplate
	req.Destination = cfg.Destination
	if cfg.Organization != nil {
		req.Organization = append([]string{}, cfg.Organization...)
	}
	if req.Category == "" {
		req.Category = cfg.Category
	}
	req.Smart = cfg.Smart
	req.FormatID = ""
	req.FormatHasVideo = false
	req.FormatHasAudio = false
	req.FormatLabel = ""
	req.ApplyProfile = false
}

// Create validates and resolves a request, persists it as a queued job, and wakes
// the scheduler. Profile and goal settings are snapshotted into the request.
func (m *Manager) Create(ctx context.Context, input model.JobRequest) (*model.Job, error) {
	settings, err := m.store.GetSettings()
	if err != nil {
		return nil, err
	}
	info, err := urlinfo.DetectWith(input.URL, urlinfo.Options{AllowGeneric: m.allowGeneric})
	if err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}
	if info.Kind == urlinfo.KindPlaylist || info.Kind == urlinfo.KindChannel {
		return nil, validation("Playlists and channels contain many videos. Choose the videos you want from the preview instead of queuing the collection URL.")
	}
	req := input
	if req.URL == "" {
		req.URL = info.URL
	}
	req.URL = info.URL
	req.VideoID = firstNonEmpty(info.VideoID, req.VideoID)
	if strings.TrimSpace(req.OutputRoot) != "" {
		abs, err := filepath.Abs(config.ExpandPath(req.OutputRoot))
		if err != nil {
			return nil, validation("The download folder path is not valid.")
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			return nil, validation("The download folder path points to a file, not a folder.")
		}
		req.OutputRoot = abs
	} else {
		req.OutputRoot = ""
	}
	req.ApplyProfile = false
	req.ProfileID = strings.TrimSpace(req.ProfileID)
	if req.ProfileID == "" {
		req.ProfileID = settings.Downloads.DefaultProfileID
	}
	profile, err := m.store.GetProfile(req.ProfileID)
	if err != nil {
		if req.ProfileID == "" {
			return nil, &ValidationError{Message: "Choose a download profile before starting."}
		}
		return nil, &ValidationError{Message: "That download profile no longer exists."}
	}
	if input.ApplyProfile {
		ApplyProfileConfig(&req, profile.Config)
		req.ProfileID = profile.ID
	}
	// Resolve unset values from the selected profile, then global defaults.
	pc := profile.Config
	if req.Quality == "" {
		req.Quality = firstNonEmpty(pc.Quality, "best")
	}
	if req.Container == "" {
		req.Container = firstNonEmpty(pc.Container, "mp4")
	}
	if req.VideoCodec == "" {
		req.VideoCodec = firstNonEmpty(pc.VideoCodec, "any")
	}
	if req.AudioFormat == "" {
		req.AudioFormat = firstNonEmpty(pc.AudioFormat, "mp3")
	}
	if req.AudioBitrate == 0 {
		if pc.AudioBitrate > 0 {
			req.AudioBitrate = pc.AudioBitrate
		} else {
			req.AudioBitrate = 192
		}
	}
	if req.AudioCodec == "" {
		req.AudioCodec = firstNonEmpty(pc.AudioCodec, "any")
	}
	if req.Subtitles == nil {
		req.Subtitles = append([]string{}, pc.Subtitles...)
	}
	if req.Smart == nil {
		req.Smart = pc.Smart
	}
	if strings.TrimSpace(req.FilenameTemplate) == "" {
		req.FilenameTemplate = firstNonEmpty(pc.FilenameTemplate, settings.Downloads.FilenameTemplate)
	}
	if req.FlatOutput {
		req.Organization = nil
	} else {
		if strings.TrimSpace(req.Destination) == "" {
			req.Destination = pc.Destination
		}
		if req.Organization == nil {
			if len(pc.Organization) > 0 {
				req.Organization = append([]string{}, pc.Organization...)
			} else {
				req.Organization = append([]string{}, settings.Downloads.Organization...)
			}
		}
	}
	if req.Category == "" {
		req.Category = pc.Category
	}
	req.Category = truncate(strings.TrimSpace(req.Category), 80)
	req.Title = truncate(strings.TrimSpace(req.Title), 500)
	req.Uploader = truncate(strings.TrimSpace(req.Uploader), 200)
	req.FormatLabel = truncate(strings.TrimSpace(req.FormatLabel), 160)
	req.ProfileID = profile.ID
	if strings.HasPrefix(req.Quality, "smart") {
		req.Quality = "smart"
	}
	if req.Quality == "smart" && (req.Smart == nil || !req.Smart.Enabled) {
		return nil, validation("Smart quality needs an enabled Smart rule. Choose a standard quality or edit the profile's Smart rule.")
	}
	// Validate and normalise all format/output choices through one code path.
	cfg := model.ProfileConfig{
		AudioOnly: req.AudioOnly, VideoOnly: req.VideoOnly, Quality: req.Quality, Container: req.Container,
		VideoCodec: req.VideoCodec, AudioFormat: req.AudioFormat, AudioBitrate: req.AudioBitrate,
		AudioCodec: req.AudioCodec, Subtitles: req.Subtitles, AutoSubtitles: req.AutoSubtitles,
		EmbedSubtitles: req.EmbedSubtitles, WriteSubtitles: req.WriteSubtitles, EmbedThumbnail: req.EmbedThumbnail,
		EmbedMetadata: req.EmbedMetadata, WriteThumbnail: req.WriteThumbnail, WriteInfoJSON: req.WriteInfoJSON,
		FilenameTemplate: req.FilenameTemplate, Destination: req.Destination, Category: req.Category,
		Organization: req.Organization, Smart: req.Smart,
	}
	if err := config.ValidateProfileConfig(&cfg, "queue"); err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}
	req.Quality, req.Container, req.VideoCodec = cfg.Quality, cfg.Container, cfg.VideoCodec
	req.AudioFormat, req.AudioBitrate, req.AudioCodec = cfg.AudioFormat, cfg.AudioBitrate, cfg.AudioCodec
	req.Subtitles = cfg.Subtitles
	req.AutoSubtitles, req.EmbedSubtitles, req.WriteSubtitles = cfg.AutoSubtitles, cfg.EmbedSubtitles, cfg.WriteSubtitles
	req.EmbedThumbnail, req.EmbedMetadata, req.WriteThumbnail, req.WriteInfoJSON = cfg.EmbedThumbnail, cfg.EmbedMetadata, cfg.WriteThumbnail, cfg.WriteInfoJSON
	req.Destination, req.Organization, req.Smart = cfg.Destination, cfg.Organization, cfg.Smart
	req.FilenameTemplate, err = organizer.PrepareFilenameTemplate(cfg.FilenameTemplate)
	if err != nil {
		return nil, &ValidationError{Message: err.Error()}
	}
	if req.FormatID != "" {
		if !selector.ValidFormatID(req.FormatID) {
			return nil, validation("The selected source format ID isn't valid.")
		}
		if req.Quality == "smart" {
			req.Quality = "best"
		}
	}
	if req.Priority < 0 || req.Priority > 10 {
		return nil, validation("Priority must be between 0 and 10.")
	}
	if strings.TrimSpace(req.ScheduledAt) != "" {
		t, perr := time.Parse(time.RFC3339, req.ScheduledAt)
		if perr != nil {
			t, perr = time.Parse(time.RFC3339Nano, req.ScheduledAt)
		}
		if perr != nil {
			return nil, validation("Scheduled time must be a valid ISO-8601 timestamp.")
		}
		if t.Before(time.Now().Add(-2 * time.Minute)) {
			return nil, validation("Scheduled time is in the past.")
		}
		req.ScheduledAt = t.UTC().Format(time.RFC3339)
	}
	job := model.Job{
		URL: req.URL, VideoID: req.VideoID, Type: "video", Title: req.Title, Uploader: req.Uploader,
		Thumbnail: req.Thumbnail, Duration: req.Duration, PlaylistID: req.PlaylistID, PlaylistTitle: req.PlaylistTitle,
		PlaylistItemID: req.PlaylistItemID, ProfileID: req.ProfileID, Request: req, Status: model.JobQueued,
		Priority: req.Priority, MaxAttempts: settings.Downloads.MaxAttempts, ScheduledAt: req.ScheduledAt,
	}
	created, err := m.store.CreateJob(job)
	if err != nil {
		return nil, err
	}
	if req.PlaylistItemID != "" {
		if err := m.store.SetPlaylistItemJob(req.PlaylistItemID, created.ID); err != nil {
			m.log.Warn("link playlist item", "err", err, "item", req.PlaylistItemID)
		}
	}
	if req.ChannelVideoID != "" {
		if err := m.store.SetChannelVideoJob(req.ChannelVideoID, created.ID); err != nil {
			m.log.Warn("link channel video", "err", err, "video", req.ChannelVideoID)
		}
	}
	m.publish("job.created", created)
	m.Trigger()
	return created, nil
}

// CreateBulkResult reports per-request outcomes for batch UI operations.
type CreateBulkResult struct {
	Jobs   []*model.Job `json:"jobs"`
	Errors []BulkError  `json:"errors"`
}

type BulkError struct {
	Index   int    `json:"index"`
	URL     string `json:"url,omitempty"`
	Message string `json:"message"`
}

// CreateBulk attempts every request and reports failures without hiding successes.
func (m *Manager) CreateBulk(ctx context.Context, reqs []model.JobRequest) CreateBulkResult {
	result := CreateBulkResult{Jobs: []*model.Job{}, Errors: []BulkError{}}
	for i, req := range reqs {
		job, err := m.Create(ctx, req)
		if err != nil {
			result.Errors = append(result.Errors, BulkError{Index: i, URL: req.URL, Message: err.Error()})
			continue
		}
		result.Jobs = append(result.Jobs, job)
	}
	return result
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncate(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}
