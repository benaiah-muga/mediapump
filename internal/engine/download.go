package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"github.com/benaiah-muga/mediapump/internal/model"
)

type downloadSource struct {
	Label    string
	Format   *model.Format
	Path     string
	Expected int64
	Unknown  bool
}

func (n *Native) downloadMedia(ctx context.Context, spec DownloadSpec, result *analyzed, onProgress func(Progress)) (DownloadResult, error) {
	req := spec.Request
	info := result.Info
	if info == nil {
		return DownloadResult{}, errors.New("the engine returned no media information")
	}
	chosen, err := chooseMedia(req, info)
	if err != nil {
		return DownloadResult{}, fmt.Errorf("choose media: %w", err)
	}
	if err := os.MkdirAll(spec.OutputDir, 0o755); err != nil {
		return DownloadResult{}, fmt.Errorf("create download folder: %w", err)
	}
	finalExt, err := mediaTargetExt(req, chosen)
	if err != nil {
		return DownloadResult{}, err
	}
	if chosen.Video == nil && chosen.Audio == nil {
		return DownloadResult{}, errors.New("no downloadable stream was selected")
	}
	jobToken := tempJobToken(spec.JobID, spec.URL)
	finalName, err := renderOutputFilename(spec.OutputTemplate, req, info, finalExt)
	if err != nil {
		return DownloadResult{}, err
	}
	selectedSubtitles, missingSubtitles := chooseSubtitleTracks(req, result.Subtitles)
	if len(missingSubtitles) > 0 && (req.EmbedSubtitles || req.WriteSubtitles) {
		return DownloadResult{}, fmt.Errorf("requested subtitle languages weren't available for this media: %s", strings.Join(missingSubtitles, ", "))
	}
	writeSubs := req.WriteSubtitles && len(selectedSubtitles) > 0
	if req.EmbedSubtitles && len(selectedSubtitles) > 0 && (chosen.AudioOnly || subtitleEmbedCodec(finalExt) == "") {
		return DownloadResult{}, fmt.Errorf("subtitles can't be embedded in .%s files. Choose MP4, MKV, or WebM, or disable Embed subtitles.", finalExt)
	}
	embedSubs := req.EmbedSubtitles && !chosen.AudioOnly && len(selectedSubtitles) > 0 && subtitleEmbedCodec(finalExt) != ""
	thumbMode := ""
	if info.Thumbnail != "" && req.EmbedThumbnail {
		thumbMode = thumbnailEmbedMode(chosen.AudioOnly, finalExt)
		if thumbMode == "" {
			return DownloadResult{}, fmt.Errorf("cover art can't be embedded in .%s files. Choose MP3, M4A, FLAC, MP4, or MKV, or disable Embed thumbnail.", finalExt)
		}
	}
	embedThumb := req.EmbedThumbnail && thumbMode != ""

	finalPath, reservationPath, err := reserveOutputPath(spec.OutputDir, finalName)
	if err != nil {
		return DownloadResult{}, err
	}
	tempPaths := []string{}
	sourcePaths := []string{}
	sidecars := []string{}
	success := false
	finalizedFromSource := false
	primarySourcePath := ""
	defer func() {
		_ = os.Remove(reservationPath)
		for _, path := range tempPaths {
			if path != "" {
				_ = os.Remove(path)
			}
		}
		if success {
			for _, path := range sourcePaths {
				if path != "" {
					_ = os.Remove(path)
				}
			}
			return
		}
		for _, path := range sidecars {
			_ = os.Remove(path)
		}
		if finalizedFromSource && primarySourcePath != "" {
			if err := os.Rename(finalPath, primarySourcePath); err == nil {
				return
			}
		}
		_ = os.Remove(finalPath)
	}()

	streams := make([]downloadSource, 0, 2)
	if chosen.AudioOnly {
		if chosen.Audio == nil {
			return DownloadResult{}, errors.New("no audio source was selected")
		}
		path, expected, unknown := sourceTempPath(spec.OutputDir, jobToken, "source", chosen.Audio)
		sourcePaths = append(sourcePaths, path, path+".part")
		streams = append(streams, downloadSource{Label: "source", Format: chosen.Audio, Path: path, Expected: expected, Unknown: unknown})
	} else {
		if chosen.Video == nil {
			return DownloadResult{}, errors.New("no video source was selected")
		}
		path, expected, unknown := sourceTempPath(spec.OutputDir, jobToken, "video", chosen.Video)
		sourcePaths = append(sourcePaths, path, path+".part")
		streams = append(streams, downloadSource{Label: "video", Format: chosen.Video, Path: path, Expected: expected, Unknown: unknown})
		if chosen.Audio != nil {
			audioPath, audioExpected, audioUnknown := sourceTempPath(spec.OutputDir, jobToken, "audio", chosen.Audio)
			sourcePaths = append(sourcePaths, audioPath, audioPath+".part")
			streams = append(streams, downloadSource{Label: "audio", Format: chosen.Audio, Path: audioPath, Expected: audioExpected, Unknown: audioUnknown})
		}
	}

	needsFFmpeg := mediaPostProcessingRequired(req, chosen, finalExt, embedSubs, embedThumb)
	ffmpegPath := ""
	if needsFFmpeg {
		paths := ResolvePaths(spec.Paths)
		ffmpegPath = paths.FFmpeg
		if ffmpegPath == "" {
			return DownloadResult{}, errors.New("FFmpeg was not found. Install FFmpeg and FFprobe, then set their paths in Settings -> Engine or run mediapumpd doctor.")
		}
	}

	tracker := newProgressTracker(onProgress)
	for _, stream := range streams {
		if stream.Unknown {
			tracker.unknown++
		} else {
			tracker.total += stream.Expected
		}
	}

	for i := range streams {
		stream := &streams[i]
		if err := downloadStream(ctx, result.client, stream, tracker, spec.LimitRateKbps); err != nil {
			return DownloadResult{}, err
		}
	}
	tracker.emit(true)

	fetchedSubtitles := make([]preparedSubtitle, 0, len(selectedSubtitles))
	if len(selectedSubtitles) > 0 && (embedSubs || writeSubs) {
		referer := platformReferer(info.Platform)
		for _, track := range selectedSubtitles {
			content, ext, err := fetchSubtitle(ctx, result.client, track, referer)
			if err != nil {
				return DownloadResult{}, fmt.Errorf("fetch subtitle %s: %w", track.Language, err)
			}
			temp := filepath.Join(spec.OutputDir, "."+jobToken+"-sub-"+strconv.Itoa(len(fetchedSubtitles))+"."+ext)
			tempPaths = append(tempPaths, temp)
			if err := os.WriteFile(temp, content, 0o644); err != nil {
				return DownloadResult{}, fmt.Errorf("write subtitle: %w", err)
			}
			prepared := preparedSubtitle{
				Track: track, Path: temp, Ext: ext,
				Content:     content,
				SidecarPath: subtitleSidecarPath(finalPath, track, ext),
				Write:       writeSubs,
				Embed:       embedSubs,
			}
			fetchedSubtitles = append(fetchedSubtitles, prepared)
		}
	}

	thumbnailCleanup := ""
	thumbnailExt := ""
	var thumbnailData []byte
	if info.Thumbnail != "" && (req.WriteThumbnail || req.EmbedThumbnail) && (req.WriteThumbnail || embedThumb) {
		referer := platformReferer(info.Platform)
		data, ext, err := fetchThumbnail(ctx, result.client, info.Thumbnail, referer)
		if err != nil {
			return DownloadResult{}, fmt.Errorf("fetch thumbnail: %w", err)
		}
		if len(data) == 0 {
			return DownloadResult{}, errors.New("fetch thumbnail: the platform returned no image data")
		}
		thumbnailData = data
		thumbnailExt = ext
		if embedThumb {
			thumbnailCleanup = filepath.Join(spec.OutputDir, "."+jobToken+"-thumb."+ext)
			tempPaths = append(tempPaths, thumbnailCleanup)
			if err := os.WriteFile(thumbnailCleanup, data, 0o644); err != nil {
				return DownloadResult{}, fmt.Errorf("write thumbnail: %w", err)
			}
		}
	}

	primaryPath := ""
	audioPath := ""
	if chosen.AudioOnly {
		primaryPath = streams[0].Path
	} else {
		primaryPath = streams[0].Path
		if len(streams) > 1 {
			audioPath = streams[1].Path
		}
	}

	postOutput := ""
	if needsFFmpeg {
		tracker.processing()
		postOutput = filepath.Join(spec.OutputDir, "."+jobToken+"-post."+finalExt)
		tempPaths = append(tempPaths, postOutput)
		subtitleInputs := make([]processedSubtitle, 0, len(fetchedSubtitles))
		for _, sub := range fetchedSubtitles {
			if sub.Embed {
				subtitleInputs = append(subtitleInputs, processedSubtitle{Path: sub.Path, Language: sub.Track.Language, Auto: sub.Track.Auto, Ext: sub.Ext})
			}
		}
		thumbInput := ""
		if embedThumb {
			thumbInput = thumbnailCleanup
		}
		err := runPostProcessor(ctx, ffmpegPath, postProcessorInput{
			PrimaryPath: primaryPath,
			AudioPath:   audioPath,
			OutputPath:  postOutput,
			OutputExt:   finalExt,
			Request:     req,
			Info:        info,
			Chosen:      chosen,
			Subtitles:   subtitleInputs,
			EmbedSubs:   embedSubs,
			ThumbPath:   thumbInput,
			EmbedThumb:  embedThumb,
			ThumbMode:   thumbMode,
			ThumbExt:    thumbnailExt,
		})
		if err != nil {
			return DownloadResult{}, err
		}
		if err := os.Rename(postOutput, finalPath); err != nil {
			return DownloadResult{}, fmt.Errorf("finalize media: %w", err)
		}
	} else {
		if err := os.Rename(primaryPath, finalPath); err != nil {
			return DownloadResult{}, fmt.Errorf("finalize media: %w", err)
		}
		finalizedFromSource = true
		primarySourcePath = primaryPath
	}

	resultPaths := DownloadResult{
		FilePath:       finalPath,
		SubtitlePaths:  []string{},
		ProviderOutput: "native engine",
	}

	if writeSubs {
		for _, sub := range fetchedSubtitles {
			if !sub.Write {
				continue
			}
			if err := os.WriteFile(sub.SidecarPath, sub.Content, 0o644); err != nil {
				return DownloadResult{}, fmt.Errorf("write subtitle sidecar: %w", err)
			}
			sidecars = append(sidecars, sub.SidecarPath)
			resultPaths.SubtitlePaths = append(resultPaths.SubtitlePaths, sub.SidecarPath)
		}
	}
	if req.WriteThumbnail && len(thumbnailData) > 0 && thumbnailExt != "" {
		thumbPath := strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + "." + thumbnailExt
		if err := os.WriteFile(thumbPath, thumbnailData, 0o644); err != nil {
			return DownloadResult{}, fmt.Errorf("write thumbnail sidecar: %w", err)
		}
		sidecars = append(sidecars, thumbPath)
		resultPaths.ThumbnailPath = thumbPath
	}
	if req.WriteInfoJSON {
		infoPath := strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + ".info.json"
		data, err := json.MarshalIndent(info, "", "  ")
		if err != nil {
			return DownloadResult{}, fmt.Errorf("encode info JSON: %w", err)
		}
		data = append(data, '\n')
		if err := os.WriteFile(infoPath, data, 0o644); err != nil {
			return DownloadResult{}, fmt.Errorf("write info JSON: %w", err)
		}
		sidecars = append(sidecars, infoPath)
		resultPaths.InfoJSONPath = infoPath
		descriptionPath := strings.TrimSuffix(finalPath, filepath.Ext(finalPath)) + ".description"
		if err := os.WriteFile(descriptionPath, []byte(info.Description), 0o644); err != nil {
			return DownloadResult{}, fmt.Errorf("write description: %w", err)
		}
		sidecars = append(sidecars, descriptionPath)
		resultPaths.DescriptionPath = descriptionPath
	}

	success = true
	return resultPaths, nil
}

