use anyhow::Result;

pub fn apply_video_codec(
    args: &mut Vec<String>,
    target: &str,
    configured_codec: &str,
    mode: &str,
    configured_crf: Option<u32>,
    bitrate_kbps: f64,
) -> Result<()> {
    let codec = if configured_codec.trim().is_empty() || configured_codec == "auto" {
        match target {
            "webm" => "vp9",
            "gif" => "gif",
            "mpeg" => "mpeg2",
            "wmv" => "wmv2",
            "avi" => "h264",
            _ => "h264",
        }
    } else {
        configured_codec.trim()
    };
    if codec == "copy" {
        args.extend(["-c:v".to_string(), "copy".to_string()]);
        return Ok(());
    }
    let crf = configured_crf.unwrap_or(match mode {
        "high" => match codec {
            "hevc" | "h265" => 20,
            "vp9" | "av1" => 24,
            _ => 18,
        },
        "small" => match codec {
            "hevc" | "h265" => 30,
            "vp9" | "av1" => 40,
            _ => 28,
        },
        _ => match codec {
            "hevc" | "h265" => 24,
            "vp9" | "av1" => 32,
            _ => 22,
        },
    });
    let crf = crf.to_string();
    let rate = if bitrate_kbps > 0.0 {
        Some(format!("{:.0}k", bitrate_kbps))
    } else {
        None
    };
    match codec {
        "h264" | "avc" => {
            args.extend([
                "-c:v".to_string(),
                "libx264".to_string(),
                "-preset".to_string(),
                "medium".to_string(),
            ]);
            if let Some(rate) = rate {
                args.extend(["-b:v".to_string(), rate]);
            } else {
                args.extend(["-crf".to_string(), crf]);
            }
            args.extend(["-pix_fmt".to_string(), "yuv420p".to_string()]);
        }
        "hevc" | "h265" => {
            args.extend([
                "-c:v".to_string(),
                "libx265".to_string(),
                "-preset".to_string(),
                "medium".to_string(),
            ]);
            if let Some(rate) = rate {
                args.extend(["-b:v".to_string(), rate]);
            } else {
                args.extend(["-crf".to_string(), crf]);
            }
            args.extend([
                "-pix_fmt".to_string(),
                "yuv420p".to_string(),
                "-tag:v".to_string(),
                "hvc1".to_string(),
            ]);
        }
        "av1" => {
            args.extend([
                "-c:v".to_string(),
                "libaom-av1".to_string(),
                "-cpu-used".to_string(),
                "5".to_string(),
                "-row-mt".to_string(),
                "1".to_string(),
            ]);
            if let Some(rate) = rate {
                args.extend(["-b:v".to_string(), rate]);
            } else {
                args.extend(["-crf".to_string(), crf, "-b:v".to_string(), "0".to_string()]);
            }
        }
        "vp9" => {
            args.extend([
                "-c:v".to_string(),
                "libvpx-vp9".to_string(),
                "-deadline".to_string(),
                "good".to_string(),
                "-cpu-used".to_string(),
                "2".to_string(),
                "-row-mt".to_string(),
                "1".to_string(),
            ]);
            if let Some(rate) = rate {
                args.extend(["-b:v".to_string(), rate]);
            } else {
                args.extend(["-crf".to_string(), crf, "-b:v".to_string(), "0".to_string()]);
            }
        }
        "mpeg2" | "mpeg2video" => {
            args.extend([
                "-c:v".to_string(),
                "mpeg2video".to_string(),
                "-q:v".to_string(),
                "3".to_string(),
            ]);
        }
        "wmv2" => {
            args.extend([
                "-c:v".to_string(),
                "wmv2".to_string(),
                "-q:v".to_string(),
                "3".to_string(),
            ]);
        }
        "gif" => {
            args.extend(["-c:v".to_string(), "gif".to_string()]);
        }
        other => {
            args.extend(["-c:v".to_string(), other.to_string()]);
        }
    }
    Ok(())
}

pub fn apply_audio_codec(
    args: &mut Vec<String>,
    target: &str,
    configured_codec: &str,
    bitrate_kbps: f64,
) {
    let codec = if configured_codec.trim().is_empty() || configured_codec == "auto" {
        match target {
            "webm" => "opus",
            "wav" => "pcm_s16le",
            "flac" => "flac",
            "mp3" => "mp3",
            "m4a" | "aac" | "mp4" | "mov" | "mkv" | "flv" => "aac",
            "ogg" => "vorbis",
            "aiff" => "pcm_s16be",
            "wma" => "wmav2",
            "avi" => "mp3",
            "mpeg" => "mp2",
            _ => "aac",
        }
    } else {
        configured_codec.trim()
    };
    if codec == "none" {
        return;
    }
    if codec == "copy" {
        args.extend(["-c:a".to_string(), "copy".to_string()]);
        return;
    }
    let encoder = match codec {
        "aac" => "aac",
        "m4a" => "aac",
        "mp3" => "libmp3lame",
        "opus" => "libopus",
        "flac" => "flac",
        "vorbis" => "libvorbis",
        "wma" => "wmav2",
        "mp2" => "mp2",
        "pcm_s16le" => "pcm_s16le",
        "pcm_s16be" => "pcm_s16be",
        other => other,
    };
    args.extend(["-c:a".to_string(), encoder.to_string()]);
    if !matches!(encoder, "flac" | "pcm_s16le" | "pcm_s16be") {
        let bitrate = if bitrate_kbps > 0.0 {
            bitrate_kbps
        } else {
            192.0
        };
        args.extend(["-b:a".to_string(), format!("{:.0}k", bitrate)]);
    }
}

pub fn audio_bitrate(audio_bitrate_kbps: f64, fallback: f64) -> f64 {
    if audio_bitrate_kbps > 0.0 {
        audio_bitrate_kbps
    } else if fallback > 0.0 {
        fallback
    } else {
        192.0
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn selects_mp4_h264_defaults() {
        let mut args = Vec::new();
        apply_video_codec(&mut args, "mp4", "", "high", None, 0.0).unwrap();
        let text = args.join(" ");
        assert!(text.contains("libx264"));
        assert!(text.contains("-crf 18"));
        assert!(text.contains("yuv420p"));
    }

    #[test]
    fn selects_webm_vp9_and_opus() {
        let mut video = Vec::new();
        apply_video_codec(&mut video, "webm", "", "balanced", None, 0.0).unwrap();
        assert!(video.join(" ").contains("libvpx-vp9"));
        let mut audio = Vec::new();
        apply_audio_codec(&mut audio, "webm", "", 128.0);
        assert!(audio.join(" ").contains("libopus"));
    }

    #[test]
    fn lossless_audio_ignores_bitrate() {
        let mut args = Vec::new();
        apply_audio_codec(&mut args, "flac", "", 320.0);
        assert!(args.join(" ").contains("flac"));
        assert!(!args.join(" ").contains("-b:a"));
    }

    #[test]
    fn copy_codec_is_explicit() {
        let mut args = Vec::new();
        apply_video_codec(&mut args, "mp4", "copy", "balanced", None, 0.0).unwrap();
        assert_eq!(args, vec!["-c:v", "copy"]);
    }
}
