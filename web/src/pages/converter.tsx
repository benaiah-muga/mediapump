import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  ArrowRightLeft,
  AudioLines,
  Clapperboard,
  FolderOpen,
  Image as ImageIcon,
  Loader2,
  Music2,
  Scissors,
  Upload,
  Wand2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryThumbnailUrl } from "@/api";
import { PageHeader, SectionHeader } from "@/components/page-header";
import { Thumbnail } from "@/components/thumbnail";
import { Button } from "@/components/ui/button";
import { FilterTabs } from "@/components/ui/filter-tabs";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { LibraryPickerDialog } from "@/components/studio/library-picker-dialog";
import { MediaUpload } from "@/components/studio/media-upload";
import { FolderPickerDialog } from "@/components/studio/folder-picker-dialog";
import { StudioQueue } from "@/components/studio/studio-queue";
import { useConversions, useSettings, useStudioCapabilities } from "@/hooks/use-api";
import { fileKind, imageEditorSupports, isGIF } from "@/lib/studio";
import { formatDuration } from "@/lib/format";
import type { LibraryFile, TargetSpec } from "@/types";

type Category = "media" | "images" | "frames";

const CATEGORIES = [
  { value: "media", label: "Video & audio" },
  { value: "images", label: "Images" },
  { value: "frames", label: "Extract frames" },
] as const;

const FALLBACK_FORMATS: Record<string, TargetSpec> = {
  mp4: { kind: "video", ext: "mp4", lossless: false },
  webm: { kind: "video", ext: "webm", lossless: false },
  mkv: { kind: "video", ext: "mkv", lossless: false },
  mov: { kind: "video", ext: "mov", lossless: false },
  gif: { kind: "video", ext: "gif", lossless: false },
  mp3: { kind: "audio", ext: "mp3", lossless: false },
  m4a: { kind: "audio", ext: "m4a", lossless: false },
  wav: { kind: "audio", ext: "wav", lossless: true },
  flac: { kind: "audio", ext: "flac", lossless: true },
  opus: { kind: "audio", ext: "opus", lossless: false },
  ogg: { kind: "audio", ext: "ogg", lossless: false },
  jpg: { kind: "image", ext: "jpg", lossless: false },
  png: { kind: "image", ext: "png", lossless: true },
  webp: { kind: "image", ext: "webp", lossless: false },
  avif: { kind: "image", ext: "avif", lossless: false },
  bmp: { kind: "image", ext: "bmp", lossless: true },
  tiff: { kind: "image", ext: "tiff", lossless: true },
};

const WATERMARK_POSITIONS = [
  { value: "top-right", label: "Top right", x: 0.82, y: 0.05 },
  { value: "top-left", label: "Top left", x: 0.03, y: 0.05 },
  { value: "bottom-right", label: "Bottom right", x: 0.82, y: 0.9 },
  { value: "bottom-left", label: "Bottom left", x: 0.03, y: 0.9 },
  { value: "center", label: "Center", x: 0.5, y: 0.5 },
] as const;

const HEIGHTS = [
  { value: "0", label: "Source resolution" },
  { value: "2160", label: "2160p · 4K" },
  { value: "1440", label: "1440p · QHD" },
  { value: "1080", label: "1080p · Full HD" },
  { value: "720", label: "720p · HD" },
  { value: "480", label: "480p" },
  { value: "360", label: "360p" },
];

function targetLabel(format: string, spec: TargetSpec): string {
  return `${format.toUpperCase()} · ${spec.kind === "audio" ? "audio" : spec.kind === "image" ? "image" : "video"}`;
}

function sourceSummary(selected: LibraryFile[], category: Category): string {
  if (selected.length === 0) return "Choose a source from the library or import one from this computer.";
  if (category === "images") {
    return selected.length === 1
      ? "One image will be processed. Open Image Studio for crop, text, watermarks, and batch presets."
      : `${selected.length} images will be processed with the same settings. Open Image Studio for advanced batch presets.`;
  }
  return "The job snapshots this file and its settings. The original is never modified.";
}

