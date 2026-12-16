use ab_glyph::{FontArc, PxScale};
use anyhow::{anyhow, bail, Context, Result};
use image::codecs::avif::AvifEncoder;
use image::codecs::gif::GifDecoder;
use image::codecs::jpeg::JpegEncoder;
use image::imageops::{self, FilterType};
use image::AnimationDecoder;
use image::ImageReader;
use image::{DynamicImage, ImageEncoder, ImageFormat, Rgba, RgbaImage};
use imageproc::drawing::{draw_filled_rect_mut, draw_text_mut, text_size};
use imageproc::geometric_transformations::{rotate_about_center, Interpolation};
use imageproc::rect::Rect;
use rayon::prelude::*;
use serde::Deserialize;
use std::collections::{HashMap, HashSet};
use std::fs::File;
use std::io::BufReader;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::Mutex;

use crate::fonts;
use crate::protocol::{emit_progress, emit_result, require_file, Request};

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase", default)]
struct ImageConfig {
    output_format: String,
    quality: u8,
    crop: Option<CropConfig>,
    width: Option<u32>,
    height: Option<u32>,
    percent: Option<f64>,
    resize_mode: String,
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
    border_width: u32,
    border_color: String,
    padding: u32,
    corner_radius: u32,
    background: String,
    texts: Vec<TextConfig>,
    watermark: Option<WatermarkConfig>,
    keep_metadata: bool,
    columns: u32,
    gap: u32,
    cell_size: u32,
    name_suffix: String,
    fps: f64,
    max_frames: u32,
}

