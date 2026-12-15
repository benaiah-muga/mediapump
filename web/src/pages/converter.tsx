import * as React from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowRightLeft, CheckCircle2, CircleX, Clock3, ExternalLink, FileSearch, Loader2, RotateCcw, Trash2, XCircle } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryThumbnailUrl } from "@/api";
import { PageHeader, SectionHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useConversions, useDebouncedValue, useLibrary, useLibraryItem, useSettings } from "@/hooks/use-api";
import { formatBytes, formatDateTime, formatDuration } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { Conversion, LibraryFile } from "@/types";

const FORMAT_LABELS: Record<string, string> = {
  mp4: "MP4",
  webm: "WebM",
  mkv: "MKV",
  mp3: "MP3",
  m4a: "M4A",
  wav: "WAV",
  flac: "FLAC",
  opus: "Opus",
};
const VIDEO_FORMATS = ["mp4", "webm", "mkv"];
const AUDIO_FORMATS = ["mp3", "m4a", "wav", "flac", "opus"];
const AUDIO_CONTAINERS = new Set(["mp3", "m4a", "opus", "flac", "wav", "ogg", "aac"]);
const MODES = [
  { value: "copy", label: "Remux — no re-encode", detail: "Keep the existing codecs and only change the container." },
  { value: "balanced", label: "Balanced", detail: "H.264/AAC MP4 at a sensible bitrate, or VP9/Opus WebM." },
  { value: "high", label: "High quality", detail: "Larger files with lower CRF values." },
  { value: "small", label: "Small size", detail: "Caps video at 720p and raises the CRF." },
];
const BITRATES = [96, 128, 160, 192, 256, 320];
const HEIGHTS = [2160, 1440, 1080, 720, 480, 360];

function sourceHasVideo(file: LibraryFile): boolean {
  if ((file.width ?? 0) > 0 || (file.height ?? 0) > 0) return true;
  const codec = (file.videoCodec ?? "").toLowerCase();
  if (codec && codec !== "none") return true;
  return !AUDIO_CONTAINERS.has((file.container ?? "").toLowerCase());
}

function conversionTone(status: string): {
  label: string;
  variant: "outline" | "brand" | "success" | "destructive" | "warning";
  icon: React.ComponentType<{ className?: string }>;
} {
  switch (status) {
    case "running":
      return { label: "Converting", variant: "brand", icon: Loader2 };
    case "queued":
      return { label: "Queued", variant: "outline", icon: Clock3 };
    case "completed":
      return { label: "Ready", variant: "success", icon: CheckCircle2 };
    case "failed":
      return { label: "Failed", variant: "destructive", icon: CircleX };
    case "cancelled":
      return { label: "Cancelled", variant: "outline", icon: XCircle };
    default:
      return { label: status, variant: "outline", icon: Clock3 };
  }
}

