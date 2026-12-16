// Package model holds the domain types shared by Mediapump's daemon packages.
package model

import "encoding/json"

const (
	AppName    = "Mediapump"
	APIVersion = 1
)

// Job statuses. Terminal jobs are completed, failed, or cancelled.
type JobStatus string

const (
	JobQueued      JobStatus = "queued"
	JobAnalyzing   JobStatus = "analyzing"
	JobDownloading JobStatus = "downloading"
	JobProcessing  JobStatus = "processing"
	JobPaused      JobStatus = "paused"
	JobCompleted   JobStatus = "completed"
	JobFailed      JobStatus = "failed"
	JobCancelled   JobStatus = "cancelled"
)

func (s JobStatus) Terminal() bool {
	return s == JobCompleted || s == JobFailed || s == JobCancelled
}

type SmartRule struct {
	Enabled            bool   `json:"enabled"`
	MaxFilesizeMB      int    `json:"maxFilesizeMB"`
	MaxHeight          int    `json:"maxHeight"`
	PreferredCodec     string `json:"preferredCodec"`
	PreferredContainer string `json:"preferredContainer"`
}

// JobRequest is the fully described download. The queue snapshots resolved profile
// and settings values into it so later configuration edits do not mutate queued work.
type JobRequest struct {
	URL              string     `json:"url"`
	VideoID          string     `json:"videoId,omitempty"`
	Title            string     `json:"title,omitempty"`
	Uploader         string     `json:"uploader,omitempty"`
	Thumbnail        string     `json:"thumbnail,omitempty"`
	Duration         float64    `json:"duration,omitempty"`
	UploadDate       string     `json:"uploadDate,omitempty"`
	PlaylistID       string     `json:"playlistId,omitempty"`
	PlaylistTitle    string     `json:"playlistTitle,omitempty"`
	PlaylistItemID   string     `json:"playlistItemId,omitempty"`
	ChannelVideoID   string     `json:"channelVideoId,omitempty"`
	ProfileID        string     `json:"profileId,omitempty"`
	Category         string     `json:"category,omitempty"`
	FormatID         string     `json:"formatId,omitempty"`
	FormatHasVideo   bool       `json:"formatHasVideo"`
	FormatHasAudio   bool       `json:"formatHasAudio"`
	FormatLabel      string     `json:"formatLabel,omitempty"`
	Quality          string     `json:"quality"`   // best, 2160, 1440, 1080, 720, 480, 360, custom number, or smart
	Container        string     `json:"container"` // mp4, webm, mkv, original
	VideoOnly        bool       `json:"videoOnly"`
	AudioOnly        bool       `json:"audioOnly"`
	AudioFormat      string     `json:"audioFormat"` // mp3, m4a, wav, flac, opus, original
	AudioBitrate     int        `json:"audioBitrate"`
	VideoCodec       string     `json:"videoCodec"` // any, h264, vp9, av1
	AudioCodec       string     `json:"audioCodec"` // any, m4a, opus
	Subtitles        []string   `json:"subtitles"`
	AutoSubtitles    bool       `json:"autoSubtitles"`
	EmbedSubtitles   bool       `json:"embedSubtitles"`
	WriteSubtitles   bool       `json:"writeSubtitles"`
	EmbedThumbnail   bool       `json:"embedThumbnail"`
	EmbedMetadata    bool       `json:"embedMetadata"`
	WriteThumbnail   bool       `json:"writeThumbnail"`
	WriteInfoJSON    bool       `json:"writeInfoJson"`
	FilenameTemplate string     `json:"filenameTemplate"`
	Destination      string     `json:"destination"`
	OutputRoot       string     `json:"outputRoot,omitempty"`
	FlatOutput       bool       `json:"flatOutput,omitempty"`
	Organization     []string   `json:"organization"`
	Smart            *SmartRule `json:"smart,omitempty"`
	Priority         int        `json:"priority"`
	ScheduledAt      string     `json:"scheduledAt,omitempty"`
	AllowDuplicate   bool       `json:"allowDuplicate"`
	ApplyProfile     bool       `json:"applyProfile,omitempty"`
}

