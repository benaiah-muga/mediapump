package config

import "github.com/benaiah-muga/mediapump/internal/model"

// BuiltinProfile pairs a stable ID with the shipped preset configuration.
type BuiltinProfile struct {
	ID          string
	Name        string
	Description string
	Config      model.ProfileConfig
}

// BuiltinProfiles are the presets Mediapump ships with. Users may edit them, but
// their IDs remain stable so automation and settings can always refer to them.
func BuiltinProfiles() []BuiltinProfile {
	return []BuiltinProfile{
		{
			ID:          "best-quality",
			Name:        "Best quality",
			Description: "Highest available video and audio, merged without quality loss.",
			Config: model.ProfileConfig{
				Quality: "best", Container: "mkv", VideoCodec: "any", AudioFormat: "m4a", AudioBitrate: 192, AudioCodec: "any",
				EmbedThumbnail: false, EmbedMetadata: true, WriteThumbnail: true, EmbedSubtitles: false, WriteSubtitles: false,
				Subtitles: []string{"en"}, FilenameTemplate: "", Destination: "",
			},
		},
		{
			ID:          "mobile",
			Name:        "Mobile",
			Description: "A 720p MP4 that plays almost anywhere, with efficient H.264 and AAC.",
			Config: model.ProfileConfig{
				Quality: "720", Container: "mp4", VideoCodec: "h264", AudioFormat: "m4a", AudioBitrate: 128, AudioCodec: "m4a",
				EmbedThumbnail: false, EmbedMetadata: true, WriteThumbnail: true, FilenameTemplate: "", Destination: "",
			},
		},
		{
			ID:          "audio-only",
			Name:        "Audio only",
			Description: "MP3 at 320 kbps with cover art and tags. Ideal for music and podcasts.",
			Config: model.ProfileConfig{
				AudioOnly: true, Quality: "best", Container: "mp4", VideoCodec: "any", AudioFormat: "mp3", AudioBitrate: 320, AudioCodec: "m4a",
				EmbedThumbnail: true, EmbedMetadata: true, WriteThumbnail: true, WriteSubtitles: false, EmbedSubtitles: false,
				FilenameTemplate: "", Destination: "",
			},
		},
		{
			ID:          "archive",
			Name:        "Archive",
			Description: "Original formats, sidecar metadata and artwork, subtitles, and no re-encoding.",
			Config: model.ProfileConfig{
				Quality: "best", Container: "original", VideoCodec: "any", AudioFormat: "original", AudioBitrate: 192, AudioCodec: "any",
				EmbedMetadata: false, WriteThumbnail: true, WriteInfoJSON: true, WriteSubtitles: true, EmbedSubtitles: false,
				Subtitles: []string{"en"}, AutoSubtitles: false, FilenameTemplate: "", Destination: "",
			},
		},
		{
			ID:          "small-size",
			Name:        "Small size",
			Description: "480p H.264 MP4 with lighter audio for constrained storage.",
			Config: model.ProfileConfig{
				Quality: "480", Container: "mp4", VideoCodec: "h264", AudioFormat: "m4a", AudioBitrate: 96, AudioCodec: "m4a",
				EmbedThumbnail: false, EmbedMetadata: true, WriteThumbnail: true, FilenameTemplate: "", Destination: "",
			},
		},
		{
			ID:          "subtitles",
			Name:        "Subtitles",
			Description: "1080p video with English subtitles embedded and saved as sidecar files.",
			Config: model.ProfileConfig{
				Quality: "1080", Container: "mp4", VideoCodec: "h264", AudioFormat: "m4a", AudioBitrate: 192, AudioCodec: "m4a",
				Subtitles: []string{"en"}, EmbedSubtitles: true, WriteSubtitles: true, EmbedMetadata: true, WriteThumbnail: true,
				FilenameTemplate: "", Destination: "",
			},
		},
	}
}
