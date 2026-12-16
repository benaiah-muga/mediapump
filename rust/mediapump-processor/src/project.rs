use anyhow::{anyhow, bail, Context, Result};
use serde::Deserialize;
use serde_json::Value;
use std::io::Write;
use std::path::Path;
use tempfile::NamedTempFile;

use crate::codec;
use crate::ffmpeg;
use crate::fonts;
use crate::image_ops;
use crate::protocol::{emit_progress, emit_result, require_file, Request};

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct VideoProject {
    title: String,
    width: u32,
    height: u32,
    fps: f64,
    background: String,
    clips: Vec<VideoClip>,
    audio_tracks: Vec<AudioTrack>,
    overlays: Vec<Overlay>,
    subtitles: Vec<SubtitleTrack>,
}

impl Default for VideoProject {
    fn default() -> Self {
        Self {
            title: String::new(),
            width: 1920,
            height: 1080,
            fps: 30.0,
            background: "#000000".to_string(),
            clips: Vec::new(),
            audio_tracks: Vec::new(),
            overlays: Vec::new(),
            subtitles: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct VideoClip {
    id: String,
    file_id: String,
    source_start: f64,
    duration: f64,
    timeline_start: f64,
    speed: f64,
    volume: f64,
    muted: bool,
    fit: String,
    crop: Option<CropConfig>,
    rotate: f64,
    flip_horizontal: bool,
    flip_vertical: bool,
    brightness: f64,
    contrast: f64,
    saturation: f64,
    blur: f64,
    grayscale: bool,
    sepia: bool,
    fade_in: f64,
    fade_out: f64,
}

impl Default for VideoClip {
    fn default() -> Self {
        Self {
            id: String::new(),
            file_id: String::new(),
            source_start: 0.0,
            duration: 0.0,
            timeline_start: 0.0,
            speed: 1.0,
            volume: 1.0,
            muted: false,
            fit: "contain".to_string(),
            crop: None,
            rotate: 0.0,
            flip_horizontal: false,
            flip_vertical: false,
            brightness: 0.0,
            contrast: 1.0,
            saturation: 1.0,
            blur: 0.0,
            grayscale: false,
            sepia: false,
            fade_in: 0.0,
            fade_out: 0.0,
        }
    }
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct CropConfig {
    x: f64,
    y: f64,
    width: f64,
    height: f64,
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct AudioTrack {
    id: String,
    name: String,
    volume: f64,
    muted: bool,
    solo: bool,
    clips: Vec<AudioClip>,
}

impl Default for AudioTrack {
    fn default() -> Self {
        Self {
            id: String::new(),
            name: String::new(),
            volume: 1.0,
            muted: false,
            solo: false,
            clips: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct AudioClip {
    id: String,
    file_id: String,
    source_start: f64,
    duration: f64,
    timeline_start: f64,
    speed: f64,
    volume: f64,
    fade_in: f64,
    fade_out: f64,
    reverse: bool,
    pitch: f64,
    noise_reduction: bool,
    remove_silence: bool,
    muted: bool,
}

impl Default for AudioClip {
    fn default() -> Self {
        Self {
            id: String::new(),
            file_id: String::new(),
            source_start: 0.0,
            duration: 0.0,
            timeline_start: 0.0,
            speed: 1.0,
            volume: 1.0,
            fade_in: 0.0,
            fade_out: 0.0,
            reverse: false,
            pitch: 0.0,
            noise_reduction: false,
            remove_silence: false,
            muted: false,
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct Overlay {
    id: String,
    kind: String,
    text: String,
    file_id: String,
    start: f64,
    duration: f64,
    x: f64,
    y: f64,
    width: f64,
    font: String,
    font_size: f64,
    color: String,
    background: String,
    padding: u32,
    opacity: Option<f64>,
    align: String,
}

impl Default for Overlay {
    fn default() -> Self {
        Self {
            id: String::new(),
            kind: "text".to_string(),
            text: String::new(),
            file_id: String::new(),
            start: 0.0,
            duration: 0.0,
            x: 0.1,
            y: 0.9,
            width: 0.2,
            font: "sans".to_string(),
            font_size: 40.0,
            color: "#ffffff".to_string(),
            background: String::new(),
            padding: 0,
            opacity: Some(1.0),
            align: "left".to_string(),
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct SubtitleTrack {
    id: String,
    file_id: String,
    subtitle_index: u32,
    start: f64,
    duration: f64,
}

impl Default for SubtitleTrack {
    fn default() -> Self {
        Self {
            id: String::new(),
            file_id: String::new(),
            subtitle_index: 0,
            start: 0.0,
            duration: 0.0,
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct AudioProject {
    title: String,
    sample_rate: u32,
    channels: u32,
    audio_tracks: Vec<AudioTrack>,
}

impl Default for AudioProject {
    fn default() -> Self {
        Self {
            title: String::new(),
            sample_rate: 48000,
            channels: 2,
            audio_tracks: Vec::new(),
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct VideoExport {
    target_format: String,
    width: Option<u32>,
    height: Option<u32>,
    fps: Option<f64>,
    video_codec: String,
    audio_codec: String,
    video_bitrate_kbps: f64,
    audio_bitrate_kbps: f64,
    crf: Option<u32>,
    mode: String,
}

impl Default for VideoExport {
    fn default() -> Self {
        Self {
            target_format: "mp4".to_string(),
            width: None,
            height: None,
            fps: None,
            video_codec: String::new(),
            audio_codec: String::new(),
            video_bitrate_kbps: 0.0,
            audio_bitrate_kbps: 0.0,
            crf: None,
            mode: "high".to_string(),
        }
    }
}

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct AudioExport {
    target_format: String,
    bitrate_kbps: f64,
    sample_rate: Option<u32>,
    channels: Option<u32>,
    normalize: bool,
}

impl Default for AudioExport {
    fn default() -> Self {
        Self {
            target_format: "mp3".to_string(),
            bitrate_kbps: 192.0,
            sample_rate: None,
            channels: None,
            normalize: false,
        }
    }
}

pub fn run_video_export(request: &Request) -> Result<()> {
    let output = request.output_path()?;
    let project_value = request
        .config
        .get("project")
        .cloned()
        .ok_or_else(|| anyhow!("The video project is missing."))?;
    let export_value = request.config.get("export").cloned().unwrap_or(Value::Null);
    let project: VideoProject =
        serde_json::from_value(project_value).context("parse video project")?;
    let export: VideoExport =
        serde_json::from_value(export_value).context("parse video export settings")?;
    if project.clips.is_empty() {
        bail!("Add at least one video clip to the timeline before exporting.");
    }
    let width = export.width.unwrap_or(project.width).max(16);
    let height = export.height.unwrap_or(project.height).max(16);
    let fps = export.fps.unwrap_or(project.fps).max(1.0);
    let total = video_total(&project);
    if total <= 0.0 {
        bail!("The timeline has no duration.");
    }
    let mut args = vec!["-y".to_string()];
    let mut inputs = InputPlan::new(&mut args);
    let base_spec = format!(
        "color=c={}:s={}x{}:r={}:d={:.3}",
        image_ops::filter_color(&project.background, "black")?,
        width,
        height,
        fps,
        total
    );
    inputs.add_raw(vec![
        "-f".to_string(),
        "lavfi".to_string(),
        "-i".to_string(),
        base_spec,
    ]);
    let mut graph = Vec::new();
    let mut temp_files: Vec<NamedTempFile> = Vec::new();
    let mut video_labels: Vec<(f64, f64, String)> = Vec::new();
    let mut audio_labels: Vec<String> = Vec::new();
    let mut clip_order: Vec<&VideoClip> = project.clips.iter().collect();
    clip_order.sort_by(|a, b| {
        a.timeline_start
            .partial_cmp(&b.timeline_start)
            .unwrap_or(std::cmp::Ordering::Equal)
    });
    for clip in clip_order {
        let path = asset_path(request, &clip.file_id)?;
        let probe = ffmpeg::probe(&request.ffprobe(), &path)?;
        if !probe.has_video {
            bail!("Clip {} has no video stream.", clip_label(clip));
        }
        let input_index = inputs.add_input(&path, None);
        let label = format!("[vc{}]", input_index);
        let mut filters = Vec::new();
        let speed = if clip.speed > 0.0 { clip.speed } else { 1.0 };
        let source_duration = (clip.duration * speed).max(0.01);
        filters.push(format!(
            "trim=start={:.6}:duration={:.6}",
            clip.source_start.max(0.0),
            source_duration
        ));
        filters.push("setpts=PTS-STARTPTS".to_string());
        if (speed - 1.0).abs() > 0.0001 {
            filters.push(format!("setpts=PTS/{:.6}", speed));
        }
        if let Some(crop) = &clip.crop {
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
        if clip.rotate.abs() > 0.001 {
            let degrees = clip.rotate.rem_euclid(360.0).round() as i32;
            match degrees {
                90 => filters.push("transpose=1".to_string()),
                180 => filters.push("transpose=1,transpose=1".to_string()),
                270 => filters.push("transpose=2".to_string()),
                _ => filters.push(format!(
                    "rotate={:.6}:ow=rotw(iw):oh=roth(ih):fillcolor=black",
                    clip.rotate.to_radians()
                )),
            }
        }
        if clip.flip_horizontal {
            filters.push("hflip".to_string());
        }
        if clip.flip_vertical {
            filters.push("vflip".to_string());
        }
        let fit = clip.fit.trim().to_ascii_lowercase();
        match fit.as_str() {
            "cover" | "fill" => filters.push(format!("scale={width}:{height}:force_original_aspect_ratio=increase,crop={width}:{height}")),
            "stretch" => filters.push(format!("scale={width}:{height}")),
            _ => filters.push(format!(
                "scale={width}:{height}:force_original_aspect_ratio=decrease,pad={width}:{height}:(ow-iw)/2:(oh-ih)/2:color={}",
                image_ops::filter_color(&project.background, "black")?
            )),
        }
        filters.push("setsar=1".to_string());
        if clip.brightness.abs() > 0.01
            || (clip.contrast - 1.0).abs() > 0.001
            || (clip.saturation - 1.0).abs() > 0.001
        {
            filters.push(format!(
                "eq=brightness={:.4}:contrast={:.4}:saturation={:.4}",
                clip.brightness / 100.0,
                clip.contrast,
                clip.saturation
            ));
        }
        if clip.grayscale {
            filters.push("hue=s=0".to_string());
        }
        if clip.sepia {
            filters.push(
                "colorchannelmixer=.393:.769:.189:0:.349:.686:.168:0:.272:.534:.131".to_string(),
            );
        }
        if clip.blur > 0.0 {
            filters.push(format!("gblur=sigma={:.3}", clip.blur));
        }
        if clip.fade_in > 0.0 {
            filters.push(format!(
                "fade=t=in:st=0:d={:.3}",
                clip.fade_in.min(clip.duration)
            ));
        }
        if clip.fade_out > 0.0 && clip.duration > clip.fade_out {
            filters.push(format!(
                "fade=t=out:st={:.3}:d={:.3}",
                clip.duration - clip.fade_out,
                clip.fade_out
            ));
        }
        filters.push(format!("fps={fps:.4}"));
        filters.push(format!("setpts=PTS+{:.6}/TB", clip.timeline_start.max(0.0)));
        graph.push(format!("[{input_index}:v]{} {label}", filters.join(",")));
        video_labels.push((clip.timeline_start.max(0.0), clip.duration, label));
        if !clip.muted && probe.has_audio && clip.volume > 0.0 {
            let audio_label = format!("[ac{}]", input_index);
            let mut chain = vec![
                format!(
                    "atrim=start={:.6}:duration={:.6}",
                    clip.source_start.max(0.0),
                    source_duration
                ),
                "asetpts=PTS-STARTPTS".to_string(),
            ];
            chain.extend(atempo_chain(speed));
            if (clip.volume - 1.0).abs() > 0.0001 {
                chain.push(format!("volume={:.4}", clip.volume));
            }
            if clip.fade_in > 0.0 {
                chain.push(format!(
                    "afade=t=in:st=0:d={:.3}",
                    clip.fade_in.min(clip.duration)
                ));
            }
            if clip.fade_out > 0.0 && clip.duration > clip.fade_out {
                chain.push(format!(
                    "afade=t=out:st={:.3}:d={:.3}",
                    clip.duration - clip.fade_out,
                    clip.fade_out
                ));
            }
            chain.push(format!(
                "adelay={}:all=1",
                (clip.timeline_start.max(0.0) * 1000.0).round() as i64
            ));
            graph.push(format!(
                "[{input_index}:a]{} {audio_label}",
                chain.join(",")
            ));
            audio_labels.push(audio_label);
        }
    }
    let some_solo = project.audio_tracks.iter().any(|track| track.solo);
    for track in &project.audio_tracks {
        if track.muted || (some_solo && !track.solo) || track.volume <= 0.0 {
            continue;
        }
        for clip in &track.clips {
            if clip.muted {
                continue;
            }
            let path = asset_path(request, &clip.file_id)?;
            let probe = ffmpeg::probe(&request.ffprobe(), &path)?;
            if !probe.has_audio {
                bail!("Audio clip {} has no audio stream.", clip_label(clip));
            }
            let input_index = inputs.add_input(&path, None);
            let label = format!("[ac{}]", input_index);
            let chain = audio_clip_chain(clip, track.volume, probe.sample_rate, &request.config);
            graph.push(format!("[{input_index}:a]{} {label}", chain.join(",")));
            audio_labels.push(label);
        }
    }
    let mut current = "[0:v]".to_string();
    for (index, (_, _, label)) in video_labels.iter().enumerate() {
        let out = format!("[vov{index}]");
        graph.push(format!(
            "{current}{label}overlay=0:0:eof_action=pass:repeatlast=0:shortest=0{out}"
        ));
        current = out;
    }
    for (index, overlay) in project.overlays.iter().enumerate() {
        if overlay.kind == "text" || (!overlay.text.trim().is_empty()) {
            if overlay.text.trim().is_empty() {
                continue;
            }
            let (font, font_file) = fonts::font_file(&overlay.font)?;
            temp_files.push(font_file);
            let mut file = NamedTempFile::new()?;
            file.write_all(overlay.text.as_bytes())?;
            let text_path = file
                .path()
                .file_name()
                .and_then(|value| value.to_str())
                .ok_or_else(|| anyhow!("temporary text has no usable name"))?
                .to_string();
            let font_path = font
                .file_name()
                .and_then(|value| value.to_str())
                .ok_or_else(|| anyhow!("temporary font has no usable name"))?
                .to_string();
            let size = if overlay.font_size > 0.0 {
                overlay.font_size
            } else {
                42.0
            };
            let color = text_color(&overlay.color, overlay.opacity.unwrap_or(1.0))?;
            let x = overlay.x.clamp(0.0, 1.0);
            let y = overlay.y.clamp(0.0, 1.0);
            let mut filter = format!(
                "drawtext=fontfile='{}':textfile='{}':fontsize={:.0}:fontcolor={}:x=(w-text_w)*{:.4}:y=(h-text_h)*{:.4}",
                escape_filter_path(&font_path), escape_filter_path(&text_path), size, color, x, y
            );
            if overlay.start > 0.0 || overlay.duration > 0.0 {
                let end = if overlay.duration > 0.0 {
                    overlay.start.max(0.0) + overlay.duration
                } else {
                    total
                };
                filter.push_str(&format!(
                    ":enable='between(t,{:.3},{:.3})'",
                    overlay.start.max(0.0),
                    end
                ));
            }
            if !overlay.background.trim().is_empty() {
                let boxcolor = image_ops::filter_color(overlay.background.trim(), "black")?;
                filter.push_str(&format!(
                    ":box=1:boxcolor={}:boxborderw={}",
                    boxcolor, overlay.padding
                ));
            }
            let out = format!("[vtx{index}]");
            graph.push(format!("{current}{filter}{out}"));
            current = out;
            temp_files.push(file);
        }
    }
    for (index, overlay) in project.overlays.iter().enumerate() {
        if overlay.kind != "image" || overlay.file_id.trim().is_empty() {
            continue;
        }
        let path = asset_path(request, &overlay.file_id)?;
        let duration = if overlay.duration > 0.0 {
            overlay.duration
        } else {
            total - overlay.start.max(0.0)
        };
        let input_index = inputs.add_input(&path, Some(duration.max(0.01)));
        let width_fraction = if overlay.width > 0.0 {
            overlay.width.clamp(0.01, 1.0)
        } else {
            0.2
        };
        let target_width = ((width as f64) * width_fraction).round().max(1.0) as u32;
        let opacity = overlay.opacity.unwrap_or(1.0).clamp(0.0, 1.0);
        let label = format!("[ovi{index}]");
        graph.push(format!(
            "[{input_index}:v]scale={target_width}:-2,format=rgba,colorchannelmixer=aa={:.3},setpts=PTS-STARTPTS+{:.6}/TB{label}",
            opacity, overlay.start.max(0.0)
        ));
        let out = format!("[vov{index}x{}]", input_index);
        let x = overlay.x.clamp(0.0, 1.0);
        let y = overlay.y.clamp(0.0, 1.0);
        graph.push(format!(
            "{current}{label}overlay=x=(W-w)*{:.4}:y=(H-h)*{:.4}:eof_action=pass:repeatlast=0:shortest=0{out}",
            x, y
        ));
        current = out;
    }
    for (index, subtitle) in project.subtitles.iter().enumerate() {
        if subtitle.file_id.trim().is_empty() {
            continue;
        }
        let key = format!("{}:subtitle:{}", subtitle.file_id, subtitle.subtitle_index);
        let path = request
            .assets
            .get(&key)
            .cloned()
            .ok_or_else(|| anyhow!("The subtitle file is no longer available."))?;
        let staged_subtitle = ffmpeg::stage_filter_file(&path, &mut temp_files)?;
        let base = format!("[vbase{index}]");
        let sub_in = format!("[vsubsrc{index}]");
        let sub_out = format!("[vsub{index}]");
        graph.push(format!("{current}split=2{base}{sub_in}"));
        let mut chain = Vec::new();
        if subtitle.start > 0.0 {
            chain.push(format!("setpts=PTS-{:.3}/TB", subtitle.start));
        }
        chain.push(format!(
            "subtitles=filename='{}'",
            escape_filter_path(&staged_subtitle)
        ));
        if subtitle.start > 0.0 {
            chain.push(format!("setpts=PTS+{:.3}/TB", subtitle.start));
        }
        graph.push(format!("{sub_in}{}{sub_out}", chain.join(",")));
        let end = if subtitle.duration > 0.0 {
            subtitle.start.max(0.0) + subtitle.duration
        } else {
            total
        };
        let out = format!("[vsubout{index}]");
        graph.push(format!(
            "{base}{sub_out}overlay=0:0:enable='between(t,{:.3},{:.3})'{out}",
            subtitle.start.max(0.0),
            end
        ));
        current = out;
    }
    let vout_label = "[vout]";
    graph.push(format!("{current}format=yuv420p{vout_label}"));
    let audio_out = mix_audio(
        &audio_labels,
        total,
        48000,
        &request.config,
        export.audio_codec.trim(),
        export.target_format.as_str(),
        export.audio_bitrate_kbps,
        &mut graph,
        &mut args,
    )?;
    let script = write_filter_script(&graph)?;
    args.extend([
        "-filter_complex_script".to_string(),
        script.path().to_string_lossy().to_string(),
    ]);
    args.extend([
        "-map".to_string(),
        vout_label.to_string(),
        "-map".to_string(),
        audio_out,
    ]);
    codec::apply_video_codec(
        &mut args,
        &export.target_format,
        &export.video_codec,
        &export.mode,
        export.crf,
        export.video_bitrate_kbps,
    )?;
    codec::apply_audio_codec(
        &mut args,
        &export.target_format,
        &export.audio_codec,
        export.audio_bitrate_kbps,
    );
    args.extend([
        "-ar".to_string(),
        "48000".to_string(),
        "-ac".to_string(),
        "2".to_string(),
    ]);
    if matches!(export.target_format.as_str(), "mp4" | "mov") {
        args.extend(["-movflags".to_string(), "+faststart".to_string()]);
    }
    args.push(output.clone());
    emit_progress(0.0, None, Some("preparing".to_string()), None);
    let temp_dir = std::env::temp_dir();
    ffmpeg::run_in(&request.ffmpeg(), &args, total, "export", Some(&temp_dir))?;
    drop(script);
    drop(temp_files);
    if !Path::new(&output).exists() {
        bail!("FFmpeg finished without creating the exported video.");
    }
    emit_result(Some(output), vec![], serde_json::json!({}), None);
    Ok(())
}

pub fn run_audio_export(request: &Request) -> Result<()> {
    let output = request.output_path()?;
    let project_value = request
        .config
        .get("project")
        .cloned()
        .ok_or_else(|| anyhow!("The audio project is missing."))?;
    let export_value = request.config.get("export").cloned().unwrap_or(Value::Null);
    let project: AudioProject =
        serde_json::from_value(project_value).context("parse audio project")?;
    let export: AudioExport =
        serde_json::from_value(export_value).context("parse audio export settings")?;
    if project
        .audio_tracks
        .iter()
        .all(|track| track.clips.is_empty())
    {
        bail!("Add at least one audio clip to the timeline before exporting.");
    }
    let total = audio_total(&project);
    if total <= 0.0 {
        bail!("The audio timeline has no duration.");
    }
    let mut args = vec!["-y".to_string()];
    let mut inputs = InputPlan::new(&mut args);
    let mut graph = Vec::new();
    let mut labels = Vec::new();
    let some_solo = project.audio_tracks.iter().any(|track| track.solo);
    for track in &project.audio_tracks {
        if track.muted || (some_solo && !track.solo) || track.volume <= 0.0 {
            continue;
        }
        for clip in &track.clips {
            if clip.muted {
                continue;
            }
            let path = asset_path(request, &clip.file_id)?;
            let probe = ffmpeg::probe(&request.ffprobe(), &path)?;
            if !probe.has_audio {
                bail!("Audio clip {} has no audio stream.", clip_label(clip));
            }
            let input_index = inputs.add_input(&path, None);
            let label = format!("[ac{}]", input_index);
            graph.push(format!(
                "[{input_index}:a]{} {label}",
                audio_clip_chain(clip, track.volume, probe.sample_rate, &request.config).join(",")
            ));
            labels.push(label);
        }
    }
    if labels.is_empty() {
        bail!("No audible audio clips remain after applying track mute and solo settings.");
    }
    let out_label = mix_audio(
        &labels,
        total,
        project.sample_rate.max(8000),
        &request.config,
        "",
        "",
        export.bitrate_kbps,
        &mut graph,
        &mut args,
    )?;
    if export.normalize {
        // mix_audio already emits [aout]; add a final loudness pass.
        let temp = "[anorm]";
        graph.push(format!("{out_label}loudnorm=I=-16:TP=-1.5:LRA=11{temp}"));
        let script = write_filter_script(&graph)?;
        args.extend([
            "-filter_complex_script".to_string(),
            script.path().to_string_lossy().to_string(),
        ]);
        args.extend(["-map".to_string(), temp.to_string(), "-vn".to_string()]);
        codec::apply_audio_codec(
            &mut args,
            &export.target_format,
            &export.format_codec(),
            export.bitrate_kbps,
        );
        let rate = export.sample_rate.unwrap_or(project.sample_rate);
        if rate > 0 {
            args.extend(["-ar".to_string(), rate.to_string()]);
        }
        let channels = export.channels.unwrap_or(project.channels);
        if channels > 0 {
            args.extend(["-ac".to_string(), channels.to_string()]);
        }
        args.push(output.clone());
        emit_progress(0.0, None, Some("preparing".to_string()), None);
        ffmpeg::run(&request.ffmpeg(), &args, total, "export")?;
        drop(script);
        if !Path::new(&output).exists() {
            bail!("FFmpeg finished without creating the exported audio.");
        }
        emit_result(Some(output), vec![], serde_json::json!({}), None);
        return Ok(());
    }
    let script = write_filter_script(&graph)?;
    args.extend([
        "-filter_complex_script".to_string(),
        script.path().to_string_lossy().to_string(),
    ]);
    args.extend(["-map".to_string(), out_label, "-vn".to_string()]);
    codec::apply_audio_codec(
        &mut args,
        &export.target_format,
        &export.format_codec(),
        export.bitrate_kbps,
    );
    let rate = export.sample_rate.unwrap_or(project.sample_rate);
    if rate > 0 {
        args.extend(["-ar".to_string(), rate.to_string()]);
    }
    let channels = export.channels.unwrap_or(project.channels);
    if channels > 0 {
        args.extend(["-ac".to_string(), channels.to_string()]);
    }
    args.push(output.clone());
    emit_progress(0.0, None, Some("preparing".to_string()), None);
    ffmpeg::run(&request.ffmpeg(), &args, total, "export")?;
    drop(script);
    if !Path::new(&output).exists() {
        bail!("FFmpeg finished without creating the exported audio.");
    }
    emit_result(Some(output), vec![], serde_json::json!({}), None);
    Ok(())
}

impl AudioExport {
    fn format_codec(&self) -> String {
        match self.target_format.as_str() {
            "m4a" | "aac" => "aac".to_string(),
            "mp3" => "libmp3lame".to_string(),
            "opus" => "libopus".to_string(),
            "ogg" => "libvorbis".to_string(),
            "flac" => "flac".to_string(),
            "wav" => "pcm_s16le".to_string(),
            "aiff" => "pcm_s16be".to_string(),
            other => other.to_string(),
        }
    }
}

struct InputPlan<'a> {
    args: &'a mut Vec<String>,
    next: usize,
}

impl<'a> InputPlan<'a> {
    fn new(args: &'a mut Vec<String>) -> Self {
        Self { args, next: 0 }
    }
    fn add_raw(&mut self, options: Vec<String>) -> usize {
        let index = self.next;
        self.args.extend(options);
        self.next += 1;
        index
    }
    fn add_input(&mut self, path: &str, loop_duration: Option<f64>) -> usize {
        let mut options = Vec::new();
        if let Some(duration) = loop_duration {
            options.extend([
                "-loop".to_string(),
                "1".to_string(),
                "-t".to_string(),
                format!("{:.3}", duration),
            ]);
        }
        options.extend(["-i".to_string(), path.to_string()]);
        self.add_raw(options)
    }
}

fn video_total(project: &VideoProject) -> f64 {
    let mut total: f64 = 0.0;
    for clip in &project.clips {
        total = total.max(clip.timeline_start + clip.duration);
    }
    for track in &project.audio_tracks {
        for clip in &track.clips {
            total = total.max(clip.timeline_start + clip.duration);
        }
    }
    for overlay in &project.overlays {
        if overlay.start + overlay.duration > total {
            total = overlay.start + overlay.duration;
        }
    }
    total.max(0.0)
}

fn audio_total(project: &AudioProject) -> f64 {
    let mut total: f64 = 0.0;
    for track in &project.audio_tracks {
        for clip in &track.clips {
            total = total.max(clip.timeline_start + clip.duration);
        }
    }
    total.max(0.0)
}

fn asset_path(request: &Request, file_id: &str) -> Result<String> {
    if file_id.trim().is_empty() {
        bail!("A clip is missing its library file ID.");
    }
    let path = request
        .assets
        .get(file_id)
        .cloned()
        .ok_or_else(|| anyhow!("A timeline asset is no longer in the library: {file_id}"))?;
    require_file(&path)?;
    Ok(path)
}

fn clip_label<T: std::fmt::Debug>(clip: &T) -> String {
    format!("{clip:?}")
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

fn audio_clip_chain(
    clip: &AudioClip,
    track_volume: f64,
    source_sample_rate: u32,
    _config: &Value,
) -> Vec<String> {
    let speed = if clip.speed > 0.0 { clip.speed } else { 1.0 };
    let source_duration = (clip.duration * speed).max(0.01);
    let mut chain = vec![
        format!(
            "atrim=start={:.6}:duration={:.6}",
            clip.source_start.max(0.0),
            source_duration
        ),
        "asetpts=PTS-STARTPTS".to_string(),
    ];
    if clip.pitch.abs() > 0.001 && source_sample_rate > 0 {
        let rate = source_sample_rate.max(8000);
        let ratio = 2.0_f64.powf(clip.pitch / 12.0);
        chain.push(format!("aresample={rate}"));
        chain.push(format!("asetrate={:.0}", rate as f64 * ratio));
        chain.push(format!("aresample={rate}"));
        chain.extend(atempo_chain(1.0 / ratio));
    }
    chain.extend(atempo_chain(speed));
    if clip.reverse {
        chain.push("areverse".to_string());
    }
    if clip.noise_reduction {
        chain.push("afftdn=nf=-25".to_string());
    }
    if clip.remove_silence {
        chain.push("silenceremove=start_periods=1:start_duration=0.1:start_threshold=-50dB:stop_periods=-1:stop_duration=0.1:stop_threshold=-50dB".to_string());
    }
    let volume = clip.volume * track_volume;
    if (volume - 1.0).abs() > 0.0001 {
        chain.push(format!("volume={:.4}", volume));
    }
    if clip.fade_in > 0.0 {
        chain.push(format!(
            "afade=t=in:st=0:d={:.3}",
            clip.fade_in.min(clip.duration)
        ));
    }
    if clip.fade_out > 0.0 && clip.duration > clip.fade_out {
        chain.push(format!(
            "afade=t=out:st={:.3}:d={:.3}",
            clip.duration - clip.fade_out,
            clip.fade_out
        ));
    }
    chain.push(format!(
        "adelay={}:all=1",
        (clip.timeline_start.max(0.0) * 1000.0).round() as i64
    ));
    chain
}

#[allow(clippy::too_many_arguments)]
fn mix_audio(
    labels: &[String],
    total: f64,
    sample_rate: u32,
    _config: &Value,
    _audio_codec: &str,
    _target: &str,
    _bitrate: f64,
    graph: &mut Vec<String>,
    _args: &mut Vec<String>,
) -> Result<String> {
    let out = "[aout]".to_string();
    if labels.is_empty() {
        graph.push(format!(
            "anullsrc=r={}:cl=stereo:d={:.3}{out}",
            sample_rate.max(8000),
            total
        ));
        return Ok(out);
    }
    if labels.len() == 1 {
        graph.push(format!(
            "{}apad=whole_dur={:.3},atrim=0:{:.3},alimiter=limit=0.95{out}",
            labels[0], total, total
        ));
        return Ok(out);
    }
    graph.push(format!(
        "{}amix=inputs={}:duration=longest:dropout_transition=0:normalize=0,apad=whole_dur={:.3},atrim=0:{:.3},alimiter=limit=0.95{out}",
        labels.join(""), labels.len(), total, total
    ));
    Ok(out)
}

fn write_filter_script(graph: &[String]) -> Result<NamedTempFile> {
    let mut file = NamedTempFile::new()?;
    file.write_all(graph.join(";").as_bytes())?;
    file.flush()?;
    Ok(file)
}

fn text_color(value: &str, opacity: f64) -> Result<String> {
    let color = image_ops::filter_color(value, "#ffffff")?;
    let base = &color[..7];
    if opacity >= 0.999 {
        Ok(base.to_string())
    } else {
        Ok(format!("{base}@{:.3}", opacity.clamp(0.0, 1.0)))
    }
}

fn escape_filter_path(path: &str) -> String {
    path.replace('\\', "\\\\")
        .replace(':', "\\:")
        .replace('\'', "\\'")
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn totals_include_video_audio_and_overlays() {
        let mut project = VideoProject {
            clips: vec![VideoClip {
                timeline_start: 2.0,
                duration: 3.0,
                ..VideoClip::default()
            }],
            audio_tracks: vec![AudioTrack {
                clips: vec![AudioClip {
                    timeline_start: 4.0,
                    duration: 2.0,
                    ..AudioClip::default()
                }],
                ..AudioTrack::default()
            }],
            overlays: vec![Overlay {
                start: 1.0,
                duration: 8.0,
                ..Overlay::default()
            }],
            ..VideoProject::default()
        };
        assert_eq!(video_total(&project), 9.0);
        project.overlays.clear();
        assert_eq!(video_total(&project), 6.0);
        let audio = AudioProject {
            audio_tracks: vec![AudioTrack {
                clips: vec![AudioClip {
                    timeline_start: 4.0,
                    duration: 2.0,
                    ..AudioClip::default()
                }],
                ..AudioTrack::default()
            }],
            ..AudioProject::default()
        };
        assert_eq!(audio_total(&audio), 6.0);
    }

    #[test]
    fn audio_chain_contains_editing_filters() {
        let clip = AudioClip {
            file_id: "clip".to_string(),
            timeline_start: 2.0,
            duration: 5.0,
            speed: 1.0,
            fade_in: 0.5,
            fade_out: 0.5,
            reverse: true,
            pitch: 2.0,
            noise_reduction: true,
            remove_silence: true,
            source_start: 1.0,
            ..AudioClip::default()
        };
        let chain = audio_clip_chain(&clip, 0.5, 48000, &Value::Null);
        let joined = chain.join(",");
        assert!(joined.contains("atrim=start=1.000000:duration=5.000000"));
        assert!(joined.contains("asetrate=53878"));
        assert!(joined.contains("atempo=0.890899"));
        assert!(joined.contains("areverse"));
        assert!(joined.contains("afftdn=nf=-25"));
        assert!(joined.contains("silenceremove"));
        assert!(joined.contains("volume=0.5000"));
        assert!(joined.contains("afade=t=in:st=0:d=0.500"));
        assert!(joined.contains("afade=t=out:st=4.500:d=0.500"));
        assert!(joined.contains("adelay=2000:all=1"));
    }

    #[test]
    fn mixes_labels_and_pads_to_total_duration() {
        let mut graph = Vec::new();
        let mut args = Vec::new();
        let out = mix_audio(
            &["[a1]".to_string(), "[a2]".to_string()],
            12.0,
            48000,
            &Value::Null,
            "",
            "",
            0.0,
            &mut graph,
            &mut args,
        )
        .unwrap();
        assert_eq!(out, "[aout]");
        let joined = graph.join(";");
        assert!(joined.contains("amix=inputs=2"));
        assert!(joined.contains("apad=whole_dur=12.000"));
        assert!(joined.contains("atrim=0:12.000"));

        let mut silent_graph = Vec::new();
        let silent = mix_audio(
            &[],
            8.0,
            48000,
            &Value::Null,
            "",
            "",
            0.0,
            &mut silent_graph,
            &mut args,
        )
        .unwrap();
        assert_eq!(silent, "[aout]");
        assert!(silent_graph
            .join(";")
            .contains("anullsrc=r=48000:cl=stereo:d=8.000"));
    }

    #[test]
    fn exposes_audio_export_encoder_names() {
        let mut export = AudioExport::default();
        assert_eq!(export.format_codec(), "libmp3lame");
        export.target_format = "m4a".to_string();
        assert_eq!(export.format_codec(), "aac");
        export.target_format = "flac".to_string();
        assert_eq!(export.format_codec(), "flac");
    }
}