type Job struct {
	ID              string     `json:"id"`
	URL             string     `json:"url"`
	VideoID         string     `json:"videoId,omitempty"`
	Type            string     `json:"type"`
	Title           string     `json:"title"`
	Uploader        string     `json:"uploader"`
	Thumbnail       string     `json:"thumbnail"`
	Duration        float64    `json:"duration"`
	PlaylistID      string     `json:"playlistId,omitempty"`
	PlaylistTitle   string     `json:"playlistTitle,omitempty"`
	PlaylistItemID  string     `json:"playlistItemId,omitempty"`
	ProfileID       string     `json:"profileId,omitempty"`
	Request         JobRequest `json:"request"`
	Status          JobStatus  `json:"status"`
	QueueOrder      int        `json:"queueOrder"`
	Priority        int        `json:"priority"`
	Progress        float64    `json:"progress"`
	Speed           float64    `json:"speed"`
	ETA             int        `json:"eta"`
	DownloadedBytes int64      `json:"downloadedBytes"`
	TotalBytes      int64      `json:"totalBytes"`
	Stage           string     `json:"stage"`
	ErrorCode       string     `json:"errorCode,omitempty"`
	ErrorMessage    string     `json:"errorMessage,omitempty"`
	ErrorDetail     string     `json:"errorDetail,omitempty"`
	Recommendation  string     `json:"recommendation,omitempty"`
	Attempts        int        `json:"attempts"`
	MaxAttempts     int        `json:"maxAttempts"`
	ScheduledAt     string     `json:"scheduledAt,omitempty"`
	StartedAt       string     `json:"startedAt,omitempty"`
	FinishedAt      string     `json:"finishedAt,omitempty"`
	OutputPath      string     `json:"outputPath,omitempty"`
	FileID          string     `json:"fileId,omitempty"`
	CreatedAt       string     `json:"createdAt"`
	UpdatedAt       string     `json:"updatedAt"`
}

type DownloadProfile struct {
	ID          string        `json:"id"`
	Name        string        `json:"name"`
	Description string        `json:"description"`
	Builtin     bool          `json:"builtin"`
	Config      ProfileConfig `json:"config"`
	CreatedAt   string        `json:"createdAt"`
	UpdatedAt   string        `json:"updatedAt"`
}

type ProfileConfig struct {
	AudioOnly        bool       `json:"audioOnly"`
	VideoOnly        bool       `json:"videoOnly"`
	Quality          string     `json:"quality"`
	Container        string     `json:"container"`
	VideoCodec       string     `json:"videoCodec"`
	AudioFormat      string     `json:"audioFormat"`
	AudioBitrate     int        `json:"audioBitrate"`
	AudioCodec       string     `json:"audioCodec"`
	Subtitles        []string   `json:"subtitles"`
	AutoSubtitles    bool       `json:"autoSubtitles"`
	EmbedSubtitles   bool       `json:"embedSubtitles"`
	WriteSubtitles   bool       `json:"writeSubtitles"`
	EmbedThumbnail   bool       `json:"embedThumbnail"`
	EmbedMetadata    bool       `json:"embedMetadata"`
	WriteThumbnail   bool       `json:"writeThumbnail"`
	WriteInfoJSON    bool       `json:"writeInfoJson"`
	FilenameTemplate string     `json:"filenameTemplate"`
	Destination      string     `json:"destination"`
	OutputRoot       string     `json:"outputRoot,omitempty"`
	FlatOutput       bool       `json:"flatOutput,omitempty"`
	Category         string     `json:"category"`
	Organization     []string   `json:"organization"`
	Smart            *SmartRule `json:"smart,omitempty"`
}