impl Default for ImageConfig {
    fn default() -> Self {
        Self {
            output_format: String::new(),
            quality: 88,
            crop: None,
            width: None,
            height: None,
            percent: None,
            resize_mode: "fit".to_string(),
            rotate: 0.0,
            flip_horizontal: false,
            flip_vertical: false,
            brightness: 0.0,
            contrast: Some(1.0),
            saturation: Some(1.0),
            grayscale: false,
            sepia: false,
            blur: 0.0,
            sharpen: 0.0,
            border_width: 0,
            border_color: String::new(),
            padding: 0,
            corner_radius: 0,
            background: String::new(),
            texts: Vec::new(),
            watermark: None,
            keep_metadata: false,
            columns: 3,
            gap: 8,
            cell_size: 512,
            name_suffix: String::new(),
            fps: 0.0,
            max_frames: 0,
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

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct TextConfig {
    text: String,
    x: f64,
    y: f64,
    size: f64,
    color: String,
    font: String,
    align: String,
    opacity: Option<f64>,
    background: String,
    padding: u32,
}

#[derive(Debug, Clone, Deserialize, Default)]
#[serde(rename_all = "camelCase", default)]
struct WatermarkConfig {
    file_id: String,
    x: f64,
    y: f64,
    width: f64,
    opacity: Option<f64>,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum OutFormat {
    Jpeg,
    Png,
    WebP,
    Avif,
    Gif,
    Bmp,
    Tiff,
    Ico,
}

impl OutFormat {
    fn ext(self) -> &'static str {
        match self {
            Self::Jpeg => "jpg",
            Self::Png => "png",
            Self::WebP => "webp",
            Self::Avif => "avif",
            Self::Gif => "gif",
            Self::Bmp => "bmp",
            Self::Tiff => "tiff",
            Self::Ico => "ico",
        }
    }
    fn supports_metadata(self) -> bool {
        matches!(self, Self::Jpeg | Self::Png | Self::WebP | Self::Tiff)
    }
}

fn parse_format(value: &str) -> Result<OutFormat> {
    match value.trim().to_ascii_lowercase().as_str() {
        "jpg" | "jpeg" | "image/jpeg" => Ok(OutFormat::Jpeg),
        "png" | "image/png" => Ok(OutFormat::Png),
        "webp" | "image/webp" => Ok(OutFormat::WebP),
        "avif" | "image/avif" => Ok(OutFormat::Avif),
        "gif" | "image/gif" => Ok(OutFormat::Gif),
        "bmp" | "image/bmp" => Ok(OutFormat::Bmp),
        "tif" | "tiff" | "image/tiff" => Ok(OutFormat::Tiff),
        "ico" | "image/x-icon" => Ok(OutFormat::Ico),
        other => bail!("Unsupported image output format: {other}"),
    }
}

fn format_from_path(path: &str, fallback: &str) -> Result<OutFormat> {
    if !fallback.trim().is_empty() {
        return parse_format(fallback);
    }
    let ext = Path::new(path)
        .extension()
        .and_then(|value| value.to_str())
        .unwrap_or("");
    parse_format(ext)
}

pub fn run(request: &Request) -> Result<()> {
    let config: ImageConfig =
        serde_json::from_value(request.config.clone()).context("parse image configuration")?;
    match request.operation.as_str() {
        "image_edit" => process_single(request, &config),
        "image_batch" => process_batch(request, &config),
        "image_collage" => process_collage(request, &config),
        "image_gif_frames" => extract_gif_frames(request, &config),
        "extract_frames" => extract_frames(request, &config),
        other => bail!("Unsupported image operation: {other}"),
    }
}

fn process_single(request: &Request, config: &ImageConfig) -> Result<()> {
    let input = request.first_input()?;
    require_file(&input)?;
    let output = request.output_path()?;
    let format = format_from_path(&output, &config.output_format)?;
    if let Some(parent) = Path::new(&output).parent() {
        std::fs::create_dir_all(parent)?;
    }
    emit_progress(
        2.0,
        None,
        Some("image".to_string()),
        Some("Opening image".to_string()),
    );
    process_image_file(request, config, &input, &output, format, &request.assets)?;
    emit_progress(100.0, None, Some("image".to_string()), None);
    emit_result(Some(output), vec![], serde_json::json!({}), None);
    Ok(())
}

fn process_batch(request: &Request, config: &ImageConfig) -> Result<()> {
    if request.inputs.is_empty() {
        bail!("Choose at least one image for the batch.");
    }
    let output_dir = request
        .output_dir
        .clone()
        .or_else(|| {
            request
                .config
                .get("outputDir")
                .and_then(|v| v.as_str())
                .map(str::to_string)
        })
        .ok_or_else(|| anyhow!("Choose an output folder for the image batch."))?;
    std::fs::create_dir_all(&output_dir)?;
    let format = if config.output_format.trim().is_empty() {
        // Preserve each source format when the batch does not request a target.
        None
    } else {
        Some(parse_format(&config.output_format)?)
    };
    let name_suffix = safe_name_suffix(&config.name_suffix)?;
    let completed = AtomicUsize::new(0);
    let failed = Mutex::new(Vec::<String>::new());
    let outputs = Mutex::new(vec![String::new(); request.inputs.len()]);
    let reserved = Mutex::new(HashSet::<PathBuf>::new());
    let total = request.inputs.len();
    let ffmpeg = request.ffmpeg();
    request
        .inputs
        .par_iter()
        .enumerate()
        .for_each(|(index, input)| {
            let result = (|| -> Result<String> {
                require_file(input)?;
                let format = format.unwrap_or(format_from_path(input, "")?);
                let stem = Path::new(input)
                    .file_stem()
                    .and_then(|value| value.to_str())
                    .unwrap_or("image");
                let filename = format!("{}{}.{}", stem, name_suffix, format.ext());
                let output = reserve_unique_path(&Path::new(&output_dir).join(filename), &reserved);
                process_image_file_with_ffmpeg(
                    input,
                    &output.to_string_lossy(),
                    format,
                    config,
                    &ffmpeg,
                    &request.assets,
                )?;
                Ok(output.to_string_lossy().to_string())
            })();
            let done = completed.fetch_add(1, Ordering::SeqCst) + 1;
            emit_progress(
                done as f64 / total as f64 * 100.0,
                None,
                Some("image batch".to_string()),
                None,
            );
            match result {
                Ok(path) => outputs.lock().unwrap()[index] = path,
                Err(error) => failed.lock().unwrap().push(format!("{input}: {error:#}")),
            }
        });
    let errors = failed.into_inner().unwrap();
    if !errors.is_empty() {
        bail!(
            "{} of {} images failed: {}",
            errors.len(),
            total,
            errors.join("; ")
        );
    }
    let outputs: Vec<String> = outputs
        .into_inner()
        .unwrap()
        .into_iter()
        .filter(|value| !value.is_empty())
        .collect();
    let first = outputs.first().cloned();
    emit_result(first, outputs, serde_json::json!({}), None);
    Ok(())
}

fn process_collage(request: &Request, config: &ImageConfig) -> Result<()> {
    if request.inputs.is_empty() {
        bail!("Choose at least one image for the contact sheet.");
    }
    let output = request.output_path()?;
    if let Some(parent) = Path::new(&output).parent() {
        std::fs::create_dir_all(parent)?;
    }
    let format = format_from_path(&output, &config.output_format)?;
    let columns = config.columns.clamp(1, 12);
    let gap = config.gap.min(256);
    let cell = config.cell_size.clamp(64, 4096);
    let background = parse_color(&config.background, Rgba([20, 20, 20, 255]))?;
    let rows = (request.inputs.len() as u32).div_ceil(columns);
    let width = columns * cell + (columns + 1) * gap;
    let height = rows * cell + (rows + 1) * gap;
    let mut sheet = RgbaImage::from_pixel(width, height, background);
    for (index, input) in request.inputs.iter().enumerate() {
        require_file(input)?;
        let image = load_image(input)?.to_rgba8();
        let contained = fit_image(&image, cell, cell);
        let column = index as u32 % columns;
        let row = index as u32 / columns;
        let x = gap + column * (cell + gap);
        let y = gap + row * (cell + gap);
        imageops::overlay(&mut sheet, &contained, x as i64, y as i64);
        emit_progress(
            (index + 1) as f64 / request.inputs.len() as f64 * 100.0,
            None,
            Some("contact sheet".to_string()),
            None,
        );
    }
    save_processed(request, config, &sheet, &output, format)?;
    emit_result(Some(output), vec![], serde_json::json!({}), None);
    Ok(())
}

fn extract_gif_frames(request: &Request, config: &ImageConfig) -> Result<()> {
    let input = request.first_input()?;
    require_file(&input)?;
    let output_dir = request
        .output_dir
        .clone()
        .or_else(|| {
            request
                .config
                .get("outputDir")
                .and_then(|v| v.as_str())
                .map(str::to_string)
        })
        .ok_or_else(|| anyhow!("Choose an output folder for the frames."))?;
    std::fs::create_dir_all(&output_dir)?;
    let format = if config.output_format.trim().is_empty() {
        OutFormat::Png
    } else {
        parse_format(&config.output_format)?
    };
    let file = File::open(&input)?;
    let decoder = GifDecoder::new(BufReader::new(file))?;
    let frames: Vec<_> = decoder.into_frames().collect_frames()?;
    let limit = if config.max_frames > 0 {
        config.max_frames as usize
    } else {
        frames.len()
    };
    let mut outputs = Vec::new();
    for (index, frame) in frames.into_iter().take(limit).enumerate() {
        let image = DynamicImage::ImageRgba8(frame.into_buffer());
        let path = Path::new(&output_dir).join(format!("frame_{:05}.{}", index + 1, format.ext()));
        save_rgba(
            &image.to_rgba8(),
            &path,
            format,
            config.quality,
            &parse_color(&config.background, Rgba([255, 255, 255, 255]))?,
        )?;
        outputs.push(path.to_string_lossy().to_string());
        emit_progress(
            (index + 1) as f64 / limit.max(1) as f64 * 100.0,
            None,
            Some("gif frames".to_string()),
            None,
        );
    }
    let first = outputs.first().cloned();
    emit_result(first, outputs, serde_json::json!({}), None);
    Ok(())
}

fn extract_frames(request: &Request, config: &ImageConfig) -> Result<()> {
    let input = request.first_input()?;
    require_file(&input)?;
    if is_still_image(&input) {
        let ext = Path::new(&input)
            .extension()
            .and_then(|value| value.to_str())
            .unwrap_or("")
            .to_ascii_lowercase();
        if ext == "gif" {
            return extract_gif_frames(request, config);
        }
        bail!("Frame extraction needs a video or an animated GIF.");
    }
    let output_dir = request
        .output_dir
        .clone()
        .or_else(|| {
            request
                .config
                .get("outputDir")
                .and_then(|v| v.as_str())
                .map(str::to_string)
        })
        .ok_or_else(|| anyhow!("Choose an output folder for the frames."))?;
    std::fs::create_dir_all(&output_dir)?;
    let format = if config.output_format.trim().is_empty() {
        "png"
    } else {
        config.output_format.as_str()
    };
    let extension = parse_format(format)?.ext();
    let fps = if config.fps > 0.0 { config.fps } else { 1.0 };
    let pattern = Path::new(&output_dir).join(format!("frame_%05d.{extension}"));
    let ffmpeg = request.ffmpeg();
    let mut args = vec!["-y".to_string(), "-i".to_string(), input];
    let filter = format!("fps={fps}");
    args.extend(["-vf".to_string(), filter]);
    if config.max_frames > 0 {
        args.extend(["-frames:v".to_string(), config.max_frames.to_string()]);
    }
    args.push(pattern.to_string_lossy().to_string());
    let duration = crate::ffmpeg::probe(&request.ffprobe(), &args[2])
        .map(|info| info.duration)
        .unwrap_or(0.0);
    crate::ffmpeg::run(&ffmpeg, &args, duration, "frames")?;
    let mut outputs = Vec::new();
    for entry in std::fs::read_dir(&output_dir)? {
        let entry = entry?;
        if entry.file_type()?.is_file() {
            let name = entry.file_name().to_string_lossy().to_string();
            if name.starts_with("frame_") && name.ends_with(&format!(".{extension}")) {
                outputs.push(entry.path().to_string_lossy().to_string());
            }
        }
    }
    outputs.sort();
    let first = outputs.first().cloned();
    emit_result(first, outputs, serde_json::json!({}), None);
    Ok(())
}

fn is_still_image(path: &str) -> bool {
    let ext = Path::new(path)
        .extension()
        .and_then(|value| value.to_str())
        .unwrap_or("")
        .to_ascii_lowercase();
    matches!(
        ext.as_str(),
        "jpg" | "jpeg" | "png" | "webp" | "gif" | "bmp" | "tiff" | "tif" | "ico" | "avif"
    )
}

fn process_image_file(
    request: &Request,
    config: &ImageConfig,
    input: &str,
    output: &str,
    format: OutFormat,
    assets: &HashMap<String, String>,
) -> Result<()> {
    process_image_file_with_ffmpeg(input, output, format, config, &request.ffmpeg(), assets)
}

fn process_image_file_with_ffmpeg(
    input: &str,
    output: &str,
    format: OutFormat,
    config: &ImageConfig,
    ffmpeg: &str,
    assets: &HashMap<String, String>,
) -> Result<()> {
    let image = load_image(input)?;
    let processed = edit_image(image, config, ffmpeg, assets)?;
    if config.keep_metadata {
        if !format.supports_metadata() {
            bail!(
                "Metadata preservation is not supported for {} output.",
                format.ext()
            );
        }
        let temp = tempfile::Builder::new().suffix(".png").tempfile()?;
        processed.save(temp.path())?;
        let output_format = match format {
            OutFormat::Jpeg => vec!["-c:v", "mjpeg", "-q:v", "2"],
            OutFormat::Png => vec!["-c:v", "png"],
            OutFormat::WebP => vec!["-c:v", "libwebp", "-quality", "88"],
            OutFormat::Tiff => vec!["-c:v", "tiff"],
            _ => vec!["-c:v", "png"],
        };
        let args = vec![
            "-y".to_string(),
            "-i".to_string(),
            input.to_string(),
            "-i".to_string(),
            temp.path().to_string_lossy().to_string(),
            "-map".to_string(),
            "1:v:0".to_string(),
            "-map_metadata".to_string(),
            "0".to_string(),
            "-frames:v".to_string(),
            "1".to_string(),
        ]
        .into_iter()
        .chain(output_format.into_iter().map(str::to_string))
        .chain(vec![output.to_string()])
        .collect::<Vec<_>>();
        crate::ffmpeg::run(ffmpeg, &args, 0.0, "metadata")?;
        return Ok(());
    }
    let background = parse_color(&config.background, Rgba([255, 255, 255, 255]))?;
    save_rgba(
        &processed,
        Path::new(output),
        format,
        config.quality,
        &background,
    )?;
    Ok(())
}

fn edit_image(
    image: DynamicImage,
    config: &ImageConfig,
    ffmpeg: &str,
    assets: &HashMap<String, String>,
) -> Result<RgbaImage> {
    let mut img = image.to_rgba8();
    if let Some(crop) = &config.crop {
        let width = img.width() as f64;
        let height = img.height() as f64;
        let x = (crop.x.clamp(0.0, 1.0) * width).floor() as u32;
        let y = (crop.y.clamp(0.0, 1.0) * height).floor() as u32;
        let w = (crop.width.clamp(0.0, 1.0) * width).ceil() as u32;
        let h = (crop.height.clamp(0.0, 1.0) * height).ceil() as u32;
        if w == 0 || h == 0 {
            bail!("The crop area is empty.");
        }
        let x = x.min(img.width().saturating_sub(1));
        let y = y.min(img.height().saturating_sub(1));
        let w = w.min(img.width() - x);
        let h = h.min(img.height() - y);
        img = imageops::crop_imm(&img, x, y, w, h).to_image();
    }
    if let Some(percent) = config.percent {
        if percent > 0.0 && (percent - 100.0).abs() > f64::EPSILON {
            let factor = percent / 100.0;
            let width = ((img.width() as f64 * factor).round() as u32).max(1);
            let height = ((img.height() as f64 * factor).round() as u32).max(1);
            img = imageops::resize(&img, width, height, FilterType::Lanczos3);
        }
    } else if config.width.is_some() || config.height.is_some() {
        img = resize_to(&img, config.width, config.height, &config.resize_mode)?;
    }
    if config.rotate.abs() > f64::EPSILON {
        img = rotate_image(&img, config.rotate);
    }
    if config.flip_horizontal {
        img = imageops::flip_horizontal(&img);
    }
    if config.flip_vertical {
        img = imageops::flip_vertical(&img);
    }
    let contrast = config.contrast.unwrap_or(1.0);
    let saturation = config.saturation.unwrap_or(1.0);
    apply_color(&mut img, config.brightness, contrast, saturation);
    if config.grayscale {
        apply_grayscale(&mut img);
    }
    if config.sepia {
        apply_sepia(&mut img);
    }
    if config.blur > 0.0 {
        img = imageops::blur(&img, config.blur as f32);
    }
    if config.sharpen > 0.0 {
        img = imageops::unsharpen(&img, config.sharpen.max(0.1) as f32, 2);
    }
    if config.corner_radius > 0 {
        apply_rounded_corners(&mut img, config.corner_radius);
    }
    if config.padding > 0 || config.border_width > 0 || !config.background.trim().is_empty() {
        img = add_frame(&img, config)?;
    }
    for text in &config.texts {
        draw_text_overlay(&mut img, text)?;
    }
    if let Some(watermark) = &config.watermark {
        if !watermark.file_id.trim().is_empty() {
            let path = assets.get(&watermark.file_id).ok_or_else(|| {
                anyhow!("The watermark file is no longer available in the library.")
            })?;
            apply_watermark(&mut img, path, watermark)?;
        }
    }
    let _ = ffmpeg;
    Ok(img)
}

fn load_image(path: &str) -> Result<DynamicImage> {
    let reader = ImageReader::open(path)?
        .with_guessed_format()
        .context("identify image format")?;
    reader
        .decode()
        .with_context(|| format!("decode image {path}"))
}

fn resize_to(
    image: &RgbaImage,
    width: Option<u32>,
    height: Option<u32>,
    mode: &str,
) -> Result<RgbaImage> {
    let (iw, ih) = (image.width() as f64, image.height() as f64);
    let target_w = width.map(|v| v as f64).filter(|v| *v > 0.0);
    let target_h = height.map(|v| v as f64).filter(|v| *v > 0.0);
    match mode.trim().to_ascii_lowercase().as_str() {
        "stretch" => {
            let w = target_w.unwrap_or(iw).round().max(1.0) as u32;
            let h = target_h.unwrap_or(ih).round().max(1.0) as u32;
            Ok(imageops::resize(image, w, h, FilterType::Lanczos3))
        }
        "fill" => {
            let mut factor = 0.0_f64;
            if let Some(w) = target_w {
                factor = factor.max(w / iw);
            }
            if let Some(h) = target_h {
                factor = factor.max(h / ih);
            }
            if factor <= 0.0 || !factor.is_finite() {
                return Ok(image.clone());
            }
            let w = (iw * factor).round().max(1.0) as u32;
            let h = (ih * factor).round().max(1.0) as u32;
            let resized = imageops::resize(image, w, h, FilterType::Lanczos3);
            let out_w = target_w.unwrap_or(w as f64).round().max(1.0) as u32;
            let out_h = target_h.unwrap_or(h as f64).round().max(1.0) as u32;
            let x = (w.saturating_sub(out_w)) / 2;
            let y = (h.saturating_sub(out_h)) / 2;
            Ok(imageops::crop_imm(&resized, x, y, out_w.min(w), out_h.min(h)).to_image())
        }
        _ => {
            let mut factor = f64::INFINITY;
            if let Some(w) = target_w {
                factor = factor.min(w / iw);
            }
            if let Some(h) = target_h {
                factor = factor.min(h / ih);
            }
            if !factor.is_finite() {
                return Ok(image.clone());
            }
            let w = (iw * factor).round().max(1.0) as u32;
            let h = (ih * factor).round().max(1.0) as u32;
            Ok(imageops::resize(image, w, h, FilterType::Lanczos3))
        }
    }
}

fn fit_image(image: &RgbaImage, width: u32, height: u32) -> RgbaImage {
    let factor = (width as f64 / image.width() as f64).min(height as f64 / image.height() as f64);
    let w = (image.width() as f64 * factor).round().max(1.0) as u32;
    let h = (image.height() as f64 * factor).round().max(1.0) as u32;
    imageops::resize(image, w, h, FilterType::Lanczos3)
}

fn rotate_image(image: &RgbaImage, degrees: f64) -> RgbaImage {
    let normalized = degrees.rem_euclid(360.0);
    match normalized.round() as i32 {
        0 => image.clone(),
        90 => imageops::rotate90(image),
        180 => imageops::rotate180(image),
        270 => imageops::rotate270(image),
        _ => {
            let radians = normalized.to_radians();
            let sin = radians.sin().abs();
            let cos = radians.cos().abs();
            let new_w =
                ((image.width() as f64 * cos) + (image.height() as f64 * sin)).ceil() as u32;
            let new_h =
                ((image.width() as f64 * sin) + (image.height() as f64 * cos)).ceil() as u32;
            let mut padded = RgbaImage::from_pixel(new_w, new_h, Rgba([0, 0, 0, 0]));
            let x = (new_w.saturating_sub(image.width())) / 2;
            let y = (new_h.saturating_sub(image.height())) / 2;
            imageops::overlay(&mut padded, image, x as i64, y as i64);
            rotate_about_center(
                &padded,
                radians as f32,
                Interpolation::Bilinear,
                Rgba([0, 0, 0, 0]),
            )
        }
    }
}

fn apply_color(image: &mut RgbaImage, brightness: f64, contrast: f64, saturation: f64) {
    let contrast = contrast.clamp(0.0, 3.0);
    let saturation = saturation.clamp(0.0, 3.0);
    for pixel in image.pixels_mut() {
        let [r, g, b, a] = pixel.0;
        let mut rf = r as f64 / 255.0;
        let mut gf = g as f64 / 255.0;
        let mut bf = b as f64 / 255.0;
        let luma = 0.2126 * rf + 0.7152 * gf + 0.0722 * bf;
        rf = luma + (rf - luma) * saturation;
        gf = luma + (gf - luma) * saturation;
        bf = luma + (bf - luma) * saturation;
        rf = ((rf - 0.5) * contrast + 0.5 + brightness / 100.0).clamp(0.0, 1.0);
        gf = ((gf - 0.5) * contrast + 0.5 + brightness / 100.0).clamp(0.0, 1.0);
        bf = ((bf - 0.5) * contrast + 0.5 + brightness / 100.0).clamp(0.0, 1.0);
        pixel.0 = [
            (rf * 255.0).round() as u8,
            (gf * 255.0).round() as u8,
            (bf * 255.0).round() as u8,
            a,
        ];
    }
}

fn apply_grayscale(image: &mut RgbaImage) {
    for pixel in image.pixels_mut() {
        let [r, g, b, a] = pixel.0;
        let luma = (0.2126 * r as f64 + 0.7152 * g as f64 + 0.0722 * b as f64).round() as u8;
        pixel.0 = [luma, luma, luma, a];
    }
}

fn apply_sepia(image: &mut RgbaImage) {
    for pixel in image.pixels_mut() {
        let [r, g, b, a] = pixel.0;
        let rf = r as f64;
        let gf = g as f64;
        let bf = b as f64;
        pixel.0 = [
            (0.393 * rf + 0.769 * gf + 0.189 * bf).clamp(0.0, 255.0) as u8,
            (0.349 * rf + 0.686 * gf + 0.168 * bf).clamp(0.0, 255.0) as u8,
            (0.272 * rf + 0.534 * gf + 0.131 * bf).clamp(0.0, 255.0) as u8,
            a,
        ];
    }
}

fn apply_rounded_corners(image: &mut RgbaImage, radius: u32) {
    let radius = radius.min(image.width() / 2).min(image.height() / 2) as i64;
    if radius <= 0 {
        return;
    }
    for y in 0..image.height() as i64 {
        for x in 0..image.width() as i64 {
            let dx = if x < radius {
                radius - x - 1
            } else if x >= image.width() as i64 - radius {
                x - (image.width() as i64 - radius)
            } else {
                0
            };
            let dy = if y < radius {
                radius - y - 1
            } else if y >= image.height() as i64 - radius {
                y - (image.height() as i64 - radius)
            } else {
                0
            };
            if dx > 0 && dy > 0 && dx * dx + dy * dy > radius * radius {
                let pixel = image.get_pixel_mut(x as u32, y as u32);
                pixel.0[3] = 0;
            }
        }
    }
}

fn add_frame(image: &RgbaImage, config: &ImageConfig) -> Result<RgbaImage> {
    let background = parse_color(&config.background, Rgba([0, 0, 0, 0]))?;
    let border = parse_color(&config.border_color, Rgba([255, 255, 255, 255]))?;
    let padding = config.padding;
    let border_width = config.border_width;
    let width = image.width() + padding * 2 + border_width * 2;
    let height = image.height() + padding * 2 + border_width * 2;
    let mut canvas = RgbaImage::from_pixel(
        width,
        height,
        if border_width > 0 { border } else { background },
    );
    if border_width > 0 && padding > 0 {
        let inner = RgbaImage::from_pixel(
            image.width() + padding * 2,
            image.height() + padding * 2,
            background,
        );
        imageops::overlay(
            &mut canvas,
            &inner,
            border_width as i64,
            border_width as i64,
        );
    }
    let offset = border_width + padding;
    imageops::overlay(&mut canvas, image, offset as i64, offset as i64);
    Ok(canvas)
}

fn draw_text_overlay(image: &mut RgbaImage, config: &TextConfig) -> Result<()> {
    if config.text.is_empty() {
        return Ok(());
    }
    let font = FontArc::try_from_slice(fonts::font_bytes(&config.font)?)
        .map_err(|error| anyhow!("load font: {error}"))?;
    let scale = PxScale::from(config.size.max(4.0) as f32);
    let color = parse_color_with_opacity(
        &config.color,
        config.opacity.unwrap_or(1.0),
        Rgba([255, 255, 255, 255]),
    )?;
    let lines: Vec<&str> = config.text.lines().collect();
    let line_height = (config.size.max(4.0) * 1.22).round() as i32;
    let max_width = lines
        .iter()
        .map(|line| text_size(scale, &font, line).0)
        .max()
        .unwrap_or(0) as i32;
    let total_height = line_height * lines.len() as i32;
    let anchor_x = (config.x * image.width() as f64).round() as i32;
    let anchor_y = (config.y * image.height() as f64).round() as i32;
    let start_x = match config.align.trim().to_ascii_lowercase().as_str() {
        "center" => anchor_x - max_width / 2,
        "right" => anchor_x - max_width,
        _ => anchor_x,
    };
    if !config.background.trim().is_empty() && config.padding > 0 {
        let background = parse_color(&config.background, Rgba([0, 0, 0, 128]))?;
        draw_filled_rect_mut(
            image,
            Rect::at(
                start_x - config.padding as i32,
                anchor_y - config.padding as i32,
            )
            .of_size(
                max_width as u32 + config.padding * 2,
                total_height as u32 + config.padding * 2,
            ),
            background,
        );
    }
    for (index, line) in lines.iter().enumerate() {
        let x = start_x;
        let y = anchor_y + index as i32 * line_height;
        draw_text_mut(image, color, x, y, scale, &font, line);
    }
    Ok(())
}

pub(crate) fn filter_color(value: &str, fallback: &str) -> Result<String> {
    let fallback_color = parse_color(fallback, Rgba([0, 0, 0, 255]))?;
    let color = parse_color(value, fallback_color)?;
    Ok(format!(
        "#{:02x}{:02x}{:02x}{:02x}",
        color.0[0], color.0[1], color.0[2], color.0[3]
    ))
}

fn parse_color(value: &str, fallback: Rgba<u8>) -> Result<Rgba<u8>> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(fallback);
    }
    parse_color_with_opacity(value, 1.0, fallback)
}

fn parse_color_with_opacity(value: &str, opacity: f64, fallback: Rgba<u8>) -> Result<Rgba<u8>> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(fallback);
    }
    let named = match value.to_ascii_lowercase().as_str() {
        "black" => Some([0, 0, 0, 255]),
        "white" => Some([255, 255, 255, 255]),
        "transparent" => Some([0, 0, 0, 0]),
        _ => None,
    };
    if let Some([r, g, b, a]) = named {
        return Ok(Rgba([
            r,
            g,
            b,
            (a as f64 * opacity.clamp(0.0, 1.0)).round() as u8,
        ]));
    }
    let hex = value.trim_start_matches('#');
    if !hex.is_ascii() || !hex.bytes().all(|byte| byte.is_ascii_hexdigit()) {
        bail!("Unsupported color value: {value}");
    }
    if hex.len() != 6 && hex.len() != 8 {
        bail!("Unsupported color value: {value}");
    }
    let parse = |start: usize, end: usize| {
        u8::from_str_radix(&hex[start..end], 16).map_err(|_| anyhow!("invalid color {value}"))
    };
    let r = parse(0, 2)?;
    let g = parse(2, 4)?;
    let b = parse(4, 6)?;
    let a = if hex.len() == 8 { parse(6, 8)? } else { 255 };
    Ok(Rgba([
        r,
        g,
        b,
        (a as f64 * opacity.clamp(0.0, 1.0)).round() as u8,
    ]))
}

