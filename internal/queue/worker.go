package queue

import (
	"context"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/selector"
	"github.com/benaiah-muga/mediapump/internal/store"
)

// runJob executes one attempt. The job's status is guarded at every transition
// so pausing, cancelling, or shutting down can win safely at any point.
func (m *Manager) runJob(ctx context.Context, job model.Job, active *activeJob) {
	settings, err := m.store.GetSettings()
	if err != nil {
		m.log.Error("read settings for job", "job", job.ID, "err", err)
		return
	}
	if ctx.Err() != nil || active.getReason() != "" {
		return
	}
	attempts := job.Attempts + 1
	started, err := m.store.StartJobAttempt(job.ID, model.JobAnalyzing, attempts)
	if err != nil {
		m.log.Error("start job attempt", "job", job.ID, "err", err)
		return
	}
	if !started {
		return
	}
	job.Attempts = attempts
	m.publishJob(job.ID)

	cookies, err := m.access.Cookies(settings.Access)
	if err != nil {
		m.handleFailure(job, active, access.Failure{
			Code: "cookie_source_error", Message: "Mediapump couldn't read the selected cookie source.",
			Recommendation: "Open Settings -> Access to upload a Netscape cookies.txt file, choose another browser or profile, or turn cookies off.",
			Detail:         err.Error(), NeedsAttention: true,
		})
		return
	}
	paths := engine.ToolPaths{FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath}
	req := job.Request
	needAnalyze := job.Title == "" || (req.Quality == "smart" && req.FormatID == "" && req.Smart != nil && req.Smart.Enabled && !req.AudioOnly)
	if needAnalyze {
		info, aerr := m.provider.Analyze(ctx, job.URL, engine.AnalyzeOptions{Flat: false, Cookies: cookies, Paths: paths})
		if aerr != nil {
			if active.getReason() != "" || ctx.Err() != nil {
				return
			}
			m.handleAttemptError(job, active, "engine", aerr, nil)
			return
		}
		if active.getReason() != "" || ctx.Err() != nil {
			return
		}
		if info != nil {
			if job.Title == "" {
				job.Title = info.Title
			}
			if job.Uploader == "" {
				job.Uploader = info.Uploader
			}
			if job.Thumbnail == "" {
				job.Thumbnail = info.Thumbnail
			}
			if job.VideoID == "" {
				job.VideoID = info.ID
			}
			if job.Duration == 0 {
				job.Duration = info.Duration
			}
			req.Title = firstNonEmpty(req.Title, job.Title)
			req.Uploader = firstNonEmpty(req.Uploader, job.Uploader)
			req.Thumbnail = firstNonEmpty(req.Thumbnail, job.Thumbnail)
			req.VideoID = firstNonEmpty(req.VideoID, job.VideoID)
			req.UploadDate = firstNonEmpty(req.UploadDate, info.UploadDate)
			if req.Duration == 0 {
				req.Duration = job.Duration
			}
			if req.Quality == "smart" && !req.AudioOnly && req.FormatID == "" && req.Smart != nil && req.Smart.Enabled {
				if len(info.Formats) == 0 {
					m.handleFailure(job, active, access.Failure{
						Code: "format_unavailable", Message: "Mediapump couldn't read any downloadable formats for Smart selection.",
						Recommendation: "Retry the job, or choose a standard quality in the preview.",
					})
					return
				}
				pick, ok := selector.Recommend(info.Formats, *req.Smart)
				if !ok {
					m.handleFailure(job, active, access.Failure{
						Code: "format_unavailable", Message: "No format matched the profile's Smart rule.",
						Recommendation: "Adjust the Smart rule or choose a standard quality in the preview.",
					})
					return
				}
				req.FormatID = pick.FormatID
				req.FormatHasVideo = true
				req.FormatHasAudio = pick.HasAudio
				req.FormatLabel = pick.Label
				req.Quality = "best"
				if req.Smart.PreferredContainer != "" {
					req.Container = req.Smart.PreferredContainer
				}
			}
		}
		job.Request = req
		if uerr := m.store.UpdateJobResolved(job.ID, job.Title, job.Uploader, job.VideoID, job.Thumbnail, job.Duration, req); uerr != nil {
			m.log.Warn("persist resolved metadata", "job", job.ID, "err", uerr)
		}
		m.publishJob(job.ID)
	}
	if ctx.Err() != nil || active.getReason() != "" {
		return
	}
	organization := req.Organization
	if !req.FlatOutput && len(organization) == 0 {
		organization = settings.Downloads.Organization
	}
	outputRoot := strings.TrimSpace(req.OutputRoot)
	if outputRoot == "" {
		outputRoot = settings.Downloads.Directory
	}
	outDir, err := organizer.DestinationDir(outputRoot, req, organization, time.Now())
	if err != nil {
		m.handleFailure(job, active, access.Failure{
			Code: "invalid_output", Message: "The download folder couldn't be resolved safely.",
			Recommendation: "Check the folder template and destination in Settings → Downloads.", Detail: err.Error(),
		})
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		m.handleFailure(job, active, access.Failure{
			Code: "storage_error", Message: "Mediapump couldn't create the download folder.",
			Recommendation: "Check folder permissions and free disk space, or choose another folder in Settings → Downloads.", Detail: err.Error(), NeedsAttention: true,
		})
		return
	}
	template := firstNonEmpty(req.FilenameTemplate, settings.Downloads.FilenameTemplate)
	template, err = organizer.PrepareFilenameTemplate(template)
	if err != nil {
		m.handleFailure(job, active, access.Failure{
			Code: "invalid_template", Message: "The filename template is not valid.",
			Recommendation: "Open Settings → Downloads and correct the filename template.", Detail: err.Error(),
		})
		return
	}
	moved, err := m.store.TransitionJobStatus(job.ID, []string{"analyzing", "downloading", "processing"}, model.JobDownloading, "Downloading", false)
	if err != nil {
		m.log.Error("transition job to downloading", "job", job.ID, "err", err)
		return
	}
	if !moved {
		return
	}
	m.publishJob(job.ID)

	rate := settings.Bandwidth.RateAt(time.Now())
	spec := engine.DownloadSpec{
		JobID: job.ID, URL: job.URL, OutputDir: outDir, OutputTemplate: template, Request: req,
		Cookies: cookies, Paths: paths, LimitRateKbps: rate,
	}
	cleanupPartials := func() {
		if err := engine.CleanupPartialFiles(outDir, job.ID, job.URL); err != nil {
			m.log.Warn("remove partial download files", "job", job.ID, "err", err)
		}
	}
	processingSet := false
	var lastWrite time.Time
	lastStage := "downloading"
	spec.OnProgress = func(p engine.Progress) {
		if active.getReason() != "" || ctx.Err() != nil {
			return
		}
		stage := "Downloading"
		if p.Stage == "processing" {
			stage = "Processing"
		}
		if stage == "Processing" && !processingSet {
			ok, terr := m.store.TransitionJobStatus(job.ID, []string{"analyzing", "downloading"}, model.JobProcessing, "Processing", false)
			if terr != nil {
				m.log.Warn("transition job to processing", "job", job.ID, "err", terr)
				return
			}
			if !ok {
				return
			}
			processingSet = true
			m.publishJob(job.ID)
		}
		now := time.Now()
		if now.Sub(lastWrite) < 350*time.Millisecond && p.Percent < 100 && stage == lastStage {
			return
		}
		lastWrite = now
		lastStage = stage
		updated, uerr := m.store.UpdateJobProgress(job.ID, store.JobProgress{
			Progress: p.Percent, DownloadedBytes: p.DownloadedBytes, TotalBytes: p.TotalBytes,
			Speed: p.Speed, ETA: p.ETA, Stage: stage,
		})
		if uerr != nil {
			m.log.Warn("update job progress", "job", job.ID, "err", uerr)
			return
		}
		if !updated {
			return
		}
		job.Progress = p.Percent
		job.DownloadedBytes = p.DownloadedBytes
		job.TotalBytes = p.TotalBytes
		job.Speed = p.Speed
		job.ETA = p.ETA
		job.Stage = stage
		job.Status = model.JobDownloading
		if stage == "Processing" {
			job.Status = model.JobProcessing
		}
		m.publishJob(job.ID)
	}
	result, derr := m.provider.Download(ctx, spec, spec.OnProgress)
	if derr != nil {
		if active.getReason() != "" || ctx.Err() != nil {
			return
		}
		m.handleAttemptError(job, active, "engine", derr, cleanupPartials)
		return
	}
	discardResult := func() {
		removeDownloadResult(outDir, result)
	}
	if active.getReason() != "" || ctx.Err() != nil {
		discardResult()
		return
	}
	if !processingSet {
		moved, err = m.store.TransitionJobStatus(job.ID, []string{"analyzing", "downloading", "processing"}, model.JobProcessing, "Processing", false)
		if err != nil {
			m.log.Error("transition job to processing", "job", job.ID, "err", err)
			discardResult()
			return
		}
		if !moved {
			discardResult()
			return
		}
		m.publishJob(job.ID)
	}
	if !organizer.Within(outDir, result.FilePath, false) {
		m.handleFailure(job, active, access.Failure{
			Code: "unsafe_output", Message: "The extraction engine reported a file outside the download folder.",
			Recommendation: "Run the job again. If it repeats, check the filename template and the engine version.", Detail: filepath.Clean(result.FilePath),
		})
		return
	}
	if active.getReason() != "" || ctx.Err() != nil {
		discardResult()
		return
	}
	var fileID string
	if m.library != nil {
		libFile, ierr := m.library.IngestDownload(ctx, job, result)
		if ierr != nil {
			if active.getReason() != "" || ctx.Err() != nil {
				return
			}
			m.handleFailure(job, active, access.Failure{
				Code: "library_error", Message: "The media downloaded, but Mediapump couldn't add it to the library.",
				Recommendation: "Run Reconcile in Storage Management to import the file, then retry if it still isn't listed.",
				Detail:         ierr.Error(), NeedsAttention: true,
			})
			return
		}
		fileID = libFile.ID
	}
	if active.getReason() != "" || ctx.Err() != nil {
		return
	}
	completed, err := m.store.CompleteJob(job.ID, result.FilePath, fileID)
	if err != nil {
		m.log.Error("complete job", "job", job.ID, "err", err)
		_, _ = m.store.FailJob(job.ID, "database_error", "The download finished, but Mediapump couldn't save the result.",
			err.Error(), "Check free disk space and the daemon log, then retry.")
		m.publishJob(job.ID)
		return
	}
	if !completed {
		return
	}
	m.publishJob(job.ID)
	if fileID != "" {
		m.publish("library.changed", map[string]any{"fileId": fileID, "jobId": job.ID})
	}
	if m.notify != nil {
		body := job.Title
		link := "/downloads"
		if fileID != "" {
			link = "/library?file=" + fileID
		}
		m.notify.Create("download_complete", "Download complete", body, link)
	}
}

