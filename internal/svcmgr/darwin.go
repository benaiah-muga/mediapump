//go:build darwin

package svcmgr

import (
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

const launchLabel = "dev.mediapump.daemon"

func plistPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "Library", "LaunchAgents", launchLabel+".plist"), nil
}

// Install writes a LaunchAgent and loads it for the current user.
func Install(binary, dataDir, addr string, autoPort bool) (string, error) {
	path, err := plistPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	args := []string{binary, "serve", "--data-dir", dataDir}
	if addr != "" {
		args = append(args, "--addr", addr)
	}
	if autoPort {
		args = append(args, "--auto-port")
	}
	args = append(args, "--no-open")
	var argXML strings.Builder
	for _, a := range args {
		argXML.WriteString("    <string>" + html.EscapeString(a) + "</string>\n")
	}
	logDir := filepath.Join(dataDir, "logs")
	_ = os.MkdirAll(logDir, 0o755)
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
%s  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, launchLabel, argXML.String(), html.EscapeString(filepath.Join(logDir, "daemon.out.log")), html.EscapeString(filepath.Join(logDir, "daemon.err.log")))
	if err := os.WriteFile(path, []byte(plist), 0o644); err != nil {
		return "", err
	}
	msg := "Wrote " + path + "\n"
	if _, err := exec.LookPath("launchctl"); err != nil {
		return msg, fmt.Errorf("launchctl isn't available. Load the plist manually through launchd")
	}
	domain := "gui/" + strconv.Itoa(os.Getuid())
	_ = exec.Command("launchctl", "bootout", domain, path).Run()
	if out, err := exec.Command("launchctl", "bootstrap", domain, path).CombinedOutput(); err != nil {
		return msg + strings.TrimSpace(string(out)), fmt.Errorf("launchctl bootstrap failed: %w. Run `launchctl bootstrap %s %s` after signing in to a desktop session", err, domain, path)
	}
	return msg + "Loaded LaunchAgent " + launchLabel + ". Mediapump now starts at login.", nil
}

// Uninstall unloads and removes the LaunchAgent.
func Uninstall() (string, error) {
	path, err := plistPath()
	if err != nil {
		return "", err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return "", fmt.Errorf("no Mediapump LaunchAgent is installed at %s", path)
	}
	if _, err := exec.LookPath("launchctl"); err == nil {
		_ = exec.Command("launchctl", "bootout", "gui/"+strconv.Itoa(os.Getuid()), path).Run()
	}
	if err := os.Remove(path); err != nil {
		return "", err
	}
	return "Removed " + path + ". The daemon is no longer started at login.", nil
}
