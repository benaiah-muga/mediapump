// Package files provides guarded filesystem browsing and operations rooted in
// Mediapump-managed folders. Every path is validated against those roots and
// checked after resolving symlinks before any operation runs.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/media"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/store"
)

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

type Service struct {
	store   *store.Store
	library *library.Service
	log     *slog.Logger
}

func New(st *store.Store, lib *library.Service, log *slog.Logger) *Service {
	return &Service{store: st, library: lib, log: log}
}

type Crumb struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

type FileEntry struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Type       string `json:"type"` // file or folder
	Size       int64  `json:"size"`
	ModifiedAt string `json:"modifiedAt"`
	Extension  string `json:"extension,omitempty"`
	IsMedia    bool   `json:"isMedia"`
	MediaKind  string `json:"mediaKind,omitempty"`
	LibraryID  string `json:"libraryId,omitempty"`
}

type Listing struct {
	Root        string      `json:"root"`
	RootName    string      `json:"rootName"`
	Path        string      `json:"path"`
	Parent      string      `json:"parent"`
	Entries     []FileEntry `json:"entries"`
	Breadcrumbs []Crumb     `json:"breadcrumbs"`
}

type RootInfo struct {
	Path       string `json:"path"`
	Name       string `json:"name"`
	FreeBytes  uint64 `json:"freeBytes"`
	TotalBytes uint64 `json:"totalBytes"`
}

type StorageOverview struct {
	DownloadDir string                 `json:"downloadDir"`
	FreeBytes   uint64                 `json:"freeBytes"`
	TotalBytes  uint64                 `json:"totalBytes"`
	Roots       []RootInfo             `json:"roots"`
	Library     store.StorageBreakdown `json:"library"`
}

type SearchResult struct {
	Root      string      `json:"root"`
	Query     string      `json:"query"`
	Entries   []FileEntry `json:"entries"`
	Truncated bool        `json:"truncated"`
}

type MoveCopyResult struct {
	Path    string `json:"path"`
	Entries int    `json:"entries"`
}

var mediaExt = map[string]string{
	".mp4": "video", ".mkv": "video", ".webm": "video", ".mov": "video", ".m4v": "video", ".avi": "video", ".ts": "video", ".3gp": "video",
	".mp3": "audio", ".m4a": "audio", ".opus": "audio", ".flac": "audio", ".wav": "audio", ".ogg": "audio", ".aac": "audio", ".wma": "audio",
	".jpg": "image", ".jpeg": "image", ".png": "image", ".webp": "image", ".avif": "image", ".gif": "image", ".bmp": "image",
	".tiff": "image", ".tif": "image", ".heic": "image", ".heif": "image", ".ico": "image", ".svg": "image",
}

var sidecarExt = map[string]bool{
	".vtt": true, ".srt": true, ".ass": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".json": true, ".description": true, ".lrc": true,
}

var openableExt = map[string]bool{
	".mp4": true, ".mkv": true, ".webm": true, ".mov": true, ".m4v": true, ".mp3": true, ".m4a": true, ".opus": true, ".flac": true,
	".wav": true, ".ogg": true, ".vtt": true, ".srt": true, ".jpg": true, ".jpeg": true, ".png": true, ".webp": true,
	".avif": true, ".gif": true, ".bmp": true, ".tiff": true, ".tif": true, ".ico": true,
}

func (s *Service) allowedRoots() (map[string]bool, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	roots := map[string]bool{filepath.Clean(config.ExpandPath(settings.Downloads.Directory)): true}
	files, err := s.store.ListAllLibraryFiles()
	if err != nil {
		return nil, err
	}
	for _, f := range files {
		if f.Root != "" {
			roots[filepath.Clean(f.Root)] = true
		} else if f.Path != "" {
			roots[filepath.Clean(filepath.Dir(f.Path))] = true
		}
	}
	return roots, nil
}

func rootName(root string) string {
	name := filepath.Base(root)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return root
	}
	return name
}