func removeDownloadResult(outDir string, result engine.DownloadResult) {
	paths := []string{result.FilePath, result.ThumbnailPath, result.InfoJSONPath, result.DescriptionPath}
	paths = append(paths, result.SubtitlePaths...)
	for _, path := range paths {
		if path != "" && organizer.Within(outDir, path, false) {
			_ = os.Remove(path)
		}
	}
}

func (m *Manager) handleAttemptError(job model.Job, active *activeJob, tool string, err error, cleanup func()) {
	if active.getReason() != "" {
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	failure := m.access.Classify(tool, err.Error())
	m.handleFailureWithCleanup(job, active, failure, cleanup)
}

func (m *Manager) handleFailure(job model.Job, active *activeJob, failure access.Failure) {
	m.handleFailureWithCleanup(job, active, failure, nil)
}

func (m *Manager) handleFailureWithCleanup(job model.Job, active *activeJob, failure access.Failure, onTerminal func()) {
	if active.getReason() != "" {
		return
	}
	if failure.Code == "" {
		failure.Code = "unknown"
	}
	if failure.Retryable && job.Attempts < job.MaxAttempts {
		settings, _ := m.store.GetSettings()
		base := time.Duration(settings.Downloads.RetryBaseSeconds) * time.Second
		delay := retryDelay(job.Attempts, base, failure.Code)
		due := time.Now().Add(delay).UTC().Format(time.RFC3339)
		ok, err := m.store.ScheduleJobRetry(job.ID, failure.Code, failure.Message, failure.Detail, failure.Recommendation, due)
		if err != nil {
			m.log.Error("schedule job retry", "job", job.ID, "err", err)
			return
		}
		if ok {
			m.publishJob(job.ID)
		}
		return
	}
	ok, err := m.store.FailJob(job.ID, failure.Code, failure.Message, failure.Detail, failure.Recommendation)
	if err != nil {
		m.log.Error("fail job", "job", job.ID, "err", err)
		return
	}
	if !ok {
		return
	}
	if onTerminal != nil {
		onTerminal()
	}
	m.publishJob(job.ID)
	if m.notify != nil {
		kind := notificationKind(failure)
		title := "Download failed"
		if job.Title != "" {
			title = "Download failed: " + job.Title
		}
		body := strings.TrimSpace(failure.Message + " " + failure.Recommendation)
		if len([]rune(body)) > 420 {
			body = string([]rune(body)[:420]) + "…"
		}
		m.notify.Create(kind, title, body, "/downloads")
	}
}

func notificationKind(f access.Failure) string {
	switch f.Code {
	case "engine_missing":
		return "engine_error"
	case "bot_check", "access_denied", "login_required", "age_restricted", "members_only", "private_video",
		"cookie_error", "cookie_file_missing", "drm", "rate_limited":
		return "access_issue"
	}
	if f.NeedsAttention {
		return "access_issue"
	}
	return "download_failed"
}

// retryDelay grows exponentially with jitter and honors a rate-limit penalty.
func retryDelay(attempt int, base time.Duration, code string) time.Duration {
	if base <= 0 {
		base = 5 * time.Second
	}
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if shift > 6 {
		shift = 6
	}
	delay := base * time.Duration(1<<shift)
	if code == "rate_limited" {
		delay *= 2
	}
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	jitter := 0.85 + rand.Float64()*0.3
	return time.Duration(float64(delay) * jitter)
}
