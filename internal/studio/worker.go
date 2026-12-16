package studio

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/store"
)

type jobPlan struct {
	request      processorRequest
	root         string
	outDir       string
	tempDir      string
	finalSingle  string
	tempSingle   string
	sourceFileID string
	inputFileIDs []string
	projectID    string
	title        string
	operation    string
	tags         []string
}

func (s *Service) run(ctx context.Context, conv model.Conversion, active *activeJob) {
	if active.getReason() != "" || ctx.Err() != nil {
		return
	}
	settings, err := s.store.GetSettings()
	if err != nil {
		s.fail(ctx, conv, active, "Mediapump couldn't read its settings.", err.Error())
		return
	}
	s.publishConversion(conv.ID)
	processor := s.resolveProcessor(settings.Engine.ProcessorPath)
	if processor == "" {
		s.fail(ctx, conv, active, "The processing engine isn't installed.", "Build mediapump-processor with `make build` and install it beside mediapumpd.")
		return
	}
	ffmpeg := s.resolveTool(settings.Engine.FFmpegPath, "ffmpeg")
	ffprobe := s.resolveTool(settings.Engine.FFprobePath, "ffprobe")
	if ffmpeg == "" || ffprobe == "" {
		s.fail(ctx, conv, active, "FFmpeg and FFprobe are required for media processing.", "Install FFmpeg or set their paths in Settings → Engine.")
		return
	}
	plan, err := s.planJob(settings, conv, ffmpeg, ffprobe)
	if err != nil {
		s.fail(ctx, conv, active, err.Error(), "")
		return
	}
	defer func() {
		if plan.tempDir != "" {
			_ = os.RemoveAll(plan.tempDir)
		}
	}()
	if active.getReason() != "" || ctx.Err() != nil {
		return
	}
	lastWrite := time.Time{}
	lastPercent := -1.0
	progress := func(event processorEvent) {
		if active.getReason() != "" || ctx.Err() != nil {
			return
		}
		now := time.Now()
		if now.Sub(lastWrite) < 450*time.Millisecond && event.Progress < 100 {
			return
		}
		if event.Progress == lastPercent {
			return
		}
		lastWrite, lastPercent = now, event.Progress
		stage := event.Stage
		if stage == "" {
			stage = "processing"
		}
		if err := s.store.UpdateConversionStage(conv.ID, event.Progress, event.Speed, stage); err == nil {
			s.publishConversion(conv.ID)
		}
	}
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	runner := s.runProcess
	if runner == nil {
		runner = runProcessor
	}
	result, err := runner(cctx, processor, plan.request, progress)
	if active.getReason() != "" || ctx.Err() != nil {
		return
	}
	if err != nil {
		message, detail := describeJobError(err)
		s.fail(ctx, conv, active, message, detail)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if active.getReason() != "" || ctx.Err() != nil {
		return
	}
	finals, err := s.publishOutputs(plan, result)
	if err != nil {
		s.failLocked(conv, active, "The files were processed, but Mediapump couldn't move them into the output folder.", err.Error())
		return
	}
	if len(finals) == 0 {
		s.failLocked(conv, active, "The processing engine finished without creating an output file.", "")
		return
	}
	outputs := []string{}
	fileIDs := []string{}
	for index, finalPath := range finals {
		title := strings.TrimSuffix(filepath.Base(finalPath), filepath.Ext(finalPath))
		var libFile *model.LibraryFile
		var ierr error
		if plan.operation == "convert" && index == 0 {
			source, serr := s.store.GetLibraryFile(plan.sourceFileID)
			if serr != nil {
				ierr = serr
			} else {
				libFile, ierr = s.library.IngestConverted(ctx, *source, finalPath, plan.root)
			}
		} else {
			libFile, ierr = s.library.IngestDerived(ctx, finalPath, plan.root, title, plan.sourceForOutput(index), plan.projectID, plan.tags)
		}
		if ierr != nil {
			s.failLocked(conv, active, "The files were processed, but Mediapump couldn't add them to the library. Run Reconcile in Storage Management.", ierr.Error())
			return
		}
		outputs = append(outputs, finalPath)
		fileIDs = append(fileIDs, libFile.ID)
	}
	firstOutput, firstFileID := finals[0], ""
	if len(fileIDs) > 0 {
		firstFileID = fileIDs[0]
	}
	if err := s.store.CompleteConversionOutputs(conv.ID, firstOutput, firstFileID, outputs); err != nil {
		s.log.Error("complete processing job", "job", conv.ID, "err", err)
		return
	}
	updated, _ := s.store.GetConversion(conv.ID)
	if updated != nil {
		s.publish("conversion.updated", updated)
	}
	s.publish("library.changed", map[string]any{"fileIds": fileIDs})
	if s.notify != nil {
		target := "/library?file=" + firstFileID
		format := strings.ToUpper(plan.request.Operation)
		title := "Processing ready"
		message := fmt.Sprintf("%s finished. Open the library to review the result.", titleCase(format))
		if plan.operation == "convert" {
			title = "Conversion ready"
			message = fmt.Sprintf("%s is now available as %s.", conv.SourceTitle, strings.ToUpper(conv.TargetFormat))
		} else if plan.operation == "video_export" || plan.operation == "audio_export" {
			title = "Project export ready"
			message = fmt.Sprintf("%s was exported successfully.", plan.title)
		} else if strings.HasPrefix(plan.operation, "image") || plan.operation == "extract_frames" {
			title = "Image processing ready"
			message = fmt.Sprintf("%s finished. The new image is in the library.", plan.title)
		}
		s.notify.Create("conversion_complete", title, message, target)
	}
	s.Trigger()
}

func (s *Service) planJob(settings config.Settings, conv model.Conversion, ffmpeg, ffprobe string) (*jobPlan, error) {
	root := config.ExpandPath(settings.Downloads.Directory)
	if custom := strings.TrimSpace(conv.OutputRoot); custom != "" {
		root = config.ExpandPath(custom)
	}
	outDir, err := organizer.SafeJoin(root, conv.OutputDir)
	if err != nil {
		return nil, fmt.Errorf("the output folder is invalid: %w", err)
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return nil, fmt.Errorf("create the output folder: %w", err)
	}
	if old, err := filepath.Glob(filepath.Join(outDir, ".mediapump-job-"+conv.ID+"-*")); err == nil {
		for _, directory := range old {
			_ = os.RemoveAll(directory)
		}
	}
	tempDir, err := os.MkdirTemp(outDir, ".mediapump-job-"+conv.ID+"-")
	if err != nil {
		return nil, fmt.Errorf("create the temporary processing folder: %w", err)
	}
	cleanupOnError := func(err error) (*jobPlan, error) {
		_ = os.RemoveAll(tempDir)
		return nil, err
	}
	plan := &jobPlan{
		root: root, outDir: outDir, tempDir: tempDir, sourceFileID: conv.SourceFileID,
		inputFileIDs: append([]string{}, conv.InputFiles...),
		projectID:    conv.ProjectID, title: conv.SourceTitle, operation: conv.Operation,
		request: processorRequest{Operation: conv.Operation, FFmpeg: ffmpeg, FFprobe: ffprobe, Assets: map[string]string{}},
	}
	switch conv.Operation {
	case "video_export", "audio_export":
		raw, err := projectConfig(conv.Config)
		if err != nil {
			return cleanupOnError(err)
		}
		project, err := projectDocument(conv.Config)
		if err != nil {
			return cleanupOnError(err)
		}
		assets, _, err := collectProjectAssets(s.store, project)
		if err != nil {
			return cleanupOnError(err)
		}
		plan.request.Config = raw
		plan.request.Assets = assets
		plan.tags = []string{"project", strings.TrimSuffix(conv.Operation, "_export")}
		ext := strings.ToLower(strings.TrimSpace(conv.TargetFormat))
		if ext == "" {
			ext = "mp4"
		}
		finalTitle := titleOr(plan.title, "Project") + " (export)"
		plan.finalSingle = uniqueOutputPath(outDir, finalTitle, ext)
		plan.tempSingle = filepath.Join(tempDir, filepath.Base(plan.finalSingle))
		plan.request.Output = plan.tempSingle
		plan.title = finalTitle
		return plan, nil
	case "image_batch", "image_gif_frames", "extract_frames":
		configMap, err := configMapFromRaw(conv.Config)
		if err != nil {
			return cleanupOnError(err)
		}
		prepared, assets, err := prepareOperationConfig(configMap, s.store)
		if err != nil {
			return cleanupOnError(err)
		}
		ids := conv.InputFiles
		if len(ids) == 0 && conv.SourceFileID != "" {
			ids = []string{conv.SourceFileID}
		}
		plan.inputFileIDs = append([]string{}, ids...)
		inputs, err := s.inputPaths(ids)
		if err != nil {
			return cleanupOnError(err)
		}
		raw, _ := json.Marshal(prepared)
		plan.request.Config = raw
		plan.request.Assets = assets
		plan.request.Inputs = inputs
		plan.request.OutputDir = tempDir
		plan.tags = []string{"studio", "image"}
		return plan, nil
	default:
		configMap, err := configMapFromRaw(conv.Config)
		if err != nil {
			return cleanupOnError(err)
		}
		prepared, assets, err := prepareOperationConfig(configMap, s.store)
		if err != nil {
			return cleanupOnError(err)
		}
		ids := conv.InputFiles
		if len(ids) == 0 && conv.SourceFileID != "" {
			ids = []string{conv.SourceFileID}
		}
		if len(ids) == 0 {
			return cleanupOnError(errors.New("no source file was selected for this processing job"))
		}
		inputs, err := s.inputPaths(ids)
		if err != nil {
			return cleanupOnError(err)
		}
		ext := strings.ToLower(strings.TrimSpace(conv.TargetFormat))
		if ext == "" {
			ext = "png"
		}
		if spec, ok := lookupTargetFormat(ext); ok && spec.Ext != "" {
			ext = spec.Ext
		}
		if conv.Operation == "convert" {
			if _, ok := prepared["targetFormat"]; !ok {
				prepared["targetFormat"] = conv.TargetFormat
			}
			plan.title = titleOr(conv.SourceTitle, "Media") + " (converted)"
			plan.tags = []string{"converted"}
		} else if conv.Operation == "image_collage" {
			plan.title = "Contact sheet"
			plan.tags = []string{"studio", "image", "collage"}
		} else {
			plan.title = titleOr(conv.SourceTitle, "Image") + " (edited)"
			plan.tags = []string{"studio", "image", "edited"}
		}
		product := strings.TrimSuffix(plan.title, " (converted)")
		product = strings.TrimSuffix(product, " (edited)")
		plan.finalSingle = uniqueOutputPath(outDir, product+" "+suffixForTitle(plan.title), ext)
		plan.tempSingle = filepath.Join(tempDir, filepath.Base(plan.finalSingle))
		if conv.Operation == "image_edit" {
			plan.finalSingle = uniqueOutputPath(outDir, product+" (edited)", ext)
		}
		plan.tempSingle = filepath.Join(tempDir, filepath.Base(plan.finalSingle))
		raw, _ := json.Marshal(prepared)
		plan.request.Config = raw
		plan.request.Assets = assets
		plan.request.Inputs = inputs
		plan.request.Output = plan.tempSingle
		return plan, nil
	}
}

func (p *jobPlan) sourceForOutput(index int) string {
	if p.operation == "image_batch" && index >= 0 && index < len(p.inputFileIDs) {
		return p.inputFileIDs[index]
	}
	return p.sourceFileID
}

func suffixForTitle(title string) string {
	if strings.Contains(title, "(converted)") {
		return "(converted)"
	}
	if strings.Contains(title, "(edited)") {
		return "(edited)"
	}
	return ""
}

func titleOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func titleCase(value string) string {
	if value == "" {
		return "Processing"
	}
	return strings.ToUpper(value[:1]) + strings.ToLower(value[1:])
}

func (s *Service) inputPaths(ids []string) ([]string, error) {
	paths := make([]string, 0, len(ids))
	for _, id := range ids {
		file, err := s.store.GetLibraryFile(id)
		if err != nil {
			if store.IsNotFound(err) {
				return nil, fmt.Errorf("a source file is no longer in the library")
			}
			return nil, err
		}
		if file.Missing {
			return nil, fmt.Errorf("%s is missing from disk", file.Title)
		}
		if info, err := os.Stat(file.Path); err != nil || info.IsDir() {
			return nil, fmt.Errorf("%s is no longer at its library location", file.Title)
		}
		paths = append(paths, file.Path)
	}
	return paths, nil
}

func configMapFromRaw(raw json.RawMessage) (map[string]any, error) {
	value := map[string]any{}
	if len(strings.TrimSpace(string(raw))) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &value); err != nil {
			return nil, errors.New("the processing configuration is not valid JSON")
		}
	}
	return value, nil
}

