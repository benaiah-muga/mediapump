// Package ports chooses loopback listener addresses for the local daemon.
package ports

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	DefaultHost = "127.0.0.1"
	DefaultPort = 8787
	DefaultAddr = "127.0.0.1:8787"
	ScanCount   = 12
)

// IsLoopbackHost reports whether host is one of the allowed local hosts.
func IsLoopbackHost(host string) bool {
	host = strings.Trim(host, "[]")
	switch strings.ToLower(host) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

// Validate checks that addr is a loopback host and a valid port.
func Validate(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("invalid --addr %q: use host:port, for example %s", addr, DefaultAddr)
	}
	if !IsLoopbackHost(host) {
		return errors.New("Mediapump is local-only and only binds to loopback addresses (127.0.0.1, ::1, or localhost). Remote mode is intentionally not enabled in this release")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("invalid port in --addr %q", addr)
	}
	return nil
}

// Listen binds preferred. When allowFallback is true and the port is busy, it
// scans the next ScanCount ports on the same loopback host, then asks the OS for
// an ephemeral port as a final safety net.
func Listen(preferred string, allowFallback bool) (net.Listener, string, bool, error) {
	if err := Validate(preferred); err != nil {
		return nil, "", false, err
	}
	host, portText, err := net.SplitHostPort(preferred)
	if err != nil {
		return nil, "", false, err
	}
	port, _ := strconv.Atoi(portText)
	listener, err := net.Listen("tcp", preferred)
	if err == nil {
		return listener, listener.Addr().String(), false, nil
	}
	if !allowFallback || port == 0 {
		return nil, "", false, err
	}
	for candidate := port + 1; candidate <= port+ScanCount && candidate <= 65535; candidate++ {
		addr := net.JoinHostPort(host, strconv.Itoa(candidate))
		next, listenErr := net.Listen("tcp", addr)
		if listenErr == nil {
			return next, next.Addr().String(), true, nil
		}
	}
	addr := net.JoinHostPort(host, "0")
	next, fallbackErr := net.Listen("tcp", addr)
	if fallbackErr == nil {
		return next, next.Addr().String(), true, nil
	}
	return nil, "", false, err
}

// PickAvailable returns a free address without keeping it bound.
func PickAvailable(preferred string, allowFallback bool) (string, error) {
	listener, addr, _, err := Listen(preferred, allowFallback)
	if err != nil {
		return "", err
	}
	_ = listener.Close()
	return addr, nil
}

// ReadSavedPort reads the last automatically selected port. Invalid or missing
// files are ignored by callers.
func ReadSavedPort(path string) (int, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return n, true
}

// WriteSavedPort atomically stores the selected port.
func WriteSavedPort(path string, port int) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid port %d", port)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".port-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(strconv.Itoa(port) + "\n"); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

// PortFromAddr extracts a numeric port from an address.
func PortFromAddr(addr string) int {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}
