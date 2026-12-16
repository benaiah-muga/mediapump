package httpapi

import (
	"errors"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

func (a *Server) handleListLibrary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := parseLimit(r, 100, 500)
	offset := 0
	if raw := q.Get("offset"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			offset = n
		}
	}
	items, total, err := a.store.ListLibrary(store.LibraryFilter{
		Query: q.Get("q"), Kind: q.Get("kind"), Channel: q.Get("channel"), Category: q.Get("category"), Tag: q.Get("tag"),
		PlaylistID: q.Get("playlistId"), CollectionID: q.Get("collectionId"), View: q.Get("view"),
		Sort: q.Get("sort"), Order: q.Get("order"), Limit: limit, Offset: offset,
	})
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	facets, err := a.store.LibraryFacets()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "facets": facets, "limit": limit, "offset": offset})
}

func (a *Server) handleGetLibraryFile(w http.ResponseWriter, r *http.Request) {
	file, err := a.store.GetLibraryFile(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, file)
}

func cleanTags(in []string) ([]string, error) {
	out := []string{}
	seen := map[string]bool{}
	for _, raw := range in {
		tag := strings.TrimSpace(strings.TrimPrefix(raw, "#"))
		if tag == "" {
			continue
		}
		if len([]rune(tag)) > 40 {
			return nil, errors.New("Tags must be 40 characters or fewer.")
		}
		key := strings.ToLower(tag)
		if !seen[key] {
			seen[key] = true
			out = append(out, tag)
		}
		if len(out) > 30 {
			return nil, errors.New("A file can have at most 30 tags.")
		}
	}
	return out, nil
}

