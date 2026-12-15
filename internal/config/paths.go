package config

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Paths are the daemon-owned directories. Everything Mediapump stores lives here,
// except downloaded media which goes to Downloads.Directory.
type Paths struct {
	DataDir      string
	DownloadDir  string
	DatabaseFile string
	LogDir       string
	ThumbnailDir string
	CacheDir     string
	TempDir      string
	SecretsFile  string
	CookieFile   string
	PortFile     string
	OpenedFile   string
	ServiceName  string
}

// DefaultDataDir follows each platform's convention for application data.
func DefaultDataDir() string {
	if v := os.Getenv("MEDIAPUMP_DATA_DIR"); v != "" {
		return ExpandPath(v)
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Mediapump")
	case "windows":
		if v := os.Getenv("LOCALAPPDATA"); v != "" {
			return filepath.Join(v, "Mediapump")
		}
		return filepath.Join(home, "AppData", "Local", "Mediapump")
	default:
		if v := os.Getenv("XDG_DATA_HOME"); v != "" {
			return filepath.Join(v, "mediapump")
		}
		return filepath.Join(home, ".local", "share", "mediapump")
	}
}

// DefaultDownloadDir keeps downloads in a dedicated folder under Downloads.
func DefaultDownloadDir() string {
	if v := os.Getenv("MEDIAPUMP_DOWNLOAD_DIR"); v != "" {
		return ExpandPath(v)
	}
	home, _ := os.UserHomeDir()
	if v := os.Getenv("XDG_DOWNLOAD_DIR"); v != "" && runtime.GOOS == "linux" {
		return filepath.Join(v, "Mediapump")
	}
	return filepath.Join(home, "Downloads", "Mediapump")
}

// ResolvePaths fills in defaults, cleans paths, and creates the daemon directories.
func ResolvePaths(dataDir, downloadDir string) (Paths, error) {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	if downloadDir == "" {
		downloadDir = DefaultDownloadDir()
	}
	dataDir = ExpandPath(dataDir)
	downloadDir = ExpandPath(downloadDir)
	absData, err := filepath.Abs(dataDir)
	if err != nil {
		return Paths{}, err
	}
	absDownloads, err := filepath.Abs(downloadDir)
	if err != nil {
		return Paths{}, err
	}
	p := Paths{
		DataDir:      absData,
		DownloadDir:  absDownloads,
		DatabaseFile: filepath.Join(absData, "mediapump.db"),
		LogDir:       filepath.Join(absData, "logs"),
		ThumbnailDir: filepath.Join(absData, "thumbnails"),
		CacheDir:     filepath.Join(absData, "cache"),
		TempDir:      filepath.Join(absData, "tmp"),
		SecretsFile:  filepath.Join(absData, "secrets.json"),
		CookieFile:   filepath.Join(absData, "cookies.txt"),
		PortFile:     filepath.Join(absData, "port"),
		OpenedFile:   filepath.Join(absData, "first-run-opened"),
		ServiceName:  "mediapump",
	}
	for _, dir := range []string{p.DataDir, p.LogDir, p.ThumbnailDir, p.CacheDir, p.TempDir, absDownloads} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return Paths{}, fmt.Errorf("create directory %s: %w", dir, err)
		}
	}
	if err := os.Chmod(p.DataDir, 0o700); err != nil && runtime.GOOS != "windows" {
		return Paths{}, fmt.Errorf("secure data directory: %w", err)
	}
	return p, nil
}
