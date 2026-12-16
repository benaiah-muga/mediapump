// Package version carries build identity injected through -ldflags.
package version

import "runtime"

var (
	Version = "0.2.2"
	Commit  = "dev"
	Date    = "unknown"
)

// Info is returned by /api/v1/health and diagnostics.
type Info struct {
	Name       string `json:"name"`
	Version    string `json:"version"`
	Commit     string `json:"commit"`
	BuildDate  string `json:"buildDate"`
	APIVersion int    `json:"apiVersion"`
	GoVersion  string `json:"goVersion"`
	Platform   string `json:"platform"`
}

func InfoForAPI() Info {
	return Info{
		Name:       "Mediapump",
		Version:    Version,
		Commit:     Commit,
		BuildDate:  Date,
		APIVersion: 1,
		GoVersion:  runtime.Version(),
		Platform:   runtime.GOOS + "/" + runtime.GOARCH,
	}
}