type preparedSubtitle struct {
	Track       subtitleTrack
	Path        string
	Ext         string
	Content     []byte
	SidecarPath string
	Write       bool
	Embed       bool
}

type processedSubtitle struct {
	Path     string
	Language string
	Auto     bool
	Ext      string
}

type progressTracker struct {
	onProgress func(Progress)
	total      int64
	downloaded int64
	unknown    int
	start      time.Time
	last       time.Time
}

func newProgressTracker(onProgress func(Progress)) *progressTracker {
	return &progressTracker{onProgress: onProgress, start: time.Now()}
}

func (t *progressTracker) add(n int64) {
	if n <= 0 {
		return
	}
	t.downloaded += n
	t.emit(false)
}

func (t *progressTracker) resolveUnknown(n int64) {
	if n <= 0 || t.unknown <= 0 {
		return
	}
	t.total += n
	t.unknown--
	t.emit(true)
}

func (t *progressTracker) emit(force bool) {
	if t.onProgress == nil {
		return
	}
	now := time.Now()
	if !force && now.Sub(t.last) < 300*time.Millisecond {
		return
	}
	t.last = now
	percent := 0.0
	if t.unknown == 0 && t.total > 0 {
		percent = float64(t.downloaded) / float64(t.total) * 100
		if percent > 100 {
			percent = 100
		}
	}
	elapsed := now.Sub(t.start).Seconds()
	speed := 0.0
	if elapsed > 0 {
		speed = float64(t.downloaded) / elapsed
	}
	eta := 0
	if t.unknown == 0 && t.total > t.downloaded && speed > 0 {
		eta = int(float64(t.total-t.downloaded) / speed)
	}
	t.onProgress(Progress{
		Percent: percent, DownloadedBytes: t.downloaded, TotalBytes: t.total,
		Speed: speed, ETA: eta, Stage: "downloading",
	})
}

