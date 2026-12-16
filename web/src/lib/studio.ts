import type { LibraryFile } from "@/types";

export type MediaKind = "video" | "audio" | "image";

const EDITABLE_IMAGE_FORMATS = new Set(["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico"]);

export function imageEditorSupports(file: LibraryFile | undefined): boolean {
  if (!file) return false;
  const container = (file.container ?? "").toLowerCase();
  if (container && EDITABLE_IMAGE_FORMATS.has(container)) return true;
  const extension = file.path.split(".").pop()?.toLowerCase() ?? "";
  return EDITABLE_IMAGE_FORMATS.has(extension);
}

export function isGIF(file: LibraryFile | undefined): boolean {
  if (!file) return false;
  return (file.container ?? "").toLowerCase() === "gif" || file.path.toLowerCase().endsWith(".gif");
}

export function fileKind(file: LibraryFile | undefined): MediaKind {
  if (!file) return "video";
  if (file.kind === "video" || file.kind === "audio" || file.kind === "image") return file.kind;
  const container = (file.container ?? "").toLowerCase();
  if (["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico"].includes(container)) return "image";
  if (["mp3", "m4a", "opus", "flac", "wav", "ogg", "aac"].includes(container) && !file.width) return "audio";
  return "video";
}

export function newStudioId(prefix: string): string {
  const random =
    typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID().slice(0, 8) : Math.random().toString(36).slice(2, 10);
  return `${prefix}-${random}`;
}

export function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

export function timecode(seconds: number): string {
  const value = Number.isFinite(seconds) ? Math.max(0, seconds) : 0;
  const minutes = Math.floor(value / 60);
  const rest = value - minutes * 60;
  return `${String(minutes).padStart(2, "0")}:${rest.toFixed(1).padStart(4, "0")}`;
}

export interface ImageTextConfig {
  id?: string;
  text: string;
  x: number;
  y: number;
  size: number;
  color: string;
  font: "sans" | "serif" | "mono";
  align: "left" | "center" | "right";
  opacity?: number;
  background?: string;
  padding?: number;
}

export interface ImageWatermarkConfig {
  fileId: string;
  x: number;
  y: number;
  width: number;
  opacity?: number;
}

