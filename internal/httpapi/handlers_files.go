package httpapi

import (
	"net/http"
	"strings"
)

func (a *Server) handleFileRoots(w http.ResponseWriter, r *http.Request) {
	roots, err := a.files.Roots()
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	settings, _ := a.store.GetSettings()
	writeJSON(w, http.StatusOK, map[string]any{"roots": roots, "downloadDir": settings.Downloads.Directory})
}

func (a *Server) handleFileList(w http.ResponseWriter, r *http.Request) {
	root := r.URL.Query().Get("root")
	path := r.URL.Query().Get("path")
	listing, err := a.files.List(root, path)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, listing)
}

func (a *Server) handleFileSearch(w http.ResponseWriter, r *http.Request) {
	res, err := a.files.Search(r.Context(), r.URL.Query().Get("root"), r.URL.Query().Get("q"), r.URL.Query().Get("ext"))
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

type fileRootPath struct {
	Root string `json:"root"`
	Path string `json:"path"`
}

func (a *Server) afterFilesChange() {
	a.bus.Publish("files.changed", map[string]any{"changedAt": true})
	a.bus.Publish("library.changed", map[string]any{"files": true})
}

func (a *Server) handleFileFolder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := a.files.CreateFolder(in.Root, in.Path, in.Name); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.bus.Publish("files.changed", map[string]any{"folder": true})
	writeJSON(w, http.StatusCreated, map[string]any{"created": true})
}

func (a *Server) handleFileRename(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if err := a.files.Rename(in.Root, in.Path, in.Name); err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.afterFilesChange()
	writeJSON(w, http.StatusOK, map[string]any{"renamed": true})
}

func (a *Server) handleFileMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root        string `json:"root"`
		Path        string `json:"path"`
		Destination string `json:"destination"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	res, err := a.files.Move(in.Root, in.Path, in.Destination)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.afterFilesChange()
	writeJSON(w, http.StatusOK, res)
}

func (a *Server) handleFileCopy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root        string `json:"root"`
		Path        string `json:"path"`
		Destination string `json:"destination"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	res, err := a.files.Copy(r.Context(), in.Root, in.Path, in.Destination)
	if err != nil {
		a.handleServiceError(w, err)
		return
	}
	a.afterFilesChange()
	writeJSON(w, http.StatusOK, res)
}

func (a *Server) handleFileDelete(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root  string   `json:"root"`
		Paths []string `json:"paths"`
	}
	if err := readJSON(w, r, &in, 512<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	if len(in.Paths) > 500 {
		writeError(w, http.StatusBadRequest, "validation_error", "Too many items selected at once.")
		return
	}
	removed, err := a.files.Delete(in.Root, in.Paths)
	if err != nil {
		a.afterFilesChange()
		a.handleServiceError(w, err)
		return
	}
	a.afterFilesChange()
	writeJSON(w, http.StatusOK, map[string]any{"removed": removed})
}

func (a *Server) handleFileOpen(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Root string `json:"root"`
		Path string `json:"path"`
		Mode string `json:"mode"`
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", err.Error())
		return
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "open"
	}
	if mode != "open" && mode != "reveal" {
		writeError(w, http.StatusBadRequest, "validation_error", "Mode must be open or reveal.")
		return
	}
	if err := a.files.Open(in.Root, in.Path, mode); err != nil {
		a.handleServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"opened": true, "mode": mode})
}