func (t *progressTracker) processing() {
	if t.onProgress == nil {
		return
	}
	percent := 99.0
	if t.unknown == 0 && t.total > 0 {
		if current := float64(t.downloaded) / float64(t.total) * 100; current < 99 {
			percent = 99
		}
	}
	t.onProgress(Progress{
		Percent: percent, DownloadedBytes: t.downloaded, TotalBytes: t.total,
		Speed: 0, ETA: 0, Stage: "processing",
	})
}

func sourceTempPath(outDir, jobToken, label string, format *model.Format) (string, int64, bool) {
	ext := formatSourceExt(format)
	id := formatIDPart(format.ID)
	name := "." + jobToken + "-" + label + "-" + id + "." + ext
	expected := int64(0)
	unknown := true
	if format.Filesize > 0 {
		expected = format.Filesize
		unknown = false
	} else if format.FilesizeApprox > 0 {
		expected = format.FilesizeApprox
		unknown = false
	} else {
		unknown = true
	}
	return filepath.Join(outDir, name), expected, unknown
}

func formatSourceExt(format *model.Format) string {
	if format == nil {
		return "bin"
	}
	if ext := safeMediaExt(format.Ext); ext != "" {
		return ext
	}
	if ext := safeMediaExt(format.Container); ext != "" {
		return ext
	}
	return "mp4"
}