type Format struct {
	ID             string  `json:"id"`
	Ext            string  `json:"ext"`
	Container      string  `json:"container,omitempty"`
	VideoCodec     string  `json:"videoCodec,omitempty"`
	AudioCodec     string  `json:"audioCodec,omitempty"`
	Width          int     `json:"width,omitempty"`
	Height         int     `json:"height,omitempty"`
	FPS            float64 `json:"fps,omitempty"`
	VideoBitrate   float64 `json:"videoBitrate,omitempty"` // kbps
	AudioBitrate   float64 `json:"audioBitrate,omitempty"` // kbps
	TotalBitrate   float64 `json:"totalBitrate,omitempty"`
	Filesize       int64   `json:"filesize,omitempty"`
	FilesizeApprox int64   `json:"filesizeApprox,omitempty"`
	Protocol       string  `json:"protocol,omitempty"`
	Note           string  `json:"note,omitempty"`
	DynamicRange   string  `json:"dynamicRange,omitempty"`
	Language       string  `json:"language,omitempty"`
	AudioIsDefault bool    `json:"-"`
	HasVideo       bool    `json:"hasVideo"`
	HasAudio       bool    `json:"hasAudio"`
	// DirectURL and RequestHeaders are engine-internal. Format IDs are the
	// public contract; signed source URLs never leave the daemon.
	DirectURL      string            `json:"-"`
	RequestHeaders map[string]string `json:"-"`
}

type PlaylistEntry struct {
	ID         string  `json:"id"`
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Uploader   string  `json:"uploader,omitempty"`
	Thumbnail  string  `json:"thumbnail,omitempty"`
	Duration   float64 `json:"duration,omitempty"`
	UploadDate string  `json:"uploadDate,omitempty"`
	ViewCount  int64   `json:"viewCount,omitempty"`
	Position   int     `json:"position"`
	IsLive     bool    `json:"isLive"`
	Downloaded bool    `json:"downloaded"`
	Queued     bool    `json:"queued"`
}

// MediaInfo is the provider-normalised preview returned by /api/v1/analyze.
type MediaInfo struct {
	Type             string          `json:"type"` // video, playlist, channel
	ID               string          `json:"id"`
	URL              string          `json:"url"`
	WebpageURL       string          `json:"webpageUrl"`
	Platform         string          `json:"platform,omitempty"`
	Title            string          `json:"title"`
	Description      string          `json:"description,omitempty"`
	Uploader         string          `json:"uploader"`
	ChannelID        string          `json:"channelId,omitempty"`
	ChannelURL       string          `json:"channelUrl,omitempty"`
	Thumbnail        string          `json:"thumbnail,omitempty"`
	Duration         float64         `json:"duration"`
	UploadDate       string          `json:"uploadDate,omitempty"`
	ViewCount        int64           `json:"viewCount,omitempty"`
	IsLive           bool            `json:"isLive"`
	Extractor        string          `json:"extractor,omitempty"`
	Formats          []Format        `json:"formats,omitempty"`
	Subtitles        []string        `json:"subtitles,omitempty"`
	AutoCaptions     []string        `json:"autoCaptions,omitempty"`
	Entries          []PlaylistEntry `json:"entries,omitempty"`
	PlaylistCount    int             `json:"playlistCount"`
	SelectedFormatID string          `json:"selectedFormatId,omitempty"`
	SmartPick        *SmartPick      `json:"smartPick,omitempty"`
	Downloaded       bool            `json:"downloaded"`
	Queued           bool            `json:"queued"`
}

type SmartPick struct {
	FormatID           string `json:"formatId"`
	Label              string `json:"label"`
	Height             int    `json:"height,omitempty"`
	EstimatedSize      int64  `json:"estimatedSize,omitempty"`
	RequiresConversion bool   `json:"requiresConversion"`
	Explanation        string `json:"explanation,omitempty"`
}

type SubtitleFile struct {
	Path     string `json:"path,omitempty"`
	Language string `json:"language"`
	Label    string `json:"label"`
	Format   string `json:"format"`
	Size     int64  `json:"size,omitempty"`
	Source   string `json:"source"` // sidecar
}

