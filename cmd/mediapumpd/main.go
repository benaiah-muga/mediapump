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

	"github.com/benaiah-muga/mediapump/internal/app"
	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/files"
	"github.com/benaiah-muga/mediapump/internal/logging"
	"github.com/benaiah-muga/mediapump/internal/ports"
	"github.com/benaiah-muga/mediapump/internal/security"
	"github.com/benaiah-muga/mediapump/internal/store"
	"github.com/benaiah-muga/mediapump/internal/studio"
	"github.com/benaiah-muga/mediapump/internal/svcmgr"
	"github.com/benaiah-muga/mediapump/internal/version"
	"github.com/benaiah-muga/mediapump/internal/webui"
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
	case "download", "dl":
		return download(args[1:])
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
		if isLikelyCLIURL(args[0]) {
			return download(args)
		}
		fmt.Fprintf(os.Stderr, "Unknown command %q.\n\n", args[0])
		usage()
		return 2
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `Mediapump daemon %s: local-first YouTube, TikTok, and Instagram downloader and media library.

Usage:
  mediapumpd [serve] [flags]        Run the local daemon and serve the PWA (default)
  mediapumpd download [flags] URL   Download media directly (see download --help)
  mediapumpd URL [URL ...]          Shortcut for download
  mediapumpd version                Print version information
  mediapumpd token [--data-dir D]   Print the API bearer token (keep it private)
  mediapumpd doctor                 Check the data folder, FFmpeg, FFprobe, Rust processor, and port
  mediapumpd install-service        Start the daemon automatically at login
  mediapumpd uninstall-service      Remove automatic startup

Serve flags:
  --addr ADDR                       Loopback address. Defaults to MEDIAPUMP_ADDR or the last
                                    selected port, then 127.0.0.1:8787
  --auto-port                       With an explicit --addr or MEDIAPUMP_ADDR, try nearby free
                                    loopback ports when the address is busy. Without an
                                    explicit address, Mediapump already falls back.
  --data-dir DIR                    Private data directory (database, logs, thumbnails)
  --download-dir DIR                Default download folder for a first run
  --web-dir DIR                     Serve a local PWA build instead of the embedded one
  --allowed-origin URL              Additional browser origin for development (repeatable)
  --allow-generic-urls              Allow arbitrary direct media URLs and pages that expose
                                    Open Graph video metadata
  --log-level debug|info|warn|error
  --open                            Open the PWA in your browser after startup
  --no-open                         Never open the browser automatically

The PWA is served from the same loopback origin as the API. The first successful startup
opens the app in a browser when a desktop session is available. Until it is installed as a
standalone app, Mediapump shows an install invitation that opens your browser's install
instructions.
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

func resolveListenAddress(flagAddr, portFile string) (string, bool) {
	if v := strings.TrimSpace(flagAddr); v != "" {
		return v, true
	}
	if v := strings.TrimSpace(os.Getenv("MEDIAPUMP_ADDR")); v != "" {
		return v, true
	}
	if port, ok := ports.ReadSavedPort(portFile); ok {
		return net.JoinHostPort(ports.DefaultHost, strconv.Itoa(port)), false
	}
	return ports.DefaultAddr, false
}

func canOpenDesktop() bool {
	switch runtime.GOOS {
	case "windows", "darwin":
		return true
	default:
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
}

func serve(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "", "loopback listen address (default: MEDIAPUMP_ADDR, the saved port, or 127.0.0.1:8787)")
	autoPort := fs.Bool("auto-port", false, "with an explicit --addr or MEDIAPUMP_ADDR, use nearby free loopback ports when the address is busy")
	dataDir := defaultDataDirFlag(fs)
	downloadDir := fs.String("download-dir", "", "default download folder for a first run")
	webDir := fs.String("web-dir", "", "serve a local built PWA directory instead of the embedded assets")
	logLevel := fs.String("log-level", "info", "log level")
	allowGeneric := fs.Bool("allow-generic-urls", false, "allow arbitrary direct media URLs and pages with Open Graph video metadata")
	openBrowser := fs.Bool("open", false, "open the app in the default browser after startup")
	noOpen := fs.Bool("no-open", false, "never open the browser automatically")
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
	if *openBrowser && *noOpen {
		fmt.Fprintln(os.Stderr, "Error: choose either --open or --no-open, not both.")
		return 2
	}
	paths, err := config.ResolvePaths(*dataDir, *downloadDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	preferred, explicitAddress := resolveListenAddress(*addr, paths.PortFile)
	if err := ports.Validate(preferred); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 2
	}
	allowFallback := !explicitAddress || *autoPort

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

	listener, actualAddr, fellBack, err := ports.Listen(preferred, allowFallback)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Mediapump couldn't listen on %s: %v\n", preferred, err)
		if allowFallback {
			fmt.Fprintln(os.Stderr, "No nearby loopback port was available. Choose another --addr, or free a port and try again.")
		} else {
			fmt.Fprintln(os.Stderr, "That address is in use. Pass --auto-port to try nearby ports, or choose another --addr such as 127.0.0.1:8788.")
		}
		return 1
	}
	defer listener.Close()
	if fellBack {
		fmt.Fprintf(os.Stderr, "Port %s is busy. Mediapump is using %s instead.\n", preferred, actualAddr)
	}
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
	fmt.Printf("\nMediapump is ready.\n  App:    %s\n  Data:   %s\n  Daemon: pid %d\n\nOpen the app in a Chromium-based browser. Closing the browser tab leaves downloads running in the daemon.\n\n", appURL, paths.DataDir, os.Getpid())

	if !explicitAddress {
		if port := ports.PortFromAddr(actualAddr); port > 0 {
			if err := ports.WriteSavedPort(paths.PortFile, port); err != nil {
				logger.Warn("save selected port", "err", err)
			}
		}
	}

	opened := false
	if *openBrowser {
		opened = openInBrowser(appURL)
	} else if !*noOpen && canOpenDesktop() {
		if _, statErr := os.Stat(paths.OpenedFile); errors.Is(statErr, os.ErrNotExist) {
			opened = openInBrowser(appURL)
		}
	}
	if opened {
		if err := os.WriteFile(paths.OpenedFile, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o600); err != nil {
			logger.Warn("record first browser open", "err", err)
		}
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
	check("data folder", writable(paths.DataDir), paths.DataDir)
	check("download folder", writable(paths.DownloadDir), paths.DownloadDir)
	if free, total, err := files.DiskUsage(paths.DownloadDir); err == nil {
		detail := fmt.Sprintf("%s free of %s", humanBytes(free), humanBytes(total))
		fmt.Printf("INFO  %-16s %s\n", "disk", detail)
	}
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
			diag := engine.NewNative().Diagnostics(context.Background(), engine.ToolPaths{
				FFmpeg: settings.Engine.FFmpegPath, FFprobe: settings.Engine.FFprobePath,
			})
			check("engine", diag.Engine.Available, toolDetail(diag.Engine))
			check("ffmpeg", diag.FFmpeg.Available, toolDetail(diag.FFmpeg))
			check("ffprobe", diag.FFprobe.Available, toolDetail(diag.FFprobe))
			processorPath := studio.ResolveProcessor(settings.Engine.ProcessorPath)
			processor := engine.ToolInfo{Name: "mediapump-processor", Path: processorPath}
			if processorPath != "" {
				cctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				out, verr := exec.CommandContext(cctx, processorPath, "--version").Output()
				cancel()
				if verr == nil {
					processor.Available = true
					processor.Version = strings.TrimSpace(string(out))
				}
			}
			check("processor", processor.Available, toolDetail(processor))
			fmt.Printf("INFO  %-16s FFmpeg path %q, FFprobe path %q\n", "engine paths", settings.Engine.FFmpegPath, settings.Engine.FFprobePath)
			fmt.Printf("INFO  %-16s processor path %q\n", "studio engine", processorPath)
			fmt.Printf("INFO  %-16s cookies mode %q, concurrency %d\n", "downloads", settings.Access.Mode, settings.Downloads.ConcurrentDownloads)
		}
		st.Close()
	}
	preferred, explicitAddress := resolveListenAddress("", paths.PortFile)
	if err := ports.Validate(preferred); err != nil {
		fmt.Printf("INFO  %-16s %v\n", "port", err)
	} else if listener, _, _, lerr := ports.Listen(preferred, false); lerr == nil {
		listener.Close()
		fmt.Printf("INFO  %-16s %s is available\n", "port", preferred)
	} else {
		fmt.Printf("INFO  %-16s %s is busy (another daemon or application may own it)\n", "port", preferred)
		if !explicitAddress {
			if alternative, aerr := ports.PickAvailable(preferred, true); aerr == nil {
				fmt.Printf("INFO  %-16s automatic mode will use %s\n", "fallback", alternative)
			}
		}
	}
	if !ok {
		fmt.Println("\nSome checks failed. Install FFmpeg, FFprobe, and the Mediapump Rust processor, or set their paths in Settings -> Engine.")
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
	addr := fs.String("addr", "", "loopback listen address for the daemon")
	autoPort := fs.Bool("auto-port", false, "with an explicit address, use the next free loopback port when the address is busy")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	paths, err := config.ResolvePaths(*dataDir, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	preferred, explicitAddress := resolveListenAddress(*addr, paths.PortFile)
	if err := ports.Validate(preferred); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	allowFallback := !explicitAddress || *autoPort
	listener, actualAddr, fellBack, err := ports.Listen(preferred, allowFallback)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: Mediapump couldn't reserve %s: %v\n", preferred, err)
		if allowFallback {
			fmt.Fprintln(os.Stderr, "No nearby loopback port was available. Free a port or choose another --addr.")
		} else {
			fmt.Fprintln(os.Stderr, "Choose another --addr or pass --auto-port to try nearby ports.")
		}
		return 1
	}
	_ = listener.Close()
	if fellBack {
		fmt.Fprintf(os.Stderr, "Port %s is busy. The service will use %s.\n", preferred, actualAddr)
	}
	if !explicitAddress {
		if port := ports.PortFromAddr(actualAddr); port > 0 {
			if err := ports.WriteSavedPort(paths.PortFile, port); err != nil {
				fmt.Fprintln(os.Stderr, "Warning: could not save the selected port:", err)
			}
		}
	}
	serviceAddr := ""
	if explicitAddress {
		serviceAddr = preferred
	}
	binary, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error: find executable:", err)
		return 1
	}
	if resolved, err := filepath.EvalSymlinks(binary); err == nil {
		binary = resolved
	}
	msg, err := svcmgr.Install(binary, paths.DataDir, serviceAddr, explicitAddress && allowFallback)
	fmt.Print(msg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "\n", err)
		return 1
	}
	target := actualAddr
	if explicitAddress {
		target = preferred
	}
	fmt.Println("\nMediapump will start at login. Open http://" + target + " to use the app, then use its Install button.")
	if explicitAddress {
		fmt.Println("The service uses your configured address and can move to the next free loopback port when --auto-port was enabled.")
	} else {
		fmt.Println("The service reads the saved port and moves to the next free loopback port if it becomes occupied.")
	}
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

func openInBrowser(url string) bool {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err == nil
	case <-time.After(2 * time.Second):
		// A browser or launcher that is still running is treated as started.
		return true
	}
}
