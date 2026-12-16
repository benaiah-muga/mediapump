package studio

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestReserveFinalPathIsAtomic(t *testing.T) {
	dir := t.TempDir()
	const workers = 8
	finals := make(chan string, workers)
	reservations := make(chan string, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			final, reservation, err := reserveFinalPath(dir, "clip", "png")
			if err != nil {
				t.Errorf("reserveFinalPath: %v", err)
				return
			}
			finals <- final
			reservations <- reservation
		}()
	}
	wg.Wait()
	close(finals)
	close(reservations)
	seen := map[string]bool{}
	for final := range finals {
		if seen[final] {
			t.Fatalf("duplicate reserved path: %s", final)
		}
		seen[final] = true
	}
	for reservation := range reservations {
		if err := os.Remove(reservation); err != nil {
			t.Fatalf("remove reservation: %v", err)
		}
	}
	if len(seen) != workers {
		t.Fatalf("reserved %d paths, want %d", len(seen), workers)
	}
}

func TestPublishOutputsDoesNotOverwrite(t *testing.T) {
	service := &Service{}
	outDir := t.TempDir()
	publish := func(content string) string {
		t.Helper()
		tempDir, err := os.MkdirTemp(outDir, ".mediapump-job-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(tempDir) })
		source := filepath.Join(tempDir, "clip.png")
		if err := os.WriteFile(source, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		plan := &jobPlan{
			outDir: outDir, tempDir: tempDir, title: "clip", operation: "image_edit",
			finalSingle: filepath.Join(outDir, "clip.png"), tempSingle: source,
		}
		finals, err := service.publishOutputs(plan, &processorResult{Output: source})
		if err != nil {
			t.Fatal(err)
		}
		if len(finals) != 1 {
			t.Fatalf("outputs = %v", finals)
		}
		return finals[0]
	}
	first := publish("first")
	second := publish("second")
	if first == second {
		t.Fatalf("both jobs published to %s", first)
	}
	firstData, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	secondData, err := os.ReadFile(second)
	if err != nil {
		t.Fatal(err)
	}
	if string(firstData) != "first" || string(secondData) != "second" {
		t.Fatalf("published contents = %q and %q", firstData, secondData)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == ".reserve" {
			t.Fatalf("reservation file was left behind: %s", entry.Name())
		}
	}
}

func TestPublishOutputsRejectsStagingEscape(t *testing.T) {
	service := &Service{}
	outDir := t.TempDir()
	tempDir, err := os.MkdirTemp(outDir, ".mediapump-job-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(tempDir) })
	outside := filepath.Join(t.TempDir(), "outside.png")
	if err := os.WriteFile(outside, []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	plan := &jobPlan{
		outDir: outDir, tempDir: tempDir, title: "clip", operation: "image_edit",
		finalSingle: filepath.Join(outDir, "clip.png"), tempSingle: filepath.Join(tempDir, "missing.png"),
	}
	if _, err := service.publishOutputs(plan, &processorResult{Output: outside}); err == nil {
		t.Fatal("publishOutputs accepted a path outside the staging folder")
	}
	if _, err := os.Stat(filepath.Join(outDir, "clip.png")); !os.IsNotExist(err) {
		t.Fatalf("escaped output was moved: %v", err)
	}
}

func TestImageBatchSourcesFollowInputOrder(t *testing.T) {
	plan := &jobPlan{operation: "image_batch", sourceFileID: "first", inputFileIDs: []string{"first", "second", "third"}}
	for index, want := range []string{"first", "second", "third"} {
		if got := plan.sourceForOutput(index); got != want {
			t.Fatalf("sourceForOutput(%d) = %q, want %q", index, got, want)
		}
	}
	if got := plan.sourceForOutput(9); got != "first" {
		t.Fatalf("sourceForOutput out of range = %q", got)
	}
}
