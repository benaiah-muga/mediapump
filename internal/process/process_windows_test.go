//go:build windows

package process

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestProcessTreeHelper(t *testing.T) {
	mode := os.Getenv("MEDIAPUMP_PROCESS_HELPER")
	if mode == "" {
		return
	}
	if mode == "child" {
		time.Sleep(2 * time.Second)
		_ = os.WriteFile(os.Getenv("MEDIAPUMP_MARKER"), []byte("child survived"), 0o644)
		time.Sleep(60 * time.Second)
		os.Exit(0)
	}
	child := exec.Command(os.Args[0], "-test.run=TestProcessTreeHelper")
	child.Env = append(os.Environ(), "MEDIAPUMP_PROCESS_HELPER=child")
	if err := child.Start(); err != nil {
		os.Exit(2)
	}
	if err := os.WriteFile(os.Getenv("MEDIAPUMP_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0o644); err != nil {
		os.Exit(3)
	}
	time.Sleep(60 * time.Second)
	os.Exit(0)
}

func TestTerminateKillsChildTree(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	marker := filepath.Join(dir, "child.marker")
	cmd := exec.Command(os.Args[0], "-test.run=TestProcessTreeHelper")
	cmd.Env = append(os.Environ(),
		"MEDIAPUMP_PROCESS_HELPER=parent",
		"MEDIAPUMP_PID="+pidFile,
		"MEDIAPUMP_MARKER="+marker,
	)
	Configure(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := Attach(cmd); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if info, err := os.Stat(pidFile); err == nil && info.Size() > 0 {
			break
		}
		if time.Now().After(deadline) {
			_ = Terminate(cmd, true)
			_ = cmd.Wait()
			Release(cmd)
			t.Fatal("the parent helper did not start a child")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := Terminate(cmd, true); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	Release(cmd)
	time.Sleep(3 * time.Second)
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("the child process outlived its Job Object")
	}
}