// Roots lists the managed folders that currently exist.
func (s *Service) Roots() ([]RootInfo, error) {
	roots, err := s.allowedRoots()
	if err != nil {
		return nil, err
	}
	out := []RootInfo{}
	for root := range roots {
		info, err := os.Stat(root)
		if err != nil || !info.IsDir() {
			continue
		}
		free, total, _ := DiskUsage(root)
		out = append(out, RootInfo{Path: root, Name: rootName(root), FreeBytes: free, TotalBytes: total})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out, nil
}

func (s *Service) requireRoot(root string) (string, error) {
	clean := filepath.Clean(root)
	if clean == "." || clean == "" {
		return "", &ValidationError{Message: "Choose a managed folder first."}
	}
	allowed, err := s.allowedRoots()
	if err != nil {
		return "", err
	}
	if !allowed[clean] {
		return "", &ValidationError{Message: "That folder is not managed by Mediapump."}
	}
	if info, err := os.Stat(clean); err != nil || !info.IsDir() {
		return "", &ValidationError{Message: "That managed folder is currently unavailable."}
	}
	return clean, nil
}

// Resolve validates a relative path under a managed root and checks symlink
// containment for the target and its deepest existing parent.
func (s *Service) Resolve(root, rel string) (string, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return "", err
	}
	full, err := organizer.SafeJoin(cleanRoot, rel)
	if err != nil {
		return "", &ValidationError{Message: "That path is outside the managed folder."}
	}
	canonRoot, err := filepath.EvalSymlinks(cleanRoot)
	if err != nil {
		return "", &ValidationError{Message: "That managed folder can't be resolved."}
	}
	check := full
	for {
		_, lerr := os.Lstat(check)
		if lerr == nil {
			canon, cerr := filepath.EvalSymlinks(check)
			if cerr != nil {
				return "", &ValidationError{Message: "That path is a broken or unreadable link."}
			}
			if !organizer.Within(canonRoot, canon, true) {
				return "", &ValidationError{Message: "That path leads outside the managed folder."}
			}
			break
		}
		if !os.IsNotExist(lerr) {
			return "", lerr
		}
		parent := filepath.Dir(check)
		if parent == check {
			break
		}
		check = parent
	}
	return full, nil
}

func relToRoot(root, full string) string {
	rel, err := filepath.Rel(root, full)
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}

func (s *Service) libraryWithPaths() map[string]string {
	files, err := s.store.ListAllLibraryFiles()
	if err != nil {
		return map[string]string{}
	}
	out := map[string]string{}
	for _, f := range files {
		out[filepath.Clean(f.Path)] = f.ID
	}
	return out
}

// List returns directory contents under a managed root.
func (s *Service) List(root, rel string) (*Listing, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return nil, err
	}
	full, err := s.Resolve(cleanRoot, rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, &ValidationError{Message: "That path is not a folder."}
	}
	entries, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	libMap := s.libraryWithPaths()
	out := make([]FileEntry, 0, len(entries))
	for _, de := range entries {
		if de.Type()&os.ModeSymlink != 0 {
			continue
		}
		fi, ierr := de.Info()
		if ierr != nil {
			continue
		}
		ext := ""
		mediaKind := ""
		if fi.IsDir() {
			// direct folder entry
		} else {
			ext = strings.ToLower(filepath.Ext(de.Name()))
			mediaKind = mediaExt[ext]
		}
		entryPath := filepath.Join(full, de.Name())
		entry := FileEntry{
			Name: de.Name(), Type: "file", Size: fi.Size(), ModifiedAt: fi.ModTime().UTC().Format(time.RFC3339),
			Extension: strings.TrimPrefix(ext, "."), IsMedia: mediaKind != "", MediaKind: mediaKind,
		}
		if fi.IsDir() {
			entry.Type, entry.Size, entry.IsMedia, entry.MediaKind, entry.Extension = "folder", 0, false, "", ""
		} else {
			entry.LibraryID = libMap[filepath.Clean(entryPath)]
		}
		entry.Path = relToRoot(cleanRoot, entryPath)
		out = append(out, entry)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type == "folder"
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	parent := ""
	if rel != "" && rel != "." {
		parent = filepath.ToSlash(filepath.Dir(rel))
		if parent == "." {
			parent = ""
		}
	}
	crumbs := []Crumb{{Name: rootName(cleanRoot), Path: ""}}
	parts := []string{}
	if rel != "" && rel != "." {
		parts = strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/")
	}
	for i, p := range parts {
		if p == "" || p == "." {
			continue
		}
		crumbs = append(crumbs, Crumb{Name: p, Path: strings.Join(parts[:i+1], "/")})
	}
	return &Listing{
		Root: cleanRoot, RootName: rootName(cleanRoot), Path: relToRoot(cleanRoot, full), Parent: parent,
		Entries: out, Breadcrumbs: crumbs,
	}, nil
}

