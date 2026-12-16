package studio

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/media"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/store"
)

type processorRunner func(context.Context, string, processorRequest, func(processorEvent)) (*processorResult, error)

type Service struct {
	store      *store.Store
	library    *library.Service
	notify     *notify.Service
	bus        *events.Bus
	log        *slog.Logger
	runProcess processorRunner

	mu      sync.Mutex
	active  map[string]*activeJob
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	trigger chan struct{}
	wg      sync.WaitGroup
}

type activeJob struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	reason string
}

func (a *activeJob) stop(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.reason == "" {
		a.reason = reason
	}
	if a.cancel != nil {
		a.cancel()
	}
}

func (a *activeJob) getReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reason
}

// New builds the shared processing service. It uses the existing conversions
// table and exposes the same persistent queue to global settings, the UI, and
// the original converter API.
func New(st *store.Store, lib *library.Service, n *notify.Service, bus *events.Bus, log *slog.Logger) *Service {
	return &Service{
		store: st, library: lib, notify: n, bus: bus, log: log,
		runProcess: runProcessor,
		active:     map[string]*activeJob{}, trigger: make(chan struct{}, 1),
	}
}

func (s *Service) Start(parent context.Context) {
	s.mu.Lock()
	if s.started {
		s.mu.Unlock()
		return
	}
	s.ctx, s.cancel = context.WithCancel(parent)
	s.started = true
	s.wg.Add(1)
	s.mu.Unlock()
	go s.loop()
	s.Trigger()
}

func (s *Service) Trigger() {
	select {
	case s.trigger <- struct{}{}:
	default:
	}
}

func (s *Service) loop() {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	s.fill()
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.trigger:
		case <-ticker.C:
		}
		s.fill()
	}
}

func (s *Service) fill() {
	settings, err := s.store.GetSettings()
	if err != nil {
		s.log.Error("read processing concurrency", "err", err)
		return
	}
	limit := settings.Converter.Concurrency
	if limit <= 0 {
		limit = 2
	}
	if limit > 16 {
		limit = 16
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil || !s.started {
		return
	}
	exclude := make([]string, 0, len(s.active))
	for id := range s.active {
		exclude = append(exclude, id)
	}
	for len(s.active) < limit {
		conv, err := s.store.NextQueuedConversionExcluding(exclude)
		if err != nil {
			if !store.IsNotFound(err) {
				s.log.Error("next processing job", "err", err)
			}
			return
		}
		started, err := s.store.StartConversion(conv.ID)
		if err != nil {
			s.log.Error("claim processing job", "job", conv.ID, "err", err)
			return
		}
		if !started {
			exclude = append(exclude, conv.ID)
			continue
		}
		exclude = append(exclude, conv.ID)
		ctx, cancel := context.WithCancel(s.ctx)
		active := &activeJob{cancel: cancel}
		s.active[conv.ID] = active
		s.wg.Add(1)
		go s.attempt(ctx, *conv, active)
	}
}

func (s *Service) attempt(ctx context.Context, conv model.Conversion, active *activeJob) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		if s.active[conv.ID] == active {
			delete(s.active, conv.ID)
		}
		s.mu.Unlock()
		s.Trigger()
	}()
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("processing worker panic", "job", conv.ID, "panic", r)
			if active.getReason() == "" {
				_ = s.store.FailConversion(conv.ID, "The processing worker stopped unexpectedly. Retry the job.")
			}
			s.publishConversion(conv.ID)
		}
	}()
	s.run(ctx, conv, active)
}

