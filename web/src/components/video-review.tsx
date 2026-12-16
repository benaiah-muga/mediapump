import * as React from "react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import { CalendarDays, Check, Clock, Download, Eye, FolderOpen, Info, Loader2, SlidersHorizontal, Sparkles } from "lucide-react";
import { ApiError, api, proxyImage } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { FolderPickerDialog } from "@/components/studio/folder-picker-dialog";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Thumbnail } from "@/components/thumbnail";
import { compactNumber, formatBytes, formatDate, formatDuration, formatLongDuration } from "@/lib/format";
import { estimateForQuality, formatEffectiveHeight, formatLabel, formatSize, isStoryboard, recommendSmart } from "@/lib/smart";
import { cn } from "@/lib/utils";
import type { CreateJobInput, DownloadProfile, Format, MediaInfo, Settings, SmartRule } from "@/types";

type ReviewTab = "video" | "audio" | "output";

interface VideoOptions {
  tab: ReviewTab;
  quality: string;
  container: string;
  videoCodec: string;
  audioFormat: string;
  audioBitrate: number;
  audioCodec: string;
  audioOnly: boolean;
  videoOnly: boolean;
  formatId: string;
  formatHasVideo: boolean;
  formatHasAudio: boolean;
  formatLabel: string;
  subtitles: string[];
  autoSubtitles: boolean;
  embedSubtitles: boolean;
  writeSubtitles: boolean;
  embedThumbnail: boolean;
  embedMetadata: boolean;
  writeThumbnail: boolean;
  writeInfoJson: boolean;
  filenameTemplate: string;
  destination: string;
  outputRoot: string;
  flatOutput: boolean;
  category: string;
  organization: string[];
  scheduledAt: string;
}

function resolveDefaultProfile(profiles: DownloadProfile[], defaultProfileId: string): DownloadProfile {
  return (
    profiles.find((profile) => profile.id === defaultProfileId) ?? profiles.find((profile) => profile.id === "best-quality") ?? profiles[0]
  );
}

function optionsFromProfile(profile: DownloadProfile, settings: Settings, scheduledAt = ""): VideoOptions {
  const config = profile.config;
  const smart = config.smart;
  const quality = config.quality === "smart" && !smart?.enabled ? "best" : config.quality || "best";
  const audioOnly = config.audioOnly;
  return {
    tab: audioOnly ? "audio" : "video",
    quality,
    container: config.container || "mp4",
    videoCodec: config.videoCodec || "any",
    audioFormat: config.audioFormat || "mp3",
    audioBitrate: config.audioBitrate || 192,
    audioCodec: config.audioCodec || "any",
    audioOnly,
    videoOnly: !audioOnly && config.videoOnly,
    formatId: "",
    formatHasVideo: false,
    formatHasAudio: false,
    formatLabel: "",
    subtitles: [...(config.subtitles ?? [])],
    autoSubtitles: config.autoSubtitles,
    embedSubtitles: config.embedSubtitles,
    writeSubtitles: config.writeSubtitles,
    embedThumbnail: config.embedThumbnail,
    embedMetadata: config.embedMetadata,
    writeThumbnail: config.writeThumbnail,
    writeInfoJson: config.writeInfoJson,
    filenameTemplate: config.filenameTemplate || settings.downloads.filenameTemplate,
    destination: config.destination || "",
    outputRoot: "",
    flatOutput: false,
    category: config.category || "",
    organization: config.organization?.length ? [...config.organization] : [...settings.downloads.organization],
    scheduledAt,
  };
}

function emptyFormat() {
  return { formatId: "", formatHasVideo: false, formatHasAudio: false, formatLabel: "" };
}

function qualityLabel(quality: string): string {
  if (quality === "best") return "Best";
  if (quality === "smart") return "Smart";
  if (quality === "4320") return "8K";
  if (quality === "2160") return "4K";
  return `${quality}p`;
}

function smartRuleSummary(rule: SmartRule): string {
  const parts: string[] = [];
  if (rule.maxFilesizeMB > 0) parts.push(`under ${rule.maxFilesizeMB} MB`);
  if (rule.maxHeight > 0) parts.push(`at most ${rule.maxHeight}p`);
  if (rule.preferredCodec && rule.preferredCodec !== "any") parts.push(`${rule.preferredCodec.toUpperCase()} preferred`);
  if (rule.preferredContainer && rule.preferredContainer !== "original") parts.push(rule.preferredContainer.toUpperCase());
  return parts.length ? `Smart rule: ${parts.join(" · ")}.` : "Smart rule picks the best source format for this profile.";
}

function bestAudioSize(formats: Format[]): number | undefined {
  const audio = formats
    .filter((format) => format.hasAudio && !format.hasVideo)
    .sort((a, b) => (b.audioBitrate ?? 0) - (a.audioBitrate ?? 0))[0];
  return audio ? formatSize(audio) : undefined;
}