func projectConfig(raw json.RawMessage) (json.RawMessage, error) {
	if !json.Valid(raw) {
		return nil, errors.New("the project configuration is not valid JSON")
	}
	return raw, nil
}

func projectDocument(raw json.RawMessage) (json.RawMessage, error) {
	var config map[string]json.RawMessage
	if err := json.Unmarshal(raw, &config); err != nil {
		return nil, errors.New("the project configuration is not valid JSON")
	}
	project, ok := config["project"]
	if !ok || len(project) == 0 {
		return nil, errors.New("the project document is missing")
	}
	return project, nil
}

func (s *Service) publishOutputs(plan *jobPlan, result *processorResult) ([]string, error) {
	if plan.finalSingle != "" {
		source := plan.tempSingle
		if _, err := os.Stat(source); err != nil && result.Output != "" {
			source = result.Output
		}
		if !stagingContains(plan.tempDir, source) {
			return nil, errors.New("the processing engine wrote outside the job staging folder")
		}
		ext := strings.TrimPrefix(filepath.Ext(plan.finalSingle), ".")
		final, reservation, err := reserveFinalPath(plan.outDir, plan.title, ext)
		if err != nil {
			return nil, err
		}
		if err := moveFile(source, final); err != nil {
			_ = os.Remove(reservation)
			return nil, err
		}
		_ = os.Remove(reservation)
		return []string{final}, nil
	}
	outputs := append([]string{}, result.Outputs...)
	if len(outputs) == 0 {
		entries, err := os.ReadDir(plan.tempDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Type().IsRegular() {
				outputs = append(outputs, filepath.Join(plan.tempDir, entry.Name()))
			}
		}
		sort.Strings(outputs)
	}
	finals := make([]string, 0, len(outputs))
	for _, output := range outputs {
		if !stagingContains(plan.tempDir, output) {
			return nil, errors.New("the processing engine wrote outside the job staging folder")
		}
		title := strings.TrimSuffix(filepath.Base(output), filepath.Ext(output))
		ext := strings.TrimPrefix(filepath.Ext(output), ".")
		final, reservation, err := reserveFinalPath(plan.outDir, title, ext)
		if err != nil {
			return nil, err
		}
		if err := moveFile(output, final); err != nil {
			_ = os.Remove(reservation)
			return nil, err
		}
		_ = os.Remove(reservation)
		finals = append(finals, final)
	}
	if len(finals) == 0 {
		return nil, errors.New("the processing engine did not create any output files")
	}
	return finals, nil
}

