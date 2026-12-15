// Package webui serves the built Mediapump PWA from the daemon binary.
package webui

import (
	"bytes"
	"embed"
	"encoding/json"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

//go:embed all:dist
var embedded embed.FS

// Embedded returns the production PWA assets baked into the daemon.
func Embedded() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// Dir opens an external build directory for development.
func Dir(dir string) fs.FS {
	return os.DirFS(dir)
}

type handler struct {
	root fs.FS
}

// Handler serves static assets with SPA fallback and sensible caching rules.
func Handler(root fs.FS) http.Handler {
	return &handler{root: root}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	clean := path.Clean("/" + r.URL.Path)
	rel := strings.TrimPrefix(clean, "/")
	if rel == "" {
		h.serveIndex(w, r)
		return
	}
	if strings.HasPrefix(rel, "api/") {
		writeJSONError(w, http.StatusNotFound, "not_found", "API route not found")
		return
	}
	if data, contentType, ok := h.readFile(rel); ok {
		h.writeAsset(w, r, rel, data, contentType)
		return
	}
	if path.Ext(rel) != "" {
		http.NotFound(w, r)
		return
	}
	h.serveIndex(w, r)
}

func (h *handler) readFile(rel string) ([]byte, string, bool) {
	f, err := h.root.Open(rel)
	if err != nil {
		return nil, "", false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return nil, "", false
	}
	data, err := fs.ReadFile(h.root, rel)
	if err != nil {
		return nil, "", false
	}
	ct := contentType(rel)
	return data, ct, true
}

func contentType(rel string) string {
	switch strings.ToLower(path.Ext(rel)) {
	case ".webmanifest":
		return "application/manifest+json"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json"
	case ".woff2":
		return "font/woff2"
	}
	if ct := mime.TypeByExtension(path.Ext(rel)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func (h *handler) serveIndex(w http.ResponseWriter, r *http.Request) {
	data, ct, ok := h.readFile("index.html")
	if !ok {
		http.Error(w, "Mediapump web assets are missing. Build the web app first.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(data))
}

func (h *handler) writeAsset(w http.ResponseWriter, r *http.Request, rel string, data []byte, ct string) {
	w.Header().Set("Content-Type", ct)
	base := path.Base(rel)
	switch {
	case strings.HasPrefix(rel, "assets/") && strings.Contains(base, "-"):
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	case base == "sw.js" || base == "registerSW.js" || base == "manifest.webmanifest" || base == "index.html":
		w.Header().Set("Cache-Control", "no-cache")
	default:
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, base, time.Time{}, bytes.NewReader(data))
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}})
}