fn save_rgba(
    image: &RgbaImage,
    output: &Path,
    format: OutFormat,
    quality: u8,
    background: &Rgba<u8>,
) -> Result<()> {
    if let Some(parent) = output.parent() {
        std::fs::create_dir_all(parent)?;
    }
    match format {
        OutFormat::Jpeg => {
            let flattened = flatten_alpha(image, *background);
            let file = File::create(output)?;
            let mut encoder = JpegEncoder::new_with_quality(file, quality.clamp(1, 100));
            encoder.encode_image(&DynamicImage::ImageRgba8(flattened))?;
        }
        OutFormat::Png => {
            DynamicImage::ImageRgba8(image.clone()).save_with_format(output, ImageFormat::Png)?
        }
        OutFormat::Bmp => {
            let flattened = flatten_alpha(image, *background);
            DynamicImage::ImageRgba8(flattened).save_with_format(output, ImageFormat::Bmp)?;
        }
        OutFormat::Tiff => {
            DynamicImage::ImageRgba8(image.clone()).save_with_format(output, ImageFormat::Tiff)?
        }
        OutFormat::Ico => {
            DynamicImage::ImageRgba8(image.clone()).save_with_format(output, ImageFormat::Ico)?
        }
        OutFormat::Gif => {
            DynamicImage::ImageRgba8(image.clone()).save_with_format(output, ImageFormat::Gif)?
        }
        OutFormat::WebP => {
            let file = File::create(output)?;
            let encoder = image::codecs::webp::WebPEncoder::new_lossless(file);
            encoder.encode(
                image.as_raw(),
                image.width(),
                image.height(),
                image::ExtendedColorType::Rgba8,
            )?;
        }
        OutFormat::Avif => {
            let file = File::create(output)?;
            let encoder = AvifEncoder::new_with_speed_quality(file, 6, quality.clamp(1, 100));
            encoder.write_image(
                image.as_raw(),
                image.width(),
                image.height(),
                image::ExtendedColorType::Rgba8,
            )?;
        }
    }
    Ok(())
}

