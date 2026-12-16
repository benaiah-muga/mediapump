package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/studio"
)

func (a *Server) handleListStudioJobs(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListConversions(parseLimit(r, 100, 500))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "formats": studio.TargetFormats()})
}

func (a *Server) handleCreateStudioJob(w http.ResponseWriter, r *http.Request) {
	var params studio.JobParams
	if err := readJSON(w, r, &params, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	job, err := a.studio.CreateJob(r.Context(), params)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, job)
}

func (a *Server) handleGetStudioJob(w http.ResponseWriter, r *http.Request) {
	job, err := a.store.GetConversion(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, job)
}

func (a *Server) handleStudioJobAction(action func(string) (*model.Conversion, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		job, err := action(chiURLParam(r, "id"))
		if err != nil {
			a.handleServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, job)
	}
}

func (a *Server) handleDeleteStudioJob(w http.ResponseWriter, r *http.Request) {
	if err := a.studio.Delete(chiURLParam(r, "id")); err != nil {
		a.handleServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleReorderStudioJobs(w http.ResponseWriter, r *http.Request) {
	var input struct {
		IDs []string `json:"ids"`
	}
	if err := readJSON(w, r, &input, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(input.IDs) == 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "Choose processing jobs to reorder.")
		return
	}
	if err := a.studio.Reorder(input.IDs); err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reordered": true})
}

func (a *Server) handleStudioCapabilities(w http.ResponseWriter, r *http.Request) {
	metadata, err := a.studio.Capabilities(r.Context())
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"capabilities": metadata})
}

func (a *Server) handleStudioWaveform(w http.ResponseWriter, r *http.Request) {
	var input struct {
		FileID  string `json:"fileId"`
		Samples int    `json:"samples"`
	}
	if err := readJSON(w, r, &input, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	result, err := a.studio.Waveform(r.Context(), input.FileID, input.Samples)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *Server) handleListStudioProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := a.store.ListStudioProjects(strings.TrimSpace(r.URL.Query().Get("kind")), parseLimit(r, 100, 500))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": projects})
}

type studioProjectInput struct {
	Kind     string          `json:"kind"`
	Name     string          `json:"name"`
	Document json.RawMessage `json:"document"`
}

func validateStudioProject(input studioProjectInput) error {
	switch strings.ToLower(strings.TrimSpace(input.Kind)) {
	case "video", "audio", "image":
	default:
		return errors.New("project kind must be video, audio, or image")
	}
	if strings.TrimSpace(input.Name) == "" {
		return errors.New("name the project before saving it")
	}
	if len([]rune(strings.TrimSpace(input.Name))) > 160 {
		return errors.New("project name is too long")
	}
	if len(input.Document) == 0 || !json.Valid(input.Document) {
		return errors.New("the project document is not valid JSON")
	}
	var document map[string]any
	if err := json.Unmarshal(input.Document, &document); err != nil {
		return errors.New("the project document must be a JSON object")
	}
	return nil
}

func (a *Server) handleCreateStudioProject(w http.ResponseWriter, r *http.Request) {
	var input studioProjectInput
	if err := readJSON(w, r, &input, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := validateStudioProject(input); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	project, err := a.store.CreateStudioProject(model.StudioProject{
		Kind: strings.ToLower(strings.TrimSpace(input.Kind)), Name: strings.TrimSpace(input.Name), Document: input.Document,
	})
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, project)
}

func (a *Server) handleGetStudioProject(w http.ResponseWriter, r *http.Request) {
	project, err := a.store.GetStudioProject(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (a *Server) handleUpdateStudioProject(w http.ResponseWriter, r *http.Request) {
	var input studioProjectInput
	if err := readJSON(w, r, &input, 4<<20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := validateStudioProject(input); err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	id := chiURLParam(r, "id")
	existing, err := a.store.GetStudioProject(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if strings.ToLower(strings.TrimSpace(input.Kind)) != existing.Kind {
		writeError(w, http.StatusBadRequest, "validation_error", "A project kind cannot be changed.")
		return
	}
	project, err := a.store.UpdateStudioProject(id, strings.TrimSpace(input.Name), input.Document)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (a *Server) handleDeleteStudioProject(w http.ResponseWriter, r *http.Request) {
	if err := a.store.DeleteStudioProject(chiURLParam(r, "id")); err != nil {
		a.handleServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleListStudioProjectVersions(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if _, err := a.store.GetStudioProject(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	versions, err := a.store.ListStudioProjectVersions(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": versions})
}

func (a *Server) handleGetStudioProjectVersion(w http.ResponseWriter, r *http.Request) {
	version, err := strconv.Atoi(chiURLParam(r, "version"))
	if err != nil || version < 1 {
		writeError(w, http.StatusBadRequest, "validation_error", "Version must be a positive number.")
		return
	}
	project, err := a.store.GetStudioProjectVersion(chiURLParam(r, "id"), version)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, project)
}

func (a *Server) handleStudioImport(w http.ResponseWriter, r *http.Request) {
	settings, err := a.store.GetSettings()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	root := config.ExpandPath(settings.Downloads.Directory)
	folder := filepath.Join("Studio Imports", time.Now().Format("2006-01-02"))
	outDir, err := organizer.SafeJoin(root, folder)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		a.handleServiceError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<30)
	reader, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_upload", "Choose one or more media files to import.")
		return
	}
	imported := []model.LibraryFile{}
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_upload", "The upload was interrupted.")
			return
		}
		name := part.FileName()
		if strings.TrimSpace(name) == "" {
			_ = part.Close()
			continue
		}
		if !library.IsMediaPath(name) {
			_ = part.Close()
			writeError(w, http.StatusBadRequest, "unsupported_media", "Choose image, audio, or video files to import.")
			return
		}
		clean := organizer.SafeSegment(strings.TrimSuffix(filepath.Base(name), filepath.Ext(filepath.Base(name))), "Imported")
		ext := strings.ToLower(filepath.Ext(name))
		base := clean + " " + uuid.NewString()[:8] + ext
		target := filepath.Join(outDir, base)
		file, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			_ = part.Close()
			a.handleServiceError(w, err)
			return
		}
		written, copyErr := io.Copy(file, io.LimitReader(part, 4<<30))
		closeErr := file.Close()
		_ = part.Close()
		if copyErr != nil || closeErr != nil || written == 0 {
			_ = os.Remove(target)
			writeError(w, http.StatusBadRequest, "upload_failed", "The file could not be saved completely.")
			return
		}
		if written >= 4<<30 {
			_ = os.Remove(target)
			writeError(w, http.StatusRequestEntityTooLarge, "upload_too_large", "Each file must be smaller than 4 GB.")
			return
		}
		item, err := a.library.IngestExisting(r.Context(), target, root)
		if err != nil {
			_ = os.Remove(target)
			a.handleServiceError(w, err)
			return
		}
		imported = append(imported, *item)
	}
	if len(imported) == 0 {
		writeError(w, http.StatusBadRequest, "empty_upload", "Choose at least one media file to import.")
		return
	}
	a.bus.Publish("library.changed", map[string]any{"files": true})
	writeJSON(w, http.StatusCreated, map[string]any{"items": imported})
}