// Create is the original converter API. It builds a generic shared job with a
// compatibility configuration.
func (s *Service) Create(ctx context.Context, p Params) (*model.Conversion, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(p.TargetFormat))
	spec, ok := lookupTargetFormat(format)
	if !ok {
		return nil, validation("Choose a supported video, audio, or image output format.")
	}
	if strings.TrimSpace(p.FileID) == "" {
		return nil, validation("Choose a media file from the library to convert.")
	}
	source, err := s.store.GetLibraryFile(strings.TrimSpace(p.FileID))
	if err != nil {
		if store.IsNotFound(err) {
			return nil, validation("Choose a media file from the library to convert.")
		}
		return nil, err
	}
	if source.Missing {
		return nil, validation("The source file is missing. Reconcile the library before converting it.")
	}
	if info, err := os.Stat(source.Path); err != nil || info.IsDir() {
		return nil, validation("The source file is no longer at its library location.")
	}
	kind := fileKind(*source)
	if spec.Kind == "audio" && kind != "audio" && kind != "video" {
		return nil, validation("This file has no audio track that can be converted.")
	}
	if spec.Kind == "video" && kind != "video" {
		return nil, validation("This file has no video track. Choose an audio or image output format instead.")
	}
	if spec.Kind == "image" && kind != "image" {
		return nil, validation("Image conversion needs an image source. Choose a video or audio output format.")
	}
	operation := "convert"
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	configValue := map[string]any{"targetFormat": format}
	if spec.Kind == "image" {
		operation = "image_edit"
		configValue["outputFormat"] = spec.Ext
		configValue["quality"] = 88
		delete(configValue, "targetFormat")
	} else if spec.Kind == "audio" {
		mode = "audio"
		bitrate := p.BitrateKbps
		if spec.Lossless {
			bitrate = 0
		} else if bitrate == 0 {
			bitrate = 192
		}
		if bitrate != 0 && (bitrate < 64 || bitrate > 320) {
			return nil, validation("Audio bitrate must be between 64 and 320 kbps.")
		}
		configValue["mode"] = mode
		configValue["audioBitrateKbps"] = bitrate
		configValue["maxHeight"] = 0
	} else {
		switch mode {
		case "", "copy", "balanced", "high", "small":
			if mode == "" {
				mode = "balanced"
			}
		default:
			return nil, validation("Choose Copy, Balanced, High quality, or Small size for video output.")
		}
		bitrate := p.BitrateKbps
		if bitrate == 0 {
			bitrate = 192
		}
		if bitrate < 64 || bitrate > 320 {
			return nil, validation("Audio bitrate must be between 64 and 320 kbps.")
		}
		maxHeight := p.MaxHeight
		if maxHeight != 0 && (maxHeight < 144 || maxHeight > 4320) {
			return nil, validation("Maximum resolution must be between 144 and 4320 pixels.")
		}
		if mode == "small" && maxHeight == 0 {
			maxHeight = 720
		}
		if mode == "copy" && maxHeight > 0 && (source.Height == 0 || source.Height > maxHeight) {
			return nil, validation("Copy mode cannot change resolution. Choose Balanced or High quality to resize, or leave the resolution at Source.")
		}
		configValue["mode"] = mode
		configValue["maxHeight"] = maxHeight
		configValue["audioBitrateKbps"] = bitrate
	}
	outDir := strings.TrimSpace(p.OutputDirectory)
	if outDir == "" {
		outDir = settings.Converter.OutputDirectory
	}
	if err := config.ValidateRelativeDir(outDir); err != nil {
		return nil, validation("Output folder: %v", err)
	}
	rawConfig, _ := json.Marshal(configValue)
	return s.CreateJob(ctx, JobParams{
		Operation: operation, FileIDs: []string{source.ID}, Config: rawConfig,
		OutputRoot: p.OutputRoot, OutputDirectory: outDir,
	})
}

