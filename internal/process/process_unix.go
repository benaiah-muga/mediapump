//go:build !windows

package process

import (
	"os/exec"
	"syscall"
)

// Configure places the child in its own process group so a cancelled job can
// stop both the Rust engine and any FFmpeg child it started.
func Configure(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// Attach is a no-op on Unix because Configure already created the process group.
func Attach(cmd *exec.Cmd) error { return nil }

// Terminate signals the child process group. force sends SIGKILL.
func Terminate(cmd *exec.Cmd, force bool) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	sig := syscall.SIGINT
	if force {
		sig = syscall.SIGKILL
	}
	return syscall.Kill(-cmd.Process.Pid, sig)
}

// Release is a no-op on Unix.
func Release(cmd *exec.Cmd) {}