// Search finds files and folders by name (and optionally extension).
func (s *Service) Search(ctx context.Context, root, query, ext string) (*SearchResult, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	libMap := s.libraryWithPaths()
	result := &SearchResult{Root: cleanRoot, Query: q, Entries: []FileEntry{}}
	if q == "" && ext == "" {
		return result, nil
	}
	walkErr := filepath.WalkDir(cleanRoot, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			if path != cleanRoot && strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		name := strings.ToLower(d.Name())
		if q != "" && !strings.Contains(name, q) {
			return nil
		}
		fileExt := strings.ToLower(strings.TrimPrefix(filepath.Ext(d.Name()), "."))
		if ext != "" && fileExt != ext {
			return nil
		}
		if len(result.Entries) >= 500 {
			result.Truncated = true
			return filepath.SkipAll
		}
		fi, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		mk := mediaExt["."+fileExt]
		result.Entries = append(result.Entries, FileEntry{
			Name: d.Name(), Path: relToRoot(cleanRoot, path), Type: "file", Size: fi.Size(),
			ModifiedAt: fi.ModTime().UTC().Format(time.RFC3339), Extension: fileExt,
			IsMedia: mk != "", MediaKind: mk, LibraryID: libMap[filepath.Clean(path)],
		})
		return nil
	})
	if walkErr != nil && !errors.Is(walkErr, context.Canceled) {
		return nil, walkErr
	}
	sort.SliceStable(result.Entries, func(i, j int) bool {
		return strings.ToLower(result.Entries[i].Name) < strings.ToLower(result.Entries[j].Name)
	})
	return result, nil
}

func validateName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return &ValidationError{Message: "Enter a name."}
	}
	if name == "." || name == ".." {
		return &ValidationError{Message: "That name isn't allowed."}
	}
	if len([]rune(name)) > 200 {
		return &ValidationError{Message: "Names must be 200 characters or fewer."}
	}
	if strings.ContainsAny(name, `/\<>:"|?*`) || strings.ContainsAny(name, "\x00\r\n\t") {
		return &ValidationError{Message: "Names can't contain / \\ < > : \" | ? * or control characters."}
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		return &ValidationError{Message: "Names can't end with a period or a space."}
	}
	return nil
}

func ensureNotExists(path string) error {
	if _, err := os.Lstat(path); err == nil {
		return &ValidationError{Message: "A file or folder with that name already exists."}
	} else if !os.IsNotExist(err) {
		return err
	}
	return nil
}

// CreateFolder creates one folder inside an existing managed directory.
func (s *Service) CreateFolder(root, parentRel, name string) error {
	name = strings.TrimSpace(name)
	if err := validateName(name); err != nil {
		return err
	}
	parent, err := s.Resolve(root, parentRel)
	if err != nil {
		return err
	}
	info, err := os.Stat(parent)
	if err != nil || !info.IsDir() {
		return &ValidationError{Message: "The parent folder doesn't exist."}
	}
	target := filepath.Join(parent, name)
	if err := ensureNotExists(target); err != nil {
		return err
	}
	if err := os.Mkdir(target, 0o755); err != nil {
		return err
	}
	return nil
}

// Rename renames an entry within its current folder and keeps library records,
// sidecar subtitles, and artwork attached to media files.
func (s *Service) Rename(root, rel, newName string) error {
	newName = strings.TrimSpace(newName)
	if err := validateName(newName); err != nil {
		return err
	}
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return err
	}
	if strings.TrimSpace(rel) == "" {
		return &ValidationError{Message: "The managed folder itself can't be renamed here."}
	}
	src, err := s.Resolve(cleanRoot, rel)
	if err != nil {
		return err
	}
	info, err := os.Lstat(src)
	if err != nil {
		return err
	}
	newAbs := filepath.Join(filepath.Dir(src), newName)
	if newAbs == src {
		return nil
	}
	if err := ensureNotExists(newAbs); err != nil {
		return err
	}
	if err := s.renameEntry(src, newAbs, info.IsDir()); err != nil {
		return err
	}
	s.syncLibraryPaths(src, newAbs, info.IsDir())
	return nil
}