// CreateJob validates a generic studio operation, snapshots its configuration,
// and queues it on the shared processing worker.
func (s *Service) CreateJob(ctx context.Context, p JobParams) (*model.Conversion, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	operation := strings.ToLower(strings.TrimSpace(p.Operation))
	if operation == "" {
		operation = "convert"
	}
	if !allowedOperations[operation] {
		return nil, validation("That processing operation is not supported.")
	}
	configMap := map[string]any{}
	if len(strings.TrimSpace(string(p.Config))) > 0 && string(p.Config) != "null" {
		if !json.Valid(p.Config) {
			return nil, validation("The processing configuration is not valid JSON.")
		}
		if err := json.Unmarshal(p.Config, &configMap); err != nil {
			return nil, validation("The processing configuration must be a JSON object.")
		}
	}
	if value, exists := configMap["nameSuffix"]; exists && value != nil {
		suffix, ok := value.(string)
		if !ok {
			return nil, validation("The image name suffix must be text.")
		}
		if err := validateImageNameSuffix(suffix); err != nil {
			return nil, validation("%s", err.Error())
		}
	}
	fileIDs := normalizeIDs(p.FileIDs)
	title := strings.TrimSpace(p.Title)
	projectID := strings.TrimSpace(p.ProjectID)
	targetFormat := ""
	targetKind := ""
	if operation == "video_export" || operation == "audio_export" {
		if projectID == "" {
			return nil, validation("Choose a saved project to export.")
		}
		project, err := s.store.GetStudioProject(projectID)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, validation("That editor project no longer exists.")
			}
			return nil, err
		}
		if operation == "video_export" && project.Kind != "video" {
			return nil, validation("That project is not a video project.")
		}
		if operation == "audio_export" && project.Kind != "audio" {
			return nil, validation("That project is not an audio project.")
		}
		configMap["project"] = project.Document
		exportMap, _ := configMap["export"].(map[string]any)
		if exportMap == nil {
			exportMap = map[string]any{}
			configMap["export"] = exportMap
		}
		targetFormat = strings.ToLower(strings.TrimSpace(stringValue(exportMap["targetFormat"])))
		if targetFormat == "" {
			if operation == "video_export" {
				targetFormat = "mp4"
			} else {
				targetFormat = "mp3"
			}
			exportMap["targetFormat"] = targetFormat
		}
		spec, ok := lookupTargetFormat(targetFormat)
		if !ok || (operation == "video_export" && spec.Kind != "video") || (operation == "audio_export" && spec.Kind != "audio") {
			return nil, validation("Choose a supported %s export format.", map[string]string{"video_export": "video", "audio_export": "audio"}[operation])
		}
		targetKind = spec.Kind
		if len(fileIDs) == 0 {
			fileIDs = collectProjectFileIDs(project.Document)
		}
		if title == "" {
			title = project.Name
		}
	} else {
		if len(fileIDs) == 0 {
			return nil, validation("Choose at least one library file for this processing job.")
		}
		switch operation {
		case "convert":
			targetFormat = strings.ToLower(strings.TrimSpace(stringValue(configMap["targetFormat"])))
			if targetFormat == "" {
				targetFormat = strings.ToLower(strings.TrimSpace(stringValue(configMap["outputFormat"])))
			}
			if targetFormat == "" {
				return nil, validation("Choose an output format for the conversion.")
			}
			spec, ok := lookupTargetFormat(targetFormat)
			if !ok {
				return nil, validation("That output format is not supported.")
			}
			targetKind = spec.Kind
			if spec.Kind == "image" {
				operation = "image_edit"
				configMap["outputFormat"] = spec.Ext
			}
		case "image_edit", "image_batch", "image_collage", "image_gif_frames":
			targetFormat = strings.ToLower(strings.TrimSpace(stringValue(configMap["outputFormat"])))
			if targetFormat == "" {
				targetFormat = strings.ToLower(strings.TrimSpace(stringValue(configMap["targetFormat"])))
			}
			if targetFormat == "" {
				targetFormat = "png"
				configMap["outputFormat"] = targetFormat
			}
			spec, ok := lookupTargetFormat(targetFormat)
			if !ok || spec.Kind != "image" {
				return nil, validation("Choose a supported image output format.")
			}
			targetKind = "image"
		case "extract_frames":
			targetFormat = "frames"
			targetKind = "image"
		}
		if targetKind == "image" && operation != "extract_frames" {
			for _, id := range fileIDs {
				file, err := s.store.GetLibraryFile(id)
				if err != nil {
					return nil, validation("A chosen file is no longer in the library.")
				}
				if fileKind(*file) != "image" {
					return nil, validation("Image tools need image files. Choose images or use the video converter for videos.")
				}
				if operation == "image_gif_frames" {
					if !isGIF(*file) {
						return nil, validation("Choose an animated GIF to extract frames.")
					}
				} else if !imageEditorSupports(*file) {
					return nil, validation("%s cannot be edited in the Image Studio. Choose a JPEG, PNG, WebP, AVIF, GIF, BMP, TIFF, or ICO image.", file.Title)
				}
			}
		}
		if operation == "extract_frames" {
			for _, id := range fileIDs {
				file, err := s.store.GetLibraryFile(id)
				if err != nil {
					return nil, validation("A chosen file is no longer in the library.")
				}
				if kind := fileKind(*file); kind != "video" && kind != "image" {
					return nil, validation("Frame extraction needs a video or an animated GIF.")
				}
				if fileKind(*file) == "image" && !isGIF(*file) {
					return nil, validation("Frame extraction needs a video or an animated GIF.")
				}
			}
		}
		if targetKind == "video" {
			for _, id := range fileIDs {
				file, err := s.store.GetLibraryFile(id)
				if err != nil {
					return nil, validation("A chosen file is no longer in the library.")
				}
				if fileKind(*file) != "video" {
					return nil, validation("Video conversion needs a video source.")
				}
			}
		}
		if targetKind == "audio" {
			for _, id := range fileIDs {
				file, err := s.store.GetLibraryFile(id)
				if err != nil {
					return nil, validation("A chosen file is no longer in the library.")
				}
				if kind := fileKind(*file); kind != "audio" && kind != "video" {
					return nil, validation("Audio conversion needs a file with an audio track.")
				}
			}
		}
	}
	for _, id := range fileIDs {
		file, err := s.store.GetLibraryFile(id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, validation("A chosen file is no longer in the library.")
			}
			return nil, err
		}
		if file.Missing {
			return nil, validation("A chosen source file is missing. Reconcile the library first.")
		}
		if info, err := os.Stat(file.Path); err != nil || info.IsDir() {
			return nil, validation("A chosen source file is no longer at its library location.")
		}
	}
	legacyMode := strings.ToLower(strings.TrimSpace(stringValue(configMap["mode"])))
	legacyBitrate := intValue(configMap["audioBitrateKbps"])
	if legacyBitrate == 0 {
		legacyBitrate = intValue(configMap["bitrateKbps"])
	}
	legacyMaxHeight := intValue(configMap["maxHeight"])
	if operation == "convert" {
		if targetKind == "audio" {
			legacyMode = "audio"
		}
		if legacyMode == "" && targetKind == "video" {
			legacyMode = "balanced"
		}
	}
	root := strings.TrimSpace(p.OutputRoot)
	if root != "" {
		abs, err := filepath.Abs(config.ExpandPath(root))
		if err != nil {
			return nil, validation("The output folder path is not valid.")
		}
		if info, err := os.Stat(abs); err == nil && !info.IsDir() {
			return nil, validation("The output folder path points to a file, not a folder.")
		}
		root = abs
	}
	outDir := strings.TrimSpace(p.OutputDirectory)
	if outDir == "" {
		if operation == "convert" {
			outDir = settings.Converter.OutputDirectory
		} else if fallback, ok := defaultOutputDirs[operation]; ok {
			outDir = fallback
		} else {
			outDir = "Studio"
		}
	}
	if err := config.ValidateRelativeDir(outDir); err != nil {
		return nil, validation("Output folder: %v", err)
	}
	rawConfig, err := json.Marshal(configMap)
	if err != nil {
		return nil, err
	}
	sourceTitle := title
	sourceFileID := ""
	sourcePath := ""
	if len(fileIDs) > 0 {
		sourceFileID = fileIDs[0]
		if file, err := s.store.GetLibraryFile(sourceFileID); err == nil {
			if sourceTitle == "" {
				sourceTitle = file.Title
			}
			sourcePath = file.Path
		}
	}
	if sourceTitle == "" {
		sourceTitle = "Mediapump project"
	}
	maxAttempts := p.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	if maxAttempts > 10 {
		maxAttempts = 10
	}
	job, err := s.store.CreateConversion(model.Conversion{
		SourceFileID: sourceFileID, SourcePath: sourcePath, SourceTitle: sourceTitle, Operation: operation,
		InputFiles: fileIDs, Config: rawConfig, TargetFormat: targetFormat, TargetKind: targetKind,
		Mode: legacyMode, BitrateKbps: legacyBitrate, MaxHeight: legacyMaxHeight,
		OutputRoot: root, OutputDir: outDir, ProjectID: projectID, Priority: p.Priority,
		MaxAttempts: maxAttempts, Status: "queued",
	})
	if err != nil {
		return nil, err
	}
	s.publish("conversion.created", job)
	s.Trigger()
	return job, nil
}

