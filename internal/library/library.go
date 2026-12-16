// Package library turns completed downloads and filesystem changes into media
// library records, and owns thumbnails and sidecar subtitle discovery.
package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/media"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var mediaExtensions = map[string]bool{
	".mp4": true, ".mkv": true, ".webm": true, ".mov": true, ".m4v": true, ".avi": true, ".ts": true, ".3gp": true,
	".mp3": true, ".m4a": true, ".opus": true, ".flac": true, ".wav": true, ".ogg": true, ".aac": true, ".wma": true,
	".jpg": true, ".jpeg": true, ".png": true, ".webp": true, ".avif": true, ".gif": true, ".bmp": true,
	".tiff": true, ".tif": true, ".heic": true, ".heif": true, ".ico": true, ".svg": true,
}

type Service struct {
	store  *store.Store
	paths  config.Paths
	log    *slog.Logger
	thumbs string
}

func New(st *store.Store, paths config.Paths, log *slog.Logger) *Service {
	return &Service{store: st, paths: paths, log: log, thumbs: paths.ThumbnailDir}
}

type ingestMeta struct {
	JobID            string
	SourceFileID     string
	ProjectID        string
	Path             string
	Root             string
	Title            string
	Description      string
	Channel          string
	ChannelID        string
	Platform         string
	PlaylistID       string
	PlaylistTitle    string
	SourceURL        string
	VideoID          string
	UploadDate       string
	Category         string
	Tags             []string
	DownloadedAt     string
	ThumbnailSrc     string
	SubtitlePaths    []string
	Job              *model.Job
	FallbackDuration float64
}