func (a *Server) handlePatchLibraryFile(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	file, err := a.store.GetLibraryFile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	var in struct {
		Title         *string   `json:"title"`
		Description   *string   `json:"description"`
		Category      *string   `json:"category"`
		Tags          *[]string `json:"tags"`
		Favorite      *bool     `json:"favorite"`
		CollectionIDs *[]string `json:"collectionIds"`
	}
	if err := readJSON(w, r, &in, 256<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	title, description, category := file.Title, file.Description, file.Category
	tags, favorite := file.Tags, file.Favorite
	if in.Title != nil {
		title = strings.TrimSpace(*in.Title)
		if title == "" {
			writeError(w, http.StatusBadRequest, "validation_error", "Title cannot be empty.")
			return
		}
		if len([]rune(title)) > 500 {
			writeError(w, http.StatusBadRequest, "validation_error", "Titles must be 500 characters or fewer.")
			return
		}
	}
	if in.Description != nil {
		description = strings.TrimSpace(*in.Description)
		if len(description) > 10000 {
			writeError(w, http.StatusBadRequest, "validation_error", "Descriptions must be 10,000 characters or fewer.")
			return
		}
	}
	if in.Category != nil {
		category = strings.TrimSpace(*in.Category)
		if len([]rune(category)) > 80 {
			writeError(w, http.StatusBadRequest, "validation_error", "Categories must be 80 characters or fewer.")
			return
		}
	}
	if in.Tags != nil {
		cleaned, terr := cleanTags(*in.Tags)
		if terr != nil {
			writeError(w, http.StatusBadRequest, "validation_error", terr.Error())
			return
		}
		tags = cleaned
	}
	if in.Favorite != nil {
		favorite = *in.Favorite
	}
	if _, err := a.store.UpdateLibraryFileMetadata(id, title, description, category, tags, favorite); err != nil {
		a.handleServiceError(w, err)
		return
	}
	if in.CollectionIDs != nil {
		if len(*in.CollectionIDs) > 100 {
			writeError(w, http.StatusBadRequest, "validation_error", "Too many collections selected.")
			return
		}
		if err := a.store.SetFileCollections(id, *in.CollectionIDs); err != nil {
			a.handleServiceError(w, err)
			return
		}
	}
	updated, err := a.store.GetLibraryFile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("library.changed", map[string]any{"fileId": id})
	writeJSON(w, http.StatusOK, updated)
}

func (a *Server) handleWatchProgress(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	file, err := a.store.GetLibraryFile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	var in struct {
		Position float64 `json:"position"`
		Watched  *bool   `json:"watched"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if math.IsNaN(in.Position) || math.IsInf(in.Position, 0) || in.Position < 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "Playback position must be a positive number.")
		return
	}
	watched := file.Watched
	if file.Duration > 0 && in.Position >= file.Duration*0.95 {
		watched = true
	}
	if in.Watched != nil {
		watched = *in.Watched
	}
	if err := a.store.UpdateLibraryFileWatch(id, in.Position, watched); err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"position": in.Position, "watched": watched})
}

func (a *Server) handleLibraryThumbnail(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if _, err := a.store.GetLibraryFile(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	path, ext, err := a.library.ThumbnailPath(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No thumbnail has been cached for this item yet.")
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "No thumbnail has been cached for this item yet.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	ct := "image/jpeg"
	switch ext {
	case ".png":
		ct = "image/png"
	case ".webp":
		ct = "image/webp"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
}

func mediaContentType(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mkv":
		return "video/x-matroska"
	case ".mov":
		return "video/quicktime"
	case ".avi":
		return "video/x-msvideo"
	case ".ts":
		return "video/mp2t"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".opus", ".ogg":
		return "audio/ogg"
	case ".flac":
		return "audio/flac"
	case ".wav":
		return "audio/wav"
	case ".aac":
		return "audio/aac"
	case ".wma":
		return "audio/x-ms-wma"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	case ".bmp":
		return "image/bmp"
	case ".tif", ".tiff":
		return "image/tiff"
	case ".avif":
		return "image/avif"
	case ".heic", ".heif":
		return "image/heic"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	default:
		return "application/octet-stream"
	}
}

func (a *Server) handleLibraryStream(w http.ResponseWriter, r *http.Request) {
	file, err := a.store.GetLibraryFile(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if file.Missing {
		writeError(w, http.StatusNotFound, "missing_file", "The media file is missing from disk.")
		return
	}
	f, err := os.Open(file.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "missing_file", "The media file is missing from disk.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		a.handleServiceError(w, err)
		return
	}
	w.Header().Set("Content-Type", mediaContentType(file.Path))
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	http.ServeContent(w, r, filepath.Base(file.Path), info.ModTime(), f)
}

func srtToVTT(input string) string {
	input = strings.ReplaceAll(input, "\r\n", "\n")
	lines := strings.Split(input, "\n")
	for i, line := range lines {
		if strings.Contains(line, "-->") {
			lines[i] = strings.ReplaceAll(line, ",", ".")
		}
	}
	return "WEBVTT\n\n" + strings.Join(lines, "\n")
}

func (a *Server) handleLibrarySubtitle(w http.ResponseWriter, r *http.Request) {
	file, err := a.store.GetLibraryFile(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	idx, err := strconv.Atoi(chiURLParam(r, "index"))
	if err != nil || idx < 0 || idx >= len(file.SubtitleFiles) {
		writeError(w, http.StatusNotFound, "not_found", "Subtitle track not found.")
		return
	}
	track := file.SubtitleFiles[idx]
	data, err := os.ReadFile(track.Path)
	if err != nil {
		writeError(w, http.StatusNotFound, "missing_file", "The subtitle file is missing from disk.")
		return
	}
	if strings.EqualFold(track.Format, "srt") || strings.EqualFold(filepath.Ext(track.Path), ".srt") {
		data = []byte(srtToVTT(string(data)))
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+filepath.Base(strings.TrimSuffix(track.Path, filepath.Ext(track.Path)))+`.vtt"`)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (a *Server) handleDeleteSubtitle(w http.ResponseWriter, r *http.Request) {
	file, err := a.store.GetLibraryFile(chiURLParam(r, "id"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	idx, err := strconv.Atoi(chiURLParam(r, "index"))
	if err != nil || idx < 0 || idx >= len(file.SubtitleFiles) {
		writeError(w, http.StatusNotFound, "not_found", "Subtitle track not found.")
		return
	}
	track := file.SubtitleFiles[idx]
	if track.Path != "" {
		if rel, rerr := filepath.Rel(file.Root, track.Path); rerr == nil {
			if resolved, verr := a.files.Resolve(file.Root, rel); verr == nil {
				_ = resolved
				if removeErr := os.Remove(track.Path); removeErr != nil && !os.IsNotExist(removeErr) {
					a.handleServiceError(w, removeErr)
					return
				}
			} else {
				a.handleServiceError(w, verr)
				return
			}
		}
	}
	remaining := append([]model.SubtitleFile{}, file.SubtitleFiles[:idx]...)
	remaining = append(remaining, file.SubtitleFiles[idx+1:]...)
	if err := a.store.UpdateLibraryFileSubtitles(file.ID, remaining); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("library.changed", map[string]any{"fileId": file.ID})
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleListSubtitles(w http.ResponseWriter, r *http.Request) {
	files, err := a.store.ListAllLibraryFiles()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	items := []model.LibraryFile{}
	trackCount := 0
	for _, f := range files {
		if f.Missing || len(f.SubtitleFiles) == 0 {
			continue
		}
		items = append(items, f)
		trackCount += len(f.SubtitleFiles)
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].DownloadedAt > items[j].DownloadedAt })
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items), "trackCount": trackCount})
}