func normalizeIDs(ids []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, raw := range ids {
		id := strings.TrimSpace(raw)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

func stringValue(value any) string {
	s, _ := value.(string)
	return s
}

func intValue(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case float32:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	case json.Number:
		n, _ := v.Int64()
		return int(n)
	default:
		return 0
	}
}

func isGIF(file model.LibraryFile) bool {
	return strings.EqualFold(strings.TrimPrefix(filepath.Ext(file.Path), "."), "gif") || strings.EqualFold(strings.TrimSpace(file.Container), "gif")
}

func imageEditorSupports(file model.LibraryFile) bool {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(file.Path), "."))
	switch ext {
	case "jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico":
		return true
	}
	container := strings.ToLower(strings.TrimSpace(file.Container))
	switch container {
	case "jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico":
		return true
	}
	return false
}

func validateImageNameSuffix(value string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil
	}
	if len([]rune(value)) > 80 {
		return errors.New("the image name suffix must be 80 characters or fewer")
	}
	if strings.ContainsAny(value, `/\`+"\x00") || strings.Contains(value, "..") {
		return errors.New("the image name suffix must be a plain filename component without path separators")
	}
	for _, r := range value {
		if unicode.IsControl(r) || strings.ContainsRune(`:*?"<>|`, r) {
			return errors.New("the image name suffix contains a character that is not allowed in a filename")
		}
	}
	return nil
}