function sanitizeSegment(value: string): string {
  return value
    .replace(/[\\/:*?"<>|]/g, " ")
    .replace(/\s+/g, " ")
    .trim()
    .replace(/[. ]+$/g, "");
}

function filePreview(info: MediaInfo, settings: Settings, options: VideoOptions, ext: string): string {
  const outputRoot = options.outputRoot.trim() || settings.downloads.directory;
  const parts: string[] = [outputRoot.replace(/[\\/]+$/, "")];
  if (options.destination.trim()) {
    for (const part of options.destination.trim().split(/[\\/]+/)) {
      if (part && part !== "." && part !== "..") parts.push(sanitizeSegment(part));
    }
  }
  const today = new Date();
  const dateLabel = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, "0")}-${String(today.getDate()).padStart(2, "0")}`;
  const folders = options.flatOutput ? [] : options.organization;
  for (const token of folders) {
    if (token === "platform") parts.push(info.platform || "Web");
    else if (token === "channel" && info.uploader) parts.push(sanitizeSegment(info.uploader) || "Unknown creator");
    else if (token === "category" && options.category.trim()) parts.push(sanitizeSegment(options.category));
    else if (token === "date") parts.push(dateLabel);
    else if (token === "format") {
      if (options.audioOnly) {
        parts.push("Audio");
        parts.push(sanitizeSegment(options.audioFormat.toUpperCase() || "Original"));
      } else {
        parts.push("Video");
      }
    }
  }
  let template = options.filenameTemplate.trim() || settings.downloads.filenameTemplate;
  if (!template.includes("%(ext)s")) template += ".%(ext)s";
  if (!template.includes("%(id)s")) template = template.replace(/\.%\(ext\)s$/, " [%(id)s].%(ext)s");
  const upload = (info.uploadDate ?? "").replace(/-/g, "");
  const replacements: Record<string, string> = {
    "%(title)s": sanitizeSegment(info.title) || "Untitled",
    "%(id)s": info.id ?? "",
    "%(uploader)s": sanitizeSegment(info.uploader) || "Unknown creator",
    "%(channel)s": sanitizeSegment(info.uploader) || "Unknown creator",
    "%(upload_date)s": upload,
    "%(ext)s": ext,
    "%(duration)s": String(Math.round(info.duration)),
  };
  let filename = template;
  for (const [key, value] of Object.entries(replacements)) filename = filename.split(key).join(value);
  filename = filename
    .replace(/%\([^)]+\)s/g, "")
    .replace(/\s+/g, " ")
    .trim();
  if (!filename) filename = `${sanitizeSegment(info.title) || "Untitled"} [${info.id}].${ext}`;
  parts.push(filename);
  return parts.join(" / ");
}

interface VideoReviewProps {
  info: MediaInfo;
  settings: Settings;
  profiles: DownloadProfile[];
}

export function VideoReview({ info, settings, profiles }: VideoReviewProps) {
  const queryClient = useQueryClient();
  const ids = React.useId();
  const initialProfile = resolveDefaultProfile(profiles, settings.downloads.defaultProfileId);
  const [profileId, setProfileId] = React.useState(initialProfile.id);
  const [options, setOptions] = React.useState<VideoOptions>(() => optionsFromProfile(initialProfile, settings));
  const [customHeight, setCustomHeight] = React.useState("");
  const [folderPickerOpen, setFolderPickerOpen] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const [queuedJobId, setQueuedJobId] = React.useState<string | null>(null);
  const [error, setError] = React.useState<{ message: string; recommendation?: string } | null>(null);

  const profile = profiles.find((item) => item.id === profileId) ?? initialProfile;
  const formats = React.useMemo(() => info.formats ?? [], [info.formats]);
  const videoFormats = React.useMemo(
    () =>
      formats
        .filter((format) => format.hasVideo)
        .sort(
          (a, b) =>
            formatEffectiveHeight(b) - formatEffectiveHeight(a) ||
            (b.fps ?? 0) - (a.fps ?? 0) ||
            (b.totalBitrate ?? 0) - (a.totalBitrate ?? 0),
        ),
    [formats],
  );
  const audioFormats = React.useMemo(
    () => formats.filter((format) => format.hasAudio && !format.hasVideo).sort((a, b) => (b.audioBitrate ?? 0) - (a.audioBitrate ?? 0)),
    [formats],
  );
  const smart = profile.config.smart?.enabled ? profile.config.smart : null;
  const smartRecommendation = React.useMemo(() => recommendSmart(formats, smart), [formats, smart]);

  const qualityCap = /^\d+$/.test(options.quality) ? Number(options.quality) : 0;
  const noSourceAtCap =
    qualityCap > 0 &&
    formats.some((format) => format.hasVideo && !isStoryboard(format)) &&
    !formats.some((format) => format.hasVideo && !isStoryboard(format) && formatEffectiveHeight(format) <= qualityCap);

  const heights = React.useMemo(() => {
    const values = new Set<number>();
    for (const format of formats) {
      const height = formatEffectiveHeight(format);
      if (format.hasVideo && height) values.add(height);
    }
    if (/^\d+$/.test(options.quality)) values.add(Number(options.quality));
    if (/^\d+$/.test(profile.config.quality)) values.add(Number(profile.config.quality));
    return [...values].sort((a, b) => b - a);
  }, [formats, options.quality, profile.config.quality]);

  const selectedVideoFormat = videoFormats.find((format) => format.id === options.formatId);
  const selectedAudioFormat = audioFormats.find((format) => format.id === options.formatId);
  const targetExt = options.audioOnly
    ? options.audioFormat === "original"
      ? "m4a"
      : options.audioFormat
    : options.container === "original"
      ? "mkv"
      : options.container;
  const filenamePreview = filePreview(info, settings, options, targetExt);

  const estimate = React.useMemo(() => {
    if (options.audioOnly) {
      if (selectedAudioFormat) {
        const size = formatSize(selectedAudioFormat);
        return { size, label: size ? "Based on the selected source audio size" : "Size unknown for this source stream" };
      }
      if (["wav", "flac"].includes(options.audioFormat)) return { size: undefined, label: "Lossless output size depends on the source" };
      if (info.duration > 0 && options.audioBitrate > 0) {
        return { size: (info.duration * options.audioBitrate * 1000) / 8, label: "Approximate, based on bitrate and duration" };
      }
      return { size: undefined, label: "Size unknown" };
    }
    if (options.formatId) {
      if (selectedVideoFormat) {
        const videoSize = formatSize(selectedVideoFormat);
        const audioSize = selectedVideoFormat.hasAudio ? undefined : bestAudioSize(formats);
        const size =
          videoSize !== undefined && (selectedVideoFormat.hasAudio || audioSize === undefined)
            ? videoSize
            : videoSize !== undefined && audioSize !== undefined
              ? videoSize + audioSize
              : undefined;
        return { size, label: "Based on source format sizes" };
      }
      if (selectedAudioFormat) {
        const size = formatSize(selectedAudioFormat);
        return { size, label: size ? "Based on the source audio size" : "Size unknown for this source stream" };
      }
    }
    if (smart && options.quality === "smart" && smartRecommendation) {
      return {
        size: smartRecommendation.estimatedSize,
        label: smartRecommendation.underCap ? "Smart selection estimate" : "Smallest viable fallback (nothing fit the rule)",
      };
    }
    const result = estimateForQuality(formats, options.quality === "best" ? "best" : Number(options.quality));
    return { size: result.size, label: result.size ? "Approximate, before merging" : "Size unknown for this quality" };
  }, [options, selectedVideoFormat, selectedAudioFormat, smart, smartRecommendation, formats, info.duration]);

  if (!profile) {
    return <div className="p-6 text-sm text-muted-foreground">No download profiles are available. Create one in Settings → Profiles.</div>;
  }

  const update = (patch: Partial<VideoOptions>) => {
    setError(null);
    setOptions((previous) => ({ ...previous, ...patch }));
  };

  const changeProfile = (nextId: string) => {
    const next = profiles.find((item) => item.id === nextId);
    if (!next) return;
    setError(null);
    setProfileId(next.id);
    setOptions((previous) => ({ ...optionsFromProfile(next, settings, previous.scheduledAt), scheduledAt: previous.scheduledAt }));
    setCustomHeight("");
  };

  const chooseQuality = (quality: string) => {
    setCustomHeight("");
    update({ quality, ...emptyFormat() });
  };

  const applyCustomHeight = () => {
    const height = Number(customHeight);
    if (!Number.isFinite(height) || height < 144 || height > 8640) {
      setError({ message: "Custom height must be between 144 and 8640 pixels." });
      return;
    }
    chooseQuality(String(Math.round(height)));
  };

  const selectTab = (next: ReviewTab) => {
    if (next === options.tab) return;
    setError(null);
    setOptions((previous) => {
      if (next === "audio") {
        return {
          ...previous,
          tab: "audio",
          audioOnly: true,
          videoOnly: false,
          ...(previous.formatHasVideo ? emptyFormat() : {}),
        };
      }
      if (next === "video") {
        return {
          ...previous,
          tab: "video",
          audioOnly: false,
          ...(previous.formatId && !previous.formatHasVideo ? emptyFormat() : {}),
        };
      }
      return { ...previous, tab: "output" };
    });
  };

  const chooseVideoSource = (value: string) => {
    if (value === "__auto__") {
      update(emptyFormat());
      return;
    }
    const format = videoFormats.find((item) => item.id === value);
    if (!format) return;
    update({ formatId: format.id, formatHasVideo: true, formatHasAudio: format.hasAudio, formatLabel: formatLabel(format) });
  };

  const chooseAudioSource = (value: string) => {
    if (value === "__auto__") {
      update(emptyFormat());
      return;
    }
    const format = audioFormats.find((item) => item.id === value);
    if (!format) return;
    update({ formatId: format.id, formatHasVideo: false, formatHasAudio: true, formatLabel: formatLabel(format) });
  };

  const submit = async () => {
    setError(null);
    let scheduledAt: string | undefined;
    if (options.scheduledAt) {
      const date = new Date(options.scheduledAt);
      if (Number.isNaN(date.getTime())) {
        setError({ message: "Choose a valid date and time, or leave the schedule empty." });
        return;
      }
      if (date.getTime() < Date.now()) {
        setError({ message: "The scheduled time is in the past. Choose a future time or leave it empty." });
        return;
      }
      scheduledAt = date.toISOString();
    }
    if (options.quality === "smart" && !smart) {
      setError({ message: "The selected profile doesn't have an enabled Smart rule." });
      return;
    }
    const request: CreateJobInput = {
      url: info.url,
      videoId: info.id,
      title: info.title,
      uploader: info.uploader,
      thumbnail: info.thumbnail,
      duration: info.duration,
      uploadDate: info.uploadDate,
      profileId: profile.id,
      category: options.category.trim(),
      formatId: options.formatId || undefined,
      formatHasVideo: options.formatHasVideo,
      formatHasAudio: options.formatHasAudio,
      formatLabel: options.formatLabel || undefined,
      quality: options.audioOnly ? "best" : options.quality,
      container: options.container,
      videoOnly: options.audioOnly ? false : options.videoOnly,
      audioOnly: options.audioOnly,
      audioFormat: options.audioFormat,
      audioBitrate: options.audioBitrate,
      videoCodec: options.videoCodec,
      audioCodec: options.audioCodec,
      subtitles: options.subtitles.map((language) => language.trim()).filter(Boolean),
      autoSubtitles: options.autoSubtitles,
      embedSubtitles: options.embedSubtitles,
      writeSubtitles: options.writeSubtitles,
      embedThumbnail: options.embedThumbnail,
      embedMetadata: options.embedMetadata,
      writeThumbnail: options.writeThumbnail,
      writeInfoJson: options.writeInfoJson,
      filenameTemplate: options.filenameTemplate.trim(),
      destination: options.destination.trim(),
      outputRoot: options.outputRoot.trim() || undefined,
      flatOutput: options.flatOutput,
      organization: options.organization,
      smart: options.quality === "smart" ? (smart ?? undefined) : undefined,
      priority: 0,
      scheduledAt,
      allowDuplicate: true,
      applyProfile: false,
    };
    setBusy(true);
    try {
      const job = await api.jobs.create(request);
      setQueuedJobId(job.id);
      toast.success(scheduledAt ? "Download scheduled" : "Added to the queue", {
        description: `${info.title} · ${profile.name}`,
      });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (caught) {
      const apiError = caught instanceof ApiError ? caught : null;
      const message = apiError?.message ?? "The daemon didn't accept the download.";
      const recommendation = apiError?.recommendation;
      setError({ message, recommendation });
      toast.error("Couldn't queue the download", { description: message });
    } finally {
      setBusy(false);
    }
  };

  const availableLanguages = [...new Set([...(info.subtitles ?? []), ...(info.autoCaptions ?? [])])];

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
        <div className="flex flex-col gap-4 sm:flex-row">
          <div className="w-full shrink-0 sm:w-[210px]">
            <Thumbnail src={proxyImage(info.thumbnail)} alt="" eager />
            <div className="mt-2 flex flex-wrap gap-1.5">
              {info.downloaded && <Badge variant="success">In library</Badge>}
              {info.queued && <Badge variant="brand">Queued</Badge>}
              {info.isLive && <Badge variant="warning">Live / upcoming</Badge>}
            </div>
          </div>
          <div className="min-w-0 flex-1">
            <h2 className="font-display text-xl font-semibold leading-tight tracking-[-0.025em] text-foreground sm:text-2xl">
              {info.title}
            </h2>
            <p className="mt-1.5 text-sm text-muted-foreground">{info.uploader}</p>
            <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1.5 font-mono text-[10.5px] uppercase tracking-wide text-muted-foreground">
              <span className="inline-flex items-center gap-1.5">
                <Clock className="size-3.5" />
                {formatLongDuration(info.duration)}
              </span>
              {info.uploadDate && (
                <span className="inline-flex items-center gap-1.5">
                  <CalendarDays className="size-3.5" />
                  {formatDate(info.uploadDate)}
                </span>
              )}
              {typeof info.viewCount === "number" && info.viewCount > 0 && (
                <span className="inline-flex items-center gap-1.5">
                  <Eye className="size-3.5" />
                  {compactNumber(info.viewCount)} views
                </span>
              )}
            </div>
            {info.description && (
              <details className="group mt-3">
                <summary className="cursor-pointer text-xs font-medium text-muted-foreground hover:text-foreground">Description</summary>
                <p className="mt-2 max-h-44 overflow-y-auto whitespace-pre-line pr-2 text-sm leading-relaxed text-muted-foreground">
                  {info.description}
                </p>
              </details>
            )}
          </div>
        </div>

        <div className="mt-5 grid gap-4 rounded-lg border border-border/70 bg-muted/20 p-4 sm:grid-cols-[minmax(0,1fr)_minmax(0,1.4fr)] sm:items-end">
          <div className="space-y-1.5">
            <Label htmlFor={`${ids}-profile`}>Download profile</Label>
            <Select value={profile.id} onValueChange={changeProfile}>
              <SelectTrigger id={`${ids}-profile`}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {profiles.map((item) => (
                  <SelectItem key={item.id} value={item.id}>
                    {item.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <p className="text-xs leading-relaxed text-muted-foreground">{profile.description || "Custom download profile."}</p>
        </div>

        <Tabs value={options.tab} onValueChange={(value) => selectTab(value as ReviewTab)} className="mt-6">
          <TabsList className="w-full justify-start overflow-x-auto sm:w-auto">
            <TabsTrigger value="video" className="flex-1 sm:flex-none">
              Video
            </TabsTrigger>
            <TabsTrigger value="audio" className="flex-1 sm:flex-none">
              Audio only
            </TabsTrigger>
            <TabsTrigger value="output" className="flex-1 sm:flex-none">
              Output &amp; subtitles
            </TabsTrigger>
          </TabsList>

          <TabsContent value="video" className="space-y-5">
            {formats.length === 0 && (
              <div className="flex gap-2 rounded-md border border-warning/30 bg-warning/[0.06] p-3 text-xs leading-relaxed text-muted-foreground">
                <Info className="mt-0.5 size-3.5 shrink-0 text-warning" />
                No source formats were listed for this item. Mediapump will still try the profile's automatic selection when the queue picks
                it up.
              </div>
            )}
            <fieldset>
              <legend className="text-xs font-medium text-foreground/90">Video quality</legend>
              <div className="mt-2 flex flex-wrap gap-1.5" role="group" aria-label="Video quality">
                {smart && (
                  <button
                    type="button"
                    aria-pressed={options.quality === "smart"}
                    onClick={() => chooseQuality("smart")}
                    className={cn(
                      "inline-flex items-center gap-1.5 rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors",
                      options.quality === "smart"
                        ? "border-brand bg-brand/15 text-foreground"
                        : "border-border/80 text-muted-foreground hover:border-foreground/25 hover:text-foreground",
                    )}
                  >
                    <Sparkles className="size-3.5 text-brand" /> Smart
                  </button>
                )}
                <button
                  type="button"
                  aria-pressed={options.quality === "best"}
                  onClick={() => chooseQuality("best")}
                  className={cn(
                    "rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors",
                    options.quality === "best"
                      ? "border-brand bg-brand/15 text-foreground"
                      : "border-border/80 text-muted-foreground hover:border-foreground/25 hover:text-foreground",
                  )}
                >
                  Best
                </button>
                {heights.map((height) => (
                  <button
                    key={height}
                    type="button"
                    aria-pressed={options.quality === String(height)}
                    onClick={() => chooseQuality(String(height))}
                    className={cn(
                      "rounded-md border px-2.5 py-1.5 text-xs font-medium transition-colors",
                      options.quality === String(height)
                        ? "border-brand bg-brand/15 text-foreground"
                        : "border-border/80 text-muted-foreground hover:border-foreground/25 hover:text-foreground",
                    )}
                  >
                    {qualityLabel(String(height))}
                  </button>
                ))}
              </div>
              {noSourceAtCap && (
                <p className="mt-2 text-[11px] leading-relaxed text-warning">
                  No source is at or below {qualityCap}p. Mediapump will use the closest available source, which is above the cap.
                </p>
              )}
              {smart && (
                <p className="mt-2 text-xs leading-relaxed text-muted-foreground">
                  {smartRuleSummary(smart)}
                  {smartRecommendation
                    ? ` ${smartRecommendation.label}${smartRecommendation.estimatedSize ? ` · ~${formatBytes(smartRecommendation.estimatedSize)}` : ""}.`
                    : ""}
                </p>
              )}
              <div className="mt-3 flex flex-wrap items-end gap-2">
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-custom-height`} className="text-[11px] text-muted-foreground">
                    Custom height (px)
                  </Label>
                  <Input
                    id={`${ids}-custom-height`}
                    type="number"
                    min={144}
                    max={8640}
                    step={1}
                    value={customHeight}
                    onChange={(event) => setCustomHeight(event.target.value)}
                    placeholder="e.g. 900"
                    className="h-8 w-28 font-mono text-xs"
                    onKeyDown={(event) => {
                      if (event.key === "Enter") {
                        event.preventDefault();
                        applyCustomHeight();
                      }
                    }}
                  />
                </div>
                <Button type="button" variant="outline" size="sm" onClick={applyCustomHeight} disabled={!customHeight}>
                  Use height
                </Button>
                <span className="ml-auto inline-flex items-center gap-1.5 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                  <SlidersHorizontal className="size-3.5" /> {formats.filter((format) => format.hasVideo).length} video formats
                </span>
              </div>
            </fieldset>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-container`}>Container</Label>
                <Select value={options.container} onValueChange={(value) => update({ container: value })}>
                  <SelectTrigger id={`${ids}-container`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="mp4">MP4 · most compatible</SelectItem>
                    <SelectItem value="webm">WebM · open web</SelectItem>
                    <SelectItem value="mkv">MKV · best for archiving</SelectItem>
                    <SelectItem value="original">Original · preserve source</SelectItem>
                  </SelectContent>
                </Select>
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  MP4, WebM, and MKV use FFmpeg to merge or remux when the source isn't already in that container.
                </p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-vcodec`}>Video codec preference</Label>
                <Select value={options.videoCodec} onValueChange={(value) => update({ videoCodec: value })}>
                  <SelectTrigger id={`${ids}-vcodec`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="any">Any codec</SelectItem>
                    <SelectItem value="h264">H.264 · broadest playback</SelectItem>
                    <SelectItem value="vp9">VP9 · efficient WebM</SelectItem>
                    <SelectItem value="av1">AV1 · smallest modern files</SelectItem>
                  </SelectContent>
                </Select>
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  If your first choice isn't offered at that resolution, Mediapump falls back to the next compatible source. If no source is
                  at or below the cap, it uses the closest available source above the cap.
                </p>
              </div>
            </div>

            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-vsource`}>Exact source format</Label>
              <Select value={options.formatId || "__auto__"} onValueChange={chooseVideoSource}>
                <SelectTrigger id={`${ids}-vsource`}>
                  <SelectValue placeholder="Automatic quality selection" />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="__auto__">Automatic quality selection</SelectItem>
                  {videoFormats.map((format) => (
                    <SelectItem key={format.id} value={format.id}>
                      {formatLabel(format)} · {format.id}
                      {formatSize(format) ? ` · ${formatBytes(formatSize(format))}` : ""}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                {options.formatId
                  ? "An exact source format overrides the quality presets. Choose Automatic to return to quality-based selection."
                  : "Pick an exact source stream to bypass the quality presets. Audio is merged automatically when the stream has no sound."}
              </p>
            </div>

            <div className="flex items-center justify-between gap-4 rounded-md border border-border/70 bg-background/40 px-3 py-3">
              <div>
                <Label htmlFor={`${ids}-video-only`} className="text-[13px]">
                  Video only (skip audio)
                </Label>
                <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                  Download the selected video stream with no audio track.
                </p>
              </div>
              <Switch
                id={`${ids}-video-only`}
                checked={options.videoOnly}
                onCheckedChange={(checked) => update({ videoOnly: checked, audioOnly: false })}
              />
            </div>

            <div className="flex items-start justify-between gap-4 rounded-md border border-border/70 bg-background/40 px-3 py-3">
              <div>
                <p className="text-xs font-medium">Estimated download size</p>
                <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{estimate.label}</p>
              </div>
              <span className="data-value shrink-0 text-right text-sm text-foreground">
                {estimate.size ? `~${formatBytes(estimate.size)}` : "Unknown"}
              </span>
            </div>
          </TabsContent>

          <TabsContent value="audio" className="space-y-5">
            <div className="flex items-start gap-2 rounded-md border border-brand/20 bg-brand/[0.045] p-3 text-xs leading-relaxed text-muted-foreground">
              <Info className="mt-0.5 size-3.5 shrink-0 text-brand" />
              Audio only uses the best available source audio and converts it with FFmpeg for lossy formats. Choosing Original keeps the
              source audio stream without re-encoding.
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-aformat`}>Audio format</Label>
                <Select value={options.audioFormat} onValueChange={(value) => update({ audioFormat: value })}>
                  <SelectTrigger id={`${ids}-aformat`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="mp3">MP3</SelectItem>
                    <SelectItem value="m4a">M4A · AAC</SelectItem>
                    <SelectItem value="opus">Opus</SelectItem>
                    <SelectItem value="wav">WAV · lossless</SelectItem>
                    <SelectItem value="flac">FLAC · lossless</SelectItem>
                    <SelectItem value="original">Original source stream</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-abitrate`}>Audio bitrate</Label>
                <Select value={String(options.audioBitrate)} onValueChange={(value) => update({ audioBitrate: Number(value) })}>
                  <SelectTrigger id={`${ids}-abitrate`} disabled={["wav", "flac", "original"].includes(options.audioFormat)}>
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
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  {["wav", "flac", "original"].includes(options.audioFormat)
                    ? "Bitrate doesn't apply to lossless or original audio."
                    : "Used when Mediapump converts the audio stream to MP3, M4A, or Opus."}
                </p>
              </div>
            </div>
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-acodec`}>Source audio preference</Label>
                <Select value={options.audioCodec} onValueChange={(value) => update({ audioCodec: value })}>
                  <SelectTrigger id={`${ids}-acodec`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="any">Any source audio</SelectItem>
                    <SelectItem value="m4a">Prefer AAC / M4A</SelectItem>
                    <SelectItem value="opus">Prefer Opus</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-asource`}>Exact source audio format</Label>
                <Select value={options.formatId || "__auto__"} onValueChange={chooseAudioSource} disabled={audioFormats.length === 0}>
                  <SelectTrigger id={`${ids}-asource`}>
                    <SelectValue placeholder="Best available audio" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="__auto__">Best available audio</SelectItem>
                    {audioFormats.map((format) => (
                      <SelectItem key={format.id} value={format.id}>
                        {formatLabel(format)} · {format.id}
                        {formatSize(format) ? ` · ${formatBytes(formatSize(format))}` : ""}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                {audioFormats.length === 0 && (
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    This link doesn't list separate audio streams. The profile's audio selection still applies.
                  </p>
                )}
              </div>
            </div>
            <div className="flex items-start justify-between gap-4 rounded-md border border-border/70 bg-background/40 px-3 py-3">
              <div>
                <p className="text-xs font-medium">Estimated audio size</p>
                <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{estimate.label}</p>
              </div>
              <span className="data-value shrink-0 text-right text-sm text-foreground">
                {estimate.size ? `~${formatBytes(estimate.size)}` : "Unknown"}
              </span>
            </div>
          </TabsContent>

          <TabsContent value="output" className="space-y-5">
            <div className="space-y-2">
              <div>
                <Label htmlFor={`${ids}-subs`}>Subtitle languages</Label>
                <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                  Comma-separated language codes. Leave empty to download no subtitles.
                </p>
              </div>
              <Input
                id={`${ids}-subs`}
                value={options.subtitles.join(", ")}
                onChange={(event) =>
                  update({
                    subtitles: event.target.value
                      .split(",")
                      .map((entry) => entry.trim())
                      .filter(Boolean),
                  })
                }
                placeholder="en, de"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
              />
              {availableLanguages.length > 0 && (
                <div className="flex flex-wrap gap-1.5 pt-1" aria-label="Available subtitle languages">
                  {availableLanguages.slice(0, 18).map((language) => {
                    const active = options.subtitles.includes(language);
                    return (
                      <button
                        key={language}
                        type="button"
                        aria-pressed={active}
                        onClick={() =>
                          update({
                            subtitles: active ? options.subtitles.filter((item) => item !== language) : [...options.subtitles, language],
                          })
                        }
                        className={cn(
                          "rounded-sm border px-2 py-1 font-mono text-[10px] transition-colors",
                          active
                            ? "border-brand/60 bg-brand/15 text-foreground"
                            : "border-border/80 text-muted-foreground hover:border-foreground/30 hover:text-foreground",
                        )}
                      >
                        {language}
                        {(info.autoCaptions ?? []).includes(language) ? " · auto" : ""}
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            <div className="grid gap-2.5 sm:grid-cols-2">
              <ToggleRow
                id={`${ids}-autosubs`}
                label="Include auto-generated captions"
                description="Adds automatic captions when selected languages have them."
                checked={options.autoSubtitles}
                onChange={(checked) => update({ autoSubtitles: checked })}
              />
              <ToggleRow
                id={`${ids}-embedsubs`}
                label="Embed subtitles in video"
                description="Requires a container that supports the selected subtitle codec."
                checked={options.embedSubtitles}
                onChange={(checked) => update({ embedSubtitles: checked })}
              />
              <ToggleRow
                id={`${ids}-writesubs`}
                label="Also save subtitle files"
                description="Writes .vtt or .srt files beside the media for the player."
                checked={options.writeSubtitles}
                onChange={(checked) => update({ writeSubtitles: checked })}
              />
              <ToggleRow
                id={`${ids}-embedmeta`}
                label="Embed metadata"
                description="Writes title, artist, and date tags when the container supports them."
                checked={options.embedMetadata}
                onChange={(checked) => update({ embedMetadata: checked })}
              />
              <ToggleRow
                id={`${ids}-embedthumb`}
                label="Embed thumbnail"
                description="Adds cover art for audio and supported video containers when the source provides an image."
                checked={options.embedThumbnail}
                onChange={(checked) => update({ embedThumbnail: checked })}
              />
              <ToggleRow
                id={`${ids}-writethumb`}
                label="Save thumbnail file"
                description="Keeps the platform thumbnail as a JPEG beside the media when available."
                checked={options.writeThumbnail}
                onChange={(checked) => update({ writeThumbnail: checked })}
              />
              <ToggleRow
                id={`${ids}-infojson`}
                label="Save metadata JSON"
                description="Writes a metadata JSON file and a description file beside the media."
                checked={options.writeInfoJson}
                onChange={(checked) => update({ writeInfoJson: checked })}
              />
            </div>

            <div className="space-y-3 rounded-lg border border-border/70 bg-background/40 p-3">
              <div className="flex flex-wrap items-start justify-between gap-3">
                <div className="min-w-0">
                  <p className="mono-label">Download folder</p>
                  <p
                    className="mt-1 break-all font-mono text-[11px] leading-relaxed text-muted-foreground"
                    title={options.outputRoot || settings.downloads.directory}
                  >
                    {options.outputRoot || settings.downloads.directory}
                  </p>
                  <p className="mt-1 text-[11px] leading-relaxed text-muted-foreground">
                    {options.outputRoot
                      ? "This download uses a custom folder. Folder rules still apply inside it unless you turn them off below."
                      : "Using the global download folder from Settings."}
                  </p>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => setFolderPickerOpen(true)}>
                  <FolderOpen /> Change folder
                </Button>
              </div>
              <div className="flex items-start justify-between gap-3 border-t border-border/60 pt-3">
                <div>
                  <Label htmlFor={`${ids}-flat-output`} className="text-[12px]">
                    Skip organization folder rules
                  </Label>
                  <p id={`${ids}-flat-output-desc`} className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                    Write to the destination subfolder without Platform, Channel, Category, Date, or Format folders.
                  </p>
                </div>
                <Switch
                  id={`${ids}-flat-output`}
                  aria-describedby={`${ids}-flat-output-desc`}
                  checked={options.flatOutput}
                  onCheckedChange={(checked) => update({ flatOutput: checked })}
                  className="mt-0.5"
                />
              </div>
            </div>

            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-category`}>Category</Label>
                <Input
                  id={`${ids}-category`}
                  value={options.category}
                  onChange={(event) => update({ category: event.target.value })}
                  placeholder="e.g. Education"
                  maxLength={80}
                />
                <p className="text-[11px] leading-relaxed text-muted-foreground">Used when your folder rules include Category.</p>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-destination`}>Destination subfolder</Label>
                <Input
                  id={`${ids}-destination`}
                  value={options.destination}
                  onChange={(event) => update({ destination: event.target.value })}
                  placeholder="Downloads root"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  A relative subfolder inside the chosen download folder. Leave empty to use the folder root and organization rules.
                </p>
              </div>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-template`}>Filename template</Label>
              <Input
                id={`${ids}-template`}
                value={options.filenameTemplate}
                onChange={(event) => update({ filenameTemplate: event.target.value })}
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
                className="font-mono text-xs"
                placeholder="%(title)s [%(id)s].%(ext)s"
              />
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                Fields such as <code className="font-mono">%(title)s</code>, <code className="font-mono">%(id)s</code>, and{" "}
                <code className="font-mono">%(ext)s</code> are supported. The template must end with{" "}
                <code className="font-mono">.%(ext)s</code>.
              </p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-schedule`}>Start at (optional)</Label>
              <Input
                id={`${ids}-schedule`}
                type="datetime-local"
                value={options.scheduledAt}
                onChange={(event) => update({ scheduledAt: event.target.value })}
              />
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                Leave empty to start as soon as a download slot is free. Scheduled jobs survive closing the app and restarting the daemon.
              </p>
            </div>

            <div className="rounded-md border border-border/70 bg-background/50 p-3">
              <p className="mono-label mb-1.5">Destination preview</p>
              <p className="break-all font-mono text-[11px] leading-relaxed text-muted-foreground" title={filenamePreview}>
                {filenamePreview}
              </p>
              <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
                Mediapump resolves the final name after it reads the real media metadata. If a filename has no ID, Mediapump adds one so two
                videos with the same title don't collide.
              </p>
            </div>
          </TabsContent>
        </Tabs>
      </div>

      <FolderPickerDialog
        open={folderPickerOpen}
        onOpenChange={setFolderPickerOpen}
        value={options.outputRoot}
        onChange={(path) => update({ outputRoot: path ?? "" })}
        defaultRoot={settings.downloads.directory}
      />
      <div className="border-t border-border/70 bg-popover/95 px-5 py-4 sm:px-6">
        {error && (
          <div
            role="alert"
            className="mb-3 rounded-md border border-destructive/25 bg-destructive/[0.06] px-3 py-2 text-xs leading-relaxed text-destructive"
          >
            <p className="font-medium">{error.message}</p>
            {error.recommendation && <p className="mt-0.5 text-muted-foreground">{error.recommendation}</p>}
          </div>
        )}
        {queuedJobId && (
          <div className="mb-3 flex items-start gap-2 rounded-md border border-success/25 bg-success/[0.06] px-3 py-2 text-xs leading-relaxed">
            <Check className="mt-0.5 size-3.5 shrink-0 text-success" />
            <div>
              <p className="font-medium text-foreground">{options.scheduledAt ? "Download scheduled" : "Added to the queue"}</p>
              <p className="mt-0.5 text-muted-foreground">Mediapump will keep working in the daemon even if you close this window.</p>
            </div>
          </div>
        )}
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0">
            <p className="truncate text-sm font-medium">
              {options.audioOnly ? "Audio download" : options.videoOnly ? "Video-only download" : "Video download"} · {profile.name}
            </p>
            <p className="mt-0.5 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
              {formatDuration(info.duration)} · {targetExt.toUpperCase()} ·{" "}
              {estimate.size ? `~${formatBytes(estimate.size)}` : "size unknown"}
            </p>
          </div>
          <Button type="button" size="lg" onClick={() => void submit()} disabled={busy || Boolean(queuedJobId)}>
            {busy ? <Loader2 className="animate-spin" /> : queuedJobId ? <Check /> : <Download />}
            {busy
              ? "Adding to queue…"
              : queuedJobId
                ? "Queued"
                : options.scheduledAt
                  ? "Schedule download"
                  : options.audioOnly
                    ? "Download audio"
                    : "Download video"}
          </Button>
        </div>
      </div>
    </div>
  );
}

function ToggleRow({
  id,
  label,
  description,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  description: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
      <div className="min-w-0">
        <Label htmlFor={id} className="text-[12px] leading-snug">
          {label}
        </Label>
        <p id={`${id}-desc`} className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
          {description}
        </p>
      </div>
      <Switch id={id} aria-describedby={`${id}-desc`} checked={checked} onCheckedChange={onChange} className="mt-0.5" />
    </div>
  );
}