fn flatten_alpha(image: &RgbaImage, background: Rgba<u8>) -> RgbaImage {
    if !image.pixels().any(|pixel| pixel.0[3] < 255) {
        return image.clone();
    }
    let mut out = RgbaImage::from_pixel(image.width(), image.height(), background);
    for (x, y, pixel) in image.enumerate_pixels() {
        let alpha = pixel.0[3] as f64 / 255.0;
        let [br, bg, bb, _] = background.0;
        let blend =
            |src: u8, dst: u8| (src as f64 * alpha + dst as f64 * (1.0 - alpha)).round() as u8;
        out.put_pixel(
            x,
            y,
            Rgba([
                blend(pixel.0[0], br),
                blend(pixel.0[1], bg),
                blend(pixel.0[2], bb),
                255,
            ]),
        );
    }
    out
}

fn save_processed(
    request: &Request,
    config: &ImageConfig,
    image: &RgbaImage,
    output: &str,
    format: OutFormat,
) -> Result<()> {
    if config.keep_metadata {
        let temp = tempfile::Builder::new().suffix(".png").tempfile()?;
        DynamicImage::ImageRgba8(image.clone()).save(temp.path())?;
        let encoder = match format {
            OutFormat::Jpeg => vec!["-c:v", "mjpeg", "-q:v", "2"],
            OutFormat::Png => vec!["-c:v", "png"],
            OutFormat::WebP => vec!["-c:v", "libwebp", "-quality", "88"],
            OutFormat::Tiff => vec!["-c:v", "tiff"],
            _ => bail!(
                "Metadata preservation is not supported for {} output.",
                format.ext()
            ),
        };
        let input = request.first_input()?;
        let args = vec![
            "-y".to_string(),
            "-i".to_string(),
            input,
            "-i".to_string(),
            temp.path().to_string_lossy().to_string(),
            "-map".to_string(),
            "1:v:0".to_string(),
            "-map_metadata".to_string(),
            "0".to_string(),
            "-frames:v".to_string(),
            "1".to_string(),
        ]
        .into_iter()
        .chain(encoder.into_iter().map(str::to_string))
        .chain(vec![output.to_string()])
        .collect::<Vec<_>>();
        crate::ffmpeg::run(&request.ffmpeg(), &args, 0.0, "metadata")?;
        return Ok(());
    }
    let background = parse_color(&config.background, Rgba([255, 255, 255, 255]))?;
    save_rgba(
        image,
        Path::new(output),
        format,
        config.quality,
        &background,
    )
}

