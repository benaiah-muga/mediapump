package engine

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/benaiah/mediapump/internal/model"
)

const (
	progressPrefix = "__MP_PROGRESS__"
	finalFileToken = "__MEDIAPUMP_FILE__"
)

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// ProviderError contains raw, bounded tool output for classification.
type ProviderError struct {
	Tool   string
	Output string
	Err    error
}

func (e *ProviderError) Error() string {
	if e.Output != "" {
		return e.Output
	}
	if e.Err != nil {
		return e.Err.Error()
	}
	return e.Tool + " failed"
}

func (e *ProviderError) Unwrap() error { return e.Err }

func cleanOutput(s string) string {
	lines := strings.Split(s, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		l = strings.TrimSpace(stripANSI(l))
		if l == "" || strings.HasPrefix(l, "Deprecated Feature:") || strings.HasPrefix(l, "WARNING: Ignoring invalid distribution") {
			continue
		}
		out = append(out, l)
	}
	joined := strings.Join(out, "\n")
	if len(joined) > 6000 {
		joined = joined[len(joined)-6000:]
	}
	return strings.TrimSpace(joined)
}

func stripANSI(s string) string { return ansiRE.ReplaceAllString(s, "") }

func (y *YtDlp) Analyze(ctx context.Context, rawURL string, opts AnalyzeOptions) (*model.MediaInfo, error) {
	paths := ResolvePaths(opts.Paths)
	if paths.YtDlp == "" {
		return nil, fmt.Errorf("yt-dlp was not found on PATH; install yt-dlp or set its path in Settings → Engine")
	}
	args := []string{"--ignore-config", "--no-warnings", "--no-color", "--skip-download"}
	if opts.Flat {
		args = append(args, "--flat-playlist")
		limit := opts.PlaylistLimit
		if limit <= 0 {
			limit = 500
		}
		if limit > 5000 {
			limit = 5000
		}
		args = append(args, "--playlist-end", strconv.Itoa(limit))
	} else {
		args = append(args, "--no-playlist")
	}
	args = append(args, opts.Cookies...)
	args = append(args, "-J", rawURL)

	cmd := commandContext(ctx, paths.YtDlp, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		output := cleanOutput(stderr.String() + "\n" + stdout.String())
		if output == "" {
			output = err.Error()
		}
		return nil, &ProviderError{Tool: "yt-dlp", Output: "ERROR: " + output, Err: err}
	}
	info, err := parseInfo(stdout.Bytes(), rawURL, opts.Flat)
	if err != nil {
		return nil, &ProviderError{Tool: "yt-dlp", Output: cleanOutput(stderr.String() + "\n" + stdout.String()), Err: err}
	}
	return info, nil
}