export interface ImageCropConfig {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface ImageConfig {
  outputFormat: string;
  quality: number;
  crop?: ImageCropConfig;
  width?: number;
  height?: number;
  percent?: number;
  resizeMode: "fit" | "fill" | "stretch";
  rotate: number;
  flipHorizontal: boolean;
  flipVertical: boolean;
  brightness: number;
  contrast: number;
  saturation: number;
  grayscale: boolean;
  sepia: boolean;
  blur: number;
  sharpen: number;
  borderWidth: number;
  borderColor: string;
  padding: number;
  cornerRadius: number;
  background: string;
  texts: ImageTextConfig[];
  watermark?: ImageWatermarkConfig;
  keepMetadata: boolean;
  columns?: number;
  gap?: number;
  cellSize?: number;
  nameSuffix?: string;
  fps?: number;
  maxFrames?: number;
}

export function defaultImageConfig(): ImageConfig {
  return {
    outputFormat: "png",
    quality: 88,
    resizeMode: "fit",
    rotate: 0,
    flipHorizontal: false,
    flipVertical: false,
    brightness: 0,
    contrast: 1,
    saturation: 1,
    grayscale: false,
    sepia: false,
    blur: 0,
    sharpen: 0,
    borderWidth: 0,
    borderColor: "#ffffff",
    padding: 0,
    cornerRadius: 0,
    background: "",
    texts: [],
    keepMetadata: false,
  };
}

export type ImageStudioMode = "edit" | "batch" | "collage" | "gif";

export interface ImageProjectDocument {
  version: 1;
  mode?: ImageStudioMode;
  sourceFileId: string;
  sourceFileIds?: string[];
  config: ImageConfig;
}

export function imageProjectDocument(mode: ImageStudioMode, files: LibraryFile[], config: ImageConfig): ImageProjectDocument {
  return {
    version: 1,
    mode,
    sourceFileId: files[0]?.id ?? "",
    sourceFileIds: files.map((file) => file.id),
    config,
  };
}

export type VideoFit = "contain" | "cover" | "stretch";

export interface VideoClip {
  id: string;
  fileId: string;
  title?: string;
  sourceStart: number;
  duration: number;
  timelineStart: number;
  speed: number;
  volume: number;
  muted: boolean;
  fit: VideoFit;
  crop?: ImageCropConfig;
  rotate: number;
  flipHorizontal: boolean;
  flipVertical: boolean;
  brightness: number;
  contrast: number;
  saturation: number;
  blur: number;
  grayscale: boolean;
  sepia: boolean;
  fadeIn: number;
  fadeOut: number;
}

export interface AudioClip {
  id: string;
  fileId: string;
  title?: string;
  sourceStart: number;
  duration: number;
  timelineStart: number;
  speed: number;
  volume: number;
  fadeIn: number;
  fadeOut: number;
  reverse: boolean;
  pitch: number;
  noiseReduction: boolean;
  removeSilence: boolean;
  muted: boolean;
}

export interface AudioTrack {
  id: string;
  name: string;
  volume: number;
  muted: boolean;
  solo: boolean;
  clips: AudioClip[];
}

export interface VideoOverlay {
  id: string;
  kind: "text" | "image";
  text?: string;
  fileId?: string;
  start: number;
  duration: number;
  x: number;
  y: number;
  width?: number;
  font: "sans" | "serif" | "mono";
  fontSize: number;
  color: string;
  background?: string;
  padding: number;
  opacity: number;
  align: "left" | "center" | "right";
}

export interface SubtitleTrack {
  id: string;
  fileId: string;
  subtitleIndex: number;
  start: number;
  duration: number;
}

export interface VideoProjectDocument {
  version: number;
  title: string;
  width: number;
  height: number;
  fps: number;
  background: string;
  clips: VideoClip[];
  audioTracks: AudioTrack[];
  overlays: VideoOverlay[];
  subtitles: SubtitleTrack[];
}

export interface AudioProjectDocument {
  version: number;
  title: string;
  sampleRate: number;
  channels: number;
  audioTracks: AudioTrack[];
}

export function defaultVideoClip(file: LibraryFile, timelineStart = 0): VideoClip {
  return {
    id: newStudioId("clip"),
    fileId: file.id,
    title: file.title,
    sourceStart: 0,
    duration: Math.max(1, file.duration || 5),
    timelineStart,
    speed: 1,
    volume: 1,
    muted: false,
    fit: "contain",
    rotate: 0,
    flipHorizontal: false,
    flipVertical: false,
    brightness: 0,
    contrast: 1,
    saturation: 1,
    blur: 0,
    grayscale: false,
    sepia: false,
    fadeIn: 0,
    fadeOut: 0,
  };
}

export function defaultAudioClip(file: LibraryFile, timelineStart = 0): AudioClip {
  return {
    id: newStudioId("audio"),
    fileId: file.id,
    title: file.title,
    sourceStart: 0,
    duration: Math.max(1, file.duration || 5),
    timelineStart,
    speed: 1,
    volume: 1,
    fadeIn: 0,
    fadeOut: 0,
    reverse: false,
    pitch: 0,
    noiseReduction: false,
    removeSilence: false,
    muted: false,
  };
}

export function defaultAudioTrack(name = "Audio 1"): AudioTrack {
  return { id: newStudioId("track"), name, volume: 1, muted: false, solo: false, clips: [] };
}

export function defaultVideoProject(name: string): VideoProjectDocument {
  return {
    version: 1,
    title: name,
    width: 1280,
    height: 720,
    fps: 30,
    background: "#000000",
    clips: [],
    audioTracks: [],
    overlays: [],
    subtitles: [],
  };
}

export function defaultAudioProject(name: string): AudioProjectDocument {
  return { version: 1, title: name, sampleRate: 48000, channels: 2, audioTracks: [defaultAudioTrack()] };
}

export function defaultImageProject(sourceFileId = ""): ImageProjectDocument {
  return { version: 1, sourceFileId, config: defaultImageConfig() };
}

export function operationLabel(operation?: string): string {
  switch (operation) {
    case "image_edit":
      return "Image edit";
    case "image_batch":
      return "Image batch";
    case "image_collage":
      return "Contact sheet";
    case "image_gif_frames":
      return "GIF frames";
    case "extract_frames":
      return "Extract frames";
    case "video_export":
      return "Video export";
    case "audio_export":
      return "Audio export";
    default:
      return "Conversion";
  }
}

export const MASTER_ACCEPT = "video/*,audio/*,image/*";