func sidecarMoves(src, dst string, isDir bool) ([]string, []string, error) {
	if isDir {
		return nil, nil, nil
	}
	if mediaExt[strings.ToLower(filepath.Ext(src))] == "" {
		return nil, nil, nil
	}
	srcStem := strings.TrimSuffix(filepath.Base(src), filepath.Ext(src))
	dstStem := strings.TrimSuffix(filepath.Base(dst), filepath.Ext(dst))
	entries, err := os.ReadDir(filepath.Dir(src))
	if err != nil {
		return nil, nil, err
	}
	var from, to []string
	for _, de := range entries {
		if de.IsDir() || de.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := de.Name()
		if !strings.HasPrefix(name, srcStem+".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !sidecarExt[ext] {
			continue
		}
		suffix := strings.TrimPrefix(name, srcStem)
		oldPath := filepath.Join(filepath.Dir(src), name)
		newPath := filepath.Join(filepath.Dir(dst), dstStem+suffix)
		if _, err := os.Lstat(newPath); err == nil {
			return nil, nil, &ValidationError{Message: "A related sidecar file already exists at the destination: " + filepath.Base(newPath)}
		}
		from = append(from, oldPath)
		to = append(to, newPath)
	}
	return from, to, nil
}

func (s *Service) renameEntry(src, dst string, isDir bool) error {
	from, to, err := sidecarMoves(src, dst, isDir)
	if err != nil {
		return err
	}
	if err := os.Rename(src, dst); err != nil {
		return friendlyRenameError(err)
	}
	for i := range from {
		if err := os.Rename(from[i], to[i]); err != nil {
			s.log.Warn("rename sidecar", "from", from[i], "to", to[i], "err", err)
		}
	}
	return nil
}

func friendlyRenameError(err error) error {
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "cross-device") || strings.Contains(msg, "different devices") {
		return errors.New("This move crosses filesystems. Copy the item and delete the original instead.")
	}
	return err
}

// Move moves an entry into another folder under the same managed root.
func (s *Service) Move(root, rel, destDirRel string) (*MoveCopyResult, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(rel) == "" {
		return nil, &ValidationError{Message: "The managed folder itself can't be moved."}
	}
	src, err := s.Resolve(cleanRoot, rel)
	if err != nil {
		return nil, err
	}
	destDir, err := s.Resolve(cleanRoot, destDirRel)
	if err != nil {
		return nil, err
	}
	destInfo, err := os.Stat(destDir)
	if err != nil || !destInfo.IsDir() {
		return nil, &ValidationError{Message: "The destination folder doesn't exist."}
	}
	info, err := os.Lstat(src)
	if err != nil {
		return nil, err
	}
	if info.IsDir() && organizer.Within(src, destDir, true) {
		return nil, &ValidationError{Message: "A folder can't be moved inside itself."}
	}
	dst := filepath.Join(destDir, filepath.Base(src))
	if dst == src {
		return &MoveCopyResult{Path: relToRoot(cleanRoot, dst), Entries: 1}, nil
	}
	if err := ensureNotExists(dst); err != nil {
		return nil, err
	}
	if err := s.renameEntry(src, dst, info.IsDir()); err != nil {
		return nil, err
	}
	s.syncLibraryPaths(src, dst, info.IsDir())
	entries := 1
	if info.IsDir() {
		entries = 0
		_ = filepath.WalkDir(dst, func(path string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				entries++
			}
			return nil
		})
	}
	return &MoveCopyResult{Path: relToRoot(cleanRoot, dst), Entries: entries}, nil
}

