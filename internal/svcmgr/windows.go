//go:build windows

package svcmgr

import (
	"fmt"
	"os/exec"
	"strings"
)

// Install registers a per-user scheduled task that starts the daemon at login.
func Install(binary, dataDir, addr string, autoPort bool) (string, error) {
	if _, err := exec.LookPath("schtasks"); err != nil {
		return "", fmt.Errorf("schtasks isn't available. Create a shortcut to `%s serve --data-dir %q` in your Startup folder instead", binary, dataDir)
	}
	parts := []string{fmt.Sprintf(`"%s"`, binary), "serve", "--data-dir", fmt.Sprintf(`"%s"`, dataDir)}
	if addr != "" {
		parts = append(parts, "--addr", addr)
	}
	if autoPort {
		parts = append(parts, "--auto-port")
	}
	parts = append(parts, "--no-open")
	tr := strings.Join(parts, " ")
	cmd := exec.Command("schtasks", "/Create", "/TN", "Mediapump", "/TR", tr, "/SC", "ONLOGON", "/F")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("couldn't create the Mediapump scheduled task: %w. Create a shortcut in shell:startup to `%s serve --data-dir %q`", err, binary, dataDir)
	}
	return "Created the Mediapump scheduled task (starts at sign-in). Start it now with: schtasks /Run /TN Mediapump", nil
}

// Uninstall removes the per-user scheduled task.
func Uninstall() (string, error) {
	if _, err := exec.LookPath("schtasks"); err != nil {
		return "", fmt.Errorf("schtasks isn't available")
	}
	out, err := exec.Command("schtasks", "/Delete", "/TN", "Mediapump", "/F").CombinedOutput()
	if err != nil {
		return strings.TrimSpace(string(out)), fmt.Errorf("couldn't remove the Mediapump scheduled task: %w", err)
	}
	return "Removed the Mediapump scheduled task.", nil
}
