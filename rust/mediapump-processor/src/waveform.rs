use anyhow::{bail, Result};
use serde_json::json;

use crate::ffmpeg;
use crate::protocol::{emit_result, Request};

pub fn run(request: &Request) -> Result<()> {
    let input = request.first_input()?;
    let ffmpeg_path = request.ffmpeg();
    let samples = request
        .config
        .get("samples")
        .and_then(serde_json::Value::as_u64)
        .unwrap_or(1200)
        .clamp(64, 12000) as usize;
    let output = std::process::Command::new(&ffmpeg_path)
        .args([
            "-hide_banner",
            "-loglevel",
            "error",
            "-i",
            &input,
            "-vn",
            "-ac",
            "1",
            "-ar",
            "8000",
            "-f",
            "f32le",
            "pipe:1",
        ])
        .output()
        .map_err(|error| anyhow::anyhow!("FFmpeg could not decode audio: {error}"))?;
    if !output.status.success() {
        bail!(
            "FFmpeg could not decode audio: {}",
            ffmpeg::tail(&String::from_utf8_lossy(&output.stderr), 2000)
        );
    }
    if output.stdout.len() < 4 {
        bail!("No audio samples were decoded.");
    }
    let bytes = &output.stdout;
    let count = bytes.len() / 4;
    let mut samples_vec = Vec::with_capacity(count);
    for chunk in bytes.chunks_exact(4) {
        samples_vec.push(f32::from_le_bytes([chunk[0], chunk[1], chunk[2], chunk[3]]));
    }
    let bucket = (samples_vec.len() as f64 / samples as f64).ceil().max(1.0) as usize;
    let mut peaks = Vec::with_capacity(samples);
    for chunk in samples_vec.chunks(bucket) {
        let peak = chunk
            .iter()
            .fold(0.0_f32, |acc, value| acc.max(value.abs()));
        peaks.push(peak);
    }
    let info = ffmpeg::probe(&request.ffprobe(), &input).unwrap_or_default();
    emit_result(
        None,
        vec![],
        json!({"duration": info.duration, "sampleRate": info.sample_rate, "channels": info.channels, "container": info.container, "size": info.size}),
        Some(peaks),
    );
    Ok(())
}