func tempJobToken(jobID, rawURL string) string {
	source := strings.TrimSpace(jobID)
	if source == "" {
		source = rawURL
	}
	return "mp-" + shortHash(source) + "-" + shortHash(rawURL)
}

// CleanupPartialFiles removes any hidden temporary files a job left in its
// download folder. It is called after a terminal failure; retryable failures
// and pause/cancel keep these files so the next attempt can resume.
func CleanupPartialFiles(outputDir, jobID, rawURL string) error {
	if strings.TrimSpace(outputDir) == "" {
		return nil
	}
	prefix := "." + tempJobToken(jobID, rawURL) + "-"
	entries, err := os.ReadDir(outputDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var firstErr error
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		if err := os.Remove(filepath.Join(outputDir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func downloadStream(ctx context.Context, client *http.Client, stream *downloadSource, tracker *progressTracker, limitKbps int) error {
	format := stream.Format
	if format == nil || strings.TrimSpace(format.DirectURL) == "" {
		return errors.New("the selected format doesn't include a downloadable stream")
	}
	if u, err := http.NewRequest(http.MethodGet, format.DirectURL, nil); err != nil || (u.URL.Scheme != "http" && u.URL.Scheme != "https") {
		return errors.New("the selected format has an invalid stream URL")
	}
	dest := stream.Path
	if info, err := os.Stat(dest); err == nil && info.Size() > 0 {
		tracker.add(info.Size())
		if stream.Unknown {
			tracker.resolveUnknown(info.Size())
		}
		return nil
	}
	part := dest + ".part"
	offset := int64(0)
	if info, err := os.Stat(part); err == nil && info.Size() > 0 {
		offset = info.Size()
		if format.Filesize > 0 && offset == format.Filesize {
			if err := os.Rename(part, dest); err != nil {
				return fmt.Errorf("finalize source: %w", err)
			}
			tracker.add(offset)
			if stream.Unknown {
				tracker.resolveUnknown(offset)
			}
			return nil
		}
		if format.Filesize > 0 && offset > format.Filesize {
			_ = os.Remove(part)
			offset = 0
		}
	}
	headers := downloadHeaders(format)
	rate := newDownloadRate(limitKbps)
	total := format.Filesize
	chunked := total > 0 && downloadChunkSize > 0
	baseReported := false
	rangeResets := 0
	for chunks := 0; chunks < 1_000_000; chunks++ {
		requestHeaders := make(map[string]string, len(headers)+1)
		for k, v := range headers {
			requestHeaders[k] = v
		}
		rangeRequested := false
		if chunked {
			end := offset + downloadChunkSize - 1
			if end >= total {
				end = total - 1
			}
			if end >= offset {
				requestHeaders["Range"] = fmt.Sprintf("bytes=%d-%d", offset, end)
				rangeRequested = true
			}
		} else if offset > 0 {
			requestHeaders["Range"] = fmt.Sprintf("bytes=%d-", offset)
			rangeRequested = true
		}
		resp, err := doRequest(ctx, client, http.MethodGet, format.DirectURL, requestHeaders)
		if err != nil {
			return fmt.Errorf("download failed: %w", err)
		}
		if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable && offset > 0 {
			_ = readErrorBody(resp, 4096, downloadIdleTimeout)
			resp.Body.Close()
			if total > 0 && offset >= total {
				if !baseReported {
					tracker.add(offset)
					if stream.Unknown {
						tracker.resolveUnknown(total)
					}
					baseReported = true
				}
				if err := os.Rename(part, dest); err != nil {
					return fmt.Errorf("finalize source: %w", err)
				}
				return nil
			}
			if baseReported {
				return errors.New("download range is no longer available")
			}
			_ = os.Remove(part)
			offset = 0
			rangeResets++
			if rangeResets > 2 {
				return errors.New("download could not be resumed")
			}
			continue
		}
		usableStatus := resp.StatusCode == http.StatusOK || (resp.StatusCode == http.StatusPartialContent && rangeRequested)
		if !usableStatus {
			body := readErrorBody(resp, 4096, downloadIdleTimeout)
			resp.Body.Close()
			return statusError(resp, body)
		}
		contentType := mediaType(resp.Header.Get("Content-Type"))
		if contentType == "text/html" || contentType == "application/json" {
			resp.Body.Close()
			return fmt.Errorf("%s returned an unexpected %s document instead of media", safeHost(format.DirectURL), contentType)
		}
		responseTotal := resp.ContentLength
		switch resp.StatusCode {
		case http.StatusPartialContent:
			if value := resp.Header.Get("Content-Range"); value != "" {
				if start := contentRangeStart(value); start >= 0 && start != offset {
					resp.Body.Close()
					if baseReported {
						return errors.New("download range changed while resuming")
					}
					_ = os.Remove(part)
					offset = 0
					rangeResets++
					if rangeResets > 2 {
						return errors.New("download could not be resumed")
					}
					continue
				}
				if value := contentRangeTotal(value); value > 0 {
					responseTotal = value
					total = value
				}
			}
		case http.StatusOK:
			if baseReported && offset > 0 {
				resp.Body.Close()
				return errors.New("server stopped honoring byte ranges")
			}
			offset = 0
			if total <= 0 && responseTotal > 0 {
				total = responseTotal
			}
		}
		if !baseReported {
			if offset > 0 {
				tracker.add(offset)
			}
			if stream.Unknown && responseTotal > 0 {
				tracker.resolveUnknown(responseTotal)
			}
			baseReported = true
		}
		flags := os.O_CREATE | os.O_WRONLY
		if resp.StatusCode == http.StatusPartialContent && offset > 0 {
			flags |= os.O_APPEND
		} else {
			flags |= os.O_TRUNC
		}
		file, err := os.OpenFile(part, flags, 0o644)
		if err != nil {
			resp.Body.Close()
			return fmt.Errorf("open partial media: %w", err)
		}
		watchdog := startDownloadWatchdog(resp.Body, downloadIdleTimeout)
		written, copyErr := copyResponse(ctx, watchdog.reader(), file, tracker, rate, watchdog.touch)
		watchdog.stop()
		closeErr := file.Close()
		resp.Body.Close()
		if copyErr != nil {
			if watchdog.wasStalled() {
				return fmt.Errorf("download stalled: no data received for %s", downloadIdleTimeout)
			}
			return copyErr
		}
		if closeErr != nil {
			return fmt.Errorf("close partial media: %w", closeErr)
		}
		offset += written
		if resp.StatusCode == http.StatusPartialContent && chunked && total > 0 && offset < total {
			if written == 0 {
				return errors.New("server returned no media for a byte range")
			}
			continue
		}
		expected := total
		if expected <= 0 {
			expected = format.Filesize
		}
		if expected > 0 && offset != expected {
			return fmt.Errorf("download ended after %d of %d bytes", offset, expected)
		}
		if err := os.Rename(part, dest); err != nil {
			return fmt.Errorf("finalize source: %w", err)
		}
		return nil
	}
	return errors.New("download could not be resumed")
}

type downloadRate struct {
	limitBytes float64
	total      int64
	start      time.Time
}

func newDownloadRate(limitKbps int) *downloadRate {
	if limitKbps <= 0 {
		return nil
	}
	return &downloadRate{limitBytes: float64(limitKbps) * 1000 / 8, start: time.Now()}
}

func (r *downloadRate) wait(ctx context.Context, n int64, activity func()) error {
	if r == nil || r.limitBytes <= 0 || n <= 0 {
		return nil
	}
	r.total += n
	target := time.Duration(float64(r.total) / r.limitBytes * float64(time.Second))
	if delay := target - time.Since(r.start); delay > 0 {
		return sleepContext(ctx, delay, activity)
	}
	return nil
}

func copyResponse(ctx context.Context, body io.Reader, file *os.File, tracker *progressTracker, rate *downloadRate, activity func()) (int64, error) {
	buf := make([]byte, 256*1024)
	var written int64
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			if _, err := file.Write(buf[:n]); err != nil {
				return written, fmt.Errorf("write media: %w", err)
			}
			written += int64(n)
			tracker.add(int64(n))
			if err := rate.wait(ctx, int64(n), activity); err != nil {
				return written, err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return written, nil
			}
			return written, fmt.Errorf("download interrupted: %w", readErr)
		}
	}
}

func sleepContext(ctx context.Context, duration time.Duration, activity func()) error {
	if duration <= 0 {
		return nil
	}
	deadline := time.Now().Add(duration)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil
		}
		step := remaining
		if step > time.Second {
			step = time.Second
		}
		if activity != nil {
			activity()
		}
		timer := time.NewTimer(step)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

var downloadIdleTimeout = 60 * time.Second
var downloadChunkSize int64 = 10 << 20
var sidecarFetchTimeout = 60 * time.Second

func readErrorBody(resp *http.Response, limit int64, timeout time.Duration) []byte {
	watchdog := startDownloadWatchdog(resp.Body, timeout)
	defer watchdog.stop()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, limit))
	return body
}