// reserveFinalPath atomically reserves a destination name in outDir. The
// reservation file is a lock for other jobs and other Mediapump processes.
func reserveFinalPath(outDir, title, ext string) (string, string, error) {
	stem := organizer.SafeSegment(title, "Processed")
	ext = strings.TrimPrefix(strings.TrimSpace(ext), ".")
	if ext == "" || ext == "." || ext == ".." || strings.ContainsAny(ext, `/\`+"\x00") {
		ext = "bin"
	}
	for i := 1; i < 10000; i++ {
		name := stem + "." + ext
		if i > 1 {
			name = fmt.Sprintf("%s (%d).%s", stem, i, ext)
		}
		candidate := filepath.Join(outDir, name)
		if _, err := os.Stat(candidate); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		reservation := filepath.Join(outDir, "."+name+".reserve")
		file, err := os.OpenFile(reservation, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_ = file.Close()
			return candidate, reservation, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return "", "", err
	}
	return "", "", errors.New("could not reserve a unique output filename")
}

func stagingContains(dir, path string) bool {
	if !organizer.Within(dir, path, false) {
		return false
	}
	resolvedDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return organizer.Within(resolvedDir, resolvedPath, false)
}

func moveFile(source, target string) error {
	if filepath.Clean(source) == filepath.Clean(target) {
		return nil
	}
	if err := os.Rename(source, target); err == nil {
		return nil
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	if err := os.WriteFile(target, data, 0o644); err != nil {
		return err
	}
	return os.Remove(source)
}

func uniqueOutputPath(outDir, title, ext string) string {
	stem := organizer.SafeSegment(title, "Processed")
	ext = strings.TrimPrefix(strings.TrimSpace(ext), ".")
	if ext == "" {
		ext = "bin"
	}
	base := filepath.Join(outDir, stem)
	candidate := base + "." + ext
	if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
		return candidate
	}
	for i := 2; i < 10000; i++ {
		candidate = fmt.Sprintf("%s (%d).%s", base, i, ext)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return fmt.Sprintf("%s-%d.%s", base, time.Now().UnixNano(), ext)
}

func (s *Service) resolveTool(configured, name string) string {
	return configTool(configured, name)
}

func (s *Service) fail(ctx context.Context, conv model.Conversion, active *activeJob, message, detail string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failLocked(conv, active, message, detail)
}

func (s *Service) failLocked(conv model.Conversion, active *activeJob, message, detail string) {
	if active.getReason() != "" {
		return
	}
	full := message
	if detail != "" {
		full += " " + strings.TrimSpace(detail)
		if len(full) > 2000 {
			full = full[:2000]
		}
	}
	if err := s.store.FailConversion(conv.ID, full); err != nil {
		s.log.Error("fail processing job", "job", conv.ID, "err", err)
		return
	}
	updated, _ := s.store.GetConversion(conv.ID)
	if updated != nil {
		s.publish("conversion.updated", updated)
	}
	if s.notify != nil {
		s.notify.Create("conversion_failed", "Processing failed", message, "/converter")
	}
	s.Trigger()
}

func describeJobError(err error) (string, string) {
	var pErr *processorError
	if errors.As(err, &pErr) {
		detail := strings.TrimSpace(pErr.Detail)
		message := strings.TrimSpace(pErr.Message)
		if message == "" {
			message = processingMessage(detail)
		}
		return message, detail
	}
	if errors.Is(err, context.Canceled) {
		return "The processing job was cancelled.", ""
	}
	return "The processing job could not finish.", err.Error()
}

func processingMessage(detail string) string {
	lower := strings.ToLower(detail)
	switch {
	case strings.Contains(lower, "no space left"):
		return "There isn't enough disk space to finish the processing job."
	case strings.Contains(lower, "no such file or directory"):
		return "A source file is missing."
	case strings.Contains(lower, "unknown encoder") || strings.Contains(lower, "not currently supported"):
		return "This codec or format isn't supported by the installed FFmpeg build. Try another output format."
	case strings.Contains(lower, "permission denied"):
		return "Mediapump doesn't have permission to write to the output folder."
	case strings.Contains(lower, "not found") && strings.Contains(lower, "processor"):
		return "The Mediapump processing engine isn't installed."
	default:
		return "The processing job could not complete. Try another format or quality setting."
	}
}

func configTool(configured, name string) string {
	return resolveToolPath(configured, name)
}
