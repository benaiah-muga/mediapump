use anyhow::{bail, Result};
use serde::Deserialize;
use serde_json::{json, Value};
use std::collections::HashMap;
use std::io::{self, Write};

#[derive(Debug, Clone, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct Request {
    #[serde(default)]
    pub operation: String,
    #[serde(default)]
    pub inputs: Vec<String>,
    #[serde(default)]
    pub output: Option<String>,
    #[serde(default, alias = "output_dir")]
    pub output_dir: Option<String>,
    #[serde(default)]
    pub config: Value,
    #[serde(default)]
    pub assets: HashMap<String, String>,
    #[serde(default)]
    pub ffmpeg: Option<String>,
    #[serde(default)]
    pub ffprobe: Option<String>,
}

impl Request {
    pub fn ffmpeg(&self) -> String {
        self.ffmpeg.clone().unwrap_or_else(|| "ffmpeg".to_string())
    }

    pub fn ffprobe(&self) -> String {
        self.ffprobe
            .clone()
            .unwrap_or_else(|| "ffprobe".to_string())
    }

    pub fn first_input(&self) -> Result<String> {
        self.inputs
            .first()
            .cloned()
            .or_else(|| {
                self.config
                    .get("input")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .ok_or_else(|| anyhow::anyhow!("No input file was provided."))
    }

    pub fn output_path(&self) -> Result<String> {
        self.output
            .clone()
            .or_else(|| {
                self.config
                    .get("output")
                    .and_then(Value::as_str)
                    .map(str::to_string)
            })
            .ok_or_else(|| anyhow::anyhow!("No output path was provided."))
    }
}

pub fn emit_progress(
    percent: f64,
    speed: Option<String>,
    stage: Option<String>,
    message: Option<String>,
) {
    let percent = percent.clamp(0.0, 100.0);
    let mut event = json!({"type": "progress", "progress": percent});
    if let Some(speed) = speed {
        if !speed.is_empty() {
            event["speed"] = Value::String(speed);
        }
    }
    if let Some(stage) = stage {
        if !stage.is_empty() {
            event["stage"] = Value::String(stage);
        }
    }
    if let Some(message) = message {
        if !message.is_empty() {
            event["message"] = Value::String(message);
        }
    }
    emit(event);
}

pub fn emit_result(
    output: Option<String>,
    outputs: Vec<String>,
    metadata: Value,
    peaks: Option<Vec<f32>>,
) {
    let mut event = json!({
        "type": "result",
        "outputs": outputs,
        "metadata": metadata,
    });
    if let Some(output) = output {
        event["output"] = Value::String(output);
    }
    if let Some(peaks) = peaks {
        event["peaks"] = serde_json::to_value(peaks).unwrap_or(Value::Null);
    }
    emit(event);
}

pub fn emit_error(message: &str, detail: &str) {
    emit(json!({"type": "error", "message": message, "detail": detail}));
}

fn emit(value: Value) {
    let stdout = io::stdout();
    let mut lock = stdout.lock();
    let _ = writeln!(lock, "{}", value);
    let _ = lock.flush();
}

pub fn require_file(path: &str) -> Result<()> {
    if path.trim().is_empty() {
        bail!("The media path is empty.");
    }
    if !std::path::Path::new(path).exists() {
        bail!("The media file no longer exists: {path}");
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn accepts_camel_case_request_fields() {
        let request: Request = serde_json::from_str(
            r#"{"operation":"image_batch","inputs":["/a.png"],"outputDir":"/tmp/out","config":{"outputFormat":"png"},"ffmpeg":"ffmpeg","ffprobe":"ffprobe"}"#,
        )
        .unwrap();
        assert_eq!(request.operation, "image_batch");
        assert_eq!(request.inputs, vec!["/a.png"]);
        assert_eq!(request.output_dir.as_deref(), Some("/tmp/out"));
        assert_eq!(request.ffmpeg(), "ffmpeg");
        assert_eq!(request.first_input().unwrap(), "/a.png");
        assert_eq!(request.config["outputFormat"], "png");
    }

    #[test]
    fn accepts_snake_case_output_dir_alias() {
        let request: Request =
            serde_json::from_str(r#"{"operation":"image_batch","output_dir":"/tmp/parts"}"#)
                .unwrap();
        assert_eq!(request.output_dir.as_deref(), Some("/tmp/parts"));
    }

    #[test]
    fn output_path_requires_a_destination() {
        let request: Request = serde_json::from_str(r#"{"operation":"convert"}"#).unwrap();
        assert!(request.output_path().is_err());
        assert!(request.first_input().is_err());
    }
}