type downloadWatchdog struct {
	body     io.ReadCloser
	done     chan struct{}
	activity chan struct{}
	stalled  atomic.Bool
	once     sync.Once
}

func startDownloadWatchdog(body io.ReadCloser, timeout time.Duration) *downloadWatchdog {
	if timeout <= 0 {
		timeout = 60 * time.Second
	}
	w := &downloadWatchdog{
		body: body, done: make(chan struct{}), activity: make(chan struct{}, 1),
	}
	go func() {
		timer := time.NewTimer(timeout)
		defer timer.Stop()
		for {
			select {
			case <-w.done:
				return
			case <-w.activity:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(timeout)
			case <-timer.C:
				w.stalled.Store(true)
				_ = body.Close()
				return
			}
		}
	}()
	return w
}

func (w *downloadWatchdog) touch() {
	select {
	case w.activity <- struct{}{}:
	default:
	}
}

func (w *downloadWatchdog) wasStalled() bool {
	return w.stalled.Load()
}

func (w *downloadWatchdog) stop() {
	w.once.Do(func() { close(w.done) })
}

func (w *downloadWatchdog) reader() io.Reader {
	return &activityReader{reader: w.body, touch: w.touch}
}

type activityReader struct {
	reader io.Reader
	touch  func()
}

func (r *activityReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 {
		r.touch()
	}
	return n, err
}