export default function ConverterPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const ids = React.useId();
  const conversionsQuery = useConversions();
  const settingsQuery = useSettings();
  const settings = settingsQuery.data?.settings;
  const formats = conversionsQuery.data?.formats;
  const linkedFileId = searchParams.get("file");
  const linkedFileQuery = useLibraryItem(linkedFileId ?? undefined);

  const [sourceFile, setSourceFile] = React.useState<LibraryFile | null>(null);
  const [targetFormat, setTargetFormat] = React.useState("mp4");
  const [mode, setMode] = React.useState("balanced");
  const [bitrate, setBitrate] = React.useState("192");
  const [maxHeight, setMaxHeight] = React.useState("0");
  const [outputDirectory, setOutputDirectory] = React.useState("Converted");
  const [busy, setBusy] = React.useState<string | null>(null);
  const [pickerOpen, setPickerOpen] = React.useState(false);
  const [pickerSearch, setPickerSearch] = React.useState("");
  const debouncedPickerSearch = useDebouncedValue(pickerSearch, 250);
  const pickerQuery = useLibrary({ q: debouncedPickerSearch.trim() || undefined, limit: 50, sort: "title", order: "asc" });
  const settingsLoaded = React.useRef(false);
  const targetTouched = React.useRef(false);

  React.useEffect(() => {
    if (linkedFileQuery.data) setSourceFile(linkedFileQuery.data);
  }, [linkedFileQuery.data]);

  React.useEffect(() => {
    if (!settings || settingsLoaded.current) return;
    settingsLoaded.current = true;
    setOutputDirectory(settings.converter.outputDirectory);
    if (!targetTouched.current) setTargetFormat(settings.converter.defaultVideoFormat || "mp4");
  }, [settings]);

  const selectedSpec = formats?.[targetFormat] ?? {
    kind: VIDEO_FORMATS.includes(targetFormat) ? "video" : "audio",
    ext: targetFormat,
    lossless: ["wav", "flac"].includes(targetFormat),
  };
  const targetIsVideo = selectedSpec.kind === "video";
  const hasVideo = sourceFile ? sourceHasVideo(sourceFile) : false;
  const sourceAudioOnly = Boolean(sourceFile) && !hasVideo;

  React.useEffect(() => {
    if (!sourceFile) return;
    if (!sourceHasVideo(sourceFile) && targetIsVideo) {
      const fallback = settings?.converter.defaultAudioFormat || "mp3";
      setTargetFormat(fallback);
      setMode("audio");
      setMaxHeight("0");
      targetTouched.current = true;
    }
  }, [sourceFile, targetIsVideo, settings]);

  const chooseTarget = (format: string) => {
    targetTouched.current = true;
    const spec = formats?.[format] ?? { kind: VIDEO_FORMATS.includes(format) ? "video" : "audio" };
    setTargetFormat(format);
    if (spec.kind === "audio") {
      setMode("audio");
      setMaxHeight("0");
      if (!bitrate) setBitrate("192");
    } else {
      setMode("balanced");
    }
  };

  const chooseSource = (file: LibraryFile) => {
    setSourceFile(file);
    setPickerOpen(false);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set("file", file.id);
        return next;
      },
      { replace: true },
    );
  };

  const convert = async () => {
    if (!sourceFile) {
      toast.error("Choose a library file to convert.");
      return;
    }
    setBusy("convert");
    try {
      const created = await api.conversions.create({
        fileId: sourceFile.id,
        targetFormat,
        mode: targetIsVideo ? mode : "audio",
        bitrateKbps: selectedSpec.lossless ? 0 : Number(bitrate),
        maxHeight: targetIsVideo ? Number(maxHeight) : 0,
        outputDirectory: outputDirectory.trim(),
      });
      toast.success("Conversion queued", { description: `${FORMAT_LABELS[targetFormat] ?? targetFormat} · ${sourceFile.title}` });
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
      if (created.id) {
        // The running row arrives via SSE, with a poll fallback from useConversions.
      }
    } catch (error) {
      toast.error("Couldn't start the conversion", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const act = async (key: string, action: () => Promise<unknown>, success: string) => {
    setBusy(key);
    try {
      await action();
      toast.success(success);
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
    } catch (error) {
      toast.error("Couldn't update that conversion", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const list = conversionsQuery.data?.items ?? [];
  const pickerItems = (pickerQuery.data?.items ?? []).filter((file) => !file.missing);

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Tools"
        title="Converter"
        description="Re-container or re-encode media with FFmpeg. Conversions run in the daemon, survive closing this window, and land back in your library."
      />

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1.25fr)_minmax(0,0.85fr)]">
        <section aria-label="New conversion">
          <SectionHeader label="New conversion" title="Choose a source and target" />
          <div className="mt-3 space-y-5 rounded-lg border border-border/70 bg-card/50 p-4 sm:p-5">
            {sourceFile ? (
              <div className="flex items-start gap-3 rounded-lg border border-border/70 bg-background/40 p-3">
                <div className="w-24 shrink-0 sm:w-28">
                  <Thumbnail src={libraryThumbnailUrl(sourceFile.id, sourceFile.updatedAt)} kind={hasVideo ? "video" : "audio"} alt="" />
                </div>
                <div className="min-w-0 flex-1">
                  <p className="line-clamp-2 text-sm font-medium leading-snug">{sourceFile.title}</p>
                  <p className="mt-1 truncate text-xs text-muted-foreground">{sourceFile.channel || "Unknown creator"}</p>
                  <p className="mt-1 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                    {sourceFile.height ? `${sourceFile.height}p · ` : ""}
                    {formatDuration(sourceFile.duration)} · {formatBytes(sourceFile.size)}
                  </p>
                  <Badge variant="outline" className="mt-2">
                    {sourceAudioOnly ? "Audio only" : "Video"}
                  </Badge>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => setPickerOpen(true)}>
                  Change
                </Button>
              </div>
            ) : (
              <div className="rounded-lg border border-dashed border-border/90 p-6 text-center">
                <span className="mx-auto mb-3 inline-flex size-10 items-center justify-center rounded-md border border-border/80 bg-muted/40 text-muted-foreground">
                  <FileSearch className="size-4" />
                </span>
                <p className="text-sm font-medium">Choose a file from your library</p>
                <p className="mx-auto mt-1 max-w-sm text-xs leading-relaxed text-muted-foreground">
                  Conversions read a file that's already in the library. If the file is gone, render it first or reconcile your folder.
                </p>
                <Button type="button" variant="outline" size="sm" className="mt-4" onClick={() => setPickerOpen(true)}>
                  Browse library
                </Button>
              </div>
            )}
            {linkedFileId && linkedFileQuery.isError && (
              <p className="rounded-md border border-warning/30 bg-warning/[0.06] px-3 py-2 text-xs text-muted-foreground">
                That library file couldn't be loaded. Choose a file from the library instead.
              </p>
            )}

            <fieldset>
              <legend className="text-xs font-medium text-foreground/90">Target format</legend>
              <div className="mt-2 space-y-2.5">
                <p className="mono-label text-[9px]">Video</p>
                <div className="flex flex-wrap gap-1.5">
                  {VIDEO_FORMATS.map((format) => (
                    <button
                      key={format}
                      type="button"
                      aria-pressed={targetFormat === format}
                      disabled={sourceAudioOnly}
                      onClick={() => chooseTarget(format)}
                      className={cn(
                        "rounded-md border px-3 py-1.5 text-xs font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-35",
                        targetFormat === format
                          ? "border-brand bg-brand/15 text-foreground"
                          : "border-border/80 text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {FORMAT_LABELS[format]}
                    </button>
                  ))}
                </div>
                <p className="mono-label text-[9px]">Audio</p>
                <div className="flex flex-wrap gap-1.5">
                  {AUDIO_FORMATS.map((format) => (
                    <button
                      key={format}
                      type="button"
                      aria-pressed={targetFormat === format}
                      onClick={() => chooseTarget(format)}
                      className={cn(
                        "rounded-md border px-3 py-1.5 text-xs font-medium transition-colors",
                        targetFormat === format
                          ? "border-brand bg-brand/15 text-foreground"
                          : "border-border/80 text-muted-foreground hover:text-foreground",
                      )}
                    >
                      {FORMAT_LABELS[format]}
                    </button>
                  ))}
                </div>
              </div>
              <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
                {targetIsVideo
                  ? "Video conversion keeps the source frame rate. Remux mode can't resize or change codecs."
                  : "Audio conversion drops the video track and re-encodes unless the target is lossless."}
              </p>
            </fieldset>

            <div className="grid gap-4 sm:grid-cols-2">
              {targetIsVideo ? (
                <>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-mode`}>Quality mode</Label>
                    <Select
                      value={mode}
                      onValueChange={(value) => {
                        setMode(value);
                        if (value === "copy") setMaxHeight("0");
                      }}
                    >
                      <SelectTrigger id={`${ids}-mode`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {MODES.map((entry) => (
                          <SelectItem key={entry.value} value={entry.value}>
                            {entry.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      {MODES.find((entry) => entry.value === mode)?.detail}
                    </p>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-height`}>Resolution</Label>
                    <Select value={maxHeight} onValueChange={setMaxHeight} disabled={mode === "copy"}>
                      <SelectTrigger id={`${ids}-height`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="0">Source resolution</SelectItem>
                        {HEIGHTS.map((height) => (
                          <SelectItem key={height} value={String(height)}>
                            {height >= 2160 ? "4K" : `${height}p`} and below
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      {mode === "copy" ? "Remux keeps the original resolution." : "Height is capped; aspect ratio is preserved."}
                    </p>
                  </div>
                </>
              ) : (
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-bitrate`}>Audio bitrate</Label>
                  <Select value={bitrate} onValueChange={setBitrate} disabled={selectedSpec.lossless}>
                    <SelectTrigger id={`${ids}-bitrate`}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {BITRATES.map((rate) => (
                        <SelectItem key={rate} value={String(rate)}>
                          {rate} kbps
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    {selectedSpec.lossless
                      ? "WAV and FLAC are lossless; bitrate doesn't apply."
                      : "Used by MP3, AAC/M4A, and Opus encoders."}
                  </p>
                </div>
              )}
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-outdir`}>Output subfolder</Label>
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
                  Relative to your download directory. A number is added if the filename already exists.
                </p>
              </div>
            </div>

            <div className="flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-4">
              <p className="max-w-md text-[11px] leading-relaxed text-muted-foreground">
                The output is added to the Media Library when it's done. The original file is never changed.
              </p>
              <Button
                type="button"
                onClick={() => void convert()}
                disabled={!sourceFile || sourceFile.missing || busy !== null || (targetIsVideo && sourceAudioOnly)}
              >
                {busy === "convert" ? <Loader2 className="animate-spin" /> : <ArrowRightLeft />}
                {busy === "convert" ? "Queueing…" : `Convert to ${FORMAT_LABELS[targetFormat] ?? targetFormat}`}
              </Button>
            </div>
          </div>
        </section>

        <section aria-label="Conversion queue and history">
          <SectionHeader
            label="Converter"
            title="Recent conversions"
            action={
              conversionsQuery.isFetching ? (
                <Loader2 className="size-3.5 animate-spin text-brand" aria-label="Refreshing conversions" />
              ) : undefined
            }
          />
          <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
            {conversionsQuery.isLoading ? (
              <div className="space-y-2 p-4">
                {[0, 1].map((index) => (
                  <div key={index} className="skeleton h-20 rounded-md" />
                ))}
              </div>
            ) : list.length === 0 ? (
              <EmptyState
                compact
                icon={ArrowRightLeft}
                title="No conversions yet"
                description="Queue one from the left. Progress and results will show up here, and finished files appear in your library."
              />
            ) : (
              <ul className="divide-y divide-border/60">
                {list.map((conversion) => (
                  <ConversionRow
                    key={conversion.id}
                    conversion={conversion}
                    busy={busy}
                    onCancel={() =>
                      void act(`cancel-${conversion.id}`, () => api.conversions.cancel(conversion.id), "Conversion cancelled")
                    }
                    onRetry={() =>
                      void act(`retry-${conversion.id}`, () => api.conversions.retry(conversion.id), "Conversion queued again")
                    }
                    onRemove={() =>
                      void act(`remove-${conversion.id}`, () => api.conversions.remove(conversion.id), "Conversion record removed")
                    }
                  />
                ))}
              </ul>
            )}
          </div>
          <div className="mt-3 rounded-lg border border-border/70 bg-background/35 p-3 text-[11px] leading-relaxed text-muted-foreground">
            <p className="font-medium text-foreground/90">Container vs codec</p>
            <p className="mt-1">
              Changing MP4 to MKV with Remux is quick and lossless. Changing WebM to MP4 may need a re-encode because browsers and players
              don't all accept VP9/Opus inside MP4. Use Balanced or High quality when Remux fails.
            </p>
          </div>
        </section>
      </div>

      <Dialog open={pickerOpen} onOpenChange={setPickerOpen}>
        <DialogContent className="max-w-2xl">
          <DialogHeader>
            <DialogTitle>Choose a library file</DialogTitle>
            <DialogDescription>Only files present in your Media Library can be converted. Missing files are hidden.</DialogDescription>
          </DialogHeader>
          <div className="space-y-1.5">
            <Label htmlFor={`${ids}-picker-search`}>Search library</Label>
            <Input
              id={`${ids}-picker-search`}
              value={pickerSearch}
              onChange={(event) => setPickerSearch(event.target.value)}
              placeholder="Search by title, channel, tag…"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
              autoFocus
            />
          </div>
          <div className="max-h-[min(48dvh,420px)] overflow-y-auto rounded-md border border-border/70">
            {pickerQuery.isLoading ? (
              <div className="space-y-2 p-3">
                {[0, 1, 2].map((index) => (
                  <div key={index} className="skeleton h-14 rounded-md" />
                ))}
              </div>
            ) : pickerItems.length === 0 ? (
              <p className="px-4 py-8 text-center text-sm text-muted-foreground">No library files match that search.</p>
            ) : (
              <ul className="divide-y divide-border/60">
                {pickerItems.map((file) => (
                  <li key={file.id}>
                    <button
                      type="button"
                      onClick={() => chooseSource(file)}
                      className="flex w-full items-center gap-3 px-3 py-2.5 text-left transition-colors hover:bg-accent/50"
                    >
                      <div className="w-16 shrink-0">
                        <Thumbnail
                          src={libraryThumbnailUrl(file.id, file.updatedAt)}
                          kind={sourceHasVideo(file) ? "video" : "audio"}
                          alt=""
                        />
                      </div>
                      <div className="min-w-0 flex-1">
                        <p className="line-clamp-1 text-[13px] font-medium">{file.title}</p>
                        <p className="mt-0.5 truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                          {file.channel || "Unknown creator"} · {formatDuration(file.duration)} · {formatBytes(file.size)}
                        </p>
                      </div>
                      {sourceFile?.id === file.id && (
                        <CheckCircle2 className="size-4 shrink-0 text-brand" aria-label="Currently selected" />
                      )}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function ConversionRow({
  conversion,
  busy,
  onCancel,
  onRetry,
  onRemove,
}: {
  conversion: Conversion;
  busy: string | null;
  onCancel: () => void;
  onRetry: () => void;
  onRemove: () => void;
}) {
  const meta = conversionTone(conversion.status);
  const Icon = meta.icon;
  const active = conversion.status === "queued" || conversion.status === "running";
  const terminal = conversion.status === "completed" || conversion.status === "failed" || conversion.status === "cancelled";
  return (
    <li className="p-4">
      <div className="flex items-start justify-between gap-3">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-1.5">
            <Badge variant={meta.variant}>
              <Icon className={cn("size-3", conversion.status === "running" && "animate-spin")} />
              {meta.label}
            </Badge>
            <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
              {FORMAT_LABELS[conversion.targetFormat] ?? conversion.targetFormat}
            </span>
            {conversion.status === "completed" && conversion.targetKind === "video" && (
              <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                {conversion.maxHeight ? `≤${conversion.maxHeight}p` : "source res"}
              </span>
            )}
          </div>
          <p className="mt-1.5 line-clamp-2 text-[13px] font-medium leading-snug text-foreground">
            {conversion.sourceTitle || "Untitled source"}
          </p>
          <p className="mt-1 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
            Started {formatDateTime(conversion.createdAt)}
            {conversion.startedAt ? ` · began ${formatDateTime(conversion.startedAt)}` : ""}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-0.5">
          {active && (
            <Button type="button" variant="ghost" size="iconSm" aria-label="Cancel conversion" onClick={onCancel} disabled={busy !== null}>
              <XCircle />
            </Button>
          )}
          {(conversion.status === "failed" || conversion.status === "cancelled") && (
            <Button type="button" variant="ghost" size="iconSm" aria-label="Retry conversion" onClick={onRetry} disabled={busy !== null}>
              <RotateCcw />
            </Button>
          )}
          {terminal && (
            <Button
              type="button"
              variant="ghost"
              size="iconSm"
              aria-label="Remove conversion record"
              onClick={onRemove}
              disabled={busy !== null}
            >
              <Trash2 />
            </Button>
          )}
        </div>
      </div>
      {active && (
        <div className="mt-3 space-y-1.5">
          <Progress value={conversion.progress} aria-label="Conversion progress" />
          <div className="flex items-center justify-between font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
            <span>
              {Math.round(conversion.progress)}%{" "}
              {conversion.status === "queued" ? "· waiting for the converter" : conversion.speed ? `· ${conversion.speed}` : ""}
            </span>
            <span>FFmpeg</span>
          </div>
        </div>
      )}
      {conversion.status === "failed" && conversion.error && (
        <p className="mt-2.5 rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground">
          {conversion.error}
        </p>
      )}
      {conversion.status === "completed" && conversion.outputFileId && (
        <Link
          to={`/library?file=${conversion.outputFileId}`}
          className="mt-2.5 inline-flex items-center gap-1.5 text-xs text-brand hover:text-foreground"
        >
          <ExternalLink className="size-3.5" /> Open in library
        </Link>
      )}
    </li>
  );
}
