package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/gofrs/flock"

	"github.com/benaiah-muga/mediapump/internal/access"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/library"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/organizer"
	"github.com/benaiah-muga/mediapump/internal/queue"
	"github.com/benaiah-muga/mediapump/internal/selector"
	"github.com/benaiah-muga/mediapump/internal/store"
)

var cliANSIRE = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

type downloadOptions struct {
	dataDir            string
	profile            string
	formatID           string
	quality            string
	container          string
	audioFormat        string
	audioBitrate       int
	cookiesFile        string
	cookiesFromBrowser string
	downloadDir        string
	outputTemplate     string
	limit              int
	retries            int
	urls               []string
	audioOnly          bool
	listFormats        bool
	flat               bool
	noLibrary          bool
	quiet              bool
}

func (o downloadOptions) validate() error {
	if o.cookiesFile != "" && o.cookiesFromBrowser != "" {
		return errors.New("use either --cookies or --cookies-from-browser, not both")
	}
	if o.retries < 0 {
		return errors.New("--retries cannot be negative")
	}
	if o.limit < 0 {
		return errors.New("--limit cannot be negative")
	}
	if o.audioBitrate < 0 {
		return errors.New("--audio-bitrate cannot be negative")
	}
	return nil
}

func download(args []string) int {
	opts, code := parseDownloadArgs(args)
	if code != 0 {
		return code
	}
	if len(opts.urls) == 0 {
		return 0
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	runner, err := newDownloadRunner(opts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	defer runner.close()
	ok := runner.run(ctx)
	if ctx.Err() != nil {
		fmt.Fprintln(os.Stderr, "Cancelled. Partial data is kept for resume.")
		return 130
	}
	if !ok {
		return 1
	}
	return 0
}

func parseDownloadArgs(args []string) (downloadOptions, int) {
	var opts downloadOptions
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() { printDownloadUsage(fs.Output()) }
	fs.StringVar(&opts.dataDir, "data-dir", "", "private data directory (default: platform data folder or MEDIAPUMP_DATA_DIR)")
	fs.StringVar(&opts.profile, "profile", "", "download profile ID or name (default: settings default profile)")
	fs.StringVar(&opts.formatID, "format", "", "exact source format ID from --list-formats")
	fs.StringVar(&opts.formatID, "f", "", "alias for --format")
	fs.BoolVar(&opts.listFormats, "list-formats", false, "list available formats instead of downloading")
	fs.BoolVar(&opts.listFormats, "F", false, "alias for --list-formats")
	fs.StringVar(&opts.quality, "quality", "", "quality cap: best, 1080, 720, 480, 360, 144, or another height")
	fs.StringVar(&opts.container, "container", "", "output container: mp4, webm, mkv, or original")
	fs.StringVar(&opts.audioFormat, "audio-format", "", "audio output: mp3, m4a, wav, flac, opus, or original")
	fs.IntVar(&opts.audioBitrate, "audio-bitrate", 0, "audio bitrate in kbps (32-512)")
	fs.BoolVar(&opts.audioOnly, "audio-only", false, "download audio only")
	fs.BoolVar(&opts.audioOnly, "x", false, "alias for --audio-only")
	fs.StringVar(&opts.cookiesFile, "cookies", "", "Netscape cookies.txt file for this run")
	fs.StringVar(&opts.cookiesFromBrowser, "cookies-from-browser", "", "browser[:profile] cookie source for this run")
	fs.StringVar(&opts.downloadDir, "download-dir", "", "download root for this run")
	fs.StringVar(&opts.downloadDir, "P", "", "alias for --download-dir")
	fs.StringVar(&opts.outputTemplate, "output-template", "", "filename template ending in .%(ext)s")
	fs.StringVar(&opts.outputTemplate, "o", "", "alias for --output-template")
	fs.IntVar(&opts.limit, "limit", 0, "maximum playlist or channel entries (0 uses the app limit)")
	fs.IntVar(&opts.retries, "retries", 0, "attempts per analysis or transfer step (0 uses the app retry setting)")
	fs.BoolVar(&opts.flat, "flat", false, "write directly to the download root instead of organization folders")
	fs.BoolVar(&opts.noLibrary, "no-library", false, "do not add completed files to the library")
	fs.BoolVar(&opts.quiet, "quiet", false, "suppress progress and informational output")
	fs.BoolVar(&opts.quiet, "q", false, "alias for --quiet")
	if err := fs.Parse(reorderDownloadArgs(fs, args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return opts, 0
		}
		if strings.HasPrefix(err.Error(), "flag provided but not defined") {
			fmt.Fprintln(os.Stderr, "Error:", err)
			fs.Usage()
			return opts, 2
		}
		return opts, 2
	}
	opts.urls = fs.Args()
	if err := opts.validate(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		fs.Usage()
		return opts, 2
	}
	if len(opts.urls) == 0 {
		fmt.Fprintln(os.Stderr, "Error: provide at least one URL.")
		fs.Usage()
		return opts, 2
	}
	return opts, 0
}

func reorderDownloadArgs(fs *flag.FlagSet, args []string) []string {
	var flags, positionals []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			flags = append(flags, "--")
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if arg == "-h" || arg == "--help" || arg == "-help" {
			flags = append(flags, arg)
			continue
		}
		if len(arg) > 1 && strings.HasPrefix(arg, "-") {
			name := strings.TrimLeft(arg, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				name = name[:eq]
			}
			f := fs.Lookup(name)
			if f == nil {
				// Let flag.Parse produce the standard unknown-flag error.
				flags = append(flags, arg)
				continue
			}
			flags = append(flags, arg)
			if !strings.Contains(arg, "=") && !flagIsBool(f) && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positionals = append(positionals, arg)
	}
	return append(flags, positionals...)
}

func flagIsBool(f *flag.Flag) bool {
	if f == nil {
		return false
	}
	if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok {
		return b.IsBoolFlag()
	}
	return false
}

func printDownloadUsage(w io.Writer) {
	fmt.Fprintln(w, "Download media directly, without using the web interface.")
	fmt.Fprintln(w, "The command uses the app's profiles, cookies, FFmpeg paths, retry policy, and download folder.")
	fmt.Fprintln(w, "Completed files inside the configured download folder are added to the library.")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  mediapumpd download [flags] URL [URL ...]")
	fmt.Fprintln(w, "  mediapumpd URL [URL ...]")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  mediapumpd download https://www.youtube.com/watch?v=aq-dKT1Qijk")
	fmt.Fprintln(w, "  mediapumpd download -F https://youtu.be/aq-dKT1Qijk")
	fmt.Fprintln(w, "  mediapumpd download --profile audio-only --audio-format mp3 URL")
	fmt.Fprintln(w, "  mediapumpd download -P ~/Downloads --flat -o '%(title)s [%(id)s].%(ext)s' URL")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Flags:")
	fmt.Fprintln(w, "  -F, --list-formats              list source formats and exit")
	fmt.Fprintln(w, "  -f, --format ID                 select an exact source format ID")
	fmt.Fprintln(w, "  -x, --audio-only                download audio only")
	fmt.Fprintln(w, "      --quality CAP               best or a height such as 1080, 720, or 480")
	fmt.Fprintln(w, "      --container FORMAT          mp4, webm, mkv, or original")
	fmt.Fprintln(w, "      --audio-format FORMAT       mp3, m4a, wav, flac, opus, or original")
	fmt.Fprintln(w, "      --audio-bitrate KBPS        audio bitrate from 32 to 512")
	fmt.Fprintln(w, "      --profile ID|NAME           download profile ID or name")
	fmt.Fprintln(w, "      --data-dir DIR              private data directory")
	fmt.Fprintln(w, "  -P, --download-dir DIR          download root for this run")
	fmt.Fprintln(w, "      --flat                      write directly to the download root")
	fmt.Fprintln(w, "  -o, --output-template TEMPLATE  filename template ending in .%(ext)s")
	fmt.Fprintln(w, "      --cookies FILE              Netscape cookies.txt file for this run")
	fmt.Fprintln(w, "      --cookies-from-browser SPEC browser[:profile] cookie source for this run")
	fmt.Fprintln(w, "      --limit N                   maximum playlist or channel entries")
	fmt.Fprintln(w, "      --retries N                 attempts per analysis or transfer step")
	fmt.Fprintln(w, "      --no-library                do not add completed files to the library")
	fmt.Fprintln(w, "  -q, --quiet                     suppress progress and informational output")
	fmt.Fprintln(w, "  -h, --help                      show this help")
}

type cliLibrary interface {
	IngestDownload(context.Context, model.Job, engine.DownloadResult) (*model.LibraryFile, error)
}

type downloadRunner struct {
	opts     downloadOptions
	paths    config.Paths
	store    *store.Store
	settings config.Settings
	profile  *model.DownloadProfile
	provider engine.Provider
	library  cliLibrary
	cookies  []*http.Cookie
	stdout   io.Writer
	stderr   io.Writer
}

func newDownloadRunner(opts downloadOptions) (*downloadRunner, error) {
	paths, err := config.ResolvePaths(opts.dataDir, opts.downloadDir)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(paths.DatabaseFile, config.DefaultSettings(paths.DownloadDir))
	if err != nil {
		return nil, err
	}
	settings, err := st.GetSettings()
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	profileID := strings.TrimSpace(opts.profile)
	if profileID == "" {
		profileID = settings.Downloads.DefaultProfileID
	}
	profile, err := findDownloadProfile(st, profileID)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	accessConfig := settings.Access
	cookieFile := paths.CookieFile
	if opts.cookiesFile != "" {
		cookieFile, err = filepath.Abs(config.ExpandPath(opts.cookiesFile))
		if err != nil {
			_ = st.Close()
			return nil, err
		}
		accessConfig = config.AccessSettings{Mode: "file"}
	}
	if opts.cookiesFromBrowser != "" {
		browser, browserProfile := splitBrowserSource(opts.cookiesFromBrowser)
		if browser == "" {
			_ = st.Close()
			return nil, errors.New("--cookies-from-browser needs a browser name such as chrome or firefox")
		}
		accessConfig = config.AccessSettings{Mode: "browser", Browser: browser, BrowserProfile: browserProfile}
	}
	cookies, err := access.NewManager(cookieFile).Cookies(accessConfig)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	runner := &downloadRunner{
		opts: opts, paths: paths, store: st, settings: settings, profile: profile,
		provider: engine.NewNative(), cookies: cookies, stdout: os.Stdout, stderr: os.Stderr,
	}
	if !opts.noLibrary {
		runner.library = library.New(st, paths, logger)
	}
	return runner, nil
}

func (r *downloadRunner) close() {
	if r != nil && r.store != nil {
		_ = r.store.Close()
	}
}

func findDownloadProfile(st *store.Store, id string) (*model.DownloadProfile, error) {
	profiles, err := st.ListProfiles()
	if err != nil {
		return nil, err
	}
	var names []string
	for i := range profiles {
		p := &profiles[i]
		names = append(names, p.ID)
		if p.ID == id || strings.EqualFold(p.Name, id) {
			return p, nil
		}
	}
	return nil, fmt.Errorf("profile %q was not found. Available profiles: %s", id, strings.Join(names, ", "))
}

func splitBrowserSource(value string) (string, string) {
	value = strings.TrimSpace(value)
	if i := strings.IndexByte(value, ':'); i >= 0 {
		return strings.TrimSpace(value[:i]), strings.TrimSpace(value[i+1:])
	}
	return value, ""
}

func (r *downloadRunner) run(ctx context.Context) bool {
	ok := true
	for _, rawURL := range r.opts.urls {
		if ctx.Err() != nil {
			return false
		}
		if !r.handleURL(ctx, rawURL, nil) {
			ok = false
		}
	}
	return ok
}

func (r *downloadRunner) handleURL(ctx context.Context, rawURL string, parent *model.MediaInfo) bool {
	info, err := r.analyzeWithRetries(ctx, rawURL)
	if err != nil {
		r.reportFailure("analyze", err)
		return false
	}
	if info.Type == "playlist" || info.Type == "channel" {
		if len(info.Entries) == 0 {
			r.errorf("%s: no downloadable entries were found.", firstNonEmptyCLI(info.Title, rawURL))
			return false
		}
		if r.opts.listFormats {
			r.printEntries(info)
			return true
		}
		r.infof("%s: %s (%d entries)", info.Type, info.Title, len(info.Entries))
		allOK := true
		for _, entry := range info.Entries {
			if ctx.Err() != nil {
				return false
			}
			if strings.TrimSpace(entry.URL) == "" {
				continue
			}
			if !r.handleVideoURL(ctx, entry.URL, info) {
				allOK = false
			}
		}
		return allOK
	}
	if r.opts.listFormats {
		r.printFormats(info)
		return true
	}
	return r.downloadVideo(ctx, info, parent)
}

func (r *downloadRunner) handleVideoURL(ctx context.Context, rawURL string, parent *model.MediaInfo) bool {
	info, err := r.analyzeWithRetries(ctx, rawURL)
	if err != nil {
		r.reportFailure("analyze", err)
		return false
	}
	if info.Type == "playlist" || info.Type == "channel" {
		r.errorf("%s: nested collections are not supported. Choose one of its videos.", rawURL)
		return false
	}
	return r.downloadVideo(ctx, info, parent)
}

func (r *downloadRunner) analyze(ctx context.Context, rawURL string) (*model.MediaInfo, error) {
	return r.provider.Analyze(ctx, rawURL, engine.AnalyzeOptions{
		PlaylistLimit: r.opts.limit,
		Cookies:       r.cookies,
		Paths:         engine.ToolPaths{FFmpeg: r.settings.Engine.FFmpegPath, FFprobe: r.settings.Engine.FFprobePath},
	})
}

func (r *downloadRunner) attempts() int {
	attempts := r.settings.Downloads.MaxAttempts
	if r.opts.retries > 0 {
		attempts = r.opts.retries
	}
	if attempts < 1 {
		return 1
	}
	return attempts
}

func (r *downloadRunner) analyzeWithRetries(ctx context.Context, rawURL string) (*model.MediaInfo, error) {
	attempts := r.attempts()
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		info, err := r.analyze(ctx, rawURL)
		if err == nil {
			return info, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		failure := access.Classify("engine", err.Error())
		if !failure.Retryable || attempt == attempts {
			return nil, err
		}
		delay := cliRetryDelay(attempt, r.settings.Downloads.RetryBaseSeconds, failure.Code)
		r.warnf("Analysis failed: %s. Retrying in %s (%d/%d).", failure.Message, delay.Round(time.Second), attempt+1, attempts)
		if err := cliSleep(ctx, delay); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("analysis could not be completed")
}

func (r *downloadRunner) downloadVideo(ctx context.Context, info *model.MediaInfo, parent *model.MediaInfo) bool {
	req, err := r.newRequest(info.URL)
	if err != nil {
		r.errorf("%s: %v", firstNonEmptyCLI(info.Title, info.URL), err)
		return false
	}
	if err := r.applyInfo(&req, info, parent); err != nil {
		r.errorf("%s: %v", firstNonEmptyCLI(info.Title, info.URL), err)
		return false
	}
	if err := r.finalizeRequest(&req); err != nil {
		r.errorf("%s: %v", firstNonEmptyCLI(info.Title, info.URL), err)
		return false
	}
	root := r.downloadRoot()
	outDir, err := organizer.DestinationDir(root, req, req.Organization, time.Now())
	if err != nil {
		r.errorf("%s: resolve download folder: %v", firstNonEmptyCLI(info.Title, info.URL), err)
		return false
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		r.errorf("%s: create download folder: %v", firstNonEmptyCLI(info.Title, info.URL), err)
		return false
	}
	jobID := cliJobID(info.URL, req, outDir)
	releaseLock, err := acquireCLILock(outDir, jobID)
	if err != nil {
		if errors.Is(err, errCLIDownloadBusy) {
			r.errorf("%s: another download for this URL and output folder is already running.", info.Title)
		} else {
			r.errorf("%s: lock download: %v", info.Title, err)
		}
		return false
	}
	defer releaseLock()
	r.infof("%s: %s", info.Title, firstNonEmptyCLI(req.FormatID, req.Quality))
	attempts := r.attempts()
	for attempt := 1; attempt <= attempts; attempt++ {
		if ctx.Err() != nil {
			return false
		}
		progress := newCLIProgress(r.stderr, r.opts.quiet)
		spec := engine.DownloadSpec{
			JobID: jobID, URL: info.URL, OutputDir: outDir, OutputTemplate: req.FilenameTemplate,
			Request: req, Cookies: r.cookies,
			Paths:         engine.ToolPaths{FFmpeg: r.settings.Engine.FFmpegPath, FFprobe: r.settings.Engine.FFprobePath},
			LimitRateKbps: r.settings.Bandwidth.RateAt(time.Now()),
		}
		result, err := r.provider.Download(ctx, spec, progress.update)
		progress.finish()
		if err == nil {
			if err := r.successOutput(ctx, req, info, result); err != nil {
				r.warnf("Library: could not add the file: %v", err)
				return false
			}
			return true
		}
		if ctx.Err() != nil {
			return false
		}
		failure := access.Classify("engine", err.Error())
		if !failure.Retryable || attempt == attempts {
			_ = engine.CleanupPartialFiles(outDir, jobID, info.URL)
			r.reportAccessFailure(failure)
			return false
		}
		delay := cliRetryDelay(attempt, r.settings.Downloads.RetryBaseSeconds, failure.Code)
		r.warnf("%s failed: %s. Retrying in %s (%d/%d).", info.Title, failure.Message, delay.Round(time.Second), attempt+1, attempts)
		if err := cliSleep(ctx, delay); err != nil {
			return false
		}
	}
	return false
}

func (r *downloadRunner) successOutput(ctx context.Context, req model.JobRequest, info *model.MediaInfo, result engine.DownloadResult) error {
	if !r.opts.quiet {
		fmt.Fprintf(r.stdout, "Downloaded: %s\n", cliSafeText(result.FilePath))
	}
	if r.library == nil {
		return nil
	}
	root := config.ExpandPath(firstNonEmptyCLI(req.OutputRoot, r.downloadRoot()))
	if !organizer.Within(root, result.FilePath, false) {
		if !r.opts.quiet {
			r.infof("Library: skipped because the file is outside %s", root)
		}
		return nil
	}
	job := model.Job{
		URL: info.URL, VideoID: info.ID, Type: "video", Title: info.Title, Uploader: info.Uploader,
		Thumbnail: info.Thumbnail, Duration: info.Duration, PlaylistID: req.PlaylistID,
		PlaylistTitle: req.PlaylistTitle, PlaylistItemID: req.PlaylistItemID,
		ProfileID: req.ProfileID, Request: req,
	}
	libFile, err := r.library.IngestDownload(ctx, job, result)
	if err != nil {
		return err
	}
	if !r.opts.quiet {
		r.infof("Library: %s (%s)", libFile.Title, libFile.ID)
	}
	return nil
}

func (r *downloadRunner) newRequest(rawURL string) (model.JobRequest, error) {
	req := model.JobRequest{URL: rawURL, ProfileID: r.profile.ID}
	queue.ApplyProfileConfig(&req, r.profile.Config)
	if r.opts.quality != "" {
		req.Quality = r.opts.quality
		if req.Quality != "smart" {
			req.Smart = nil
		}
	}
	if r.opts.formatID != "" {
		req.FormatID = r.opts.formatID
		req.Quality = "best"
		req.Smart = nil
	}
	if r.opts.audioOnly {
		req.AudioOnly = true
	}
	if r.opts.container != "" {
		req.Container = r.opts.container
	}
	if r.opts.audioFormat != "" {
		req.AudioFormat = r.opts.audioFormat
	}
	if r.opts.audioBitrate > 0 {
		req.AudioBitrate = r.opts.audioBitrate
	}
	if r.opts.outputTemplate != "" {
		req.FilenameTemplate = r.opts.outputTemplate
	}
	return req, r.finalizeRequest(&req)
}

func (r *downloadRunner) finalizeRequest(req *model.JobRequest) error {
	if req.FilenameTemplate == "" {
		req.FilenameTemplate = r.settings.Downloads.FilenameTemplate
	}
	if req.FilenameTemplate == "" {
		req.FilenameTemplate = "%(title)s [%(id)s].%(ext)s"
	}
	template, err := prepareCLITemplate(req.FilenameTemplate)
	if err != nil {
		return err
	}
	req.FilenameTemplate = template
	if r.opts.flat {
		req.Organization = nil
		req.Destination = ""
		req.FlatOutput = true
	} else if req.Organization == nil {
		req.Organization = append([]string{}, r.settings.Downloads.Organization...)
	}
	if strings.TrimSpace(req.OutputRoot) == "" {
		req.OutputRoot = r.downloadRoot()
	}
	if req.Quality == "smart" && (req.Smart == nil || !req.Smart.Enabled) {
		return errors.New("quality smart needs an enabled Smart rule in the selected profile")
	}
	cfg := model.ProfileConfig{
		AudioOnly: req.AudioOnly, VideoOnly: req.VideoOnly, Quality: req.Quality, Container: req.Container,
		VideoCodec: req.VideoCodec, AudioFormat: req.AudioFormat, AudioBitrate: req.AudioBitrate,
		AudioCodec: req.AudioCodec, Subtitles: req.Subtitles, AutoSubtitles: req.AutoSubtitles,
		EmbedSubtitles: req.EmbedSubtitles, WriteSubtitles: req.WriteSubtitles, EmbedThumbnail: req.EmbedThumbnail,
		EmbedMetadata: req.EmbedMetadata, WriteThumbnail: req.WriteThumbnail, WriteInfoJSON: req.WriteInfoJSON,
		FilenameTemplate: req.FilenameTemplate, Destination: req.Destination, Category: req.Category,
		Organization: req.Organization, Smart: req.Smart,
	}
	if err := config.ValidateProfileConfig(&cfg, "cli download"); err != nil {
		return err
	}
	req.Quality, req.Container, req.VideoCodec = cfg.Quality, cfg.Container, cfg.VideoCodec
	req.AudioFormat, req.AudioBitrate, req.AudioCodec = cfg.AudioFormat, cfg.AudioBitrate, cfg.AudioCodec
	req.Subtitles = cfg.Subtitles
	req.AutoSubtitles, req.EmbedSubtitles, req.WriteSubtitles = cfg.AutoSubtitles, cfg.EmbedSubtitles, cfg.WriteSubtitles
	req.EmbedThumbnail, req.EmbedMetadata, req.WriteThumbnail, req.WriteInfoJSON = cfg.EmbedThumbnail, cfg.EmbedMetadata, cfg.WriteThumbnail, cfg.WriteInfoJSON
	req.Destination, req.Organization, req.Smart = cfg.Destination, cfg.Organization, cfg.Smart
	if req.FormatID != "" && !selector.ValidFormatID(req.FormatID) {
		return fmt.Errorf("format ID %q is not valid", req.FormatID)
	}
	return nil
}

func prepareCLITemplate(template string) (string, error) {
	t := strings.TrimSpace(template)
	if t == "" {
		return "", errors.New("filename template cannot be empty")
	}
	if !strings.HasSuffix(t, ".%(ext)s") {
		if strings.Contains(t, "%(ext)s") {
			return "", errors.New("filename template must end with .%(ext)s")
		}
		t = strings.TrimRight(t, ".") + ".%(ext)s"
	}
	return organizer.PrepareFilenameTemplate(t)
}

func (r *downloadRunner) applyInfo(req *model.JobRequest, info *model.MediaInfo, parent *model.MediaInfo) error {
	req.URL = info.URL
	req.VideoID = info.ID
	req.Title = info.Title
	req.Uploader = info.Uploader
	req.Duration = info.Duration
	req.UploadDate = info.UploadDate
	req.Thumbnail = info.Thumbnail
	if parent != nil && parent.Type == "playlist" {
		req.PlaylistID = parent.ID
		req.PlaylistTitle = parent.Title
		req.PlaylistItemID = info.ID
	}
	if req.Quality == "smart" && req.FormatID == "" {
		if req.Smart == nil {
			return errors.New("Smart selection needs an enabled rule")
		}
		if len(info.Formats) == 0 {
			return errors.New("no formats were found for Smart selection")
		}
		pick, ok := selector.Recommend(info.Formats, *req.Smart)
		if !ok {
			return errors.New("no format matched the Smart rule")
		}
		req.FormatID = pick.FormatID
		req.FormatHasVideo = true
		req.FormatHasAudio = pick.HasAudio
		req.FormatLabel = cliSafeText(pick.Label)
		req.Quality = "best"
		if req.Smart.PreferredContainer != "" {
			req.Container = req.Smart.PreferredContainer
		}
	}
	if req.FormatID == "" {
		return nil
	}
	selected := findCLIFormat(info.Formats, req.FormatID)
	if selected == nil {
		return fmt.Errorf("format %q was not found. Run with -F to list available format IDs", req.FormatID)
	}
	req.FormatHasVideo = selected.HasVideo
	req.FormatHasAudio = selected.HasAudio
	if label := cliFormatLabel(*selected); label != "" {
		req.FormatLabel = cliSafeText(label)
	}
	if selected.HasAudio && !selected.HasVideo && !req.AudioOnly {
		req.AudioOnly = true
		if r.opts.audioFormat == "" {
			req.AudioFormat = "original"
		}
	}
	if selected.HasVideo && !selected.HasAudio && req.AudioOnly {
		return fmt.Errorf("format %q is video only; choose an audio format or change the profile", req.FormatID)
	}
	return nil
}

func findCLIFormat(formats []model.Format, id string) *model.Format {
	for i := range formats {
		if formats[i].ID == id {
			return &formats[i]
		}
	}
	return nil
}

func cliFormatLabel(f model.Format) string {
	if f.HasVideo {
		if f.Height > 0 {
			return fmt.Sprintf("%dp", f.Height)
		}
		if f.Note != "" {
			return f.Note
		}
	}
	if f.AudioIsDefault {
		return "audio default"
	}
	if f.Language != "" {
		return "audio " + f.Language
	}
	if f.Note != "" {
		return f.Note
	}
	return strings.ToUpper(firstNonEmptyCLI(f.Ext, f.Container))
}

func (r *downloadRunner) downloadRoot() string {
	if r.opts.downloadDir != "" {
		return r.paths.DownloadDir
	}
	return config.ExpandPath(r.settings.Downloads.Directory)
}

var errCLIDownloadBusy = errors.New("another download for this URL and output folder is already running")

// acquireCLILock serializes command-line downloads that would share the same
// deterministic job token and output folder. The operating system releases the
// lock if the process dies, so the hidden lock file is safe to keep for reuse.
func acquireCLILock(outDir, jobID string) (func(), error) {
	path := filepath.Join(outDir, ".mediapump-"+jobID+".lock")
	lock := flock.New(path)
	locked, err := lock.TryLock()
	if err != nil {
		return nil, err
	}
	if !locked {
		return nil, errCLIDownloadBusy
	}
	return func() {
		_ = lock.Unlock()
	}, nil
}

func cliJobID(rawURL string, req model.JobRequest, outDir string) string {
	h := sha256.New()
	parts := []string{rawURL, req.ProfileID, req.FormatID, req.Quality, req.Container, req.AudioFormat,
		strconv.Itoa(req.AudioBitrate), strconv.FormatBool(req.AudioOnly), req.FilenameTemplate, outDir}
	for _, part := range parts {
		_, _ = io.WriteString(h, part)
		_, _ = io.WriteString(h, "\x00")
	}
	return "cli-" + hex.EncodeToString(h.Sum(nil))[:24]
}

func cliRetryDelay(attempt, baseSeconds int, code string) time.Duration {
	if baseSeconds <= 0 {
		baseSeconds = 5
	}
	if attempt < 1 {
		attempt = 1
	}
	shift := attempt - 1
	if shift > 6 {
		shift = 6
	}
	delay := time.Duration(baseSeconds) * time.Second * time.Duration(1<<shift)
	if code == "rate_limited" {
		delay *= 2
	}
	if delay > 15*time.Minute {
		delay = 15 * time.Minute
	}
	return delay
}

func cliSleep(ctx context.Context, duration time.Duration) error {
	if duration <= 0 {
		return nil
	}
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *downloadRunner) printEntries(info *model.MediaInfo) {
	fmt.Fprintf(r.stdout, "%s\n", cliSafeText(info.Title))
	if info.PlaylistCount > len(info.Entries) {
		fmt.Fprintf(r.stdout, "Showing %d of %d entries\n", len(info.Entries), info.PlaylistCount)
	}
	w := tabwriter.NewWriter(r.stdout, 0, 0, 2, ' ', 0)
	defer w.Flush()
	fmt.Fprintln(w, "POSITION\tID\tDURATION\tTITLE\tUPLOADER")
	for _, entry := range info.Entries {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\t%s\n", entry.Position, cliSafeText(entry.ID), cliDuration(entry.Duration), cliSafeText(entry.Title), cliSafeText(entry.Uploader))
	}
}

func (r *downloadRunner) printFormats(info *model.MediaInfo) {
	fmt.Fprintf(r.stdout, "%s\n", cliSafeText(info.Title))
	if info.Uploader != "" {
		fmt.Fprintf(r.stdout, "Channel: %s\n", cliSafeText(info.Uploader))
	}
	if info.Duration > 0 {
		fmt.Fprintf(r.stdout, "Duration: %s\n", cliDuration(info.Duration))
	}
	fmt.Fprintf(r.stdout, "Formats: %d\n\n", len(info.Formats))
	formats := append([]model.Format{}, info.Formats...)
	sort.SliceStable(formats, func(i, j int) bool {
		a, b := formats[i], formats[j]
		if a.HasVideo != b.HasVideo {
			return a.HasVideo
		}
		if a.HasVideo {
			if a.Height != b.Height {
				return a.Height > b.Height
			}
			if a.FPS != b.FPS {
				return a.FPS > b.FPS
			}
			return a.TotalBitrate > b.TotalBitrate
		}
		if a.AudioIsDefault != b.AudioIsDefault {
			return a.AudioIsDefault
		}
		if a.AudioBitrate != b.AudioBitrate {
			return a.AudioBitrate > b.AudioBitrate
		}
		return a.ID < b.ID
	})
	w := tabwriter.NewWriter(r.stdout, 0, 0, 2, ' ', 0)
	defer w.Flush()
	fmt.Fprintln(w, "ID\tEXT\tRESOLUTION\tFPS\tVCODEC\tACODEC\tBITRATE\tSIZE\tPROTO\tLANGUAGE")
	for _, f := range formats {
		res := "-"
		if f.HasVideo && f.Width > 0 && f.Height > 0 {
			res = fmt.Sprintf("%dx%d", f.Width, f.Height)
		}
		fps := "-"
		if f.FPS > 0 {
			fps = strconv.FormatFloat(f.FPS, 'f', -1, 64)
		}
		size := "-"
		if f.Filesize > 0 {
			size = humanBytes(uint64(f.Filesize))
		} else if f.FilesizeApprox > 0 {
			size = "~" + humanBytes(uint64(f.FilesizeApprox))
		}
		language := f.Language
		if f.AudioIsDefault {
			language = strings.TrimSpace(language + " (default)")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%.0f\t%s\t%s\t%s\n", cliSafeText(f.ID), cliSafeText(f.Ext), res, fps,
			cliSafeText(firstNonEmptyCLI(f.VideoCodec, "-")), cliSafeText(firstNonEmptyCLI(f.AudioCodec, "-")),
			f.TotalBitrate, size, cliSafeText(firstNonEmptyCLI(f.Protocol, "-")), cliSafeText(language))
	}
}

func cliDuration(seconds float64) string {
	total := int(seconds)
	if total <= 0 {
		return "-"
	}
	h := total / 3600
	m := (total % 3600) / 60
	s := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func firstNonEmptyCLI(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func sanitizeCLIArgs(args []any) []any {
	out := make([]any, len(args))
	copy(out, args)
	for i, arg := range out {
		switch value := arg.(type) {
		case string:
			out[i] = cliSafeText(value)
		case error:
			out[i] = cliSafeText(value.Error())
		}
	}
	return out
}

func cliSafeText(value string) string {
	value = cliANSIRE.ReplaceAllString(value, "")
	var b strings.Builder
	for _, r := range value {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func (r *downloadRunner) infof(format string, args ...any) {
	if !r.opts.quiet {
		fmt.Fprintf(r.stderr, format+"\n", sanitizeCLIArgs(args)...)
	}
}

func (r *downloadRunner) warnf(format string, args ...any) {
	fmt.Fprintf(r.stderr, "Warning: "+format+"\n", sanitizeCLIArgs(args)...)
}

func (r *downloadRunner) errorf(format string, args ...any) {
	fmt.Fprintf(r.stderr, "Error: "+format+"\n", sanitizeCLIArgs(args)...)
}

func (r *downloadRunner) reportFailure(stage string, err error) {
	failure := access.Classify("engine", err.Error())
	if stage == "analyze" {
		failure.Detail = strings.TrimSpace(failure.Detail)
	}
	r.reportAccessFailure(failure)
}

func (r *downloadRunner) reportAccessFailure(failure access.Failure) {
	if failure.Message == "" {
		failure.Message = "The download failed."
	}
	fmt.Fprintln(r.stderr, "Error:", cliSafeText(failure.Message))
	if failure.Recommendation != "" {
		fmt.Fprintln(r.stderr, cliSafeText(failure.Recommendation))
	}
	if failure.Detail != "" && !r.opts.quiet {
		fmt.Fprintln(r.stderr, "Detail:", cliSafeText(failure.Detail))
	}
}

type cliProgress struct {
	w         io.Writer
	quiet     bool
	tty       bool
	active    bool
	lastAt    time.Time
	lastStage string
}

func newCLIProgress(w io.Writer, quiet bool) *cliProgress {
	p := &cliProgress{w: w, quiet: quiet}
	if f, ok := w.(*os.File); ok {
		if info, err := f.Stat(); err == nil {
			p.tty = info.Mode()&os.ModeCharDevice != 0
		}
	}
	return p
}

func (p *cliProgress) update(prog engine.Progress) {
	if p == nil || p.quiet {
		return
	}
	now := time.Now()
	interval := time.Second
	if p.tty {
		interval = 200 * time.Millisecond
	}
	if p.active && prog.Stage == p.lastStage && now.Sub(p.lastAt) < interval && prog.Percent < 100 {
		return
	}
	label := "download"
	if prog.Stage == "processing" {
		label = "process"
	}
	line := fmt.Sprintf("[%s] %5.1f%%", label, prog.Percent)
	if prog.DownloadedBytes > 0 {
		line += " " + humanBytes(uint64(prog.DownloadedBytes))
		if prog.TotalBytes > 0 {
			line += " / " + humanBytes(uint64(prog.TotalBytes))
		}
	}
	if prog.Speed > 0 {
		line += " at " + humanBytes(uint64(prog.Speed)) + "/s"
	}
	if prog.ETA > 0 {
		line += " ETA " + cliDuration(float64(prog.ETA))
	}
	if p.tty {
		fmt.Fprintf(p.w, "\r%-100s", line)
	} else {
		fmt.Fprintln(p.w, line)
	}
	p.active = true
	p.lastAt = now
	p.lastStage = prog.Stage
}

func (p *cliProgress) finish() {
	if p == nil || p.quiet || !p.active {
		return
	}
	if p.tty {
		fmt.Fprintln(p.w)
	}
	p.active = false
}

func isLikelyCLIURL(arg string) bool {
	lower := strings.ToLower(strings.TrimSpace(arg))
	return strings.Contains(lower, "://") || strings.Contains(lower, ".") || strings.HasPrefix(lower, "localhost:")
}
