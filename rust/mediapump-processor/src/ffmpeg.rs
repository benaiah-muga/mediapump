use anyhow::{anyhow, bail, Context, Result};
use serde_json::Value;
use std::io::{BufRead, BufReader, Read};
use std::path::Path;
use std::process::{Command, Stdio};
use std::thread;

use tempfile::NamedTempFile;

use crate::protocol::emit_progress;

#[derive(Debug, Clone, Default)]
pub struct ProbeInfo {
    pub duration: f64,
    pub width: u32,
    pub height: u32,
    pub fps: f64,
    pub has_video: bool,
    pub has_audio: bool,
    pub video_codec: String,
    pub audio_codec: String,
    pub sample_rate: u32,
    pub channels: u32,
    pub container: String,
    pub size: u64,
}

pub fn run(ffmpeg: &str, args: &[String], duration: f64, stage: &str) -> Result<()> {
    run_in(ffmpeg, args, duration, stage, None)
}

/// Copies a filter-referenced file to a random temp name and returns its
/// basename. Callers run FFmpeg with `std::env::temp_dir()` as the working
/// directory, so filtergraph values never contain user paths.
pub fn stage_filter_file(path: &str, temps: &mut Vec<NamedTempFile>) -> Result<String> {
    let source = Path::new(path);
    let suffix = source
        .extension()
        .and_then(|value| value.to_str())
        .map(|value| format!(".{value}"))
        .unwrap_or_default();
    let file = tempfile::Builder::new()
        .prefix("mediapump-filter-")
        .suffix(&suffix)
        .tempfile()?;
    std::fs::copy(source, file.path())?;
    let name = file
        .path()
        .file_name()
        .and_then(|value| value.to_str())
        .ok_or_else(|| anyhow!("temporary filter file has no usable name"))?
        .to_string();
    temps.push(file);
    Ok(name)
}

pub fn run_in(
    ffmpeg: &str,
    args: &[String],
    duration: f64,
    stage: &str,
    working_dir: Option<&Path>,
) -> Result<()> {
    let mut command = Command::new(ffmpeg);
    if let Some(directory) = working_dir {
        command.current_dir(directory);
    }
    command
        .arg("-hide_banner")
        .arg("-loglevel")
        .arg("error")
        .arg("-nostats")
        .arg("-progress")
        .arg("pipe:1")
        .args(args)
        .stdin(Stdio::null())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped());
    let mut child = command
        .spawn()
        .with_context(|| format!("FFmpeg could not start using {ffmpeg}"))?;
    let stderr_handle = child.stderr.take().map(|mut stderr| {
        thread::spawn(move || {
            let mut output = String::new();
            let _ = stderr.read_to_string(&mut output);
            output
        })
    });
    let stdout = child
        .stdout
        .take()
        .ok_or_else(|| anyhow!("FFmpeg stdout was unavailable"))?;
    let mut last_progress = std::time::Instant::now() - std::time::Duration::from_secs(10);
    let mut out_seconds = 0.0;
    let mut speed = String::new();
    let reader = BufReader::new(stdout);
    for line in reader.lines() {
        let line = line?;
        if let Some(value) = line.strip_prefix("out_time_us=") {
            out_seconds = value.trim().parse::<f64>().unwrap_or(0.0) / 1_000_000.0;
        } else if let Some(value) = line.strip_prefix("out_time_ms=") {
            if out_seconds == 0.0 {
                out_seconds = value.trim().parse::<f64>().unwrap_or(0.0) / 1_000_000.0;
            }
        } else if let Some(value) = line.strip_prefix("speed=") {
            speed = value.trim().to_string();
        } else if line.starts_with("progress=") {
            let now = std::time::Instant::now();
            let percent = if duration > 0.0 {
                (out_seconds / duration * 100.0).clamp(0.0, 99.5)
            } else {
                0.0
            };
            if line.trim_end() == "progress=end"
                || now.duration_since(last_progress).as_millis() >= 350
            {
                emit_progress(percent, Some(speed.clone()), Some(stage.to_string()), None);
                last_progress = now;
            }
        }
    }
    let status = child.wait()?;
    let stderr = stderr_handle
        .and_then(|handle| handle.join().ok())
        .unwrap_or_default();
    if !status.success() {
        let detail = tail(&stderr, 4000);
        if detail.is_empty() {
            bail!("FFmpeg exited with status {status}");
        }
        bail!("FFmpeg could not complete the operation: {detail}");
    }
    emit_progress(100.0, Some(speed), Some(stage.to_string()), None);
    Ok(())
}

