use anyhow::{bail, Context, Result};
use serde::Deserialize;
use std::path::Path;
use tempfile::NamedTempFile;

use crate::codec;
use crate::ffmpeg::{self, ProbeInfo};
use crate::fonts;
use crate::image_ops;
use crate::protocol::{emit_progress, emit_result, require_file, Request};

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct ConvertConfig {
    target_format: String,
    mode: String,
    video_codec: String,
    audio_codec: String,
    video_bitrate_kbps: f64,
    audio_bitrate_kbps: f64,
    bitrate_kbps: f64,
    crf: Option<u32>,
    max_height: u32,
    max_width: u32,
    framerate: f64,
    start: f64,
    end: f64,
    speed: f64,
    crop: Option<CropConfig>,
    aspect_ratio: String,
    rotate: f64,
    flip_horizontal: bool,
    flip_vertical: bool,
    brightness: f64,
    contrast: Option<f64>,
    saturation: Option<f64>,
    grayscale: bool,
    sepia: bool,
    blur: f64,
    sharpen: f64,
    mute: bool,
    audio_only: bool,
    sample_rate: u32,
    channels: u32,
    normalize: bool,
    volume: Option<f64>,
    fade_in: f64,
    fade_out: f64,
    reverse: bool,
    remove_silence: bool,
    watermark_text: String,
    watermark_font: String,
    watermark_size: f64,
    watermark_color: String,
    watermark_opacity: Option<f64>,
    watermark_x: f64,
    watermark_y: f64,
    watermark_start: f64,
    watermark_end: f64,
    subtitles_path: String,
    audio_replacement_path: String,
    output_size: bool,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct CropConfig {
    x: f64,
    y: f64,
    width: f64,
    height: f64,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Kind {
    Video,
    Audio,
    Image,
    Frames,
}

fn kind_for(format: &str) -> Kind {
    match format {
        "mp3" | "m4a" | "wav" | "flac" | "opus" | "ogg" | "aac" | "aiff" | "wma" => Kind::Audio,
        "jpg" | "jpeg" | "png" | "webp" | "avif" | "bmp" | "tiff" | "ico" => Kind::Image,
        "frames" => Kind::Frames,
        _ => Kind::Video,
    }
}

pub fn run(request: &Request) -> Result<()> {
    let input = request.first_input()?;
    require_file(&input)?;
    let output = request.output_path()?;
    let config: ConvertConfig =
        serde_json::from_value(request.config.clone()).context("parse conversion configuration")?;
    let target = if config.target_format.trim().is_empty() {
        Path::new(&output)
            .extension()
            .and_then(|v| v.to_str())
            .unwrap_or("mp4")
            .to_ascii_lowercase()
    } else {
        config.target_format.trim().to_ascii_lowercase()
    };
    if kind_for(&target) == Kind::Image {
        bail!("Use the image operation for image output.");
    }
    if kind_for(&target) == Kind::Frames {
        bail!("Use the extract_frames operation for frame output.");
    }
    if let Some(parent) = Path::new(&output).parent() {
        std::fs::create_dir_all(parent)?;
    }
    let probe = ffmpeg::probe(&request.ffprobe(), &input).context("read source media metadata")?;
    let (args, duration, temps) = build_args(&config, &probe, &input, &output, &target)?;
    emit_progress(0.0, None, Some("preparing".to_string()), None);
    let temp_dir = std::env::temp_dir();
    ffmpeg::run_in(
        &request.ffmpeg(),
        &args,
        duration,
        "encoding",
        Some(&temp_dir),
    )?;
    drop(temps);
    if !Path::new(&output).exists() {
        bail!("FFmpeg finished without creating the output file.");
    }
    emit_result(Some(output), vec![], serde_json::json!({}), None);
    Ok(())
}

fn build_args(
    config: &ConvertConfig,
    probe: &ProbeInfo,
    input: &str,
    output: &str,
    target: &str,
) -> Result<(Vec<String>, f64, Vec<NamedTempFile>)> {
    let kind = kind_for(target);
    if kind == Kind::Audio && !probe.has_audio {
        bail!("The source has no audio stream to convert.");
    }
    if kind == Kind::Video && target != "gif" && !probe.has_video && !config.audio_only {
        bail!("The source has no video stream to convert.");
    }
    let mut temps = Vec::new();
    let start = config.start.max(0.0);
    let end = if config.end > 0.0 {
        config.end
    } else {
        probe.duration
    };
    let trim_duration = if end > start {
        end - start
    } else {
        probe.duration.max(0.0)
    };
    let speed = if config.speed > 0.0 {
        config.speed
    } else {
        1.0
    };
    let output_duration = if trim_duration > 0.0 {
        trim_duration / speed
    } else {
        probe.duration / speed
    };
    let audio_replacement = if !config.audio_replacement_path.trim().is_empty() {
        require_file(&config.audio_replacement_path)?;
        Some(config.audio_replacement_path.clone())
    } else {
        None
    };
    let has_audio_for_output = !config.mute && (audio_replacement.is_some() || probe.has_audio);
    let mut args: Vec<String> = vec!["-y".to_string(), "-i".to_string(), input.to_string()];
    if let Some(path) = &audio_replacement {
        args.extend(["-i".to_string(), path.clone()]);
    }
    let mut audio_index = if audio_replacement.is_some() { 1 } else { 0 };
    if config.audio_only {
        // The audio-only path still uses the source file as input.
        audio_index = if audio_replacement.is_some() { 1 } else { 0 };
    }
    if kind == Kind::Video && target == "gif" {
        if !probe.has_video {
            bail!("GIF conversion needs a video or image source.");
        }
        let filters = video_filter_chain(
            config,
            probe,
            start,
            trim_duration,
            speed,
            output_duration,
            &mut temps,
        )?;
        let fps = if config.framerate > 0.0 {
            config.framerate
        } else {
            10.0
        };
        let gif_chain = if filters.is_empty() {
            format!("fps={fps},split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=5[outv]")
        } else {
            format!("{},fps={fps},split[s0][s1];[s0]palettegen=stats_mode=diff[p];[s1][p]paletteuse=dither=bayer:bayer_scale=5[outv]", filters.join(","))
        };
        args.extend(["-filter_complex".to_string(), gif_chain]);
        args.extend([
            "-map".to_string(),
            "[outv]".to_string(),
            "-an".to_string(),
            "-loop".to_string(),
            "0".to_string(),
        ]);
        args.push(output.to_string());
        return Ok((args, output_duration, temps));
    }
    let mode = config.mode.trim().to_ascii_lowercase();
    let video_filters = if kind == Kind::Video && target != "gif" {
        video_filter_chain(
            config,
            probe,
            start,
            trim_duration,
            speed,
            output_duration,
            &mut temps,
        )?
    } else {
        Vec::new()
    };
    let audio_filters = if has_audio_for_output {
        audio_filter_chain(
            config,
            probe.duration,
            start,
            trim_duration,
            speed,
            output_duration,
            &mut temps,
        )?
    } else {
        Vec::new()
    };
    if !video_filters.is_empty() {
        if config.video_codec.trim() == "copy" {
            bail!("Video copy mode cannot be combined with trimming, speed, filters, subtitles, or a watermark.");
        }
        args.extend(["-vf".to_string(), video_filters.join(",")]);
    }
    if !audio_filters.is_empty() {
        if config.audio_codec.trim() == "copy" {
            bail!("Audio copy mode cannot be combined with trimming, speed, volume, fades, or other audio effects.");
        }
        args.extend(["-af".to_string(), audio_filters.join(",")]);
    }
    let copy_video = mode == "copy"
        && kind == Kind::Video
        && target != "gif"
        && video_filters.is_empty()
        && audio_filters.is_empty()
        && audio_replacement.is_none()
        && codec_is_copy_compatible(&config.video_codec)
        && codec_is_copy_compatible(&config.audio_codec);
    if kind == Kind::Audio {
        args.extend([
            "-vn".to_string(),
            "-map".to_string(),
            format!("{audio_index}:a:0?"),
        ]);
    } else {
        args.extend(["-map".to_string(), "0:v:0".to_string()]);
        if has_audio_for_output {
            if audio_replacement.is_some() {
                args.extend(["-map".to_string(), "1:a:0?".to_string()]);
                if config.start > 0.0 || end > 0.0 {
                    // The replacement audio is trimmed by the same atrim filter below.
                }
            } else {
                args.extend(["-map".to_string(), "0:a:0?".to_string()]);
            }
        } else if config.mute || audio_replacement.is_none() {
            args.push("-an".to_string());
        }
    }
    args.extend(["-map_metadata".to_string(), "0".to_string()]);
    if kind == Kind::Audio {
        codec::apply_audio_codec(
            &mut args,
            target,
            &config.audio_codec,
            codec::audio_bitrate(config.audio_bitrate_kbps, config.bitrate_kbps),
        );
        if config.sample_rate > 0 {
            args.extend(["-ar".to_string(), config.sample_rate.to_string()]);
        }
        if config.channels > 0 {
            args.extend(["-ac".to_string(), config.channels.to_string()]);
        }
    } else {
        if copy_video {
            args.extend(["-c".to_string(), "copy".to_string()]);
        } else {
            codec::apply_video_codec(
                &mut args,
                target,
                &config.video_codec,
                &mode,
                config.crf,
                config.video_bitrate_kbps,
            )?;
            if has_audio_for_output {
                codec::apply_audio_codec(
                    &mut args,
                    target,
                    &config.audio_codec,
                    codec::audio_bitrate(config.audio_bitrate_kbps, config.bitrate_kbps),
                );
                if config.sample_rate > 0 {
                    args.extend(["-ar".to_string(), config.sample_rate.to_string()]);
                }
                if config.channels > 0 {
                    args.extend(["-ac".to_string(), config.channels.to_string()]);
                }
            } else {
                args.push("-an".to_string());
            }
        }
        if !config.aspect_ratio.trim().is_empty() && !copy_video {
            args.extend([
                "-aspect".to_string(),
                config.aspect_ratio.trim().to_string(),
            ]);
        }
        if config.framerate > 0.0 && !copy_video {
            args.extend(["-r".to_string(), config.framerate.to_string()]);
        }
        if matches!(target, "mp4" | "mov") && !copy_video {
            args.extend(["-movflags".to_string(), "+faststart".to_string()]);
        }
    }
    if audio_replacement.is_some() && kind == Kind::Video {
        args.push("-shortest".to_string());
    }
    args.push(output.to_string());
    Ok((args, output_duration, temps))
}

fn video_filter_chain(
    config: &ConvertConfig,
    probe: &ProbeInfo,
    start: f64,
    trim_duration: f64,
    speed: f64,
    output_duration: f64,
    temps: &mut Vec<NamedTempFile>,
) -> Result<Vec<String>> {
    let mut filters = Vec::new();
    if start > 0.0
        || config.end > 0.0
        || trim_duration > 0.0
            && probe.duration > 0.0
            && (probe.duration - trim_duration).abs() > 0.01
    {
        if trim_duration > 0.0 {
            filters.push(format!(
                "trim=start={:.6}:duration={:.6}",
                start, trim_duration
            ));
        } else if start > 0.0 {
            filters.push(format!("trim=start={:.6}", start));
        }
    }
    if !filters.is_empty() {
        filters.push("setpts=PTS-STARTPTS".to_string());
    }
    if (speed - 1.0).abs() > 0.0001 {
        filters.push(format!("setpts=PTS/{:.6}", speed));
    }
    if let Some(crop) = &config.crop {
        if crop.width > 0.0 && crop.height > 0.0 {
            filters.push(format!(
                "crop=iw*{:.6}:ih*{:.6}:iw*{:.6}:ih*{:.6}",
                crop.width.clamp(0.0, 1.0),
                crop.height.clamp(0.0, 1.0),
                crop.x.clamp(0.0, 1.0),
                crop.y.clamp(0.0, 1.0)
            ));
        }
    }
    if config.rotate.abs() > 0.001 {
        let degrees = config.rotate.rem_euclid(360.0).round() as i32;
        match degrees {
            90 => filters.push("transpose=1".to_string()),
            180 => filters.push("transpose=1,transpose=1".to_string()),
            270 => filters.push("transpose=2".to_string()),
            _ => filters.push(format!(
                "rotate={:.6}:ow=rotw(iw):oh=roth(ih):fillcolor=black",
                config.rotate.to_radians()
            )),
        }
    }
    if config.flip_horizontal {
        filters.push("hflip".to_string());
    }
    if config.flip_vertical {
        filters.push("vflip".to_string());
    }
    if config.max_height > 0 || config.max_width > 0 {
        let height = if config.max_height > 0 {
            format!("'min(ih,{})'", config.max_height)
        } else {
            "-2".to_string()
        };
        let width = if config.max_width > 0 {
            format!("'min(iw,{})'", config.max_width)
        } else {
            "-2".to_string()
        };
        if config.max_width > 0 && config.max_height > 0 {
            filters.push(format!(
                "scale={width}:{height}:force_original_aspect_ratio=decrease"
            ));
        } else {
            filters.push(format!("scale={width}:{height}"));
        }
    }
    let contrast = config.contrast.unwrap_or(1.0);
    let saturation = config.saturation.unwrap_or(1.0);
    if config.brightness.abs() > 0.01
        || (contrast - 1.0).abs() > 0.001
        || (saturation - 1.0).abs() > 0.001
    {
        filters.push(format!(
            "eq=brightness={:.4}:contrast={:.4}:saturation={:.4}",
            config.brightness / 100.0,
            contrast,
            saturation
        ));
    }
    if config.grayscale {
        filters.push("hue=s=0".to_string());
    }
    if config.sepia {
        filters
            .push("colorchannelmixer=.393:.769:.189:0:.349:.686:.168:0:.272:.534:.131".to_string());
    }
    if config.blur > 0.0 {
        filters.push(format!("gblur=sigma={:.3}", config.blur));
    }
    if config.sharpen > 0.0 {
        filters.push(format!("unsharp=5:5:{:.3}", config.sharpen));
    }
    if config.framerate > 0.0 {
        filters.push(format!("fps={}", config.framerate));
    }
    if !config.subtitles_path.trim().is_empty() {
        let subtitle = ffmpeg::stage_filter_file(&config.subtitles_path, temps)?;
        filters.push(format!(
            "subtitles=filename='{}'",
            escape_filter_path(&subtitle)
        ));
    }
    if !config.watermark_text.trim().is_empty() {
        let (font, font_file) = fonts::font_file(&config.watermark_font)?;
        temps.push(font_file);
        let mut file = NamedTempFile::new()?;
        use std::io::Write;
        file.write_all(config.watermark_text.as_bytes())?;
        let font_name = font
            .file_name()
            .and_then(|value| value.to_str())
            .ok_or_else(|| anyhow::anyhow!("temporary font has no usable name"))?
            .to_string();
        let text_name = file
            .path()
            .file_name()
            .and_then(|value| value.to_str())
            .ok_or_else(|| anyhow::anyhow!("temporary text has no usable name"))?
            .to_string();
        let color = image_ops::filter_color(&config.watermark_color, "white")?;
        let x = config.watermark_x.clamp(0.0, 1.0);
        let y = config.watermark_y.clamp(0.0, 1.0);
        let size = if config.watermark_size > 0.0 {
            config.watermark_size
        } else {
            32.0
        };
        let mut filter = format!(
            "drawtext=fontfile='{}':textfile='{}':fontsize={:.0}:fontcolor={}:x=(w-text_w)*{:.4}:y=(h-text_h)*{:.4}",
            escape_filter_path(&font_name),
            escape_filter_path(&text_name),
            size,
            color,
            x,
            y
        );
        if config.watermark_start > 0.0 || config.watermark_end > 0.0 {
            let end = if config.watermark_end > 0.0 {
                config.watermark_end
            } else {
                output_duration
            };
            filter.push_str(&format!(
                ":enable='between(t,{:.3},{:.3})'",
                config.watermark_start.max(0.0),
                end
            ));
        }
        if let Some(opacity) = config.watermark_opacity {
            filter.push_str(&format!(":alpha='{:.3}'", opacity.clamp(0.0, 1.0)));
        }
        filters.push(filter);
        temps.push(file);
    }
    Ok(filters)
}

fn codec_is_copy_compatible(value: &str) -> bool {
    let value = value.trim();
    value.is_empty() || value.eq_ignore_ascii_case("auto") || value.eq_ignore_ascii_case("copy")
}

fn audio_filter_chain(
    config: &ConvertConfig,
    probe_duration: f64,
    start: f64,
    trim_duration: f64,
    speed: f64,
    output_duration: f64,
    temps: &mut Vec<NamedTempFile>,
) -> Result<Vec<String>> {
    let _ = temps;
    let mut filters = Vec::new();
    let needs_trim = start > 0.0
        || config.end > 0.0
        || (trim_duration > 0.0
            && probe_duration > 0.0
            && (probe_duration - trim_duration).abs() > 0.01);
    if needs_trim {
        if trim_duration > 0.0 {
            filters.push(format!(
                "atrim=start={:.6}:duration={:.6}",
                start, trim_duration
            ));
        } else if start > 0.0 {
            filters.push(format!("atrim=start={:.6}", start));
        }
    }
    if !filters.is_empty() {
        filters.push("asetpts=PTS-STARTPTS".to_string());
    }
    if (speed - 1.0).abs() > 0.0001 {
        filters.extend(atempo_chain(speed));
    }
    if let Some(volume) = config.volume {
        if (volume - 1.0).abs() > 0.0001 {
            filters.push(format!("volume={:.4}", volume));
        }
    }
    if config.fade_in > 0.0 {
        filters.push(format!("afade=t=in:st=0:d={:.3}", config.fade_in));
    }
    if config.fade_out > 0.0 && output_duration > config.fade_out {
        filters.push(format!(
            "afade=t=out:st={:.3}:d={:.3}",
            output_duration - config.fade_out,
            config.fade_out
        ));
    }
    if config.normalize {
        filters.push("loudnorm=I=-16:TP=-1.5:LRA=11".to_string());
    }
    if config.remove_silence {
        filters.push("silenceremove=start_periods=1:start_duration=0.1:start_threshold=-50dB:stop_periods=-1:stop_duration=0.1:stop_threshold=-50dB".to_string());
    }
    if config.reverse {
        filters.push("areverse".to_string());
    }
    if config.sample_rate > 0 {
        filters.push(format!("aresample={}", config.sample_rate));
    }
    Ok(filters)
}

fn atempo_chain(mut speed: f64) -> Vec<String> {
    let mut filters = Vec::new();
    while speed > 2.0 {
        filters.push("atempo=2.0".to_string());
        speed /= 2.0;
    }
    while speed < 0.5 {
        filters.push("atempo=0.5".to_string());
        speed /= 0.5;
    }
    if (speed - 1.0).abs() > 0.0001 {
        filters.push(format!("atempo={:.6}", speed));
    }
    filters
}

fn escape_filter_path(path: &str) -> String {
    path.replace('\\', "\\\\")
        .replace(':', "\\:")
        .replace('\'', "\\'")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn test_probe() -> ProbeInfo {
        ProbeInfo {
            duration: 10.0,
            width: 1920,
            height: 1080,
            fps: 30.0,
            has_video: true,
            has_audio: true,
            video_codec: "h264".to_string(),
            audio_codec: "aac".to_string(),
            sample_rate: 48000,
            channels: 2,
            container: "mp4".to_string(),
            size: 100,
        }
    }

    #[test]
    fn maps_target_kinds() {
        assert_eq!(kind_for("mp4"), Kind::Video);
        assert_eq!(kind_for("webm"), Kind::Video);
        assert_eq!(kind_for("mp3"), Kind::Audio);
        assert_eq!(kind_for("flac"), Kind::Audio);
        assert_eq!(kind_for("png"), Kind::Image);
        assert_eq!(kind_for("frames"), Kind::Frames);
    }

    #[test]
    fn splits_atempo_into_supported_steps() {
        let fast = atempo_chain(3.0).join(" ");
        assert!(fast.contains("atempo=2.0"));
        assert!(fast.contains("atempo=1.5"));
        let slow = atempo_chain(0.25).join(" ");
        assert_eq!(slow.matches("atempo=0.5").count(), 2);
    }

    #[test]
    fn builds_trim_speed_crop_and_resize_filters() {
        let config = ConvertConfig {
            max_height: 720,
            crop: Some(CropConfig {
                x: 0.1,
                y: 0.2,
                width: 0.5,
                height: 0.5,
            }),
            rotate: 90.0,
            brightness: 10.0,
            contrast: Some(1.2),
            ..ConvertConfig::default()
        };
        let mut temps = Vec::new();
        let filters =
            video_filter_chain(&config, &test_probe(), 1.0, 4.0, 2.0, 2.0, &mut temps).unwrap();
        let joined = filters.join(",");
        assert!(joined.contains("trim=start=1.000000:duration=4.000000"));
        assert!(joined.contains("setpts=PTS/2.000000"));
        assert!(joined.contains("crop=iw*0.500000"));
        assert!(joined.contains("transpose=1"));
        assert!(joined.contains("scale=-2:'min(ih,720)'"));
        assert!(joined.contains("eq=brightness=0.1000"));
    }

    #[test]
    fn remux_mode_preserves_copy_when_the_full_input_is_used() {
        let config = ConvertConfig {
            mode: "copy".to_string(),
            video_codec: "auto".to_string(),
            audio_codec: "auto".to_string(),
            ..ConvertConfig::default()
        };
        let temps = Vec::<NamedTempFile>::new();
        let (args, _, _) =
            build_args(&config, &test_probe(), "input.mkv", "output.mkv", "mkv").unwrap();
        assert!(args
            .windows(2)
            .any(|pair| pair[0] == "-c" && pair[1] == "copy"));
        assert!(!args.iter().any(|arg| arg == "-vf" || arg == "-af"));
        assert!(temps.is_empty());
    }

    #[test]
    fn audio_filters_include_trim_speed_volume_fades_and_normalize() {
        let config = ConvertConfig {
            volume: Some(0.5),
            fade_in: 1.0,
            fade_out: 1.0,
            normalize: true,
            remove_silence: true,
            reverse: true,
            ..ConvertConfig::default()
        };
        let mut temps = Vec::new();
        let filters = audio_filter_chain(&config, 10.0, 1.0, 4.0, 1.5, 3.0, &mut temps).unwrap();
        let joined = filters.join(",");
        assert!(joined.contains("atrim=start=1.000000:duration=4.000000"));
        assert!(joined.contains("atempo=1.500000"));
        assert!(joined.contains("volume=0.5000"));
        assert!(joined.contains("afade=t=in:st=0:d=1.000"));
        assert!(joined.contains("afade=t=out:st=2.000:d=1.000"));
        assert!(joined.contains("loudnorm"));
        assert!(joined.contains("silenceremove"));
        assert!(joined.contains("areverse"));
    }
}