func (a *Server) handleScanSubtitles(w http.ResponseWriter, r *http.Request) {
	files, err := a.store.ListAllLibraryFiles()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	checked, updated, tracks := 0, 0, 0
	for i := range files {
		f := &files[i]
		if f.Missing || f.Path == "" {
			continue
		}
		if info, err := os.Stat(f.Path); err != nil || info.IsDir() {
			continue
		}
		checked++
		found := library.ScanSubtitles(f.Path)
		tracks += len(found)
		if !reflect.DeepEqual(found, f.SubtitleFiles) {
			if err := a.store.UpdateLibraryFileSubtitles(f.ID, found); err != nil {
				a.log.Warn("update subtitles", "file", f.ID, "err", err)
				continue
			}
			updated++
		}
	}
	if updated > 0 {
		a.bus.Publish("library.changed", map[string]any{"subtitles": true})
	}
	writeJSON(w, http.StatusOK, map[string]any{"checked": checked, "updated": updated, "tracks": tracks})
}

func (a *Server) handleDeleteLibraryFile(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	file, err := a.store.GetLibraryFile(id)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	if queryBool(r, "deleteFile") {
		if !file.Missing && file.Root != "" && file.Path != "" {
			if rel, rerr := filepath.Rel(file.Root, file.Path); rerr == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				if _, derr := a.files.Delete(file.Root, []string{rel}); derr != nil {
					if !os.IsNotExist(derr) {
						a.handleServiceError(w, derr)
						return
					}
				}
			}
		}
	}
	if _, err := a.store.GetLibraryFile(id); err == nil {
		if derr := a.store.DeleteLibraryFile(id); derr != nil && !store.IsNotFound(derr) {
			a.handleServiceError(w, derr)
			return
		}
		a.library.DeleteThumbnail(id)
	}
	a.bus.Publish("library.changed", map[string]any{"fileId": id, "deleted": true})
	w.WriteHeader(http.StatusNoContent)
}

func (a *Server) handleReconcileLibrary(w http.ResponseWriter, r *http.Request) {
	summary, err := a.library.Reconcile(r.Context())
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("library.changed", map[string]any{"reconciled": true})
	writeJSON(w, http.StatusOK, summary)
}

type collectionInput struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

func validateCollection(in collectionInput) (string, string, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return "", "", errors.New("Enter a collection name.")
	}
	if len([]rune(name)) > 80 {
		return "", "", errors.New("Collection names must be 80 characters or fewer.")
	}
	if len(in.Description) > 600 {
		return "", "", errors.New("Collection descriptions must be 600 characters or fewer.")
	}
	return name, strings.TrimSpace(in.Description), nil
}

func (a *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListCollections()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (a *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	var in collectionInput
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name, desc, err := validateCollection(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	c, err := a.store.CreateCollection(name, desc)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("collections.updated", map[string]any{"id": c.ID})
	writeJSON(w, http.StatusCreated, c)
}

func (a *Server) handleUpdateCollection(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var in collectionInput
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	name, desc, err := validateCollection(in)
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_error", err.Error())
		return
	}
	c, err := a.store.UpdateCollection(id, name, desc)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("collections.updated", map[string]any{"id": id})
	writeJSON(w, http.StatusOK, c)
}

func (a *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	if err := a.store.DeleteCollection(id); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("collections.updated", map[string]any{"id": id, "deleted": true})
	a.bus.Publish("library.changed", map[string]any{"collections": true})
	w.WriteHeader(http.StatusNoContent)
}

type collectionFilesInput struct {
	FileIDs []string `json:"fileIds"`
}

func (a *Server) handleAddCollectionFiles(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var in collectionFilesInput
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(in.FileIDs) == 0 {
		writeError(w, http.StatusBadRequest, "validation_error", "Choose at least one library file.")
		return
	}
	if len(in.FileIDs) > 500 {
		writeError(w, http.StatusBadRequest, "validation_error", "Too many files selected at once.")
		return
	}
	added, err := a.store.AddFilesToCollection(id, in.FileIDs)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("collections.updated", map[string]any{"id": id})
	a.bus.Publish("library.changed", map[string]any{"collections": true})
	writeJSON(w, http.StatusOK, map[string]any{"added": added})
}

func (a *Server) handleRemoveCollectionFiles(w http.ResponseWriter, r *http.Request) {
	id := chiURLParam(r, "id")
	var in collectionFilesInput
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	removed, err := a.store.RemoveFilesFromCollection(id, in.FileIDs)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("collections.updated", map[string]any{"id": id})
	a.bus.Publish("library.changed", map[string]any{"collections": true})
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (a *Server) handleStorage(w http.ResponseWriter, r *http.Request) {
	overview, err := a.files.Storage()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, overview)
}