type LibraryFile struct {
	ID             string         `json:"id"`
	JobID          string         `json:"jobId,omitempty"`
	Kind           string         `json:"kind,omitempty"`
	SourceFileID   string         `json:"sourceFileId,omitempty"`
	ProjectID      string         `json:"projectId,omitempty"`
	Path           string         `json:"path"`
	Root           string         `json:"root"`
	Title          string         `json:"title"`
	Description    string         `json:"description,omitempty"`
	Channel        string         `json:"channel,omitempty"`
	ChannelID      string         `json:"channelId,omitempty"`
	Platform       string         `json:"platform"`
	Duration       float64        `json:"duration"`
	Width          int            `json:"width,omitempty"`
	Height         int            `json:"height,omitempty"`
	FPS            float64        `json:"fps,omitempty"`
	VideoCodec     string         `json:"videoCodec,omitempty"`
	AudioCodec     string         `json:"audioCodec,omitempty"`
	Container      string         `json:"container,omitempty"`
	FormatLabel    string         `json:"formatLabel,omitempty"`
	Size           int64          `json:"size"`
	Fingerprint    string         `json:"fingerprint,omitempty"`
	SubtitleFiles  []SubtitleFile `json:"subtitleFiles"`
	Category       string         `json:"category,omitempty"`
	Tags           []string       `json:"tags"`
	PlaylistID     string         `json:"playlistId,omitempty"`
	PlaylistTitle  string         `json:"playlistTitle,omitempty"`
	SourceURL      string         `json:"sourceUrl,omitempty"`
	VideoID        string         `json:"videoId,omitempty"`
	UploadDate     string         `json:"uploadDate,omitempty"`
	Favorite       bool           `json:"favorite"`
	Missing        bool           `json:"missing"`
	Watched        bool           `json:"watched"`
	WatchPosition  float64        `json:"watchPosition"`
	DownloadedAt   string         `json:"downloadedAt"`
	CreatedAt      string         `json:"createdAt"`
	UpdatedAt      string         `json:"updatedAt"`
	DuplicateCount int            `json:"duplicateCount,omitempty"`
	Collections    []string       `json:"collections,omitempty"`
}