fn safe_name_suffix(value: &str) -> Result<String> {
    let value = value.trim();
    if value.is_empty() {
        return Ok(String::new());
    }
    if value.chars().count() > 80 {
        bail!("The image name suffix must be 80 characters or fewer.");
    }
    if value.contains('/')
        || value.contains('\\')
        || value.contains("..")
        || value.contains('\0')
        || value
            .chars()
            .any(|c| c.is_control() || matches!(c, ':' | '*' | '?' | '"' | '<' | '>' | '|'))
    {
        bail!("The image name suffix must be a plain filename component without path separators.");
    }
    Ok(value.to_string())
}

fn reserve_unique_path(path: &Path, reserved: &Mutex<HashSet<PathBuf>>) -> PathBuf {
    let stem = path
        .file_stem()
        .and_then(|value| value.to_str())
        .unwrap_or("image");
    let extension = path
        .extension()
        .and_then(|value| value.to_str())
        .unwrap_or("");
    let parent = path.parent().unwrap_or_else(|| Path::new("."));
    for index in 1..100_000 {
        let candidate = if index == 1 {
            path.to_path_buf()
        } else {
            parent.join(format!("{stem} ({index}).{extension}"))
        };
        let mut names = reserved.lock().unwrap();
        if candidate.exists() || names.contains(&candidate) {
            continue;
        }
        names.insert(candidate.clone());
        return candidate;
    }
    let fallback = parent.join(format!("{stem}-{}.{extension}", std::process::id()));
    reserved.lock().unwrap().insert(fallback.clone());
    fallback
}

