use anyhow::{bail, Result};
use std::io::Write;
use std::path::PathBuf;
use tempfile::NamedTempFile;

pub const SANS: &[u8] = include_bytes!("../assets/DejaVuSans.ttf");
pub const SERIF: &[u8] = include_bytes!("../assets/DejaVuSerif.ttf");
pub const MONO: &[u8] = include_bytes!("../assets/DejaVuSansMono.ttf");

pub fn font_bytes(name: &str) -> Result<&'static [u8]> {
    match name.trim().to_ascii_lowercase().as_str() {
        "" | "sans" | "sans-serif" | "dejavu sans" => Ok(SANS),
        "serif" | "dejavu serif" => Ok(SERIF),
        "mono" | "monospace" | "dejavu sans mono" => Ok(MONO),
        other => {
            bail!("The font \"{other}\" is not one of the bundled fonts (sans, serif, or mono).")
        }
    }
}

/// Writes one bundled font to a unique temp file. The caller keeps the guard
/// alive until FFmpeg exits, so concurrent jobs never share a font path.
pub fn font_file(name: &str) -> Result<(PathBuf, NamedTempFile)> {
    let bytes = font_bytes(name)?;
    let suffix = match name.trim().to_ascii_lowercase().as_str() {
        "serif" | "dejavu serif" => "serif",
        "mono" | "monospace" | "dejavu sans mono" => "mono",
        _ => "sans",
    };
    let mut file = tempfile::Builder::new()
        .prefix("mediapump-font-")
        .suffix(&format!("-{suffix}.ttf"))
        .tempfile()?;
    file.write_all(bytes)?;
    file.flush()?;
    let path = file.path().to_path_buf();
    Ok((path, file))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn concurrent_font_files_are_unique_and_complete() {
        let handles: Vec<_> = (0..4)
            .map(|_| std::thread::spawn(|| font_file("sans").unwrap()))
            .collect();
        let files: Vec<_> = handles
            .into_iter()
            .map(|handle| handle.join().unwrap())
            .collect();
        let unique: std::collections::HashSet<_> = files.iter().map(|(path, _)| path).collect();
        assert_eq!(unique.len(), files.len());
        assert!(files
            .iter()
            .all(|(path, _)| std::fs::metadata(path).unwrap().len() as usize == SANS.len()));
    }
}