func contentRangeTotal(value string) int64 {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(strings.ToLower(value), "bytes ") {
		return 0
	}
	_, total, ok := strings.Cut(value, "/")
	if !ok || total == "*" {
		return 0
	}
	n, _ := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
	return n
}

func contentRangeStart(value string) int64 {
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(strings.ToLower(value), "bytes ") {
		return -1
	}
	rangePart, _, ok := strings.Cut(strings.TrimPrefix(value, "bytes "), "/")
	if !ok {
		return -1
	}
	start, _, ok := strings.Cut(rangePart, "-")
	if !ok {
		return -1
	}
	n, err := strconv.ParseInt(strings.TrimSpace(start), 10, 64)
	if err != nil {
		return -1
	}
	return n
}

func downloadHeaders(format *model.Format) map[string]string {
	headers := map[string]string{
		"User-Agent":      browserUserAgent,
		"Accept":          "*/*",
		"Accept-Encoding": "identity",
	}
	for k, v := range format.RequestHeaders {
		headers[k] = v
	}
	return headers
}

var outputTokenRE = regexp.MustCompile(`%\([^)]+\)s`)

func renderOutputFilename(template string, req model.JobRequest, info *model.MediaInfo, finalExt string) (string, error) {
	template = strings.TrimSpace(template)
	if template == "" {
		template = "%(title)s [%(id)s].%(ext)s"
	}
	if !strings.Contains(template, "%(ext)s") {
		return "", errors.New("filename template must contain %(ext)s")
	}
	title := firstNonEmpty(info.Title, req.Title, "Untitled")
	id := firstNonEmpty(info.ID, req.VideoID, "media")
	uploader := firstNonEmpty(info.Uploader, req.Uploader, "Unknown creator")
	uploadDate := strings.ReplaceAll(firstNonEmpty(info.UploadDate, req.UploadDate), "-", "")
	duration := int(info.Duration)
	if duration <= 0 {
		duration = int(req.Duration)
	}
	playlist := req.PlaylistTitle
	replacements := map[string]string{
		"%(title)s":          safeFilenameToken(title, "Untitled"),
		"%(id)s":             safeFilenameToken(id, "media"),
		"%(uploader)s":       safeFilenameToken(uploader, "Unknown creator"),
		"%(channel)s":        safeFilenameToken(uploader, "Unknown creator"),
		"%(upload_date)s":    safeFilenameToken(uploadDate, ""),
		"%(ext)s":            finalExt,
		"%(duration)s":       strconv.Itoa(duration),
		"%(playlist)s":       safeFilenameToken(playlist, ""),
		"%(playlist_title)s": safeFilenameToken(playlist, ""),
	}
	name := template
	for key, value := range replacements {
		name = strings.ReplaceAll(name, key, value)
	}
	name = outputTokenRE.ReplaceAllString(name, "")
	name = sanitizeFilename(name)
	if name == "" {
		name = safeFilenameToken(title, "Untitled") + " [" + safeFilenameToken(id, "media") + "]." + finalExt
	}
	if filepath.Ext(name) == "" {
		name += "." + finalExt
	}
	return truncateFilenameBytes(name, maxFilenameBytes, safeFilenameToken(id, "media"), strings.Contains(template, "%(id)s")), nil
}