// Copy duplicates a file or folder. Name collisions get a (copy) suffix.
func (s *Service) Copy(ctx context.Context, root, rel, destDirRel string) (*MoveCopyResult, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(rel) == "" {
		return nil, &ValidationError{Message: "The managed folder itself can't be copied."}
	}
	src, err := s.Resolve(cleanRoot, rel)
	if err != nil {
		return nil, err
	}
	destDir, err := s.Resolve(cleanRoot, destDirRel)
	if err != nil {
		return nil, err
	}
	destInfo, err := os.Stat(destDir)
	if err != nil || !destInfo.IsDir() {
		return nil, &ValidationError{Message: "The destination folder doesn't exist."}
	}
	info, err := os.Lstat(src)
	if err != nil {
		return nil, err
	}
	if info.IsDir() && organizer.Within(src, destDir, true) {
		return nil, &ValidationError{Message: "A folder can't be copied inside itself."}
	}
	dst := uniqueCopyPath(destDir, filepath.Base(src), info.IsDir())
	entries := 0
	if info.IsDir() {
		entries, err = s.copyTree(ctx, src, dst)
	} else {
		err = copyFile(src, dst)
		if err == nil {
			entries = 1
		}
	}
	if err != nil {
		return nil, err
	}
	s.ingestCopied(ctx, dst, cleanRoot)
	return &MoveCopyResult{Path: relToRoot(cleanRoot, dst), Entries: entries}, nil
}

func uniqueCopyPath(dir, name string, isDir bool) string {
	try := func(n int) string {
		base := name
		ext := ""
		if !isDir {
			ext = filepath.Ext(name)
			base = strings.TrimSuffix(name, ext)
		}
		copyLabel := " (copy)"
		if n > 1 {
			copyLabel = fmt.Sprintf(" (copy %d)", n)
		}
		return filepath.Join(dir, base+copyLabel+ext)
	}
	candidate := try(1)
	if _, err := os.Lstat(candidate); os.IsNotExist(err) {
		return candidate
	}
	for i := 2; i < 10000; i++ {
		candidate = try(i)
		if _, err := os.Lstat(candidate); os.IsNotExist(err) {
			return candidate
		}
	}
	return filepath.Join(dir, fmt.Sprintf("%s (copy %d)", name, time.Now().UnixNano()))
}

func (s *Service) copyTree(ctx context.Context, src, dst string) (int, error) {
	count := 0
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(src, path)
		if rerr != nil {
			return rerr
		}
		target := filepath.Join(dst, rel)
		info, ierr := d.Info()
		if ierr != nil {
			return ierr
		}
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if err := copyFile(path, target); err != nil {
			return err
		}
		count++
		return nil
	})
	return count, err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func (s *Service) ingestCopied(ctx context.Context, path, root string) {
	count := 0
	importOne := func(p string) {
		if count >= 1000 {
			return
		}
		if _, err := s.library.IngestExisting(ctx, p, root); err != nil {
			s.log.Debug("ingest copied media", "path", p, "err", err)
		} else {
			count++
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		return
	}
	if !info.IsDir() {
		if mediaExt[strings.ToLower(filepath.Ext(path))] != "" {
			importOne(path)
		}
		return
	}
	_ = filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if mediaExt[strings.ToLower(filepath.Ext(p))] != "" {
			importOne(p)
		}
		return nil
	})
}