// IngestDownload adds a completed job's output to the library.
func (s *Service) IngestDownload(ctx context.Context, job model.Job, res engine.DownloadResult) (*model.LibraryFile, error) {
	st, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	root := config.ExpandPath(st.Downloads.Directory)
	if custom := strings.TrimSpace(job.Request.OutputRoot); custom != "" {
		root = config.ExpandPath(custom)
	}
	if existing, err := s.store.FindLibraryFileByPath(res.FilePath); err == nil {
		return existing, nil
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	meta := ingestMeta{
		JobID: job.ID, Path: res.FilePath, Root: root,
		Title: job.Title, Description: "", Channel: job.Uploader,
		Platform: organizer.Platform(job.URL), PlaylistID: job.PlaylistID, PlaylistTitle: job.PlaylistTitle,
		SourceURL: job.URL, VideoID: job.VideoID, UploadDate: job.Request.UploadDate, Category: job.Request.Category,
		Tags: []string{}, ThumbnailSrc: res.ThumbnailPath, SubtitlePaths: res.SubtitlePaths, Job: &job,
		FallbackDuration: job.Duration,
	}
	if job.ProfileID != "" {
		// profile names are not stored in the file record; keep the ID in tags only when useful.
	}
	return s.ingest(ctx, meta, st)
}

// IngestConverted adds a converter output to the library, inheriting metadata.
func (s *Service) IngestConverted(ctx context.Context, src model.LibraryFile, outputPath, root string) (*model.LibraryFile, error) {
	st, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	if existing, err := s.store.FindLibraryFileByPath(outputPath); err == nil {
		return existing, nil
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	title := src.Title
	if title == "" {
		title = strings.TrimSuffix(filepath.Base(outputPath), filepath.Ext(outputPath))
	}
	title += " (converted)"
	meta := ingestMeta{
		SourceFileID: src.ID, Path: outputPath, Root: root, Title: title, Description: src.Description, Channel: src.Channel,
		ChannelID: src.ChannelID, Platform: src.Platform, PlaylistID: src.PlaylistID, PlaylistTitle: src.PlaylistTitle,
		SourceURL: src.SourceURL, VideoID: src.VideoID, UploadDate: src.UploadDate,
		Category: src.Category, Tags: appendUnique(src.Tags, "converted"), ThumbnailSrc: s.thumbnailSourceFor(src),
		FallbackDuration: src.Duration,
	}
	return s.ingest(ctx, meta, st)
}

// IngestDerived adds a converted, edited, or project-rendered output and links it
// back to its source library file and editor project.
func (s *Service) IngestDerived(ctx context.Context, outputPath, root, title, sourceFileID, projectID string, tags []string) (*model.LibraryFile, error) {
	if existing, err := s.store.FindLibraryFileByPath(outputPath); err == nil {
		return existing, nil
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	st, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	meta := ingestMeta{
		Path: outputPath, Root: root, Title: title, SourceFileID: sourceFileID, ProjectID: projectID,
		Tags: tags, Platform: platformForPath(outputPath), DownloadedAt: fileModTime(outputPath),
	}
	if sourceFileID != "" {
		if src, err := s.store.GetLibraryFile(sourceFileID); err == nil {
			if meta.Title == "" {
				meta.Title = src.Title
			}
			meta.Description = src.Description
			meta.Channel = src.Channel
			meta.ChannelID = src.ChannelID
			meta.Platform = firstNonEmpty(src.Platform, meta.Platform)
			meta.PlaylistID = src.PlaylistID
			meta.PlaylistTitle = src.PlaylistTitle
			meta.Category = src.Category
			meta.ThumbnailSrc = s.thumbnailSourceFor(*src)
			meta.FallbackDuration = src.Duration
			meta.SourceURL = src.SourceURL
			meta.VideoID = src.VideoID
			meta.UploadDate = src.UploadDate
			for _, tag := range src.Tags {
				meta.Tags = appendUnique(meta.Tags, tag)
			}
		}
	}
	return s.ingest(ctx, meta, st)
}

func (s *Service) thumbnailSourceFor(src model.LibraryFile) string {
	if p, _, err := s.ThumbnailPath(src.ID); err == nil {
		return p
	}
	return ""
}

// IsMediaPath reports whether a path has a supported media extension.
func IsMediaPath(path string) bool {
	return mediaExtensions[strings.ToLower(filepath.Ext(path))]
}

// IngestExisting adds a media file discovered on disk to the library.
func (s *Service) IngestExisting(ctx context.Context, path, root string) (*model.LibraryFile, error) {
	if !IsMediaPath(path) {
		return nil, fmt.Errorf("unsupported media type: %s", filepath.Ext(path))
	}
	if existing, err := s.store.FindLibraryFileByPath(path); err == nil {
		return existing, nil
	} else if !store.IsNotFound(err) {
		return nil, err
	}
	st, err := s.store.GetSettings()
	if err != nil {
		return nil, err
	}
	if media.IsImagePath(path) {
		if _, probeErr := media.ProbeImage(ctx, st.Engine.FFprobePath, path); probeErr != nil {
			return nil, fmt.Errorf("the file could not be read as an image: %w", probeErr)
		}
	} else if _, probeErr := media.Probe(ctx, st.Engine.FFprobePath, path); probeErr != nil {
		return nil, fmt.Errorf("the file could not be read as media: %w", probeErr)
	}
	base := filepath.Base(path)
	title := strings.TrimSuffix(base, filepath.Ext(base))
	meta := ingestMeta{
		Path: path, Root: root, Title: title, Platform: platformForPath(path), Tags: []string{},
		DownloadedAt: fileModTime(path),
	}
	return s.ingest(ctx, meta, st)
}

func (s *Service) ingest(ctx context.Context, meta ingestMeta, settings config.Settings) (*model.LibraryFile, error) {
	info, err := os.Stat(meta.Path)
	if err != nil {
		return nil, fmt.Errorf("media file: %w", err)
	}
	if info.IsDir() {
		return nil, errors.New("media path is a directory")
	}
	isImage := media.IsImagePath(meta.Path)
	var probe media.ProbeResult
	var probeErr error
	if isImage {
		probe, probeErr = media.ProbeImage(ctx, settings.Engine.FFprobePath, meta.Path)
	} else {
		probe, probeErr = media.Probe(ctx, settings.Engine.FFprobePath, meta.Path)
	}
	if probeErr != nil {
		s.log.Warn("probe media", "file", meta.Path, "err", probeErr)
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(meta.Path)), ".")
	kind := libraryKind(meta.Path, isImage, probe)
	lib := model.LibraryFile{
		ID: uuid.NewString(), JobID: meta.JobID, Kind: kind, SourceFileID: meta.SourceFileID, ProjectID: meta.ProjectID,
		Path: meta.Path, Root: meta.Root,
		Title: meta.Title, Description: meta.Description, Channel: meta.Channel, ChannelID: meta.ChannelID,
		Platform: firstNonEmpty(meta.Platform, "YouTube"), Duration: probe.Duration,
		Width: probe.Width, Height: probe.Height, FPS: probe.FPS, VideoCodec: probe.VideoCodec,
		AudioCodec: probe.AudioCodec, Container: ext, FormatLabel: probe.FormatLabel, Size: info.Size(),
		Category: meta.Category, Tags: dedupeStrings(meta.Tags), PlaylistID: meta.PlaylistID,
		PlaylistTitle: meta.PlaylistTitle, SourceURL: meta.SourceURL, VideoID: meta.VideoID,
		UploadDate: meta.UploadDate, DownloadedAt: meta.DownloadedAt, SubtitleFiles: []model.SubtitleFile{},
	}
	if lib.Title == "" {
		lib.Title = strings.TrimSuffix(filepath.Base(meta.Path), filepath.Ext(meta.Path))
	}
	if lib.FormatLabel == "" {
		lib.FormatLabel = strings.ToUpper(ext)
	}
	if probeErr != nil {
		// Fall back to job metadata when ffprobe is unavailable.
		if meta.Job != nil {
			lib.Duration = meta.Job.Duration
			lib.FormatLabel = firstNonEmpty(meta.Job.Request.FormatLabel, strings.ToUpper(ext))
		} else {
			lib.Duration = meta.FallbackDuration
		}
	}
	if lib.Platform == "" {
		lib.Platform = "YouTube"
	}
	if lib.DownloadedAt == "" {
		lib.DownloadedAt = time.Now().UTC().Format(time.RFC3339)
	}
	if lib.Tags == nil {
		lib.Tags = []string{}
	}
	if fp, err := media.Fingerprint(meta.Path); err == nil {
		lib.Fingerprint = fp
	}
	subs := ScanSubtitles(meta.Path)
	if len(meta.SubtitlePaths) > 0 {
		subs = subtitlesFromPaths(meta.Path, meta.SubtitlePaths)
	}
	lib.SubtitleFiles = subs

	// Persist first so a generated thumbnail can be keyed by the stable ID.
	created, err := s.store.CreateLibraryFile(lib)
	if err != nil {
		return nil, err
	}
	thumbPath := ""
	if meta.ThumbnailSrc != "" {
		if info, err := os.Stat(meta.ThumbnailSrc); err == nil && !info.IsDir() {
			dest := filepath.Join(s.thumbs, created.ID+normalizeThumbExt(meta.ThumbnailSrc))
			if err := copyFile(meta.ThumbnailSrc, dest); err == nil {
				thumbPath = dest
			} else {
				s.log.Warn("copy thumbnail", "err", err)
			}
		}
	}
	if thumbPath == "" {
		dest := filepath.Join(s.thumbs, created.ID+".jpg")
		if isImage {
			if err := media.GenerateImageThumbnail(ctx, settings.Engine.FFmpegPath, meta.Path, dest); err == nil {
				thumbPath = dest
			} else {
				s.log.Debug("generate image thumbnail", "file", meta.Path, "err", err)
			}
		} else if probe.HasVideo {
			if err := media.GenerateVideoThumbnail(ctx, settings.Engine.FFmpegPath, meta.Path, dest, lib.Duration); err == nil {
				thumbPath = dest
			} else {
				s.log.Debug("generate thumbnail", "file", meta.Path, "err", err)
			}
		}
	}
	_ = thumbPath
	return created, nil
}

func normalizeThumbExt(p string) string {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png":
		return ".png"
	case ".webp":
		return ".webp"
	case ".jpeg", ".jpg":
		return ".jpg"
	default:
		return ".jpg"
	}
}

// ThumbnailPath locates a cached thumbnail for a library file.
func (s *Service) ThumbnailPath(fileID string) (string, string, error) {
	fileID = filepath.Base(fileID)
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
		p := filepath.Join(s.thumbs, fileID+ext)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Size() > 0 {
			return p, ext, nil
		}
	}
	return "", "", os.ErrNotExist
}