pub fn probe(ffprobe: &str, path: &str) -> Result<ProbeInfo> {
    let output = Command::new(ffprobe)
        .args([
            "-v",
            "error",
            "-print_format",
            "json",
            "-show_format",
            "-show_streams",
            path,
        ])
        .output()
        .with_context(|| format!("FFprobe could not start using {ffprobe}"))?;
    if !output.status.success() {
        let detail = tail(&String::from_utf8_lossy(&output.stderr), 2000);
        bail!("FFprobe could not read the media: {detail}");
    }
    let raw: Value =
        serde_json::from_slice(&output.stdout).context("FFprobe returned invalid JSON")?;
    Ok(parse_probe(&raw))
}

fn parse_probe(raw: &Value) -> ProbeInfo {
    let mut info = ProbeInfo {
        duration: raw
            .pointer("/format/duration")
            .and_then(Value::as_str)
            .and_then(|v| v.parse().ok())
            .unwrap_or(0.0),
        size: raw
            .pointer("/format/size")
            .and_then(Value::as_str)
            .and_then(|v| v.parse().ok())
            .unwrap_or(0),
        container: raw
            .pointer("/format/format_name")
            .and_then(Value::as_str)
            .unwrap_or("")
            .to_string(),
        ..Default::default()
    };
    if let Some(streams) = raw.get("streams").and_then(Value::as_array) {
        for stream in streams {
            let kind = stream
                .get("codec_type")
                .and_then(Value::as_str)
                .unwrap_or("");
            let attached = stream
                .pointer("/disposition/attached_pic")
                .and_then(Value::as_u64)
                .unwrap_or(0);
            match kind {
                "video" if attached == 0 && !info.has_video => {
                    info.has_video = true;
                    info.width = stream.get("width").and_then(Value::as_u64).unwrap_or(0) as u32;
                    info.height = stream.get("height").and_then(Value::as_u64).unwrap_or(0) as u32;
                    info.video_codec = stream
                        .get("codec_name")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string();
                    info.fps = stream
                        .get("avg_frame_rate")
                        .and_then(Value::as_str)
                        .map(parse_ratio)
                        .unwrap_or(0.0);
                }
                "audio" if !info.has_audio => {
                    info.has_audio = true;
                    info.audio_codec = stream
                        .get("codec_name")
                        .and_then(Value::as_str)
                        .unwrap_or("")
                        .to_string();
                    info.sample_rate = stream
                        .get("sample_rate")
                        .and_then(Value::as_str)
                        .and_then(|v| v.parse().ok())
                        .unwrap_or(0);
                    info.channels =
                        stream.get("channels").and_then(Value::as_u64).unwrap_or(0) as u32;
                }
                _ => {}
            }
        }
    }
    if info.duration <= 0.0 {
        if let Some(streams) = raw.get("streams").and_then(Value::as_array) {
            for stream in streams {
                if let Some(duration) = stream
                    .get("duration")
                    .and_then(Value::as_str)
                    .and_then(|v| v.parse().ok())
                {
                    if duration > 0.0 {
                        info.duration = duration;
                        break;
                    }
                }
            }
        }
    }
    info
}

pub fn parse_ratio(value: &str) -> f64 {
    let mut parts = value.split('/');
    let numerator = parts
        .next()
        .and_then(|v| v.parse::<f64>().ok())
        .unwrap_or(0.0);
    let denominator = parts
        .next()
        .and_then(|v| v.parse::<f64>().ok())
        .unwrap_or(1.0);
    if denominator == 0.0 {
        0.0
    } else {
        numerator / denominator
    }
}