// Delete removes files/folders and their library records. Symlinks are never followed.
func (s *Service) Delete(root string, rels []string) (int, error) {
	cleanRoot, err := s.requireRoot(root)
	if err != nil {
		return 0, err
	}
	if len(rels) == 0 {
		return 0, &ValidationError{Message: "Choose at least one item to delete."}
	}
	type target struct {
		rel string
		abs string
	}
	var targets []target
	seen := map[string]bool{}
	for _, rel := range rels {
		rel = strings.TrimSpace(rel)
		if rel == "" || rel == "." {
			return 0, &ValidationError{Message: "The managed folder itself can't be deleted here."}
		}
		abs, err := s.Resolve(cleanRoot, rel)
		if err != nil {
			return 0, err
		}
		if seen[abs] {
			continue
		}
		if _, err := os.Lstat(abs); err != nil {
			return 0, err
		}
		seen[abs] = true
		targets = append(targets, target{rel: rel, abs: abs})
	}
	sort.Slice(targets, func(i, j int) bool { return len(targets[i].rel) < len(targets[j].rel) })
	libFiles, _ := s.store.ListAllLibraryFiles()
	removed := 0
	var firstErr error
	for _, t := range targets {
		if firstErr != nil {
			break
		}
		skip := false
		for _, prev := range targets {
			if prev.rel == t.rel {
				continue
			}
			if len(prev.rel) < len(t.rel) && organizer.Within(prev.abs, t.abs, false) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		if err := os.RemoveAll(t.abs); err != nil {
			firstErr = err
			continue
		}
		removed++
		for i := range libFiles {
			f := &libFiles[i]
			if filepath.Clean(f.Path) == t.abs || organizer.Within(t.abs, f.Path, false) {
				if err := s.store.DeleteLibraryFile(f.ID); err == nil {
					s.library.DeleteThumbnail(f.ID)
				}
			}
		}
	}
	if firstErr != nil {
		return removed, firstErr
	}
	return removed, nil
}

func (s *Service) syncLibraryPaths(oldAbs, newAbs string, isDir bool) {
	files, err := s.store.ListAllLibraryFiles()
	if err != nil {
		s.log.Warn("read library for path update", "err", err)
		return
	}
	for i := range files {
		f := &files[i]
		if filepath.Clean(f.Path) != filepath.Clean(oldAbs) && !(isDir && organizer.Within(oldAbs, f.Path, false)) {
			continue
		}
		newPath := newAbs
		if isDir {
			rel, err := filepath.Rel(oldAbs, f.Path)
			if err != nil {
				continue
			}
			newPath = filepath.Join(newAbs, rel)
		}
		if info, err := os.Stat(newPath); err == nil && !info.IsDir() {
			fp, _ := media.Fingerprint(newPath)
			_ = s.store.UpdateLibraryFileLocation(f.ID, newPath, f.Root, info.Size(), fp, false)
			_ = s.store.UpdateLibraryFileSubtitles(f.ID, library.ScanSubtitles(newPath))
		} else {
			_ = s.store.SetLibraryMissing(f.ID, true)
		}
	}
}

// Open launches the OS default application or reveals an item in the file manager.
func (s *Service) Open(root, rel, mode string) error {
	settings, err := s.store.GetSettings()
	if err != nil {
		return err
	}
	if !settings.General.NativeFileActions {
		return &ValidationError{Message: "Native file actions are disabled in Settings → General."}
	}
	if strings.TrimSpace(rel) == "" {
		return &ValidationError{Message: "Choose a file or folder to open."}
	}
	full, err := s.Resolve(root, rel)
	if err != nil {
		return err
	}
	info, err := os.Stat(full)
	if err != nil {
		return err
	}
	if (mode == "" || mode == "open") && !info.IsDir() && !openableExt[strings.ToLower(filepath.Ext(full))] {
		return &ValidationError{Message: "For safety, only media, subtitle, and image files can be opened with the system application."}
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		if _, err := exec.LookPath("xdg-open"); err != nil {
			return errors.New("Native open isn't available on this system (xdg-open was not found).")
		}
		arg := full
		if mode == "reveal" {
			arg = filepath.Dir(full)
		}
		cmd = exec.Command("xdg-open", arg)
	case "darwin":
		if _, err := exec.LookPath("open"); err != nil {
			return errors.New("Native open isn't available on this system.")
		}
		if mode == "reveal" {
			cmd = exec.Command("open", "-R", full)
		} else {
			cmd = exec.Command("open", full)
		}
	case "windows":
		if mode == "reveal" {
			cmd = exec.Command("explorer.exe", "/select,"+full)
		} else if info.IsDir() {
			cmd = exec.Command("explorer.exe", full)
		} else {
			cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", full)
		}
	default:
		return errors.New("Native open isn't available on this system.")
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open with system application: %w", err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// Storage returns disk capacity plus library usage grouped by category/format.
func (s *Service) Storage() (*StorageOverview, error) {
	settings, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	roots, err := s.Roots()
	if err != nil {
		return nil, err
	}
	breakdown, err := s.store.StorageBreakdown()
	if err != nil {
		return nil, err
	}
	downloadDir := filepath.Clean(config.ExpandPath(settings.Downloads.Directory))
	free, total, _ := DiskUsage(downloadDir)
	return &StorageOverview{DownloadDir: downloadDir, FreeBytes: free, TotalBytes: total, Roots: roots, Library: breakdown}, nil
}
