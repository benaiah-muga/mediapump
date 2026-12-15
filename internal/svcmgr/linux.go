//go:build linux

// Package svcmgr installs Mediapump's daemon to start at login on supported OSes.
package svcmgr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const unitName = "mediapump.service"

func configDir() (string, error) {
	if v := os.Getenv("XDG_CONFIG_HOME"); v != "" {
		return v, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config"), nil
}

func quoteSystemd(s string) string {
	return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
}

func systemdQuotePath(p string) string {
	if !strings.ContainsAny(p, " \t\"\\") {
		return p
	}
	return quoteSystemd(p)
}

func serviceExecStart(binary, dataDir, addr string, autoPort bool) string {
	parts := []string{systemdQuotePath(binary), "serve", "--data-dir", systemdQuotePath(dataDir)}
	if addr != "" {
		parts = append(parts, "--addr", systemdQuotePath(addr))
	}
	if autoPort {
		parts = append(parts, "--auto-port")
	}
	parts = append(parts, "--no-open")
	return strings.Join(parts, " ")
}

// Install writes a systemd --user unit and enables it.
func Install(binary, dataDir, addr string, autoPort bool) (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	unitDir := filepath.Join(dir, "systemd", "user")
	if err := os.MkdirAll(unitDir, 0o755); err != nil {
		return "", err
	}
	unitPath := filepath.Join(unitDir, unitName)
	execStart := serviceExecStart(binary, dataDir, addr, autoPort)
	unit := fmt.Sprintf(`[Unit]
Description=Mediapump local media daemon
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
ExecStart=%s
Restart=on-failure
RestartSec=3

[Install]
WantedBy=default.target
`, execStart)
	if err := os.WriteFile(unitPath, []byte(unit), 0o644); err != nil {
		return "", err
	}
	msg := "Wrote " + unitPath + "\n"
	if _, err := exec.LookPath("systemctl"); err != nil {
		return msg, fmt.Errorf("systemctl isn't available. Start the daemon from your desktop's autostart settings or run: mediapumpd serve --data-dir %q", dataDir)
	}
	run := func(args ...string) (string, error) {
		cmd := exec.Command("systemctl", append([]string{"--user"}, args...)...)
		out, err := cmd.CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	if out, err := run("daemon-reload"); err != nil {
		return msg + out, fmt.Errorf("systemctl --user daemon-reload failed: %w. Run `systemctl --user enable --now %s` after fixing your user session", err, unitName)
	}
	if out, err := run("enable", "--now", unitName); err != nil {
		return msg + out, fmt.Errorf("the unit was written, but enabling it failed: %w. Run `systemctl --user enable --now %s` manually", err, unitName)
	}
	msg += "Enabled systemd user service mediapump.service. Start it at login with: systemctl --user enable --now mediapump.service\n"
	return msg, nil
}

// Uninstall disables and removes the systemd user unit.
func Uninstall() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	unitPath := filepath.Join(dir, "systemd", "user", unitName)
	if _, err := os.Stat(unitPath); os.IsNotExist(err) {
		return "", fmt.Errorf("no Mediapump user service is installed at %s", unitPath)
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "disable", "--now", unitName).Run()
	}
	if err := os.Remove(unitPath); err != nil {
		return "", err
	}
	if _, err := exec.LookPath("systemctl"); err == nil {
		_ = exec.Command("systemctl", "--user", "daemon-reload").Run()
	}
	return "Removed " + unitPath + ". The daemon is no longer started at login.", nil
}