pub fn tail(value: &str, max: usize) -> String {
    let value = value.trim();
    if value.chars().count() <= max {
        return value.to_string();
    }
    value
        .chars()
        .rev()
        .take(max)
        .collect::<String>()
        .chars()
        .rev()
        .collect()
}

pub fn encoders(ffmpeg: &str) -> Result<Vec<String>> {
    let output = Command::new(ffmpeg)
        .args(["-hide_banner", "-encoders"])
        .output()
        .with_context(|| format!("FFmpeg could not start using {ffmpeg}"))?;
    if !output.status.success() {
        bail!("FFmpeg could not list encoders");
    }
    let mut list = Vec::new();
    for line in String::from_utf8_lossy(&output.stdout).lines() {
        let parts: Vec<&str> = line.split_whitespace().collect();
        if parts.len() >= 2
            && parts[0].len() == 6
            && parts[0]
                .chars()
                .next()
                .map(|c| c == 'V' || c == 'A')
                .unwrap_or(false)
        {
            list.push(parts[1].to_string());
        }
    }
    Ok(list)
}

pub fn run_version(ffmpeg: &str) -> Result<String> {
    let output = Command::new(ffmpeg)
        .args(["-hide_banner", "-version"])
        .output()
        .with_context(|| format!("FFmpeg could not start using {ffmpeg}"))?;
    if !output.status.success() {
        bail!("FFmpeg could not report its version");
    }
    Ok(String::from_utf8_lossy(&output.stdout)
        .lines()
        .next()
        .unwrap_or("")
        .to_string())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn stages_filter_paths_under_safe_names() {
        let directory = tempfile::Builder::new()
            .prefix("mp's filter-")
            .tempdir()
            .unwrap();
        let source = directory.path().join("subtitle's.vtt");
        std::fs::write(&source, "WEBVTT").unwrap();
        let mut temps = Vec::new();
        let name = stage_filter_file(&source.to_string_lossy(), &mut temps).unwrap();
        assert!(!name.contains('\''));
        assert!(!name.contains('/'));
        assert!(name.ends_with(".vtt"));
        assert_eq!(
            std::fs::read(directory.path().join("subtitle's.vtt")).unwrap(),
            b"WEBVTT"
        );
    }

    #[test]
    fn parses_video_and_audio_streams() {
        let raw: Value = serde_json::from_str(
            r#"{
              "format": {"duration":"12.5","size":"4096","format_name":"matroska,webm"},
              "streams": [
                {"codec_type":"video","codec_name":"vp9","width":1280,"height":720,"avg_frame_rate":"30/1"},
                {"codec_type":"audio","codec_name":"opus","sample_rate":"48000","channels":2}
              ]
            }"#,
        )
        .unwrap();
        let info = parse_probe(&raw);
        assert_eq!(info.duration, 12.5);
        assert_eq!(info.size, 4096);
        assert_eq!(info.container, "matroska,webm");
        assert!(info.has_video);
        assert!(info.has_audio);
        assert_eq!((info.width, info.height), (1280, 720));
        assert!((info.fps - 30.0).abs() < 0.001);
        assert_eq!(info.video_codec, "vp9");
        assert_eq!(info.audio_codec, "opus");
        assert_eq!(info.sample_rate, 48000);
        assert_eq!(info.channels, 2);
    }

    #[test]
    fn ignores_attached_cover_images() {
        let raw: Value = serde_json::from_str(
            r#"{
              "format": {"duration":"4","format_name":"mp3"},
              "streams": [
                {"codec_type":"audio","codec_name":"mp3","sample_rate":"44100","channels":2},
                {"codec_type":"video","codec_name":"mjpeg","disposition":{"attached_pic":1}}
              ]
            }"#,
        )
        .unwrap();
        let info = parse_probe(&raw);
        assert!(!info.has_video);
        assert!(info.has_audio);
    }

    #[test]
    fn returns_tail_of_long_error_text() {
        let text = format!("{}END", "x".repeat(20));
        let tailed = tail(&text, 4);
        assert!(tailed.ends_with("xEND"));
    }
}