// DeleteThumbnail removes a cached thumbnail when a library record is deleted.
func (s *Service) DeleteThumbnail(fileID string) {
	fileID = filepath.Base(fileID)
	for _, ext := range []string{".jpg", ".jpeg", ".png", ".webp"} {
		_ = os.Remove(filepath.Join(s.thumbs, fileID+ext))
	}
}

// ScanSubtitles discovers VTT/SRT sidecar files next to a media file.
func ScanSubtitles(mediaPath string) []model.SubtitleFile {
	dir := filepath.Dir(mediaPath)
	base := filepath.Base(mediaPath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []model.SubtitleFile{}
	}
	var paths []string
	for _, de := range entries {
		if de.IsDir() || !strings.HasPrefix(de.Name(), stem+".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(de.Name()))
		if ext == ".vtt" || ext == ".srt" {
			paths = append(paths, filepath.Join(dir, de.Name()))
		}
	}
	return subtitlesFromPaths(mediaPath, paths)
}

func subtitlesFromPaths(mediaPath string, paths []string) []model.SubtitleFile {
	stem := strings.TrimSuffix(filepath.Base(mediaPath), filepath.Ext(mediaPath))
	out := []model.SubtitleFile{}
	seen := map[string]bool{}
	for _, p := range paths {
		clean := filepath.Clean(p)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		info, err := os.Stat(clean)
		if err != nil || info.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(clean))
		if ext != ".vtt" && ext != ".srt" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(clean), ext)
		lang := strings.TrimPrefix(name, stem+".")
		if lang == name || lang == "" {
			lang = ""
		}
		source := "sidecar"
		label := lang
		lower := strings.ToLower(lang)
		switch {
		case lang == "":
			label = "Subtitles"
		case strings.HasSuffix(lower, "-orig"):
			label = strings.TrimSuffix(lang, "-orig") + " (auto)"
		case strings.Contains(lower, "auto"):
			label = lang
		}
		out = append(out, model.SubtitleFile{
			Path: clean, Language: lang, Label: label, Format: strings.TrimPrefix(ext, "."), Size: info.Size(), Source: source,
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Language != out[j].Language {
			return out[i].Language < out[j].Language
		}
		return out[i].Path < out[j].Path
	})
	return out
}