type Collection struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	FileCount   int    `json:"fileCount"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type Playlist struct {
	ID                  string         `json:"id"`
	URL                 string         `json:"url"`
	Title               string         `json:"title"`
	Uploader            string         `json:"uploader"`
	Thumbnail           string         `json:"thumbnail"`
	Description         string         `json:"description,omitempty"`
	ItemCount           int            `json:"itemCount"`
	AutoSync            bool           `json:"autoSync"`
	SyncIntervalMinutes int            `json:"syncIntervalMinutes"`
	AutoDownloadNew     bool           `json:"autoDownloadNew"`
	ProfileID           string         `json:"profileId,omitempty"`
	LastSyncedAt        string         `json:"lastSyncedAt,omitempty"`
	NextSyncAt          string         `json:"nextSyncAt,omitempty"`
	LastSyncStatus      string         `json:"lastSyncStatus,omitempty"`
	LastSyncError       string         `json:"lastSyncError,omitempty"`
	CreatedAt           string         `json:"createdAt"`
	UpdatedAt           string         `json:"updatedAt"`
	Items               []PlaylistItem `json:"items,omitempty"`
	SyncRuns            []SyncRun      `json:"syncRuns,omitempty"`
}

type PlaylistItem struct {
	ID         string  `json:"id"`
	PlaylistID string  `json:"playlistId"`
	VideoID    string  `json:"videoId"`
	URL        string  `json:"url"`
	Title      string  `json:"title"`
	Uploader   string  `json:"uploader,omitempty"`
	Thumbnail  string  `json:"thumbnail,omitempty"`
	Duration   float64 `json:"duration"`
	UploadDate string  `json:"uploadDate,omitempty"`
	Position   int     `json:"position"`
	Downloaded bool    `json:"downloaded"`
	JobID      string  `json:"jobId,omitempty"`
	Available  bool    `json:"available"`
	CreatedAt  string  `json:"createdAt"`
	UpdatedAt  string  `json:"updatedAt"`
}

type Channel struct {
	ID                   string         `json:"id"`
	URL                  string         `json:"url"`
	ChannelID            string         `json:"channelId,omitempty"`
	Name                 string         `json:"name"`
	Thumbnail            string         `json:"thumbnail,omitempty"`
	Description          string         `json:"description,omitempty"`
	AutoDownload         bool           `json:"autoDownload"`
	CheckIntervalMinutes int            `json:"checkIntervalMinutes"`
	ProfileID            string         `json:"profileId,omitempty"`
	Destination          string         `json:"destination"`
	IgnoreShorts         bool           `json:"ignoreShorts"`
	MinDurationSeconds   int            `json:"minDurationSeconds"`
	MaxDurationSeconds   int            `json:"maxDurationSeconds"`
	SubtitlesMode        string         `json:"subtitlesMode"`
	SubtitleLanguages    string         `json:"subtitleLanguages"`
	Notify               bool           `json:"notify"`
	LastCheckedAt        string         `json:"lastCheckedAt,omitempty"`
	NextCheckAt          string         `json:"nextCheckAt,omitempty"`
	LastCheckStatus      string         `json:"lastCheckStatus,omitempty"`
	LastCheckError       string         `json:"lastCheckError,omitempty"`
	CreatedAt            string         `json:"createdAt"`
	UpdatedAt            string         `json:"updatedAt"`
	Videos               []ChannelVideo `json:"videos,omitempty"`
	SyncRuns             []SyncRun      `json:"syncRuns,omitempty"`
}

type ChannelVideo struct {
	ID          string  `json:"id"`
	ChannelID   string  `json:"channelId"`
	VideoID     string  `json:"videoId"`
	URL         string  `json:"url"`
	Title       string  `json:"title"`
	Thumbnail   string  `json:"thumbnail,omitempty"`
	Duration    float64 `json:"duration"`
	UploadDate  string  `json:"uploadDate,omitempty"`
	Position    int     `json:"position"`
	Downloaded  bool    `json:"downloaded"`
	JobID       string  `json:"jobId,omitempty"`
	FirstSeenAt string  `json:"firstSeenAt"`
	CreatedAt   string  `json:"createdAt"`
	UpdatedAt   string  `json:"updatedAt"`
}

type SyncRun struct {
	ID          string `json:"id"`
	TargetType  string `json:"targetType"`
	TargetID    string `json:"targetId"`
	TargetTitle string `json:"targetTitle,omitempty"`
	Trigger     string `json:"trigger"`
	Status      string `json:"status"`
	StartedAt   string `json:"startedAt"`
	FinishedAt  string `json:"finishedAt,omitempty"`
	NewItems    int    `json:"newItems"`
	Queued      int    `json:"queued"`
	Error       string `json:"error,omitempty"`
	Details     string `json:"details,omitempty"`
}

type Notification struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	Link      string `json:"link,omitempty"`
	Read      bool   `json:"read"`
	CreatedAt string `json:"createdAt"`
}

type Conversion struct {
	ID           string          `json:"id"`
	SourceFileID string          `json:"sourceFileId"`
	SourcePath   string          `json:"sourcePath"`
	SourceTitle  string          `json:"sourceTitle"`
	Operation    string          `json:"operation"`
	InputFiles   []string        `json:"inputFiles,omitempty"`
	Config       json.RawMessage `json:"config,omitempty"`
	TargetFormat string          `json:"targetFormat"`
	TargetKind   string          `json:"targetKind"` // video, audio, image, project
	BitrateKbps  int             `json:"bitrateKbps"`
	MaxHeight    int             `json:"maxHeight"`
	Mode         string          `json:"mode"` // copy, balanced, high, small
	OutputRoot   string          `json:"outputRoot,omitempty"`
	OutputDir    string          `json:"outputDir"`
	OutputPath   string          `json:"outputPath,omitempty"`
	OutputPaths  []string        `json:"outputPaths,omitempty"`
	OutputFileID string          `json:"outputFileId,omitempty"`
	ProjectID    string          `json:"projectId,omitempty"`
	Status       string          `json:"status"`
	Stage        string          `json:"stage,omitempty"`
	Progress     float64         `json:"progress"`
	Speed        string          `json:"speed,omitempty"`
	Priority     int             `json:"priority"`
	Attempts     int             `json:"attempts"`
	MaxAttempts  int             `json:"maxAttempts"`
	Error        string          `json:"error,omitempty"`
	CreatedAt    string          `json:"createdAt"`
	StartedAt    string          `json:"startedAt,omitempty"`
	FinishedAt   string          `json:"finishedAt,omitempty"`
	UpdatedAt    string          `json:"updatedAt"`
}

type StudioProject struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Version   int             `json:"version"`
	Document  json.RawMessage `json:"document"`
	CreatedAt string          `json:"createdAt"`
	UpdatedAt string          `json:"updatedAt"`
}

type StudioProjectVersion struct {
	ProjectID string          `json:"projectId"`
	Version   int             `json:"version"`
	Document  json.RawMessage `json:"document"`
	CreatedAt string          `json:"createdAt"`
}