type rawThumbnail struct {
	URL    string  `json:"url"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type rawFormat struct {
	FormatID       string  `json:"format_id"`
	FormatNote     string  `json:"format_note"`
	Ext            string  `json:"ext"`
	Container      string  `json:"container"`
	VCodec         string  `json:"vcodec"`
	ACodec         string  `json:"acodec"`
	Width          float64 `json:"width"`
	Height         float64 `json:"height"`
	FPS            float64 `json:"fps"`
	VBR            float64 `json:"vbr"`
	ABR            float64 `json:"abr"`
	TBR            float64 `json:"tbr"`
	Filesize       float64 `json:"filesize"`
	FilesizeApprox float64 `json:"filesize_approx"`
	Protocol       string  `json:"protocol"`
	Language       string  `json:"language"`
	DynamicRange   string  `json:"dynamic_range"`
	VideoExt       string  `json:"video_ext"`
	AudioExt       string  `json:"audio_ext"`
	Resolution     string  `json:"resolution"`
}

type rawEntry struct {
	ID          string         `json:"id"`
	URL         string         `json:"url"`
	WebpageURL  string         `json:"webpage_url"`
	Title       string         `json:"title"`
	Uploader    string         `json:"uploader"`
	Channel     string         `json:"channel"`
	Thumbnail   string         `json:"thumbnail"`
	Thumbnails  []rawThumbnail `json:"thumbnails"`
	Duration    float64        `json:"duration"`
	UploadDate  string         `json:"upload_date"`
	Timestamp   float64        `json:"timestamp"`
	ViewCount   float64        `json:"view_count"`
	IsLive      bool           `json:"is_live"`
	LiveStatus  string         `json:"live_status"`
	IEExtractor string         `json:"ie_key"`
}

type rawInfo struct {
	ID            string                       `json:"id"`
	Type          string                       `json:"_type"`
	Title         string                       `json:"title"`
	Description   string                       `json:"description"`
	Uploader      string                       `json:"uploader"`
	Channel       string                       `json:"channel"`
	ChannelID     string                       `json:"channel_id"`
	ChannelURL    string                       `json:"channel_url"`
	Thumbnail     string                       `json:"thumbnail"`
	Thumbnails    []rawThumbnail               `json:"thumbnails"`
	WebpageURL    string                       `json:"webpage_url"`
	OriginalURL   string                       `json:"original_url"`
	Extractor     string                       `json:"extractor"`
	ExtractorKey  string                       `json:"extractor_key"`
	Duration      float64                      `json:"duration"`
	UploadDate    string                       `json:"upload_date"`
	Timestamp     float64                      `json:"timestamp"`
	ViewCount     float64                      `json:"view_count"`
	IsLive        bool                         `json:"is_live"`
	LiveStatus    string                       `json:"live_status"`
	Formats       []rawFormat                  `json:"formats"`
	Subtitles     map[string][]json.RawMessage `json:"subtitles"`
	AutoCaptions  map[string][]json.RawMessage `json:"automatic_captions"`
	Entries       []rawEntry                   `json:"entries"`
	PlaylistCount float64                      `json:"playlist_count"`
	EntryCount    float64                      `json:"entry_count"`
	FollowerCount float64                      `json:"channel_follower_count"`
}

func parseInfo(data []byte, rawURL string, flat bool) (*model.MediaInfo, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, errors.New("yt-dlp returned no metadata")
	}
	// In rare cases a plugin prints extra lines before the JSON document.
	if trimmed[0] != '{' {
		if i := bytes.IndexByte(trimmed, '{'); i >= 0 {
			trimmed = trimmed[i:]
		}
	}
	var raw rawInfo
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return nil, fmt.Errorf("interpret yt-dlp metadata: %w", err)
	}
	pageURL := raw.WebpageURL
	if pageURL == "" {
		pageURL = raw.OriginalURL
	}
	if pageURL == "" {
		pageURL = rawURL
	}
	info := &model.MediaInfo{
		ID:            raw.ID,
		URL:           rawURL,
		WebpageURL:    pageURL,
		Title:         strings.TrimSpace(raw.Title),
		Description:   truncateRunes(strings.TrimSpace(raw.Description), 20000),
		Uploader:      firstNonEmpty(raw.Uploader, raw.Channel, "Unknown creator"),
		ChannelID:     raw.ChannelID,
		ChannelURL:    raw.ChannelURL,
		Duration:      raw.Duration,
		UploadDate:    normalizeDate(raw.UploadDate, raw.Timestamp),
		ViewCount:     int64(raw.ViewCount),
		IsLive:        raw.IsLive || raw.LiveStatus == "is_live" || raw.LiveStatus == "is_upcoming",
		Extractor:     firstNonEmpty(raw.ExtractorKey, raw.Extractor),
		Type:          "video",
		PlaylistCount: int(raw.PlaylistCount),
	}
	if info.Title == "" {
		info.Title = firstNonEmpty(raw.ID, "Untitled")
	}
	info.Thumbnail = bestThumbnail(raw.Thumbnail, raw.Thumbnails)
	if info.Thumbnail == "" && raw.Type == "video" && len(raw.ID) == 11 {
		info.Thumbnail = youtubeThumb(raw.ID)
	}
	if info.Thumbnail == "" && len(raw.Entries) > 0 {
		for _, e := range raw.Entries {
			if t := entryThumbnail(e); t != "" {
				info.Thumbnail = t
				break
			}
		}
	}

	var formats []model.Format
	for _, rf := range raw.Formats {
		f, ok := convertFormat(rf)
		if ok {
			formats = append(formats, f)
		}
	}
	info.Formats = sortFormats(formats)
	info.Subtitles = subtitleLanguages(raw.Subtitles)
	info.AutoCaptions = subtitleLanguages(raw.AutoCaptions)

	for i, e := range raw.Entries {
		id := e.ID
		if id == "" {
			if u, ok := parseVideoID(e.WebpageURL); ok {
				id = u
			} else if u, ok := parseVideoID(e.URL); ok {
				id = u
			}
		}
		entryURL := e.WebpageURL
		if entryURL == "" {
			entryURL = e.URL
		}
		if len(id) == 11 && (entryURL == "" || id == entryURL || strings.HasPrefix(entryURL, "http") == false) {
			entryURL = "https://www.youtube.com/watch?v=" + id
		}
		if entryURL == "" && id == "" {
			continue
		}
		pe := model.PlaylistEntry{
			ID:         id,
			URL:        entryURL,
			Title:      firstNonEmpty(strings.TrimSpace(e.Title), id, "Untitled"),
			Uploader:   firstNonEmpty(e.Uploader, e.Channel, info.Uploader),
			Thumbnail:  entryThumbnail(e),
			Duration:   e.Duration,
			UploadDate: normalizeDate(e.UploadDate, e.Timestamp),
			ViewCount:  int64(e.ViewCount),
			Position:   i + 1,
			IsLive:     e.IsLive || e.LiveStatus == "is_live",
		}
		if pe.Thumbnail == "" && len(id) == 11 {
			pe.Thumbnail = youtubeThumb(id)
		}
		info.Entries = append(info.Entries, pe)
	}
	if len(info.Entries) > 0 {
		info.Type = "playlist"
		info.PlaylistCount = maxInt(info.PlaylistCount, int(maxFloat(raw.PlaylistCount, raw.EntryCount)), len(info.Entries))
	}
	if info.Duration > 0 && info.Type == "video" {
		// Keep the video duration from the top-level extraction.
	}
	if raw.Type == "playlist" && len(info.Entries) == 0 {
		info.Type = "playlist"
		info.PlaylistCount = maxInt(info.PlaylistCount, int(raw.PlaylistCount))
	}
	_ = flat
	return info, nil
}

func convertFormat(rf rawFormat) (model.Format, bool) {
	note := strings.ToLower(rf.FormatNote)
	if strings.Contains(note, "storyboard") || strings.EqualFold(rf.Ext, "mhtml") || strings.Contains(strings.ToLower(rf.Protocol), "mhtml") {
		return model.Format{}, false
	}
	vcodec := cleanCodec(rf.VCodec)
	acodec := cleanCodec(rf.ACodec)
	videoExt := cleanCodec(rf.VideoExt)
	audioExt := cleanCodec(rf.AudioExt)
	hasVideo := vcodec != "" && vcodec != "none"
	hasAudio := acodec != "" && acodec != "none"
	if vcodec == "" && videoExt != "" && videoExt != "none" {
		hasVideo = true
	}
	if acodec == "" && audioExt != "" && audioExt != "none" {
		hasAudio = true
	}
	if hasVideo && !hasAudio && acodec == "" && audioExt == "none" && strings.HasPrefix(strings.ToLower(rf.Protocol), "http") {
		// Direct media links often arrive without codec metadata; keep them usable.
		hasAudio = true
	}
	if !hasVideo && !hasAudio {
		return model.Format{}, false
	}
	container := firstNonEmpty(rf.Container, rf.Ext)
	return model.Format{
		ID:             rf.FormatID,
		Ext:            rf.Ext,
		Container:      container,
		VideoCodec:     vcodec,
		AudioCodec:     acodec,
		Width:          int(rf.Width),
		Height:         int(rf.Height),
		FPS:            rf.FPS,
		VideoBitrate:   rf.VBR,
		AudioBitrate:   rf.ABR,
		TotalBitrate:   rf.TBR,
		Filesize:       int64(rf.Filesize),
		FilesizeApprox: int64(rf.FilesizeApprox),
		Protocol:       rf.Protocol,
		Note:           rf.FormatNote,
		DynamicRange:   rf.DynamicRange,
		Language:       rf.Language,
		HasVideo:       hasVideo,
		HasAudio:       hasAudio,
	}, true
}

func cleanCodec(s string) string {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, "null") {
		return ""
	}
	return s
}

func sortFormats(in []model.Format) []model.Format {
	videos := make([]model.Format, 0, len(in))
	audios := make([]model.Format, 0, len(in))
	for _, f := range in {
		if f.HasVideo {
			videos = append(videos, f)
		} else {
			audios = append(audios, f)
		}
	}
	sort.SliceStable(videos, func(i, j int) bool {
		a, b := videos[i], videos[j]
		if a.Height != b.Height {
			return a.Height > b.Height
		}
		if a.FPS != b.FPS {
			return a.FPS > b.FPS
		}
		if a.TotalBitrate != b.TotalBitrate {
			return a.TotalBitrate > b.TotalBitrate
		}
		return a.ID < b.ID
	})
	sort.SliceStable(audios, func(i, j int) bool {
		a, b := audios[i], audios[j]
		if a.AudioBitrate != b.AudioBitrate {
			return a.AudioBitrate > b.AudioBitrate
		}
		if a.TotalBitrate != b.TotalBitrate {
			return a.TotalBitrate > b.TotalBitrate
		}
		return a.ID < b.ID
	})
	return append(videos, audios...)
}

func subtitleLanguages(m map[string][]json.RawMessage) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		l := strings.TrimSpace(k)
		if l == "" || l == "live_chat" {
			continue
		}
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func bestThumbnail(top string, thumbs []rawThumbnail) string {
	if top != "" {
		return top
	}
	var bestUnder string
	var bestUnderW float64
	var smallest string
	var smallestW float64 = 1 << 30
	for _, t := range thumbs {
		if t.URL == "" {
			continue
		}
		if t.Width > 0 && t.Width <= 1280 && t.Width >= bestUnderW {
			bestUnder, bestUnderW = t.URL, t.Width
		}
		if t.Width > 0 && t.Width < smallestW {
			smallest, smallestW = t.URL, t.Width
		}
	}
	if bestUnder != "" {
		return bestUnder
	}
	if smallest != "" {
		return smallest
	}
	if len(thumbs) > 0 {
		return thumbs[len(thumbs)-1].URL
	}
	return ""
}

func entryThumbnail(e rawEntry) string {
	if e.Thumbnail != "" {
		return e.Thumbnail
	}
	if t := bestThumbnail("", e.Thumbnails); t != "" {
		return t
	}
	return ""
}

func youtubeThumb(id string) string {
	if len(id) != 11 {
		return ""
	}
	return "https://i.ytimg.com/vi/" + id + "/hqdefault.jpg"
}

func normalizeDate(uploadDate string, timestamp float64) string {
	uploadDate = strings.TrimSpace(uploadDate)
	if len(uploadDate) == 8 {
		if _, err := strconv.Atoi(uploadDate); err == nil {
			return uploadDate[:4] + "-" + uploadDate[4:6] + "-" + uploadDate[6:]
		}
	}
	if uploadDate != "" && uploadDate != "NA" {
		return uploadDate
	}
	if timestamp > 0 {
		return time.Unix(int64(timestamp), 0).UTC().Format("2006-01-02")
	}
	return ""
}

func parseVideoID(u string) (string, bool) {
	if len(u) == 11 && !strings.Contains(u, "/") && !strings.Contains(u, ".") {
		return u, true
	}
	if i := strings.Index(u, "v="); i >= 0 {
		rest := u[i+2:]
		if j := strings.IndexAny(rest, "&#"); j >= 0 {
			rest = rest[:j]
		}
		if len(rest) == 11 {
			return rest, true
		}
	}
	return "", false
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func truncateRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

func maxInt(values ...int) int {
	m := 0
	for _, v := range values {
		if v > m {
			m = v
		}
	}
	return m
}

func maxFloat(values ...float64) float64 {
	m := 0.0
	for _, v := range values {
		if v > m {
			m = v
		}
	}
	return m
}

func (y *YtDlp) Download(ctx context.Context, spec DownloadSpec, onProgress func(Progress)) (DownloadResult, error) {
	paths := ResolvePaths(spec.Paths)
	if paths.YtDlp == "" {
		return DownloadResult{}, fmt.Errorf("yt-dlp was not found on PATH; install yt-dlp or set its path in Settings → Engine")
	}
	if err := os.MkdirAll(spec.OutputDir, 0o755); err != nil {
		return DownloadResult{}, fmt.Errorf("create download folder: %w", err)
	}
	// Keep the capture file inside the output directory so confined tool
	// installations (for example snap builds of yt-dlp) can write to it.
	finalFile, err := os.CreateTemp(spec.OutputDir, ".mediapump-final-*.txt")
	if err != nil {
		return DownloadResult{}, err
	}
	finalFilePath := finalFile.Name()
	finalFile.Close()
	defer os.Remove(finalFilePath)

	args := []string{
		"--ignore-config", "--newline", "--no-color", "--no-warnings", "--no-playlist",
		"--no-simulate", "--progress", "--continue",
		"--trim-filenames", "180",
		"--retries", "5", "--fragment-retries", "5", "--extractor-retries", "2",
		"--socket-timeout", "20",
		"--progress-template", "download:" + progressPrefix + " %(progress._percent_str)s|%(progress.downloaded_bytes)s|%(progress.total_bytes)s|%(progress.total_bytes_estimate)s|%(progress.speed)s|%(progress.eta)s",
		"--print-to-file", "after_move:%(filepath)s", finalFilePath,
		"-P", spec.OutputDir,
		"-o", spec.OutputTemplate,
	}
	args = append(args, spec.SelectorArgs...)
	args = append(args, spec.Cookies...)
	if spec.LimitRateKbps > 0 {
		args = append(args, "--limit-rate", fmt.Sprintf("%dK", spec.LimitRateKbps))
	}
	if ffmpeg := paths.FFmpeg; ffmpeg != "" {
		args = append(args, "--ffmpeg-location", ffmpeg)
	}
	args = append(args, spec.URL)

	cmd := exec.Command(paths.YtDlp, args...)
	cmd.Env = sanitizedEnv()
	configureProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return DownloadResult{}, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return DownloadResult{}, &ProviderError{Tool: "yt-dlp", Output: "ERROR: " + err.Error(), Err: err}
	}
	killDone := make(chan struct{})
	var stop func() bool
	if ctx != nil {
		stop = context.AfterFunc(ctx, func() {
			_ = terminateProcess(cmd, false)
			select {
			case <-killDone:
			case <-time.After(4 * time.Second):
				_ = terminateProcess(cmd, true)
			}
		})
	}

	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 2*1024*1024)
	var outputTail strings.Builder
	stage := "downloading"
	lastStage := "downloading"
	lastProgress := Progress{Stage: "downloading"}
	appendTail := func(line string) {
		if outputTail.Len() > 20000 {
			outputTail.Reset()
		}
		outputTail.WriteString(line)
		outputTail.WriteByte('\n')
	}
	scanDone := make(chan struct{})
	go func() {
		defer close(scanDone)
		for scanner.Scan() {
			line := strings.TrimRight(stripANSI(scanner.Text()), "\r")
			if strings.HasPrefix(strings.TrimSpace(line), "[") {
				if bracket := strings.Index(line, "]"); bracket > 1 {
					tag := line[1:bracket]
					switch tag {
					case "Merger", "ExtractAudio", "VideoRemuxer", "VideoConvertor", "Metadata", "EmbedThumbnail",
						"EmbedSubtitle", "SubtitlesConvertor", "ThumbnailsConvertor", "FixupM3u8", "MoveFiles", "SplitChapters", "ModifyChapters":
						if stage != "processing" {
							stage = "processing"
							if onProgress != nil {
								p := lastProgress
								p.Stage = "processing"
								onProgress(p)
							}
						}
					case "download":
						if stage != "processing" {
							stage = "downloading"
						}
					}
				}
				appendTail(line)
				continue
			}
			if i := strings.Index(line, progressPrefix); i >= 0 {
				if p, ok := parseProgressLine(line[i+len(progressPrefix):]); ok {
					p.Stage = stage
					lastStage = stage
					lastProgress = p
					if onProgress != nil {
						onProgress(p)
					}
				}
				continue
			}
			if strings.TrimSpace(line) != "" {
				appendTail(line)
			}
		}
	}()

	waitErr := cmd.Wait()
	<-scanDone
	if stop != nil {
		stop()
	}
	close(killDone)
	if ctx != nil && ctx.Err() != nil {
		return DownloadResult{}, ctx.Err()
	}
	combined := cleanOutput(outputTail.String() + "\n" + stderr.String())
	if waitErr != nil {
		if combined == "" {
			combined = waitErr.Error()
		}
		return DownloadResult{}, &ProviderError{Tool: "yt-dlp", Output: "ERROR: " + combined, Err: waitErr}
	}
	finalBytes, _ := os.ReadFile(finalFilePath)
	finalPath := strings.TrimSpace(string(finalBytes))
	if finalPath == "" {
		// Fallback for engines/extractors that skip after_move in rare cases.
		finalPath = findNewMediaFile(spec.OutputDir)
	}
	if finalPath == "" {
		return DownloadResult{}, &ProviderError{Tool: "yt-dlp", Output: "ERROR: yt-dlp finished but didn't report an output file.\n" + combined}
	}
	if !filepath.IsAbs(finalPath) {
		finalPath, _ = filepath.Abs(finalPath)
	}
	if info, err := os.Stat(finalPath); err != nil || info.IsDir() {
		return DownloadResult{}, &ProviderError{Tool: "yt-dlp", Output: fmt.Sprintf("ERROR: output file %s wasn't found after download.\n%s", finalPath, combined)}
	}
	result := DownloadResult{FilePath: filepath.Clean(finalPath), ProviderOutput: combined}
	scanSidecars(&result)
	if onProgress != nil {
		onProgress(Progress{Percent: 100, Stage: lastStage})
	}
	return result, nil
}

func scanSidecars(result *DownloadResult) {
	dir := filepath.Dir(result.FilePath)
	base := filepath.Base(result.FilePath)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var thumbnails []string
	for _, de := range entries {
		if de.IsDir() {
			continue
		}
		name := de.Name()
		if name == base || !strings.HasPrefix(name, stem+".") {
			continue
		}
		suffix := strings.TrimPrefix(name, stem+".")
		lower := strings.ToLower(suffix)
		full := filepath.Join(dir, name)
		switch {
		case lower == "info.json" || strings.HasSuffix(lower, ".info.json"):
			result.InfoJSONPath = full
		case lower == "description" || strings.HasSuffix(lower, ".description"):
			result.DescriptionPath = full
		case lower == "jpg" || lower == "jpeg" || lower == "png" || lower == "webp":
			thumbnails = append(thumbnails, full)
		case strings.HasSuffix(lower, ".vtt") || strings.HasSuffix(lower, ".srt"):
			result.SubtitlePaths = append(result.SubtitlePaths, full)
		}
	}
	if len(thumbnails) > 0 {
		sort.SliceStable(thumbnails, func(i, j int) bool {
			return extRank(thumbnails[i]) < extRank(thumbnails[j])
		})
		result.ThumbnailPath = thumbnails[0]
	}
	sort.Strings(result.SubtitlePaths)
}

func extRank(path string) int {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return 0
	case ".png":
		return 1
	case ".webp":
		return 2
	default:
		return 3
	}
}

func parseProgressLine(s string) (Progress, bool) {
	fields := strings.Split(s, "|")
	if len(fields) < 6 {
		return Progress{}, false
	}
	pct := parseFloat(strings.TrimSuffix(strings.TrimSpace(fields[0]), "%"))
	downloaded := parseInt(fields[1])
	total := parseInt(fields[2])
	estimate := parseInt(fields[3])
	speed := parseFloat(fields[4])
	eta := parseInt(fields[5])
	if total == 0 {
		total = estimate
	}
	if pct == 0 && downloaded > 0 && total > 0 {
		pct = float64(downloaded) / float64(total) * 100
	}
	if total == 0 && pct > 0 && downloaded > 0 {
		total = int64(float64(downloaded) / (pct / 100))
	}
	if pct > 100 {
		pct = 100
	}
	if pct < 0 {
		pct = 0
	}
	return Progress{Percent: pct, DownloadedBytes: downloaded, TotalBytes: total, Speed: speed, ETA: int(eta), Stage: "downloading"}, true
}

func parseNumber(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	switch strings.ToLower(s) {
	case "", "na", "n/a", "none", "unknown", "null":
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseFloat(s string) float64 {
	v, _ := parseNumber(s)
	return v
}

func parseInt(s string) int64 {
	v, ok := parseNumber(s)
	if !ok {
		return 0
	}
	return int64(v)
}

func findNewMediaFile(dir string) string {
	var newest string
	var newestTime time.Time
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		switch ext {
		case ".mp4", ".mkv", ".webm", ".mov", ".mp3", ".m4a", ".opus", ".flac", ".wav":
		default:
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(newestTime) {
			newest, newestTime = path, info.ModTime()
		}
		return nil
	})
	if newest != "" && time.Since(newestTime) < 24*time.Hour {
		return newest
	}
	return ""
}
