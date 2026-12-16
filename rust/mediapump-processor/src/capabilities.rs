use anyhow::Result;
use serde_json::json;

use crate::ffmpeg;
use crate::protocol::{emit_result, Request};

pub fn run(request: &Request) -> Result<()> {
    let ffmpeg_path = request.ffmpeg();
    let encoders = ffmpeg::encoders(&ffmpeg_path).unwrap_or_default();
    let version = ffmpeg::run_version(&ffmpeg_path).unwrap_or_default();
    let find = |name: &str| encoders.iter().any(|encoder| encoder == name);
    let video = json!({
        "h264": find("libx264"),
        "hevc": find("libx265"),
        "av1": find("libaom-av1") || find("libsvtav1"),
        "vp9": find("libvpx-vp9"),
        "gif": true,
    });
    let audio = json!({
        "aac": find("aac"),
        "mp3": find("libmp3lame"),
        "opus": find("libopus"),
        "flac": find("flac"),
        "vorbis": find("libvorbis"),
        "wma": find("wmav2"),
    });
    let image = json!(["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "ico"]);
    emit_result(
        None,
        vec![],
        json!({
            "ffmpeg": version,
            "videoCodecs": video,
            "audioCodecs": audio,
            "imageFormats": image,
            "videoFormats": ["mp4", "mkv", "webm", "mov", "avi", "wmv", "flv", "mpeg", "gif"],
            "audioFormats": ["mp3", "m4a", "wav", "flac", "opus", "ogg", "aac", "aiff", "wma"],
        }),
        None,
    );
    Ok(())
}