const (
	maxFilenameBytes      = 200
	maxFilenameTokenBytes = 100
)

func truncateFilenameBytes(name string, limit int, idToken string, preserveID bool) string {
	if len(name) <= limit {
		return name
	}
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	budget := limit - len(ext)
	if budget <= 0 {
		return truncateUTF8Bytes(name, limit)
	}
	if preserveID && idToken != "" {
		suffix := " [" + idToken + "]"
		if len(suffix) < budget {
			base := stem
			if strings.HasSuffix(base, suffix) {
				base = strings.TrimSuffix(base, suffix)
			}
			candidate := strings.TrimRight(truncateUTF8Bytes(base, budget), ". ")
			if !strings.Contains(candidate, idToken) {
				candidate = strings.TrimRight(truncateUTF8Bytes(base, budget-len(suffix)), ". ")
				if candidate == "" {
					candidate = "media"
				}
				candidate += suffix
			}
			if len(candidate) <= budget {
				return candidate + ext
			}
		}
	}
	stem = strings.TrimRight(truncateUTF8Bytes(stem, budget), ". ")
	if stem == "" {
		stem = "media"
	}
	return stem + ext
}

func truncateUTF8Bytes(value string, limit int) string {
	if limit <= 0 {
		return ""
	}
	if len(value) <= limit {
		return value
	}
	var b strings.Builder
	b.Grow(limit)
	for _, r := range value {
		size := len(string(r))
		if b.Len()+size > limit {
			break
		}
		b.WriteRune(r)
	}
	return b.String()
}

func safeFilenameToken(value, fallback string) string {
	value = strings.TrimRight(truncateUTF8Bytes(sanitizeFilename(value), maxFilenameTokenBytes), ". ")
	if value == "" {
		return fallback
	}
	return value
}

