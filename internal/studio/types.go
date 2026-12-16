// Package studio runs Mediapump's shared processing queue through the Rust
// mediapump-processor engine. Database rows and the public job API extend the
// original conversions table so downloads, conversions, image edits, and editor
// exports share one persistent queue.
package studio

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type TargetSpec struct {
	Kind     string `json:"kind"`
	Ext      string `json:"ext"`
	Lossless bool   `json:"lossless"`
}

var targetSpecs = map[string]TargetSpec{
	"mp4":  {Kind: "video", Ext: "mp4"},
	"webm": {Kind: "video", Ext: "webm"},
	"mkv":  {Kind: "video", Ext: "mkv"},
	"mov":  {Kind: "video", Ext: "mov"},
	"avi":  {Kind: "video", Ext: "avi"},
	"wmv":  {Kind: "video", Ext: "wmv"},
	"flv":  {Kind: "video", Ext: "flv"},
	"mpeg": {Kind: "video", Ext: "mpeg"},
	"gif":  {Kind: "video", Ext: "gif"},
	"mp3":  {Kind: "audio", Ext: "mp3"},
	"m4a":  {Kind: "audio", Ext: "m4a"},
	"wav":  {Kind: "audio", Ext: "wav", Lossless: true},
	"flac": {Kind: "audio", Ext: "flac", Lossless: true},
	"opus": {Kind: "audio", Ext: "opus"},
	"ogg":  {Kind: "audio", Ext: "ogg"},
	"aac":  {Kind: "audio", Ext: "aac"},
	"aiff": {Kind: "audio", Ext: "aiff", Lossless: true},
	"wma":  {Kind: "audio", Ext: "wma"},
	"jpg":  {Kind: "image", Ext: "jpg"},
	"jpeg": {Kind: "image", Ext: "jpg"},
	"png":  {Kind: "image", Ext: "png"},
	"webp": {Kind: "image", Ext: "webp"},
	"avif": {Kind: "image", Ext: "avif"},
	"bmp":  {Kind: "image", Ext: "bmp"},
	"tiff": {Kind: "image", Ext: "tiff"},
	"ico":  {Kind: "image", Ext: "ico"},
}

// TargetFormats describes supported conversion outputs for the API.
func TargetFormats() map[string]TargetSpec { return targetSpecs }

func lookupTargetFormat(format string) (TargetSpec, bool) {
	spec, ok := targetSpecs[strings.ToLower(strings.TrimSpace(format))]
	return spec, ok
}

// Params is the original video/audio converter request shape.
type Params struct {
	FileID          string `json:"fileId"`
	TargetFormat    string `json:"targetFormat"`
	Mode            string `json:"mode"`
	BitrateKbps     int    `json:"bitrateKbps"`
	MaxHeight       int    `json:"maxHeight"`
	OutputDirectory string `json:"outputDirectory"`
	OutputRoot      string `json:"outputRoot,omitempty"`
}

// JobParams is the generic shared processing request.
type JobParams struct {
	Operation       string          `json:"operation"`
	FileIDs         []string        `json:"fileIds"`
	ProjectID       string          `json:"projectId"`
	Config          json.RawMessage `json:"config"`
	OutputRoot      string          `json:"outputRoot"`
	OutputDirectory string          `json:"outputDirectory"`
	Priority        int             `json:"priority"`
	Title           string          `json:"title"`
	MaxAttempts     int             `json:"maxAttempts"`
}

var ErrInvalidState = errors.New("the processing job is not in a state that allows that action")

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

func validation(format string, args ...any) error {
	return &ValidationError{Message: fmt.Sprintf(format, args...)}
}

var allowedOperations = map[string]bool{
	"convert":          true,
	"image_edit":       true,
	"image_batch":      true,
	"image_collage":    true,
	"image_gif_frames": true,
	"extract_frames":   true,
	"video_export":     true,
	"audio_export":     true,
}

var defaultOutputDirs = map[string]string{
	"image_edit":       "Studio/Images",
	"image_batch":      "Studio/Images",
	"image_collage":    "Studio/Images",
	"image_gif_frames": "Studio/Images",
	"extract_frames":   "Studio/Frames",
	"video_export":     "Studio/Projects",
	"audio_export":     "Studio/Projects",
}