export default function ConverterPage() {
  const queryClient = useQueryClient();
  const settingsQuery = useSettings();
  const settings = settingsQuery.data?.settings;
  const capabilitiesQuery = useStudioCapabilities();
  const conversionsQuery = useConversions();
  const formats = conversionsQuery.data?.formats ?? FALLBACK_FORMATS;
  const ids = React.useId();

  const [category, setCategory] = React.useState<Category>("media");
  const [selected, setSelected] = React.useState<LibraryFile[]>([]);
  const [sourcePickerOpen, setSourcePickerOpen] = React.useState(false);
  const [audioPickerOpen, setAudioPickerOpen] = React.useState(false);
  const [folderPickerOpen, setFolderPickerOpen] = React.useState(false);
  const [audioReplacement, setAudioReplacement] = React.useState<LibraryFile | null>(null);
  const [busy, setBusy] = React.useState(false);

  const [targetFormat, setTargetFormat] = React.useState("mp4");
  const [videoMode, setVideoMode] = React.useState("balanced");
  const [maxHeight, setMaxHeight] = React.useState("0");
  const [videoCodec, setVideoCodec] = React.useState("auto");
  const [audioCodec, setAudioCodec] = React.useState("auto");
  const [audioBitrate, setAudioBitrate] = React.useState("192");
  const [start, setStart] = React.useState("0");
  const [end, setEnd] = React.useState("0");
  const [speed, setSpeed] = React.useState("1");
  const [rotate, setRotate] = React.useState("0");
  const [flipHorizontal, setFlipHorizontal] = React.useState(false);
  const [flipVertical, setFlipVertical] = React.useState(false);
  const [brightness, setBrightness] = React.useState(0);
  const [contrast, setContrast] = React.useState(1);
  const [saturation, setSaturation] = React.useState(1);
  const [grayscale, setGrayscale] = React.useState(false);
  const [sepia, setSepia] = React.useState(false);
  const [blur, setBlur] = React.useState(0);
  const [sharpen, setSharpen] = React.useState(0);
  const [watermarkText, setWatermarkText] = React.useState("");
  const [watermarkPosition, setWatermarkPosition] = React.useState("bottom-right");
  const [watermarkSize, setWatermarkSize] = React.useState("32");
  const [watermarkOpacity, setWatermarkOpacity] = React.useState("0.75");
  const [subtitleIndex, setSubtitleIndex] = React.useState(-1);

  const [imageFormat, setImageFormat] = React.useState("png");
  const [imageQuality, setImageQuality] = React.useState("88");
  const [imageWidth, setImageWidth] = React.useState("");

  const [frameFormat, setFrameFormat] = React.useState("png");
  const [frameFps, setFrameFps] = React.useState("1");
  const [frameMax, setFrameMax] = React.useState("0");

  const [outputRoot, setOutputRoot] = React.useState("");
  const [outputDirectory, setOutputDirectory] = React.useState("Converted");

  const source = selected[0];
  const sourceKind = source ? fileKind(source) : null;
  const targetSpec = formats[targetFormat] ?? FALLBACK_FORMATS[targetFormat] ?? FALLBACK_FORMATS.mp4;
  const targetIsAudio = targetSpec.kind === "audio";
  const targetIsVideo = targetSpec.kind === "video";

  const mediaTargets = React.useMemo(
    () =>
      Object.entries(formats).filter(([, spec]) => {
        if (spec.kind !== "video" && spec.kind !== "audio") return false;
        if (!sourceKind) return true;
        if (sourceKind === "audio") return spec.kind === "audio";
        if (sourceKind === "video") return true;
        return false;
      }),
    [formats, sourceKind],
  );
  const imageTargets = React.useMemo(() => Object.entries(formats).filter(([, spec]) => spec.kind === "image"), [formats]);

  React.useEffect(() => {
    if (category === "media" && mediaTargets.length > 0 && !mediaTargets.some(([format]) => format === targetFormat)) {
      const preferred = sourceKind === "audio" ? settings?.converter.defaultAudioFormat : settings?.converter.defaultVideoFormat;
      setTargetFormat(mediaTargets.find(([format]) => format === preferred)?.[0] ?? mediaTargets[0][0]);
    }
  }, [category, mediaTargets, settings, sourceKind, targetFormat]);

  React.useEffect(() => {
    if (category === "images" && imageTargets.length > 0 && !imageTargets.some(([format]) => format === imageFormat)) {
      setImageFormat(imageTargets[0][0]);
    }
  }, [category, imageFormat, imageTargets]);

  React.useEffect(() => {
    const fallback =
      category === "media" ? settings?.converter.outputDirectory || "Converted" : category === "images" ? "Studio/Images" : "Studio/Frames";
    setOutputDirectory(fallback);
  }, [category, settings?.converter.outputDirectory]);

  React.useEffect(() => {
    setSubtitleIndex(-1);
  }, [source?.id]);

  const chooseCategory = (next: Category) => {
    setCategory(next);
    setSelected([]);
    setAudioReplacement(null);
  };

  const chooseFiles = (files: LibraryFile[]) => {
    if (files.length === 0) return;
    if (category === "images") {
      const usable = files.filter(imageEditorSupports);
      if (usable.length !== files.length) {
        toast.error("Some selected images cannot be edited in the Image Studio.");
      }
      if (usable.length > 0) setSelected(usable);
      return;
    }
    const file = files[0];
    const kind = fileKind(file);
    if (category === "media" && kind === "image") {
      setCategory("images");
      setSelected([file]);
      return;
    }
    if (category === "frames" && (kind === "audio" || (kind === "image" && !isGIF(file)))) {
      toast.error("Frame extraction needs a video or an animated GIF.");
      return;
    }
    if (category === "media" && kind === "audio") {
      const preferred = settings?.converter.defaultAudioFormat || "mp3";
      if (formats[preferred]?.kind === "audio") setTargetFormat(preferred);
    }
    if (category === "media" && kind === "video") {
      const preferred = settings?.converter.defaultVideoFormat || "mp4";
      if (formats[preferred]?.kind === "video") setTargetFormat(preferred);
    }
    setSelected([file]);
  };

  const uploadAccept = category === "images" ? "image/*" : category === "frames" ? "video/*,image/*" : "video/*,audio/*";

  const submit = async () => {
    if (selected.length === 0) {
      toast.error("Choose a source first.");
      return;
    }
    setBusy(true);
    try {
      let input: Parameters<typeof api.studio.jobs.create>[0];
      if (category === "media") {
        if (sourceKind === "image") {
          toast.error("Use the Images tab for image conversion.");
          return;
        }
        const position = WATERMARK_POSITIONS.find((item) => item.value === watermarkPosition) ?? WATERMARK_POSITIONS[0];
        const subtitle = source?.subtitleFiles?.[subtitleIndex];
        input = {
          operation: "convert",
          fileIds: selected.map((file) => file.id),
          outputRoot: outputRoot || undefined,
          outputDirectory: outputDirectory.trim(),
          config: {
            targetFormat,
            mode: targetIsAudio ? "audio" : videoMode,
            maxHeight: targetIsAudio ? 0 : Number(maxHeight) || 0,
            videoCodec: targetIsAudio ? undefined : videoCodec,
            audioCodec,
            audioBitrateKbps: targetSpec.lossless ? 0 : Number(audioBitrate) || 192,
            start: Number(start) || 0,
            end: Number(end) || 0,
            speed: Number(speed) || 1,
            rotate: Number(rotate) || 0,
            flipHorizontal,
            flipVertical,
            brightness,
            contrast,
            saturation,
            grayscale,
            sepia,
            blur,
            sharpen,
            watermarkText: watermarkText.trim() || undefined,
            watermarkX: position.x,
            watermarkY: position.y,
            watermarkSize: Number(watermarkSize) || 32,
            watermarkOpacity: Number(watermarkOpacity) || 0.75,
            subtitleFileId: subtitle ? source?.id : undefined,
            subtitleIndex: subtitle ? subtitleIndex : undefined,
            audioReplacementFileId: targetIsVideo && audioReplacement ? audioReplacement.id : undefined,
          },
        };
      } else if (category === "images") {
        input = {
          operation: selected.length > 1 ? "image_batch" : "image_edit",
          fileIds: selected.map((file) => file.id),
          outputRoot: outputRoot || undefined,
          outputDirectory: outputDirectory.trim(),
          config: {
            outputFormat: imageFormat,
            quality: Number(imageQuality) || 88,
            ...(imageWidth.trim() ? { width: Number(imageWidth) || undefined } : {}),
          },
        };
      } else {
        input = {
          operation: "extract_frames",
          fileIds: selected.map((file) => file.id),
          outputRoot: outputRoot || undefined,
          outputDirectory: outputDirectory.trim(),
          config: {
            outputFormat: frameFormat,
            fps: Number(frameFps) || 1,
            maxFrames: Number(frameMax) || 0,
          },
        };
      }
      const job = await api.studio.jobs.create(input);
      toast.success("Processing queued", { description: `${source?.title ?? "Selected media"} · ${job.operation ?? input.operation}` });
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
    } catch (error) {
      toast.error("Couldn't start that job", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(false);
    }
  };

  const outputBase = outputRoot || settings?.downloads.directory || "Download folder";
  const sourceTitle = selected.length > 1 ? `${selected.length} images` : source?.title || "No source selected";
  const capabilitiesUnavailable = capabilitiesQuery.isError;
  const allowedImageFormats = imageTargets.length
    ? imageTargets
    : Object.entries(FALLBACK_FORMATS).filter(([, spec]) => spec.kind === "image");

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Studio"
        title="Universal Converter"
        description="Convert video and audio, compress images, or pull still frames. Every job runs in the shared processing queue and lands back in your library."
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/image">
                <ImageIcon /> Image Studio
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/video">
                <Clapperboard /> Video Editor
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/audio">
                <AudioLines /> Audio Editor
              </Link>
            </Button>
          </>
        }
      />

      {capabilitiesUnavailable && (
        <div
          className="mb-5 flex items-start gap-2 rounded-lg border border-warning/30 bg-warning/[0.06] px-4 py-3 text-xs leading-relaxed text-muted-foreground"
          role="status"
        >
          <Wand2 className="mt-0.5 size-3.5 shrink-0 text-warning" />
          <span>
            The Rust processing engine could not be reached. Conversion jobs can still be queued, but they need mediapump-processor
            installed beside mediapumpd.{" "}
            <Link to="/engine" className="link-quiet">
              Check Engine Diagnostics
            </Link>
            .
          </span>
        </div>
      )}

      <FilterTabs
        value={category}
        onChange={(value) => chooseCategory(value as Category)}
        label="Conversion type"
        options={CATEGORIES}
        className="mb-5"
      />

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1.2fr)_minmax(0,0.8fr)]">
        <section aria-label="New processing job">
          <SectionHeader
            label="New job"
            title={
              category === "media"
                ? "Choose a source and output format"
                : category === "images"
                  ? "Compress or convert images"
                  : "Extract still frames"
            }
          />
          <form
            className="mt-3 space-y-5 rounded-lg border border-border/70 bg-card/50 p-4 sm:p-5"
            onSubmit={(event) => {
              event.preventDefault();
              void submit();
            }}
          >
            <div className="rounded-lg border border-border/70 bg-background/35 p-3">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <p className="mono-label">Source</p>
                  <p className="mt-1 text-sm font-medium">{sourceTitle}</p>
                  <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">{sourceSummary(selected, category)}</p>
                </div>
                <div className="flex flex-wrap gap-2">
                  <Button type="button" variant="outline" size="sm" onClick={() => setSourcePickerOpen(true)}>
                    <Upload /> Choose from library
                  </Button>
                  {selected.length > 0 && (
                    <Button type="button" variant="ghost" size="sm" onClick={() => setSelected([])} aria-label="Clear source">
                      <X /> Clear
                    </Button>
                  )}
                </div>
              </div>
              {selected.length > 0 && (
                <div className="mt-3 grid gap-2 sm:grid-cols-2">
                  {selected.slice(0, 4).map((file) => (
                    <div key={file.id} className="flex items-center gap-2 rounded-md border border-border/60 bg-background/50 p-2">
                      <div className="w-16 shrink-0">
                        <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={fileKind(file)} alt="" />
                      </div>
                      <div className="min-w-0 flex-1">
                        <p className="line-clamp-2 text-[11px] font-medium leading-snug">{file.title}</p>
                        <p className="mt-1 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                          {fileKind(file)}
                          {file.duration > 0 ? ` · ${formatDuration(file.duration)}` : ""}
                        </p>
                      </div>
                    </div>
                  ))}
                  {selected.length > 4 && <p className="text-xs text-muted-foreground">and {selected.length - 4} more</p>}
                </div>
              )}
              <MediaUpload
                className="mt-3"
                compact
                accept={uploadAccept}
                onUploaded={(files) => {
                  const usable = files.filter((file) => {
                    const kind = fileKind(file);
                    if (category === "images") return kind === "image";
                    if (category === "frames") return kind !== "audio";
                    return kind !== "image";
                  });
                  if (usable.length > 0) chooseFiles(category === "images" ? usable : [usable[0]]);
                }}
              />
            </div>

            {category === "media" && (
              <>
                <div className="grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-target`}>Output format</Label>
                    <Select value={targetFormat} onValueChange={setTargetFormat}>
                      <SelectTrigger id={`${ids}-target`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {mediaTargets.length === 0 && (
                          <SelectItem value="__none__" disabled>
                            Choose a video or audio source
                          </SelectItem>
                        )}
                        {mediaTargets.map(([format, spec]) => (
                          <SelectItem key={format} value={format}>
                            {targetLabel(format, spec)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      {targetIsAudio
                        ? "The video stream is removed and the audio is encoded to the chosen format."
                        : "Video is re-encoded or remuxed according to the preset."}
                    </p>
                  </div>
                  {targetIsVideo ? (
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-mode`}>Quality preset</Label>
                      <Select value={videoMode} onValueChange={setVideoMode}>
                        <SelectTrigger id={`${ids}-mode`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="copy">Remux · no re-encode</SelectItem>
                          <SelectItem value="balanced">Balanced</SelectItem>
                          <SelectItem value="high">High quality</SelectItem>
                          <SelectItem value="small">Small size</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-audio-bitrate`}>Audio bitrate</Label>
                      <Select value={audioBitrate} onValueChange={setAudioBitrate} disabled={targetSpec.lossless}>
                        <SelectTrigger id={`${ids}-audio-bitrate`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {[96, 128, 160, 192, 256, 320].map((rate) => (
                            <SelectItem key={rate} value={String(rate)}>
                              {rate} kbps
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                      {targetSpec.lossless && <p className="text-[11px] text-muted-foreground">Lossless output ignores bitrate.</p>}
                    </div>
                  )}
                </div>

                {targetIsVideo && (
                  <div className="grid gap-4 sm:grid-cols-3">
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-height`}>Maximum resolution</Label>
                      <Select value={maxHeight} onValueChange={setMaxHeight} disabled={videoMode === "copy"}>
                        <SelectTrigger id={`${ids}-height`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {HEIGHTS.map((height) => (
                            <SelectItem key={height.value} value={height.value}>
                              {height.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-vcodec`}>Video codec</Label>
                      <Select value={videoCodec} onValueChange={setVideoCodec} disabled={videoMode === "copy"}>
                        <SelectTrigger id={`${ids}-vcodec`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="auto">Automatic</SelectItem>
                          <SelectItem value="h264">H.264</SelectItem>
                          <SelectItem value="hevc">H.265 / HEVC</SelectItem>
                          <SelectItem value="av1">AV1</SelectItem>
                          <SelectItem value="vp9">VP9</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-acodec`}>Audio codec</Label>
                      <Select value={audioCodec} onValueChange={setAudioCodec} disabled={videoMode === "copy"}>
                        <SelectTrigger id={`${ids}-acodec`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="auto">Automatic</SelectItem>
                          <SelectItem value="aac">AAC</SelectItem>
                          <SelectItem value="mp3">MP3</SelectItem>
                          <SelectItem value="opus">Opus</SelectItem>
                          <SelectItem value="flac">FLAC</SelectItem>
                          <SelectItem value="copy">Copy source audio</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                )}

                <div className="grid gap-4 sm:grid-cols-3">
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-start`}>Trim start (seconds)</Label>
                    <Input
                      id={`${ids}-start`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={start}
                      onChange={(event) => setStart(event.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-end`}>Trim end (seconds, 0 = end)</Label>
                    <Input
                      id={`${ids}-end`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={end}
                      onChange={(event) => setEnd(event.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-speed`}>Playback speed</Label>
                    <Input
                      id={`${ids}-speed`}
                      type="number"
                      min={0.25}
                      max={4}
                      step={0.05}
                      value={speed}
                      onChange={(event) => setSpeed(event.target.value)}
                    />
                  </div>
                </div>

                <details className="rounded-lg border border-border/70 bg-background/35 p-3">
                  <summary className="cursor-pointer text-xs font-medium text-foreground">Adjustments, watermark, and subtitles</summary>
                  <div className="mt-4 space-y-4">
                    <div className="grid gap-4 sm:grid-cols-3">
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-rotate`}>Rotate</Label>
                        <Select value={rotate} onValueChange={setRotate}>
                          <SelectTrigger id={`${ids}-rotate`}>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {[0, 90, 180, 270].map((degree) => (
                              <SelectItem key={degree} value={String(degree)}>
                                {degree}°
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <label className="flex items-center justify-between gap-3 self-end rounded-md border border-border/70 bg-background/40 px-3 py-2">
                        <span className="text-xs">Flip horizontally</span>
                        <Switch checked={flipHorizontal} onCheckedChange={setFlipHorizontal} aria-label="Flip horizontally" />
                      </label>
                      <label className="flex items-center justify-between gap-3 self-end rounded-md border border-border/70 bg-background/40 px-3 py-2">
                        <span className="text-xs">Flip vertically</span>
                        <Switch checked={flipVertical} onCheckedChange={setFlipVertical} aria-label="Flip vertically" />
                      </label>
                    </div>
                    <div className="grid gap-4 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-brightness`}>Brightness ({brightness})</Label>
                        <input
                          id={`${ids}-brightness`}
                          type="range"
                          min={-100}
                          max={100}
                          value={brightness}
                          onChange={(event) => setBrightness(Number(event.target.value))}
                          className="w-full accent-[hsl(var(--brand))]"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-contrast`}>Contrast ({contrast.toFixed(2)})</Label>
                        <input
                          id={`${ids}-contrast`}
                          type="range"
                          min={0.1}
                          max={2.5}
                          step={0.05}
                          value={contrast}
                          onChange={(event) => setContrast(Number(event.target.value))}
                          className="w-full accent-[hsl(var(--brand))]"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-saturation`}>Saturation ({saturation.toFixed(2)})</Label>
                        <input
                          id={`${ids}-saturation`}
                          type="range"
                          min={0}
                          max={2.5}
                          step={0.05}
                          value={saturation}
                          onChange={(event) => setSaturation(Number(event.target.value))}
                          className="w-full accent-[hsl(var(--brand))]"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-blur`}>Blur ({blur.toFixed(1)})</Label>
                        <input
                          id={`${ids}-blur`}
                          type="range"
                          min={0}
                          max={20}
                          step={0.5}
                          value={blur}
                          onChange={(event) => setBlur(Number(event.target.value))}
                          className="w-full accent-[hsl(var(--brand))]"
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-sharpen`}>Sharpen ({sharpen.toFixed(1)})</Label>
                        <input
                          id={`${ids}-sharpen`}
                          type="range"
                          min={0}
                          max={5}
                          step={0.1}
                          value={sharpen}
                          onChange={(event) => setSharpen(Number(event.target.value))}
                          className="w-full accent-[hsl(var(--brand))]"
                        />
                      </div>
                      <div className="flex items-end gap-4">
                        <label className="flex items-center gap-2 text-xs">
                          <Switch checked={grayscale} onCheckedChange={setGrayscale} aria-label="Grayscale" /> Grayscale
                        </label>
                        <label className="flex items-center gap-2 text-xs">
                          <Switch checked={sepia} onCheckedChange={setSepia} aria-label="Sepia" /> Sepia
                        </label>
                      </div>
                    </div>
                    <div className="grid gap-4 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-watermark`}>Text watermark</Label>
                        <Input
                          id={`${ids}-watermark`}
                          value={watermarkText}
                          onChange={(event) => setWatermarkText(event.target.value)}
                          placeholder="Optional"
                          maxLength={160}
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-watermark-pos`}>Watermark position</Label>
                        <Select value={watermarkPosition} onValueChange={setWatermarkPosition}>
                          <SelectTrigger id={`${ids}-watermark-pos`}>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            {WATERMARK_POSITIONS.map((position) => (
                              <SelectItem key={position.value} value={position.value}>
                                {position.label}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-watermark-size`}>Watermark size</Label>
                        <Input
                          id={`${ids}-watermark-size`}
                          type="number"
                          min={8}
                          max={240}
                          value={watermarkSize}
                          onChange={(event) => setWatermarkSize(event.target.value)}
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-watermark-opacity`}>Watermark opacity</Label>
                        <Input
                          id={`${ids}-watermark-opacity`}
                          type="number"
                          min={0.05}
                          max={1}
                          step={0.05}
                          value={watermarkOpacity}
                          onChange={(event) => setWatermarkOpacity(event.target.value)}
                        />
                      </div>
                    </div>
                    <div className="grid gap-4 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor={`${ids}-subtitle`}>Embed subtitle track</Label>
                        <Select
                          value={subtitleIndex >= 0 ? String(subtitleIndex) : "__none__"}
                          onValueChange={(value) => setSubtitleIndex(value === "__none__" ? -1 : Number(value))}
                          disabled={!source || (source.subtitleFiles?.length ?? 0) === 0 || !targetIsVideo}
                        >
                          <SelectTrigger id={`${ids}-subtitle`}>
                            <SelectValue />
                          </SelectTrigger>
                          <SelectContent>
                            <SelectItem value="__none__">No embedded subtitles</SelectItem>
                            {(source?.subtitleFiles ?? []).map((track, index) => (
                              <SelectItem key={`${track.language}-${index}`} value={String(index)}>
                                {track.label || track.language || `Track ${index + 1}`}
                              </SelectItem>
                            ))}
                          </SelectContent>
                        </Select>
                        <p className="text-[11px] leading-relaxed text-muted-foreground">
                          Subtitles are burned into or embedded with the video. Add sidecar subtitles to the source in the library first.
                        </p>
                      </div>
                      <div className="space-y-1.5">
                        <Label>Replace audio track</Label>
                        <div className="flex gap-2">
                          <Button
                            type="button"
                            variant="outline"
                            size="sm"
                            onClick={() => setAudioPickerOpen(true)}
                            disabled={!targetIsVideo}
                          >
                            <Music2 /> {audioReplacement ? "Change audio" : "Choose audio"}
                          </Button>
                          {audioReplacement && (
                            <Button type="button" variant="ghost" size="sm" onClick={() => setAudioReplacement(null)}>
                              <X /> Remove
                            </Button>
                          )}
                        </div>
                        <p className="line-clamp-2 text-[11px] leading-relaxed text-muted-foreground">
                          {audioReplacement
                            ? audioReplacement.title
                            : "Optional. The new audio starts at the beginning of the trimmed video."}
                        </p>
                      </div>
                    </div>
                  </div>
                </details>
              </>
            )}

            {category === "images" && (
              <div className="space-y-4">
                <div className="grid gap-4 sm:grid-cols-3">
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-image-format`}>Image format</Label>
                    <Select value={imageFormat} onValueChange={setImageFormat}>
                      <SelectTrigger id={`${ids}-image-format`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {allowedImageFormats.map(([format, spec]) => (
                          <SelectItem key={format} value={format}>
                            {targetLabel(format, spec)}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-image-quality`}>Quality</Label>
                    <Input
                      id={`${ids}-image-quality`}
                      type="number"
                      min={1}
                      max={100}
                      value={imageQuality}
                      onChange={(event) => setImageQuality(event.target.value)}
                    />
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-image-width`}>Resize width (optional)</Label>
                    <Input
                      id={`${ids}-image-width`}
                      type="number"
                      min={16}
                      max={16384}
                      value={imageWidth}
                      onChange={(event) => setImageWidth(event.target.value)}
                      placeholder="Keep original"
                    />
                  </div>
                </div>
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-brand/20 bg-brand/[0.045] px-3 py-3 text-xs leading-relaxed text-muted-foreground">
                  <span>
                    Need crop, text, watermarks, contacts sheets, or a batch preset? Image Studio keeps the original and previews every
                    change.
                  </span>
                  <Button asChild variant="outline" size="sm">
                    <Link to="/studio/image">
                      <Wand2 /> Open Image Studio
                    </Link>
                  </Button>
                </div>
              </div>
            )}

            {category === "frames" && (
              <div className="grid gap-4 sm:grid-cols-3">
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-frame-format`}>Frame format</Label>
                  <Select value={frameFormat} onValueChange={setFrameFormat}>
                    <SelectTrigger id={`${ids}-frame-format`}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="png">PNG · lossless</SelectItem>
                      <SelectItem value="jpg">JPEG</SelectItem>
                      <SelectItem value="webp">WebP</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-frame-fps`}>Frames per second</Label>
                  <Input
                    id={`${ids}-frame-fps`}
                    type="number"
                    min={0.05}
                    max={60}
                    step={0.05}
                    value={frameFps}
                    onChange={(event) => setFrameFps(event.target.value)}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-frame-max`}>Maximum frames (0 = all)</Label>
                  <Input
                    id={`${ids}-frame-max`}
                    type="number"
                    min={0}
                    max={10000}
                    value={frameMax}
                    onChange={(event) => setFrameMax(event.target.value)}
                  />
                </div>
                <p className="text-[11px] leading-relaxed text-muted-foreground sm:col-span-3">
                  Frames are extracted to the output folder and added to the library as images. Animated GIFs are supported.
                </p>
              </div>
            )}

            <div className="space-y-3 rounded-lg border border-border/70 bg-background/35 p-3">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <p className="mono-label">Output folder</p>
                  <p
                    className="mt-1 break-all font-mono text-[11px] leading-relaxed text-muted-foreground"
                    title={`${outputBase} / ${outputDirectory}`}
                  >
                    {outputBase} / {outputDirectory}
                  </p>
                  <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">
                    {outputRoot ? "Using a custom folder for this job." : "Using the global download folder from Settings."}
                  </p>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => setFolderPickerOpen(true)}>
                  <FolderOpen /> Change folder
                </Button>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-outdir`}>Subfolder inside that folder</Label>
                <Input
                  id={`${ids}-outdir`}
                  value={outputDirectory}
                  onChange={(event) => setOutputDirectory(event.target.value)}
                  placeholder="Converted"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  Relative to the chosen output folder. Mediapump creates it when the job starts.
                </p>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-4">
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                {selected.length > 0
                  ? category === "images" && selected.length > 1
                    ? "Each image becomes its own library item."
                    : "The result is added to the library and linked to its source."
                  : "Choose a source to start."}
              </p>
              <Button type="submit" variant="brand" disabled={busy || selected.length === 0}>
                {busy ? <Loader2 className="animate-spin" /> : <ArrowRightLeft />}
                {busy
                  ? "Queueing…"
                  : category === "media"
                    ? "Queue conversion"
                    : category === "images"
                      ? "Queue image job"
                      : "Queue frame extraction"}
              </Button>
            </div>
          </form>
        </section>

        <aside className="space-y-6" aria-label="Processing queue">
          <StudioQueue limit={8} showViewAll />
          <div className="rounded-lg border border-border/70 bg-card/40 p-4">
            <p className="mono-label">Studio tools</p>
            <p className="mt-1 text-sm font-medium">One queue, four workspaces</p>
            <p className="mt-1.5 text-xs leading-relaxed text-muted-foreground">
              Video, audio, image, and frame jobs share the same worker and library. Projects stay editable and their exports become
              versioned library items.
            </p>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button asChild variant="outline" size="sm">
                <Link to="/studio/image">
                  <ImageIcon /> Image Studio
                </Link>
              </Button>
              <Button asChild variant="outline" size="sm">
                <Link to="/studio/video">
                  <Clapperboard /> Video Editor
                </Link>
              </Button>
              <Button asChild variant="outline" size="sm">
                <Link to="/studio/audio">
                  <Music2 /> Audio Editor
                </Link>
              </Button>
              <Button asChild variant="ghost" size="sm">
                <Link to="/studio/queue">
                  <Scissors /> Queue
                </Link>
              </Button>
            </div>
          </div>
        </aside>
      </div>

      <LibraryPickerDialog
        open={sourcePickerOpen}
        onOpenChange={setSourcePickerOpen}
        onSelect={chooseFiles}
        kind={category === "images" ? "image" : "any"}
        multiple={category === "images"}
        title={category === "images" ? "Choose images" : category === "frames" ? "Choose a video or GIF" : "Choose media"}
        filter={
          category === "images"
            ? imageEditorSupports
            : category === "frames"
              ? (file) => fileKind(file) !== "image" || isGIF(file)
              : undefined
        }
      />
      <LibraryPickerDialog
        open={audioPickerOpen}
        onOpenChange={setAudioPickerOpen}
        onSelect={(files) => setAudioReplacement(files[0] ?? null)}
        kind="audio"
        title="Choose replacement audio"
      />
      <FolderPickerDialog
        open={folderPickerOpen}
        onOpenChange={setFolderPickerOpen}
        value={outputRoot}
        onChange={(path) => setOutputRoot(path ?? "")}
        defaultRoot={settings?.downloads.directory}
      />
    </div>
  );
}