func fileKind(file model.LibraryFile) string {
	if file.Kind != "" {
		return file.Kind
	}
	if media.IsImagePath(file.Path) {
		return "image"
	}
	if file.Width > 0 || file.Height > 0 || (file.VideoCodec != "" && file.VideoCodec != "none") {
		return "video"
	}
	switch strings.ToLower(file.Container) {
	case "mp3", "m4a", "opus", "flac", "wav", "ogg", "aac", "wma", "aiff":
		return "audio"
	default:
		return "video"
	}
}

// Pause stops a queued or running job and leaves it resumable.
func (s *Service) Pause(id string) (*model.Conversion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, err := s.store.GetConversion(id)
	if err != nil {
		return nil, err
	}
	switch conv.Status {
	case "paused":
		return conv, nil
	case "queued", "running":
		if active := s.active[id]; active != nil {
			active.stop("pause")
		}
		if err := s.store.PauseConversion(id); err != nil {
			return nil, err
		}
	default:
		return nil, ErrInvalidState
	}
	updated, err := s.store.GetConversion(id)
	if err == nil {
		s.publish("conversion.updated", updated)
	}
	return updated, err
}

func (s *Service) Resume(id string) (*model.Conversion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, err := s.store.GetConversion(id)
	if err != nil {
		return nil, err
	}
	if conv.Status != "paused" {
		return nil, ErrInvalidState
	}
	if active := s.active[id]; active != nil {
		return nil, ErrInvalidState
	}
	if err := s.store.ResumeConversion(id); err != nil {
		return nil, err
	}
	updated, err := s.store.GetConversion(id)
	if err == nil {
		s.publish("conversion.updated", updated)
		s.Trigger()
	}
	return updated, err
}

func (s *Service) Cancel(id string) (*model.Conversion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conv, err := s.store.GetConversion(id)
	if err != nil {
		return nil, err
	}
	if conv.Status == "cancelled" {
		return conv, nil
	}
	if conv.Status != "queued" && conv.Status != "running" && conv.Status != "paused" {
		return conv, ErrInvalidState
	}
	if active := s.active[id]; active != nil {
		active.stop("cancel")
	}
	if err := s.store.SetConversionStatus(id, "cancelled", "Cancelled"); err != nil {
		return nil, err
	}
	updated, err := s.store.GetConversion(id)
	if err == nil {
		s.publish("conversion.updated", updated)
	}
	return updated, err
}

