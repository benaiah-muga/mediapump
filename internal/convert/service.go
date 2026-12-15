// Package convert runs FFmpeg conversions for library media. Conversion jobs
// are persisted and survive browser closure and daemon restarts.
package convert

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/events"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/notify"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var ErrInvalidState = errors.New("the conversion is not in a state that allows that action")

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

type TargetSpec struct {
	Kind     string `json:"kind"`
	Ext      string `json:"ext"`
	Lossless bool   `json:"lossless"`
}

var targetSpecs = map[string]TargetSpec{
	"mp4":  {Kind: "video", Ext: "mp4"},
	"webm": {Kind: "video", Ext: "webm"},
	"mkv":  {Kind: "video", Ext: "mkv"},
	"mp3":  {Kind: "audio", Ext: "mp3"},
	"m4a":  {Kind: "audio", Ext: "m4a"},
	"wav":  {Kind: "audio", Ext: "wav", Lossless: true},
	"flac": {Kind: "audio", Ext: "flac", Lossless: true},
	"opus": {Kind: "audio", Ext: "opus"},
}

// TargetFormats is used by the API to describe supported outputs.
func TargetFormats() map[string]TargetSpec { return targetSpecs }

type Service struct {
	store   *store.Store
	library *library.Service
	notify  *notify.Service
	bus     *events.Bus
	log     *slog.Logger

	mu      sync.Mutex
	active  map[string]*activeConversion
	started bool
	ctx     context.Context
	cancel  context.CancelFunc
	trigger chan struct{}
	wg      sync.WaitGroup
}

type activeConversion struct {
	mu     sync.Mutex
	cancel context.CancelFunc
	reason string
}

type Params struct {
	FileID          string `json:"fileId"`
	TargetFormat    string `json:"targetFormat"`
	Mode            string `json:"mode"`
	BitrateKbps     int    `json:"bitrateKbps"`
	MaxHeight       int    `json:"maxHeight"`
	OutputDirectory string `json:"outputDirectory"`
}

func New(st *store.Store, lib *library.Service, n *notify.Service, bus *events.Bus, log *slog.Logger) *Service {
	return &Service{store: st, library: lib, notify: n, bus: bus, log: log, active: map[string]*activeConversion{}, trigger: make(chan struct{}, 1)}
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
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx == nil || s.ctx.Err() != nil || len(s.active) > 0 {
		return
	}
	conv, err := s.store.NextQueuedConversion()
	if err != nil {
		if !store.IsNotFound(err) {
			s.log.Error("next conversion", "err", err)
		}
		return
	}
	ctx, cancel := context.WithCancel(s.ctx)
	active := &activeConversion{cancel: cancel}
	s.active[conv.ID] = active
	s.wg.Add(1)
	go s.attempt(ctx, *conv, active)
}

func (a *activeConversion) stop(reason string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.reason == "" {
		a.reason = reason
	}
	if a.cancel != nil {
		a.cancel()
	}
}

func (a *activeConversion) getReason() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.reason
}

func (s *Service) attempt(ctx context.Context, conv model.Conversion, active *activeConversion) {
	defer s.wg.Done()
	defer func() {
		s.mu.Lock()
		delete(s.active, conv.ID)
		s.mu.Unlock()
		s.Trigger()
	}()
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("conversion worker panic", "conversion", conv.ID, "panic", r)
			s.mu.Lock()
			if active.getReason() == "" {
				_ = s.store.FailConversion(conv.ID, "The conversion worker stopped unexpectedly. Try again.")
			}
			s.mu.Unlock()
			s.publishConversion(conv.ID)
		}
	}()
	s.run(ctx, conv, active)
}

