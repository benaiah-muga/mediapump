// Package catalog analyses URLs through the extraction provider, normalises the
// result, and annotates it with local library/queue state.
package catalog

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/selector"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/urlinfo"
)

const maxPlaylistPreview = 500

type Service struct {
	store    *store.Store
	provider engine.Provider
	access   *access.Manager
	log      *slog.Logger
}

func New(st *store.Store, provider engine.Provider, accessManager *access.Manager, log *slog.Logger) *Service {
	return &Service{store: st, provider: provider, access: accessManager, log: log}
}

type AnalyzeParams struct {
	URL          string
	AllowGeneric bool
	ProfileID    string
}

// Analyze extracts a video, playlist, or channel preview.
func (s *Service) Analyze(ctx context.Context, params AnalyzeParams) (*model.MediaInfo, *access.Failure) {
	info, err := urlinfo.DetectWith(params.URL, urlinfo.Options{AllowGeneric: params.AllowGeneric})
	if err != nil {
		return nil, &access.Failure{
			Code: "invalid_url", Message: err.Error(),
			Recommendation: "Paste a complete video, playlist, or channel link from a supported platform.",
		}
	}
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, &access.Failure{Code: "settings_error", Message: "Mediapump couldn't read its settings.", Recommendation: "Check that the data directory is readable and restart the daemon.", Detail: err.Error(), NeedsAttention: true}
	}
	cookies, err := s.access.Cookies(settings.Access)
	if err != nil {
		return nil, &access.Failure{
			Code: "cookie_source_error", Message: "Mediapump couldn't read the selected cookie source.",
			Recommendation: "Open Settings -> Access to upload a Netscape cookies.txt file, choose another browser profile, or turn cookies off.",
			Detail:         err.Error(), NeedsAttention: true,
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
	flat := info.Kind == urlinfo.KindPlaylist || info.Kind == urlinfo.KindChannel
	result, err := s.provider.Analyze(cctx, info.URL, engine.AnalyzeOptions{
		Flat: flat, PlaylistLimit: maxPlaylistPreview, Cookies: cookies,
		Paths: engine.ToolPaths{FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath},
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, &access.Failure{Code: "cancelled", Message: "The analysis was cancelled.", Recommendation: "Try again when you're ready."}
		}
		failure := s.access.Classify("engine", err.Error())
		if strings.Contains(strings.ToLower(err.Error()), "deadline exceeded") {
			failure = access.Failure{
				Code: "network", Message: "The analysis timed out.", Detail: failure.Detail,
				Recommendation: "Check your connection or lower the number of simultaneous downloads, then try again.", Retryable: true,
			}
		}
		return nil, &failure
	}
	// The URL kind is authoritative when an extractor reports a broad type.
	switch info.Kind {
	case urlinfo.KindChannel:
		result.Type = "channel"
	case urlinfo.KindPlaylist:
		result.Type = "playlist"
	case urlinfo.KindVideo, urlinfo.KindGeneric:
		result.Type = "video"
	}
	result.URL = info.URL
	result.WebpageURL = info.URL
	if info.Kind == urlinfo.KindVideo {
		result.ID = firstNonEmpty(info.VideoID, result.ID)
	}
	if result.Type != "video" {
		// Ensure every playlist/channel entry can be handed to the queue and
		// annotate download state in one batch query.
		ids := make([]string, 0, len(result.Entries))
		for i := range result.Entries {
			e := &result.Entries[i]
			if normalized, derr := urlinfo.Detect(e.URL); derr == nil && normalized.Kind == urlinfo.KindVideo {
				e.URL = normalized.URL
				if e.ID == "" {
					e.ID = normalized.VideoID
				}
			} else if len(e.ID) == 11 && e.URL == "" {
				e.URL = "https://www.youtube.com/watch?v=" + e.ID
			}
			if e.Uploader == "" {
				e.Uploader = result.Uploader
			}
			ids = append(ids, e.ID)
		}
		states, serr := s.store.VideoStates(ids)
		if serr != nil {
			s.log.Warn("annotate playlist entries", "err", serr)
		} else {
			for i := range result.Entries {
				st := states[result.Entries[i].ID]
				result.Entries[i].Downloaded = st.Downloaded
				result.Entries[i].Queued = st.Queued
			}
		}
	}
	if result.Type == "video" {
		state := s.storeVideoState(result.ID)
		result.Downloaded = state.Downloaded
		result.Queued = state.Queued
		s.setSmartPick(result, settings, params.ProfileID)
	}
	return result, nil
}

func (s *Service) storeVideoState(videoID string) store.VideoState {
	if videoID == "" {
		return store.VideoState{}
	}
	states, err := s.store.VideoStates([]string{videoID})
	if err != nil {
		return store.VideoState{}
	}
	return states[videoID]
}

// setSmartPick evaluates the preview against the selected (or default) profile's
// Smart Quality rule so the interface can show the recommended source format.
func (s *Service) setSmartPick(info *model.MediaInfo, settings config.Settings, profileID string) {
	if profileID == "" {
		profileID = settings.Downloads.DefaultProfileID
	}
	profile, err := s.store.GetProfile(profileID)
	if err != nil && profileID != settings.Downloads.DefaultProfileID {
		profile, err = s.store.GetProfile(settings.Downloads.DefaultProfileID)
	}
	if err != nil || profile == nil || profile.Config.Smart == nil || !profile.Config.Smart.Enabled {
		return
	}
	pick, ok := selector.Recommend(info.Formats, *profile.Config.Smart)
	if !ok {
		return
	}
	info.SmartPick = &model.SmartPick{
		FormatID: pick.FormatID, Label: pick.Label, Height: pick.Height, EstimatedSize: pick.EstimatedSize,
		RequiresConversion: pick.RequiresConversion, Explanation: pick.Explanation,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
