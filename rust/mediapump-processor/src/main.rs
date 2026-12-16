mod capabilities;
mod codec;
mod convert;
mod ffmpeg;
mod fonts;
mod image_ops;
mod project;
mod protocol;
mod waveform;

use anyhow::{Context, Result};
use protocol::{emit_error, emit_result, Request};
use std::io::{self, Read};

fn main() {
    if let Err(error) = run() {
        emit_error(&format!("{error:#}"), &format!("{error:#}"));
        std::process::exit(1);
    }
}

fn run() -> Result<()> {
    let args: Vec<String> = std::env::args().collect();
    if args.iter().any(|arg| arg == "--version" || arg == "-v") {
        println!("mediapump-processor {}", env!("CARGO_PKG_VERSION"));
        return Ok(());
    }
    let mut input = String::new();
    if args.len() >= 3 && args[1] == "--input" {
        input = std::fs::read_to_string(&args[2]).context("read request")?;
    } else {
        io::stdin()
            .read_to_string(&mut input)
            .context("read request from stdin")?;
    }
    if input.trim().is_empty() {
        anyhow::bail!("No request JSON was provided.");
    }
    let request: Request = serde_json::from_str(&input).context("parse request JSON")?;
    match request.operation.as_str() {
        "capabilities" => capabilities::run(&request)?,
        "waveform" => waveform::run(&request)?,
        "convert" => convert::run(&request)?,
        "image_edit" | "image_batch" | "image_collage" | "image_gif_frames" | "extract_frames" => {
            image_ops::run(&request)?
        }
        "video_export" => project::run_video_export(&request)?,
        "audio_export" => project::run_audio_export(&request)?,
        other => anyhow::bail!("Unsupported processor operation: {other}"),
    }
    Ok(())
}

#[allow(dead_code)]
fn finish(output: Option<String>, outputs: Vec<String>) {
    emit_result(output, outputs, serde_json::json!({}), None);
}