// Create validates a conversion request and queues it.
func (s *Service) Create(ctx context.Context, p Params) (*model.Conversion, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	format := strings.ToLower(strings.TrimSpace(p.TargetFormat))
	spec, ok := targetSpecs[format]
	if !ok {
		return nil, &ValidationError{Message: "Choose MP4, WebM, MKV, MP3, M4A, WAV, FLAC, or Opus as the output format."}
	}
	source, err := s.store.GetLibraryFile(strings.TrimSpace(p.FileID))
	if err != nil {
		if store.IsNotFound(err) {
			return nil, &ValidationError{Message: "Choose a media file from the library to convert."}
		}
		return nil, err
	}
	if source.Missing {
		return nil, &ValidationError{Message: "The source file is missing. Reconcile the library before converting it."}
	}
	if info, err := os.Stat(source.Path); err != nil || info.IsDir() {
		return nil, &ValidationError{Message: "The source file is no longer at its library location."}
	}
	if spec.Kind == "video" && isAudioOnly(*source) {
		return nil, &ValidationError{Message: "This file has no video track. Choose an audio output format instead."}
	}
	mode := strings.ToLower(strings.TrimSpace(p.Mode))
	if spec.Kind == "audio" {
		mode = "audio"
	} else {
		switch mode {
		case "", "copy", "balanced", "high", "small":
			if mode == "" {
				mode = "balanced"
			}
		default:
			return nil, &ValidationError{Message: "Choose Copy, Balanced, High quality, or Small size for video output."}
		}
	}
	bitrate := p.BitrateKbps
	if spec.Lossless {
		bitrate = 0
	} else {
		if bitrate == 0 {
			bitrate = 192
		}
		if bitrate < 64 || bitrate > 320 {
			return nil, &ValidationError{Message: "Audio bitrate must be between 64 and 320 kbps."}
		}
	}
	maxHeight := p.MaxHeight
	if spec.Kind == "audio" {
		maxHeight = 0
	} else if maxHeight != 0 && (maxHeight < 144 || maxHeight > 4320) {
		return nil, &ValidationError{Message: "Maximum resolution must be between 144 and 4320 pixels."}
	}
	if mode == "small" && maxHeight == 0 {
		maxHeight = 720
	}
	if spec.Kind == "video" && mode == "copy" && maxHeight > 0 && (source.Height == 0 || source.Height > maxHeight) {
		return nil, &ValidationError{Message: "Copy mode cannot change resolution. Choose Balanced or High quality to resize, or leave the resolution at Source."}
	}
	outDir := strings.TrimSpace(p.OutputDirectory)
	if outDir == "" {
		outDir = settings.Converter.OutputDirectory
	}
	if err := config.ValidateRelativeDir(outDir); err != nil {
		return nil, &ValidationError{Message: "Output folder: " + err.Error()}
	}
	conv, err := s.store.CreateConversion(model.Conversion{
		SourceFileID: source.ID, SourcePath: source.Path, SourceTitle: source.Title, TargetFormat: format,
		TargetKind: spec.Kind, BitrateKbps: bitrate, MaxHeight: maxHeight, Mode: mode, OutputDir: outDir,
		Status: "queued",
	})
	if err != nil {
		return nil, err
	}
	s.publish("conversion.created", conv)
	s.Trigger()
	return conv, nil
}

func isAudioOnly(f model.LibraryFile) bool {
	if f.Width > 0 || f.Height > 0 {
		return false
	}
	switch strings.ToLower(f.Container) {
	case "mp4", "mkv", "webm", "mov", "m4v", "avi", "ts", "3gp":
		return f.VideoCodec == ""
	default:
		return true
	}
}

// Cancel stops a queued/running conversion. Terminal conversions return ErrInvalidState.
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
	if conv.Status != "queued" && conv.Status != "running" {
		return conv, ErrInvalidState
	}
	if a := s.active[id]; a != nil {
		a.stop("cancel")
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

// Retry queues a failed or cancelled conversion again.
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

// Delete removes a terminal conversion record (the output file stays in the library).
func (s *Service) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, active := s.active[id]; active {
		return ErrInvalidState
	}
	return s.store.DeleteConversion(id)
}

// Stop cancels active ffmpeg processes and requeues interrupted conversions.
func (s *Service) Stop() {
	s.mu.Lock()
	if !s.started {
		s.mu.Unlock()
		return
	}
	s.started = false
	cancel := s.cancel
	for _, a := range s.active {
		a.stop("shutdown")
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
		s.log.Warn("converter shutdown timed out")
	}
	if _, err := s.store.RecoverConversions(); err != nil {
		s.log.Error("requeue conversions after shutdown", "err", err)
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