fn apply_watermark(image: &mut RgbaImage, path: &str, config: &WatermarkConfig) -> Result<()> {
    let watermark = load_image(path)?.to_rgba8();
    let width_fraction = if config.width > 0.0 {
        config.width.clamp(0.01, 1.0)
    } else {
        0.2
    };
    let target_width = ((image.width() as f64 * width_fraction).round() as u32).max(1);
    let target_height = ((watermark.height() as f64
        * (target_width as f64 / watermark.width() as f64))
        .round() as u32)
        .max(1);
    let mut resized = imageops::resize(
        &watermark,
        target_width,
        target_height,
        FilterType::Lanczos3,
    );
    let opacity = config.opacity.unwrap_or(1.0).clamp(0.0, 1.0);
    for pixel in resized.pixels_mut() {
        pixel.0[3] = (pixel.0[3] as f64 * opacity).round() as u8;
    }
    let x = (config.x.clamp(0.0, 1.0) * image.width() as f64).round() as i64;
    let y = (config.y.clamp(0.0, 1.0) * image.height() as f64).round() as i64;
    let x = x.min(image.width().saturating_sub(1) as i64).max(0);
    let y = y.min(image.height().saturating_sub(1) as i64).max(0);
    imageops::overlay(image, &resized, x, y);
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_supported_image_formats() {
        assert_eq!(parse_format("JPEG").unwrap(), OutFormat::Jpeg);
        assert_eq!(parse_format("png").unwrap(), OutFormat::Png);
        assert_eq!(parse_format("image/webp").unwrap(), OutFormat::WebP);
        assert!(parse_format("raw").is_err());
    }

    #[test]
    fn filter_colors_reject_filter_injection() {
        assert_eq!(filter_color("white", "black").unwrap(), "#ffffffff");
        assert_eq!(filter_color("", "black").unwrap(), "#000000ff");
        assert_eq!(filter_color("#11223380", "black").unwrap(), "#11223380");
        assert!(filter_color("black,drawtext=textfile=/etc/passwd", "black").is_err());
        assert!(filter_color("#fff@0.5", "black").is_err());
        assert!(filter_color("aééa", "black").is_err());
    }

    #[test]
    fn rejects_path_like_name_suffixes() {
        assert_eq!(safe_name_suffix(" (copy)").unwrap(), "(copy)");
        assert!(safe_name_suffix("../escape").is_err());
        assert!(safe_name_suffix("nested/name").is_err());
        assert!(safe_name_suffix("line\nbreak").is_err());
    }

    #[test]
    fn reserves_unique_batch_paths_concurrently() {
        let dir = tempfile::tempdir().unwrap();
        let reserved = Mutex::new(HashSet::<PathBuf>::new());
        let paths: Vec<PathBuf> = (0..16)
            .into_par_iter()
            .map(|_| reserve_unique_path(&dir.path().join("photo.png"), &reserved))
            .collect();
        let unique: HashSet<&PathBuf> = paths.iter().collect();
        assert_eq!(unique.len(), paths.len());
        assert!(paths.iter().all(|path| path.starts_with(dir.path())));
    }

    #[test]
    fn parses_hex_and_named_colors() {
        assert_eq!(
            parse_color("#112233", Rgba([0, 0, 0, 0])).unwrap().0,
            [17, 34, 51, 255]
        );
        assert_eq!(
            parse_color("#11223380", Rgba([0, 0, 0, 0])).unwrap().0,
            [17, 34, 51, 128]
        );
        assert_eq!(
            parse_color("white", Rgba([0, 0, 0, 0])).unwrap().0,
            [255, 255, 255, 255]
        );
        assert_eq!(
            parse_color_with_opacity("white", 0.5, Rgba([0, 0, 0, 0]))
                .unwrap()
                .0[3],
            128
        );
        assert_eq!(parse_color("", Rgba([9, 8, 7, 6])).unwrap().0, [9, 8, 7, 6]);
    }

    #[test]
    fn fit_resize_preserves_aspect_ratio() {
        let image = RgbaImage::new(200, 100);
        let fitted = resize_to(&image, Some(100), Some(100), "fit").unwrap();
        assert_eq!((fitted.width(), fitted.height()), (100, 50));
        let covered = resize_to(&image, Some(100), Some(100), "fill").unwrap();
        assert_eq!((covered.width(), covered.height()), (100, 100));
        let stretched = resize_to(&image, Some(50), Some(80), "stretch").unwrap();
        assert_eq!((stretched.width(), stretched.height()), (50, 80));
    }

    #[test]
    fn fit_image_fits_inside_box() {
        let image = RgbaImage::new(400, 200);
        let fitted = fit_image(&image, 100, 100);
        assert_eq!((fitted.width(), fitted.height()), (100, 50));
    }

    #[test]
    fn adds_padding_and_border() {
        let image = RgbaImage::new(100, 50);
        let config = ImageConfig {
            padding: 10,
            border_width: 2,
            border_color: "#ffffff".to_string(),
            background: "black".to_string(),
            ..ImageConfig::default()
        };
        let framed = add_frame(&image, &config).unwrap();
        assert_eq!((framed.width(), framed.height()), (124, 74));
    }

    #[test]
    fn grayscale_uses_luma_and_keeps_alpha() {
        let mut image = RgbaImage::from_pixel(1, 1, Rgba([255, 0, 0, 200]));
        apply_grayscale(&mut image);
        assert_eq!(image.get_pixel(0, 0).0, [54, 54, 54, 200]);
    }
}
