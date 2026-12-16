package library

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/png"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/benaiah-muga/mediapump/internal/config"
	"github.com/benaiah-muga/mediapump/internal/model"
	"github.com/benaiah-muga/mediapump/internal/store"
)

func writeTestPNG(t *testing.T, path string) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.Set(x, y, color.RGBA{R: 20, G: 80, B: 160, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestIngestImageAndDerivedRelationship(t *testing.T) {
	downloadDir := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(downloadDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	paths := config.Paths{DownloadDir: downloadDir, ThumbnailDir: filepath.Join(t.TempDir(), "thumbs")}
	service := New(st, paths, slog.New(slog.NewTextHandler(io.Discard, nil)))

	sourcePath := filepath.Join(downloadDir, "source.png")
	writeTestPNG(t, sourcePath)
	source, err := service.IngestExisting(context.Background(), sourcePath, downloadDir)
	if err != nil {
		t.Fatal(err)
	}
	if source.Kind != "image" || source.Width != 320 || source.Height != 180 || source.Container != "png" {
		t.Fatalf("source image = %+v", source)
	}
	if source.FormatLabel != "PNG" {
		t.Fatalf("image format label = %q, want PNG", source.FormatLabel)
	}

	derivedPath := filepath.Join(filepath.Dir(downloadDir), "edited.png")
	writeTestPNG(t, derivedPath)
	derived, err := service.IngestDerived(context.Background(), derivedPath, downloadDir, "Edited image", source.ID, "project-1", []string{"studio", "image"})
	if err != nil {
		t.Fatal(err)
	}
	if derived.Kind != "image" || derived.SourceFileID != source.ID || derived.ProjectID != "project-1" || derived.Title != "Edited image" {
		t.Fatalf("derived image = %+v", derived)
	}
	if !contains(derived.Tags, "studio") || !contains(derived.Tags, "image") {
		t.Fatalf("derived tags = %v", derived.Tags)
	}
	loaded, err := st.GetLibraryFile(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Kind != "image" || loaded.Width != 320 {
		t.Fatalf("stored source image = %+v", loaded)
	}
}

func contains(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

var _ = model.LibraryFile{}

func TestIngestExistingRejectsUnsupportedFiles(t *testing.T) {
	downloadDir := t.TempDir()
	st, err := store.Open(filepath.Join(t.TempDir(), "mediapump.db"), config.DefaultSettings(downloadDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	paths := config.Paths{DownloadDir: downloadDir, ThumbnailDir: filepath.Join(t.TempDir(), "thumbs")}
	service := New(st, paths, slog.New(slog.NewTextHandler(io.Discard, nil)))
	path := filepath.Join(downloadDir, "notes.txt")
	if err := os.WriteFile(path, []byte("not media"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := service.IngestExisting(context.Background(), path, downloadDir); err == nil {
		t.Fatal("IngestExisting accepted a text file")
	}
}