// ReconcileSummary reports filesystem/media-library reconciliation results.
type ReconcileSummary struct {
	Checked  int `json:"checked"`
	Imported int `json:"imported"`
	Moved    int `json:"moved"`
	Missing  int `json:"missing"`
	Found    int `json:"found"`
}

type diskFile struct {
	Path string
	Root string
	Size int64
	Mod  time.Time
}

// Reconcile compares the database with the filesystem: missing files are flagged,
// moved files are relinked by name and size, and new media is imported.
func (s *Service) Reconcile(ctx context.Context) (ReconcileSummary, error) {
	var sum ReconcileSummary
	settings, err := s.store.GetSettings()
	if err != nil {
		return sum, err
	}
	files, err := s.store.ListAllLibraryFiles()
	if err != nil {
		return sum, err
	}
	rootsSet := map[string]bool{filepath.Clean(config.ExpandPath(settings.Downloads.Directory)): true}
	for _, f := range files {
		if f.Root != "" {
			rootsSet[filepath.Clean(f.Root)] = true
		} else if f.Path != "" {
			rootsSet[filepath.Clean(filepath.Dir(f.Path))] = true
		}
	}
	roots := make([]string, 0, len(rootsSet))
	for r := range rootsSet {
		if info, err := os.Stat(r); err == nil && info.IsDir() {
			roots = append(roots, r)
		}
	}
	sort.Strings(roots)
	scanned := []diskFile{}
	seenOnDisk := map[string]bool{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if d.IsDir() {
				if path != root && strings.HasPrefix(d.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !mediaExtensions[strings.ToLower(filepath.Ext(path))] {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") || strings.Contains(d.Name(), ".part") {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			abs, _ := filepath.Abs(path)
			abs = filepath.Clean(abs)
			if seenOnDisk[abs] {
				return nil
			}
			seenOnDisk[abs] = true
			scanned = append(scanned, diskFile{Path: abs, Root: root, Size: info.Size(), Mod: info.ModTime()})
			if len(scanned) >= 50000 {
				return filepath.SkipAll
			}
			return nil
		})
	}
	byPath := map[string]model.LibraryFile{}
	tracked := map[string]bool{}
	for _, f := range files {
		byPath[filepath.Clean(f.Path)] = f
		tracked[filepath.Clean(f.Path)] = true
	}
	for i := range files {
		f := &files[i]
		sum.Checked++
		cleanPath := filepath.Clean(f.Path)
		if df, ok := findDiskFile(scanned, cleanPath); ok {
			if f.Missing {
				_ = s.store.SetLibraryMissing(f.ID, false)
				sum.Found++
			}
			if df.Size != f.Size {
				size := df.Size
				fp, _ := media.Fingerprint(cleanPath)
				_ = s.store.UpdateLibraryFileLocation(f.ID, cleanPath, df.Root, size, fp, false)
			}
			continue
		}
		// Try to relink a moved file with the same basename and size.
		moved := false
		base := filepath.Base(cleanPath)
		for _, df := range scanned {
			if tracked[df.Path] || filepath.Base(df.Path) != base || df.Size != f.Size {
				continue
			}
			fp, _ := media.Fingerprint(df.Path)
			if err := s.store.UpdateLibraryFileLocation(f.ID, df.Path, df.Root, df.Size, fp, false); err == nil {
				tracked[cleanPath] = false
				tracked[df.Path] = true
				byPath[df.Path] = *f
				sum.Moved++
				moved = true
				break
			}
		}
		if moved {
			continue
		}
		if !f.Missing {
			_ = s.store.SetLibraryMissing(f.ID, true)
			sum.Missing++
		}
	}
	for _, df := range scanned {
		if tracked[df.Path] {
			continue
		}
		if _, err := s.IngestExisting(ctx, df.Path, df.Root); err != nil {
			s.log.Warn("import existing media", "path", df.Path, "err", err)
			continue
		}
		sum.Imported++
	}
	return sum, nil
}

func findDiskFile(files []diskFile, path string) (diskFile, bool) {
	for _, f := range files {
		if f.Path == path {
			return f, true
		}
	}
	return diskFile{}, false
}

func platformForPath(string) string { return "Local" }

func fileModTime(path string) string {
	if info, err := os.Stat(path); err == nil {
		return info.ModTime().UTC().Format(time.RFC3339)
	}
	return ""
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func appendUnique(in []string, val string) []string {
	for _, v := range in {
		if v == val {
			return in
		}
	}
	return append(append([]string{}, in...), val)
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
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
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func libraryKind(path string, isImage bool, probe media.ProbeResult) string {
	if isImage {
		return "image"
	}
	if probe.HasVideo {
		return "video"
	}
	if probe.HasAudio {
		return "audio"
	}
	switch strings.ToLower(strings.TrimPrefix(filepath.Ext(path), ".")) {
	case "mp3", "m4a", "opus", "flac", "wav", "ogg", "aac", "wma":
		return "audio"
	default:
		return "video"
	}
}