func (s *Service) Retry(id string) (*model.Conversion, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, active := s.active[id]; active {
		return nil, ErrInvalidState
	}
	conv, err := s.store.GetConversion(id)
	if err != nil {
		return nil, err
	}
	if conv.Status != "failed" && conv.Status != "cancelled" {
		return conv, ErrInvalidState
	}
	if err := s.store.ResetConversionForRetry(id); err != nil {
		return nil, err
	}
	updated, err := s.store.GetConversion(id)
	if err != nil {
		return nil, err
	}
	s.publish("conversion.updated", updated)
	s.Trigger()
	return updated, nil
}

func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, active := s.active[id]; active {
		return ErrInvalidState
	}
	if err := s.store.DeleteConversion(id); err != nil {
		return err
	}
	s.publish("queue.changed", map[string]any{"processing": true})
	return nil
}

func (s *Service) Reorder(ids []string) error {
	if err := s.store.ReorderConversions(ids); err != nil {
		return err
	}
	s.publish("queue.changed", map[string]any{"processing": true})
	s.Trigger()
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	cancel := s.cancel
	for _, active := range s.active {
		active.stop("shutdown")
	}
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		s.log.Warn("processing shutdown timed out")
	}
	if _, err := s.store.RecoverConversions(); err != nil {
		s.log.Error("requeue processing jobs after shutdown", "err", err)
	}
}

func (s *Service) publishConversion(id string) {
	conv, err := s.store.GetConversion(id)
	if err != nil {
		return
	}
	s.publish("conversion.updated", conv)
}

func (s *Service) publish(typ string, data any) {
	if s.bus != nil {
		s.bus.Publish(typ, data)
	}
}

// Capabilities reports the Rust engine and available FFmpeg codecs.
func (s *Service) Capabilities(ctx context.Context) (json.RawMessage, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	ffmpeg, ffprobe := processorPaths(settings.Engine.FFmpegPath, settings.Engine.FFprobePath)
	processor, _, _ := s.processorRequest(settings.Engine.ProcessorPath, ffmpeg, ffprobe)
	result, err := runProcessor(ctx, processor, processorRequest{
		Operation: "capabilities", FFmpeg: ffmpeg, FFprobe: ffprobe,
	}, nil)
	if err != nil {
		return nil, err
	}
	return result.Metadata, nil
}

// Waveform returns normalized peak data for the audio editor preview.
func (s *Service) Waveform(ctx context.Context, fileID string, samples int) (map[string]any, error) {
	file, err := s.store.GetLibraryFile(strings.TrimSpace(fileID))
	if err != nil {
		return nil, err
	}
	if file.Missing {
		return nil, errors.New("The source file is missing from the library.")
	}
	if info, err := os.Stat(file.Path); err != nil || info.IsDir() {
		return nil, errors.New("The source file is no longer at its library location.")
	}
	if samples <= 0 {
		samples = 1200
	}
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	ffmpeg, ffprobe := processorPaths(settings.Engine.FFmpegPath, settings.Engine.FFprobePath)
	processor, _, _ := s.processorRequest(settings.Engine.ProcessorPath, ffmpeg, ffprobe)
	payload, _ := json.Marshal(map[string]any{"samples": samples})
	result, err := runProcessor(ctx, processor, processorRequest{
		Operation: "waveform", Inputs: []string{file.Path}, Config: payload, FFmpeg: ffmpeg, FFprobe: ffprobe,
	}, nil)
	if err != nil {
		return nil, err
	}
	var metadata map[string]any
	_ = json.Unmarshal(result.Metadata, &metadata)
	if metadata == nil {
		metadata = map[string]any{}
	}
	return map[string]any{"peaks": result.Peaks, "metadata": metadata}, nil
}

func (s *Service) logFailure(id string, err error) {
	if err != nil {
		s.log.Error("processing job", "job", id, "err", err)
	}
}

func mapValue(value any) map[string]any {
	m, _ := value.(map[string]any)
	return m
}

func stringMap(value any) map[string]string {
	m, _ := value.(map[string]any)
	out := map[string]string{}
	for key, raw := range m {
		if text, ok := raw.(string); ok {
			out[key] = text
		}
	}
	return out
}
