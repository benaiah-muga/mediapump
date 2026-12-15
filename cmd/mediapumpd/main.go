// Command mediapumpd is Mediapump's persistent local media daemon.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gofrs/flock"

	"github.com/benaiah/mediapump/internal/app"
	"github.com/benaiah/mediapump/internal/config"
	"github.com/benaiah/mediapump/internal/engine"
	"github.com/benaiah/mediapump/internal/files"
	"github.com/benaiah/mediapump/internal/logging"
	"github.com/benaiah/mediapump/internal/security"
	"github.com/benaiah/mediapump/internal/store"
	"github.com/benaiah/mediapump/internal/svcmgr"
	"github.com/benaiah/mediapump/internal/version"
	"github.com/benaiah/mediapump/internal/webui"
)

type stringList []string

func (s *stringList) String() string { return strings.Join(*s, ",") }
func (s *stringList) Set(v string) error {
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			*s = append(*s, p)
		}
	}
	return nil
}

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return serve(nil)
	}
	switch args[0] {
	case "serve":
		return serve(args[1:])
	case "version", "--version", "-v":
		return printVersion()
	case "token":
		return token(args[1:])
	case "doctor":
		return doctor(args[1:])
	case "install-service":
		return installService(args[1:])
	case "uninstall-service":
		return uninstallService(args[1:])
	case "help", "--help", "-h":
		usage()
		return 0
	default:
		if strings.HasPrefix(args[0], "-") {
			return serve(args)
		}
		fmt.Fprintf(os.Stderr, "Unknown command %q.\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Mediapump daemon %s — local-first YouTube downloader and media library.

Usage:
  mediapumpd [serve] [flags]        Run the local daemon and serve the PWA (default)
  mediapumpd version                Print version information
  mediapumpd token [--data-dir D]   Print the API bearer token (keep it private)
  mediapumpd doctor                 Check the data folder, engine, FFmpeg, and port
  mediapumpd install-service        Start the daemon automatically at login
  mediapumpd uninstall-service      Remove automatic startup

Serve flags:
  --addr 127.0.0.1:8765             Loopback address to listen on
  --data-dir DIR                    Private data directory (database, logs, thumbnails)
  --download-dir DIR                Default download folder for a first run
  --web-dir DIR                     Serve a local PWA build instead of the embedded one
  --allowed-origin URL              Additional browser origin for development (repeatable)
  --allow-generic-urls              Experimental: send non-YouTube direct media links to yt-dlp
  --log-level debug|info|warn|error
  --open                            Open the PWA in your browser after startup

The PWA is served from the same loopback origin as the API. Open the printed URL and use
your browser's "Install app" action for a standalone window and OS application entry.
`, version.Version)
}

func printVersion() int {
	info := version.InfoForAPI()
	fmt.Printf("mediapumpd %s (commit %s, built %s)\nAPI v%d · %s · %s\n", info.Version, info.Commit, info.BuildDate, info.APIVersion, info.GoVersion, info.Platform)
	return 0
}

func defaultDataDirFlag(fs *flag.FlagSet) *string {
	return fs.String("data-dir", "", "data directory (default: platform data folder or MEDIAPUMP_DATA_DIR)")
}

func isLoopbackListenHost(host string) bool {
	host = strings.Trim(host, "[]")
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func validateAddr(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --addr %q: use host:port, for example 127.0.0.1:8765", addr)
	}
	if !isLoopbackListenHost(host) {
		return fmt.Errorf("Mediapump %s is local-only and only binds to loopback addresses (127.0.0.1, ::1, or localhost). Remote headless mode needs TLS and remote authentication and is intentionally not enabled in this release", version.Version)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("invalid port in --addr %q", addr)
	}
	return nil
}

func serve(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:8765", "loopback listen address")
	dataDir := defaultDataDirFlag(fs)
	downloadDir := fs.String("download-dir", "", "default download folder for a first run")
	webDir := fs.String("web-dir", "", "serve a local built PWA directory instead of the embedded assets")
	logLevel := fs.String("log-level", "info", "log level")
	allowGeneric := fs.Bool("allow-generic-urls", false, "experimental: allow direct generic media URLs")
	openBrowser := fs.Bool("open", false, "open the app in the default browser after startup")
	showVersion := fs.Bool("version", false, "print version and exit")
	var origins stringList
	fs.Var(&origins, "allowed-origin", "extra allowed browser origin for development")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		return printVersion()
	}
	if err := validateAddr(*addr); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 2
	}
	paths, err := config.ResolvePaths(*dataDir, *downloadDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	log, closeLog, err := logging.New(*logLevel, paths.DataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error: set up logging:", err)
		return 1
	}
	defer closeLog()
	logger := log.With("component", "daemon")

	lock := flock.New(filepath.Join(paths.DataDir, "daemon.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		logger.Error("acquire data directory lock", "err", err)
		return 1
	}
	if !locked {
		fmt.Fprintf(os.Stderr, "Another Mediapump daemon is already using %s.\nOpen the existing daemon in your browser, or stop it before starting a second one.\n", paths.DataDir)
		return 1
	}
	defer lock.Unlock()

	secrets, err := security.LoadOrCreateSecrets(paths.SecretsFile)
	if err != nil {
		logger.Error("load or create secrets", "err", err)
		return 1
	}

	var web http.Handler
	if strings.TrimSpace(*webDir) != "" {
		abs, err := filepath.Abs(*webDir)
		if err != nil {
			logger.Error("resolve web dir", "err", err)
			return 1
		}
		if info, err := os.Stat(abs); err != nil || !info.IsDir() {
			fmt.Fprintf(os.Stderr, "The --web-dir %q isn't a readable directory.\n", abs)
			return 1
		}
		web = webui.Handler(webui.Dir(abs))
	}

	// Bind before expensive initialization so a port collision fails quickly.
	listener, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Mediapump couldn't listen on %s: %v\n", *addr, err)
		fmt.Fprintln(os.Stderr, "If another Mediapump daemon is already running, open its URL instead. Otherwise choose another --addr, for example 127.0.0.1:8766.")
		return 1
	}
	defer listener.Close()
	actualAddr := listener.Addr().String()
	appURL := "http://" + actualAddr
	if host, _, _ := net.SplitHostPort(actualAddr); strings.Contains(host, ":") {
		appURL = "http://[" + host + "]:"
		_, port, _ := net.SplitHostPort(actualAddr)
		appURL += port
	}

	application, err := app.New(app.Options{
		Paths: paths, Secrets: secrets, Log: logger, Web: web,
		AllowGeneric: *allowGeneric, AllowedOrigins: origins,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Mediapump couldn't start: %v\n", err)
		return 1
	}

	rootCtx, cancelRoot := context.WithCancel(context.Background())
	defer cancelRoot()
	application.Start(rootCtx)

	httpServer := &http.Server{
		Handler: application.Handler(), ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 120 * time.Second,
		MaxHeaderBytes: 1 << 20,
	}
	httpServer.RegisterOnShutdown(application.CloseStreams)
	serverErr := make(chan error, 1)
	go func() {
		err := httpServer.Serve(listener)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
			return
		}
		serverErr <- nil
	}()

	logger.Info("Mediapump daemon started", "url", appURL, "dataDir", paths.DataDir, "downloadDir", paths.DownloadDir, "version", version.Version)
	fmt.Printf("\nMediapump is ready.\n  App:    %s\n  Data:   %s\n  Daemon: pid %d\n\nOpen the App URL in a Chromium-based browser and use \"Install app\" to add Mediapump to your computer. Closing the browser tab leaves downloads running in the daemon.\n\n", appURL, paths.DataDir, os.Getpid())
	if *openBrowser {
		openInBrowser(appURL)
	}

	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sigCh)

	select {
	case sig := <-sigCh:
		logger.Info("shutdown requested", "signal", sig.String())
	case err := <-serverErr:
		if err != nil {
			logger.Error("http server stopped", "err", err)
			application.Stop()
			return 1
		}
		application.Stop()
		return 0
	}

	application.CloseStreams()
	shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancelShutdown()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		logger.Warn("http shutdown timed out; closing remaining connections", "err", err)
		_ = httpServer.Close()
	}
	application.Stop()
	<-serverErr
	logger.Info("Mediapump daemon stopped")
	return 0
}

func token(args []string) int {
	fs := flag.NewFlagSet("token", flag.ContinueOnError)
	dataDir := defaultDataDirFlag(fs)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	paths, err := config.ResolvePaths(*dataDir, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	if _, err := os.Stat(paths.SecretsFile); err != nil {
		fmt.Fprintf(os.Stderr, "No API token exists yet at %s. Start the daemon once first.\n", paths.SecretsFile)
		return 1
	}
	secrets, err := security.LoadOrCreateSecrets(paths.SecretsFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	fmt.Println(secrets.APIToken)
	return 0
}

func doctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	dataDir := defaultDataDirFlag(fs)
	downloadDir := fs.String("download-dir", "", "download directory to check (first-run default)")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	paths, err := config.ResolvePaths(*dataDir, *downloadDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAIL  paths:", err)
		return 1
	}
	fmt.Printf("Mediapump doctor\nData folder:     %s\nDownload folder: %s\n\n", paths.DataDir, paths.DownloadDir)
	ok := true
	check := func(name string, pass bool, detail string) {
		status := "PASS"
		if !pass {
			status = "FAIL"
			ok = false
		}
		fmt.Printf("%s  %-16s %s\n", status, name, detail)
	}
	// Data directory writability.
	check("data folder", writable(paths.DataDir), paths.DataDir)
	check("download folder", writable(paths.DownloadDir), paths.DownloadDir)
	if free, total, err := files.DiskUsage(paths.DownloadDir); err == nil {
		detail := fmt.Sprintf("%s free of %s", humanBytes(free), humanBytes(total))
		fmt.Printf("INFO  %-16s %s\n", "disk", detail)
	}
	// Settings + schema are read from the real database so configured engine paths are tested.
	defaults := config.DefaultSettings(paths.DownloadDir)
	st, err := store.Open(paths.DatabaseFile, defaults)
	if err != nil {
		check("database", false, err.Error())
	} else {
		check("database", true, paths.DatabaseFile)
		settings, serr := st.GetSettings()
		if serr != nil {
			check("settings", false, serr.Error())
		} else {
			check("settings", true, "readable")
			diag := engine.NewYtDlp().Diagnostics(context.Background(), engine.ToolPaths{
				YtDlp: settings.Engine.YtDlpPath, FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath,
			})
			check("yt-dlp", diag.Engine.Available, toolDetail(diag.Engine))
			check("ffmpeg", diag.FFmpeg.Available, toolDetail(diag.FFmpeg))
			check("ffprobe", diag.FFprobe.Available, toolDetail(diag.FFprobe))
			fmt.Printf("INFO  %-16s yt-dlp path %q · FFmpeg path %q\n", "engine paths", settings.Engine.YtDlpPath, settings.Engine.FFmpegPath)
			fmt.Printf("INFO  %-16s cookies mode %q · concurrency %d\n", "downloads", settings.Access.Mode, settings.Downloads.ConcurrentDownloads)
		}
		st.Close()
	}
	// Is the default port already serving a Mediapump daemon?
	listener, lerr := net.Listen("tcp", "127.0.0.1:8765")
	if lerr == nil {
		listener.Close()
		fmt.Printf("INFO  %-16s 127.0.0.1:8765 is available\n", "port")
	} else {
		fmt.Printf("INFO  %-16s 127.0.0.1:8765 is busy (a daemon may already be running)\n", "port")
	}
	if !ok {
		fmt.Println("\nSome checks failed. Install yt-dlp and FFmpeg, or set their paths in Settings → Engine.")
		return 1
	}
	fmt.Println("\nAll critical checks passed.")
	return 0
}

func toolDetail(t engine.ToolInfo) string {
	if t.Available {
		return t.Version + " · " + t.Path
	}
	if t.Path == "" {
		return "not found"
	}
	return "not usable · " + t.Path
}

func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".mediapump-write-test-*")
	if err != nil {
		return false
	}
	name := f.Name()
	f.Close()
	_ = os.Remove(name)
	return true
}

func humanBytes(n uint64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := uint64(unit), 0
	for n/div >= unit && exp < 6 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

func installService(args []string) int {
	fs := flag.NewFlagSet("install-service", flag.ContinueOnError)
	dataDir := defaultDataDirFlag(fs)
	addr := fs.String("addr", "127.0.0.1:8765", "loopback listen address for the daemon")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if err := validateAddr(*addr); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	paths, err := config.ResolvePaths(*dataDir, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	binary, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error: find executable:", err)
		return 1
	}
	if resolved, err := filepath.EvalSymlinks(binary); err == nil {
		binary = resolved
	}
	msg, err := svcmgr.Install(binary, paths.DataDir, *addr)
	fmt.Print(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "\n", err)
		return 1
	}
	fmt.Println("\nMediapump will start at login. Open http://" + *addr + " to install the app in your browser.")
	return 0
}

func uninstallService(args []string) int {
	fs := flag.NewFlagSet("uninstall-service", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	msg, err := svcmgr.Uninstall()
	fmt.Print(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func openInBrowser(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}