func sanitizeFilename(value string) string {
	if value == "" {
		return ""
	}
	var b strings.Builder
	for _, r := range value {
		switch {
		case r < 32, r == 127, strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte(' ')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.TrimSpace(out)
	out = strings.TrimLeft(out, ".")
	out = strings.TrimRight(out, ". ")
	return out
}

func reserveOutputPath(dir, name string) (string, string, error) {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 0; i < 1000; i++ {
		candidateName := name
		if i > 0 {
			candidateName = fmt.Sprintf("%s (%d)%s", stem, i+1, ext)
		}
		candidate := filepath.Join(dir, candidateName)
		if _, err := os.Stat(candidate); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", "", err
		}
		reservation := filepath.Join(dir, "."+candidateName+".reserve")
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
	return "", "", errors.New("no available output filename after 1000 attempts")
}

func mediaPostProcessingRequired(req model.JobRequest, chosen chosenMedia, finalExt string, embedSubs, embedThumb bool) bool {
	if req.EmbedMetadata || embedSubs || embedThumb {
		return true
	}
	if chosen.AudioOnly {
		format := strings.ToLower(strings.TrimSpace(req.AudioFormat))
		if format == "" {
			format = "mp3"
		}
		return format != "original" || (chosen.Audio != nil && chosen.Audio.HasVideo)
	}
	if chosen.Video == nil {
		return true
	}
	if chosen.Audio != nil {
		return true
	}
	if chosen.VideoOnly && chosen.Video.HasAudio {
		return true
	}
	return finalExt != formatSourceExt(chosen.Video)
}

func chooseSubtitleTracks(req model.JobRequest, tracks []subtitleTrack) ([]subtitleTrack, []string) {
	if len(req.Subtitles) == 0 {
		return nil, nil
	}
	var out []subtitleTrack
	var missing []string
	seen := map[string]bool{}
	for _, requested := range req.Subtitles {
		requested = strings.TrimSpace(requested)
		if requested == "" {
			continue
		}
		var manual, auto *subtitleTrack
		for i := range tracks {
			track := &tracks[i]
			if !languageMatches(requested, track.Language) {
				continue
			}
			if track.Auto {
				if auto == nil {
					copyTrack := *track
					auto = &copyTrack
				}
			} else if manual == nil {
				copyTrack := *track
				manual = &copyTrack
			}
		}
		selected := manual
		if selected == nil && req.AutoSubtitles {
			selected = auto
		}
		if selected == nil {
			missing = append(missing, requested)
			continue
		}
		key := strings.ToLower(selected.Language)
		if selected.Auto {
			key += "|auto"
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, *selected)
	}
	return out, missing
}

func languageMatches(requested, actual string) bool {
	requested = strings.ToLower(strings.TrimSpace(requested))
	actual = strings.ToLower(strings.TrimSpace(actual))
	if requested == "" || actual == "" {
		return false
	}
	if requested == "*" || requested == "all" {
		return true
	}
	if requested == actual {
		return true
	}
	if !strings.Contains(requested, "-") && strings.HasPrefix(actual, requested+"-") {
		return true
	}
	return strings.HasPrefix(requested, actual+"-")
}

func fetchSubtitle(ctx context.Context, client *http.Client, track subtitleTrack, referer string) ([]byte, string, error) {
	if track.URL == "" {
		return nil, "", errors.New("subtitle track has no URL")
	}
	fetchCtx, cancel := context.WithTimeout(ctx, sidecarFetchTimeout)
	defer cancel()
	headers := platformHeaders()
	headers["Accept"] = "*/*"
	if referer != "" {
		headers["Referer"] = referer
	}
	for key, value := range track.Headers {
		headers[key] = value
	}
	body, err := fetchText(fetchCtx, client, track.URL, headers, 8<<20)
	if err != nil {
		return nil, "", err
	}
	if strings.TrimSpace(body) == "" {
		return nil, "", errors.New("subtitle track was empty")
	}
	ext := "vtt"
	if strings.Contains(strings.ToLower(track.Format), "srt") {
		ext = "srt"
	}
	return []byte(body), ext, nil
}

func subtitleSidecarPath(finalPath string, track subtitleTrack, ext string) string {
	stem := strings.TrimSuffix(finalPath, filepath.Ext(finalPath))
	lang := sanitizeSubtitleLanguage(track.Language)
	if lang == "" {
		lang = "und"
	}
	if track.Auto {
		lang += "-orig"
	}
	return stem + "." + lang + "." + ext
}

func sanitizeSubtitleLanguage(value string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(value)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		case unicode.IsLetter(r):
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-_")
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func subtitleEmbedCodec(ext string) string {
	switch strings.ToLower(ext) {
	case "mp4", "m4v", "mov":
		return "mov_text"
	case "mkv":
		return "srt"
	case "webm":
		return "webvtt"
	default:
		return ""
	}
}

func thumbnailEmbedMode(audioOnly bool, ext string) string {
	ext = strings.ToLower(ext)
	if audioOnly {
		switch ext {
		case "mp3", "m4a", "flac":
			return "audio-cover"
		default:
			return ""
		}
	}
	switch ext {
	case "mp4", "m4v", "mov":
		return "mp4-cover"
	case "mkv":
		return "mkv-attach"
	default:
		return ""
	}
}

func fetchThumbnail(ctx context.Context, client *http.Client, rawURL, referer string) ([]byte, string, error) {
	fetchCtx, cancel := context.WithTimeout(ctx, sidecarFetchTimeout)
	defer cancel()
	headers := platformHeaders()
	headers["Accept"] = "image/avif,image/webp,image/png,image/jpeg,image/*;q=0.8,*/*;q=0.5"
	if referer != "" {
		headers["Referer"] = referer
	}
	resp, err := doRequest(fetchCtx, client, http.MethodGet, rawURL, headers)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, "", statusError(resp, body)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 25<<20+1))
	if err != nil {
		return nil, "", err
	}
	if len(data) == 0 || len(data) > 25<<20 {
		return nil, "", errors.New("thumbnail was empty or too large")
	}
	contentType := mediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(contentType, "image/") {
		detected := http.DetectContentType(data)
		if !strings.HasPrefix(detected, "image/") {
			return nil, "", errors.New("thumbnail response wasn't an image")
		}
		contentType = detected
	}
	ext := "jpg"
	switch contentType {
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	case "image/jpeg", "image/jpg":
		ext = "jpg"
	default:
		return nil, "", fmt.Errorf("thumbnail image type %s isn't supported", contentType)
	}
	return data, ext, nil
}

func platformReferer(platform string) string {
	switch strings.ToLower(platform) {
	case "youtube":
		return "https://www.youtube.com/"
	case "tiktok":
		return "https://www.tiktok.com/"
	case "instagram":
		return "https://www.instagram.com/"
	default:
		return ""
	}
}
