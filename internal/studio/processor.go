package studio

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/benaiah-muga/mediapump/internal/engine"
	"github.com/benaiah-muga/mediapump/internal/process"
)

type processorRequest struct {
	Operation string            `json:"operation"`
	Inputs    []string          `json:"inputs,omitempty"`
	Output    string            `json:"output,omitempty"`
	OutputDir string            `json:"outputDir,omitempty"`
	Config    json.RawMessage   `json:"config,omitempty"`
	Assets    map[string]string `json:"assets,omitempty"`
	FFmpeg    string            `json:"ffmpeg,omitempty"`
	FFprobe   string            `json:"ffprobe,omitempty"`
}

type processorEvent struct {
	Type     string          `json:"type"`
	Progress float64         `json:"progress"`
	Speed    string          `json:"speed"`
	Stage    string          `json:"stage"`
	Message  string          `json:"message"`
	Output   string          `json:"output"`
	Outputs  []string        `json:"outputs"`
	Metadata json.RawMessage `json:"metadata"`
	Peaks    []float32       `json:"peaks"`
	Detail   string          `json:"detail"`
}

type processorResult struct {
	Output   string
	Outputs  []string
	Metadata json.RawMessage
	Peaks    []float32
}

type processorError struct {
	Message string
	Detail  string
}

func (e *processorError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return e.Detail
}

// ResolveProcessor discovers the Rust sidecar from the environment, settings,
// the daemon directory, or PATH.
func ResolveProcessor(settingsPath string) string {
	if env := strings.TrimSpace(os.Getenv("MEDIAPUMP_PROCESSOR_PATH")); env != "" {
		if resolved := engine.ResolveTool(env, "mediapump-processor"); resolved != "" {
			if info, err := os.Stat(resolved); err == nil && !info.IsDir() {
				return resolved
			}
		}
	}
	if configured := strings.TrimSpace(settingsPath); configured != "" {
		if resolved := engine.ResolveTool(configured, "mediapump-processor"); resolved != "" {
			if info, err := os.Stat(resolved); err == nil && !info.IsDir() {
				return resolved
			}
		}
	}
	name := "mediapump-processor"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if executable, err := os.Executable(); err == nil {
		sibling := filepath.Join(filepath.Dir(executable), name)
		if info, err := os.Stat(sibling); err == nil && !info.IsDir() {
			return sibling
		}
	}
	if found, err := exec.LookPath("mediapump-processor"); err == nil {
		return found
	}
	return ""
}

func (s *Service) resolveProcessor(settingsPath string) string {
	return ResolveProcessor(settingsPath)
}

func runProcessor(ctx context.Context, processor string, request processorRequest, onProgress func(processorEvent)) (*processorResult, error) {
	if strings.TrimSpace(processor) == "" {
		return nil, errors.New("The Mediapump processing engine is not installed. Run `make build` and install the mediapump-processor binary beside mediapumpd.")
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(processor)
	process.Configure(cmd)
	cmd.Stdin = bytes.NewReader(payload)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("The Mediapump processing engine could not start: %w", err)
	}
	if err := process.Attach(cmd); err != nil {
		_ = process.Terminate(cmd, true)
		_ = cmd.Wait()
		process.Release(cmd)
		return nil, fmt.Errorf("The Mediapump processing engine could not be attached to a process job: %w", err)
	}
	waitDone := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = process.Terminate(cmd, false)
			select {
			case <-time.After(2 * time.Second):
				_ = process.Terminate(cmd, true)
			case <-waitDone:
			}
		case <-waitDone:
		}
	}()
	var result *processorResult
	var eventErr string
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var event processorEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			continue
		}
		switch event.Type {
		case "progress":
			if onProgress != nil {
				onProgress(event)
			}
		case "result":
			result = &processorResult{
				Output: event.Output, Outputs: event.Outputs, Metadata: event.Metadata, Peaks: event.Peaks,
			}
			if result.Output == "" && len(result.Outputs) > 0 {
				result.Output = result.Outputs[0]
			}
		case "error":
			if event.Message != "" {
				eventErr = event.Message
			} else {
				eventErr = event.Detail
			}
		}
	}
	scanErr := scanner.Err()
	// exec.Cmd.Wait closes StdoutPipe. Drain the pipe first so a fast process
	// cannot close it underneath the scanner.
	waitErr := cmd.Wait()
	process.Release(cmd)
	close(waitDone)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if scanErr != nil && eventErr == "" {
		eventErr = scanErr.Error()
	}
	detail := strings.TrimSpace(stderr.String())
	if eventErr != "" {
		return nil, &processorError{Message: eventErr, Detail: detail}
	}
	if waitErr != nil {
		return nil, &processorError{Message: "The processing engine stopped before the job finished.", Detail: detail}
	}
	if result == nil {
		return nil, &processorError{Message: "The processing engine finished without returning a result.", Detail: detail}
	}
	return result, nil
}

func processorPaths(ffmpeg, ffprobe string) (string, string) {
	return engine.ResolveTool(ffmpeg, "ffmpeg"), engine.ResolveTool(ffprobe, "ffprobe")
}

func (s *Service) processorRequest(settingsPath, ffmpeg, ffprobe string) (string, string, string) {
	return s.resolveProcessor(settingsPath), ffmpeg, ffprobe
}
