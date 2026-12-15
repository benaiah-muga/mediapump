import * as React from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Copy, Loader2, Pencil, Plus, Trash2, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { useProfiles } from "@/hooks/use-api";
import type { DownloadProfile, ProfileConfig, SmartRule } from "@/types";

const QUALITY_PRESETS = ["best", "smart", "4320", "2160", "1440", "1080", "720", "480", "360", "240"];
const BITRATES = [64, 96, 128, 160, 192, 256, 320];
const CONTAINERS = [
  { value: "mkv", label: "MKV: flexible container" },
  { value: "mp4", label: "MP4: plays almost anywhere" },
  { value: "webm", label: "WebM: open web formats" },
  { value: "original", label: "Original: keep the source container" },
];
const VIDEO_CODECS = [
  { value: "any", label: "Any available codec" },
  { value: "h264", label: "H.264 / AVC: widest playback support" },
  { value: "vp9", label: "VP9: efficient open codec" },
  { value: "av1", label: "AV1: smallest modern files, slower to decode" },
];
const AUDIO_FORMATS = [
  { value: "m4a", label: "M4A / AAC" },
  { value: "mp3", label: "MP3" },
  { value: "opus", label: "Opus" },
  { value: "wav", label: "WAV: lossless" },
  { value: "flac", label: "FLAC: lossless compressed" },
  { value: "original", label: "Keep the source audio" },
];
const AUDIO_CODECS = ["any", "m4a", "opus"];
const SMART_HEIGHTS = [0, 2160, 1440, 1080, 720, 480, 360, 240];

function blankConfig(): ProfileConfig {
  return {
    audioOnly: false,
    videoOnly: false,
    quality: "best",
    container: "mkv",
    videoCodec: "any",
    audioFormat: "m4a",
    audioBitrate: 192,
    audioCodec: "any",
    subtitles: ["en"],
    autoSubtitles: false,
    embedSubtitles: false,
    writeSubtitles: false,
    embedThumbnail: false,
    embedMetadata: true,
    writeThumbnail: true,
    writeInfoJson: false,
    filenameTemplate: "",
    destination: "",
    category: "",
    organization: null,
    smart: null,
  };
}

function defaultSmart(config: ProfileConfig): SmartRule {
  return (
    config.smart ?? {
      enabled: config.quality === "smart",
      maxFilesizeMB: 0,
      maxHeight: 1080,
      preferredCodec: "any",
      preferredContainer: config.container === "original" ? "mkv" : config.container,
    }
  );
}

function cloneConfig(config: ProfileConfig): ProfileConfig {
  return {
    ...config,
    subtitles: [...(config.subtitles ?? [])],
    organization: config.organization ? [...config.organization] : null,
    smart: config.smart ? { ...config.smart } : null,
  };
}

function splitLanguages(value: string): string[] {
  return [
    ...new Set(
      value
        .split(/[, ]+/)
        .map((part) => part.trim().toLowerCase())
        .filter(Boolean),
    ),
  ];
}

function qualityLabel(quality: string): string {
  if (quality === "best") return "Best available";
  if (quality === "smart") return "Smart rule";
  return `${quality}p max`;
}

function profileSummary(config: ProfileConfig): string {
  if (config.audioOnly) return `Audio only · ${(config.audioFormat || "audio").toUpperCase()} · ${config.audioBitrate} kbps`;
  return `${qualityLabel(config.quality)} · ${(config.container || "mkv").toUpperCase()} · ${config.videoCodec === "any" ? "any video codec" : config.videoCodec}`;
}

export function ProfileManager() {
  const queryClient = useQueryClient();
  const { data, isLoading, isError, refetch } = useProfiles();
  const profiles = data?.items ?? [];
  const [editorOpen, setEditorOpen] = React.useState(false);
  const [editing, setEditing] = React.useState<DownloadProfile | null>(null);
  const [deleteTarget, setDeleteTarget] = React.useState<DownloadProfile | null>(null);
  const [busy, setBusy] = React.useState<string | null>(null);

  const [name, setName] = React.useState("");
  const [description, setDescription] = React.useState("");
  const [config, setConfig] = React.useState<ProfileConfig>(blankConfig);
  const [qualityChoice, setQualityChoice] = React.useState("best");
  const [customQuality, setCustomQuality] = React.useState("");
  const [languages, setLanguages] = React.useState("en");
  const [formError, setFormError] = React.useState<string | null>(null);
  const ids = React.useId();

  const openCreate = () => {
    setEditing(null);
    setName("");
    setDescription("");
    setConfig(blankConfig());
    setQualityChoice("best");
    setCustomQuality("");
    setLanguages("en");
    setFormError(null);
    setEditorOpen(true);
  };

  const openEdit = (profile: DownloadProfile) => {
    const next = cloneConfig(profile.config);
    setEditing(profile);
    setName(profile.name);
    setDescription(profile.description);
    setConfig(next);
    setQualityChoice(QUALITY_PRESETS.includes(next.quality) ? next.quality : "custom");
    setCustomQuality(QUALITY_PRESETS.includes(next.quality) ? "" : next.quality);
    setLanguages((next.subtitles ?? []).join(", "));
    setFormError(null);
    setEditorOpen(true);
  };

  const patchConfig = (patch: Partial<ProfileConfig>) => setConfig((previous) => ({ ...previous, ...patch }));
  const patchSmart = (patch: Partial<SmartRule>) =>
    setConfig((previous) => ({ ...previous, smart: { ...defaultSmart(previous), ...patch } }));
  const smart = defaultSmart(config);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!name.trim()) {
      setFormError("Give this profile a name.");
      return;
    }
    if (qualityChoice === "custom") {
      const height = Number(customQuality);
      if (!Number.isInteger(height) || height < 144 || height > 8640) {
        setFormError("Enter a height between 144 and 8640, or choose a preset.");
        return;
      }
    }
    if (config.audioOnly && config.audioFormat === "original" && config.audioBitrate < 32) {
      setFormError("Choose a supported audio format.");
      return;
    }
    if (!config.audioOnly && qualityChoice === "smart" && smart.maxFilesizeMB === 0 && smart.maxHeight === 0) {
      setFormError("Smart selection needs at least one limit: a maximum file size or a maximum height.");
      return;
    }
    const quality = config.audioOnly ? "best" : qualityChoice === "custom" ? String(Number(customQuality)) : qualityChoice;
    const finalConfig: ProfileConfig = {
      ...config,
      quality,
      videoOnly: false,
      subtitles: splitLanguages(languages),
      organization: config.organization && config.organization.length > 0 ? [...config.organization] : null,
      smart: {
        ...smart,
        enabled: !config.audioOnly && quality === "smart",
        preferredContainer: smart.preferredContainer === "original" ? "mkv" : smart.preferredContainer,
      },
      filenameTemplate: config.filenameTemplate.trim(),
      destination: config.destination.trim(),
      category: config.category.trim(),
    };
    setBusy("save");
    setFormError(null);
    try {
      if (editing) await api.profiles.update(editing.id, { name: name.trim(), description: description.trim(), config: finalConfig });
      else await api.profiles.create({ name: name.trim(), description: description.trim(), config: finalConfig });
      toast.success(editing ? "Profile saved" : "Profile created", { description: "New downloads use the updated settings." });
      await queryClient.invalidateQueries({ queryKey: ["profiles"] });
      setEditorOpen(false);
    } catch (error) {
      const message =
        error instanceof ApiError
          ? `${error.message}${error.recommendation ? ` ${error.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setFormError(message);
      toast.error("Couldn't save the profile", { description: message });
    } finally {
      setBusy(null);
    }
  };

  const duplicate = async (profile: DownloadProfile) => {
    setBusy(`duplicate-${profile.id}`);
    try {
      const created = await api.profiles.duplicate(profile.id);
      toast.success("Profile duplicated", { description: created.name });
      await queryClient.invalidateQueries({ queryKey: ["profiles"] });
    } catch (error) {
      toast.error("Couldn't duplicate the profile", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const remove = async () => {
    if (!deleteTarget) return;
    setBusy("delete");
    try {
      await api.profiles.remove(deleteTarget.id);
      toast.success("Profile deleted", { description: deleteTarget.name });
      await queryClient.invalidateQueries({ queryKey: ["profiles"] });
      setDeleteTarget(null);
    } catch (error) {
      toast.error("Couldn't delete the profile", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <p className="mono-label mb-1">Download profiles</p>
          <h2 className="font-display text-xl font-semibold tracking-[-0.025em]">Quality, format, and naming presets</h2>
          <p className="mt-1 max-w-2xl text-xs leading-relaxed text-muted-foreground">
            Profiles drive the choices you see while reviewing a link and the defaults used by playlists and channels. Built-in profiles can
            be edited but not deleted.
          </p>
        </div>
        <Button type="button" onClick={openCreate}>
          <Plus /> New profile
        </Button>
      </div>

      {isLoading ? (
        <div className="grid gap-3 lg:grid-cols-2">
          {[0, 1, 2, 3].map((index) => (
            <div key={index} className="skeleton h-32 rounded-lg" />
          ))}
        </div>
      ) : isError ? (
        <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> Profiles couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : (
        <div className="grid gap-3 lg:grid-cols-2">
          {profiles.map((profile) => (
            <article key={profile.id} className="flex flex-col rounded-lg border border-border/70 bg-card/50 p-4">
              <div className="flex items-start justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <h3 className="font-display text-base font-semibold tracking-[-0.015em]">{profile.name}</h3>
                    <Badge variant={profile.builtin ? "outline" : "brand"}>{profile.builtin ? "Built-in" : "Custom"}</Badge>
                    {profile.config.audioOnly && <Badge variant="secondary">Audio</Badge>}
                  </div>
                  <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{profile.description || "No description."}</p>
                </div>
                <div className="flex shrink-0 items-center gap-0.5">
                  <Button type="button" variant="ghost" size="iconSm" aria-label={`Edit ${profile.name}`} onClick={() => openEdit(profile)}>
                    <Pencil />
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="iconSm"
                    aria-label={`Duplicate ${profile.name}`}
                    onClick={() => void duplicate(profile)}
                    disabled={busy !== null}
                  >
                    {busy === `duplicate-${profile.id}` ? <Loader2 className="animate-spin" /> : <Copy />}
                  </Button>
                  {!profile.builtin && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="iconSm"
                      aria-label={`Delete ${profile.name}`}
                      className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                      onClick={() => setDeleteTarget(profile)}
                    >
                      <Trash2 />
                    </Button>
                  )}
                </div>
              </div>
              <dl className="mt-3 grid grid-cols-1 gap-x-3 gap-y-1.5 border-t border-border/60 pt-3 text-[11px] sm:grid-cols-2">
                <SummaryLine label="Format" value={profileSummary(profile.config)} />
                <SummaryLine label="Naming" value={profile.config.filenameTemplate || "Global template"} />
                <SummaryLine label="Destination" value={profile.config.destination || "Default root"} />
                <SummaryLine
                  label="Subtitles"
                  value={
                    profile.config.embedSubtitles || profile.config.writeSubtitles
                      ? profile.config.subtitles?.length
                        ? profile.config.subtitles.join(", ")
                        : "Automatic"
                      : "Off"
                  }
                />
              </dl>
            </article>
          ))}
        </div>
      )}

      <Dialog
        open={editorOpen}
        onOpenChange={(open) => {
          if (!open) setEditorOpen(false);
        }}
      >
        <DialogContent className="max-w-2xl">
          <DialogHeader className="pr-8">
            <DialogTitle>{editing ? `Edit ${editing.name}` : "New download profile"}</DialogTitle>
            <DialogDescription>
              These values are merged into new download requests that use this profile. You can still override them in the review dialog.
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={submit} className="space-y-5">
            <div className="grid gap-4 sm:grid-cols-2">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-name`}>Name</Label>
                <Input
                  id={`${ids}-name`}
                  value={name}
                  onChange={(event) => setName(event.target.value)}
                  maxLength={64}
                  placeholder="e.g. Lecture archive"
                  autoFocus
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-languages`}>Subtitle languages</Label>
                <Input
                  id={`${ids}-languages`}
                  value={languages}
                  onChange={(event) => setLanguages(event.target.value)}
                  placeholder="en, de"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
                <p className="text-[11px] text-muted-foreground">Comma-separated language codes. Ignored when subtitles are off.</p>
              </div>
              <div className="space-y-1.5 sm:col-span-2">
                <Label htmlFor={`${ids}-description`}>Description</Label>
                <Textarea
                  id={`${ids}-description`}
                  value={description}
                  onChange={(event) => setDescription(event.target.value)}
                  rows={2}
                  maxLength={600}
                  className="min-h-[62px] text-xs"
                  placeholder="What is this profile for?"
                />
              </div>
            </div>

            <fieldset className="rounded-lg border border-border/70 bg-muted/15 p-3.5">
              <legend className="px-1 text-xs font-medium">Media</legend>
              <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/40 px-3 py-2.5">
                <div>
                  <Label htmlFor={`${ids}-audio-only`} className="text-[13px]">
                    Audio only
                  </Label>
                  <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                    Download the audio track as MP3, M4A, Opus, WAV, or FLAC. Video settings are hidden.
                  </p>
                </div>
                <Switch
                  id={`${ids}-audio-only`}
                  checked={config.audioOnly}
                  onCheckedChange={(checked) => {
                    patchConfig({
                      audioOnly: checked,
                      videoOnly: false,
                      quality: checked ? "best" : config.quality,
                      container: checked ? "mp4" : config.container,
                    });
                    if (checked) setQualityChoice("best");
                  }}
                />
              </div>
              {!config.audioOnly && (
                <div className="mt-3 grid gap-4 sm:grid-cols-2">
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-quality`}>Maximum quality</Label>
                    <Select
                      value={qualityChoice}
                      onValueChange={(value) => {
                        setQualityChoice(value);
                        if (value !== "custom" && value !== "smart") setConfig((previous) => ({ ...previous, quality: value }));
                      }}
                    >
                      <SelectTrigger id={`${ids}-quality`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectItem value="best">Best available</SelectItem>
                        <SelectItem value="smart">Smart: pick with a rule</SelectItem>
                        {QUALITY_PRESETS.filter((value) => value !== "best" && value !== "smart").map((value) => (
                          <SelectItem key={value} value={value}>
                            {value === "4320" ? "8K" : value === "2160" ? "4K" : `${value}p`} and below
                          </SelectItem>
                        ))}
                        <SelectItem value="custom">Custom height…</SelectItem>
                      </SelectContent>
                    </Select>
                    {qualityChoice === "custom" && (
                      <Input
                        aria-label="Custom maximum height in pixels"
                        type="number"
                        min={144}
                        max={8640}
                        value={customQuality}
                        onChange={(event) => setCustomQuality(event.target.value)}
                        placeholder="Height in pixels"
                        autoFocus
                      />
                    )}
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Heights are caps, not force-fit guarantees. ffmpeg merges the best available video and audio.
                    </p>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-container`}>Container</Label>
                    <Select
                      value={config.container}
                      onValueChange={(value) =>
                        patchConfig({
                          container: value,
                          ...(config.smart
                            ? {
                                smart: {
                                  ...config.smart,
                                  preferredContainer:
                                    config.smart.preferredContainer === "original" ? value : config.smart.preferredContainer,
                                },
                              }
                            : {}),
                        })
                      }
                    >
                      <SelectTrigger id={`${ids}-container`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {CONTAINERS.map((item) => (
                          <SelectItem key={item.value} value={item.value}>
                            {item.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-video-codec`}>Video codec</Label>
                    <Select value={config.videoCodec || "any"} onValueChange={(value) => patchConfig({ videoCodec: value })}>
                      <SelectTrigger id={`${ids}-video-codec`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {VIDEO_CODECS.map((item) => (
                          <SelectItem key={item.value} value={item.value}>
                            {item.label}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor={`${ids}-audio-codec`}>Audio codec</Label>
                    <Select value={config.audioCodec || "any"} onValueChange={(value) => patchConfig({ audioCodec: value })}>
                      <SelectTrigger id={`${ids}-audio-codec`}>
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {AUDIO_CODECS.map((value) => (
                          <SelectItem key={value} value={value}>
                            {value === "any" ? "Any available" : value === "m4a" ? "AAC / M4A" : "Opus"}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                </div>
              )}
              <div className="mt-3 grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-audio-format`}>Audio format</Label>
                  <Select value={config.audioFormat || "m4a"} onValueChange={(value) => patchConfig({ audioFormat: value })}>
                    <SelectTrigger id={`${ids}-audio-format`}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {AUDIO_FORMATS.map((item) => (
                        <SelectItem key={item.value} value={item.value}>
                          {item.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-audio-bitrate`}>Audio bitrate</Label>
                  <Select
                    value={String(config.audioBitrate || 192)}
                    onValueChange={(value) => patchConfig({ audioBitrate: Number(value) })}
                  >
                    <SelectTrigger id={`${ids}-audio-bitrate`}>
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {[...new Set([...BITRATES, config.audioBitrate || 192])]
                        .sort((a, b) => a - b)
                        .map((rate) => (
                          <SelectItem key={rate} value={String(rate)}>
                            {rate} kbps
                          </SelectItem>
                        ))}
                    </SelectContent>
                  </Select>
                </div>
              </div>
              {!config.audioOnly && qualityChoice === "smart" && (
                <div className="mt-3 rounded-md border border-brand/25 bg-brand/[0.045] p-3">
                  <p className="text-xs font-medium">Smart selection rule</p>
                  <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                    When no single format satisfies the limits, Mediapump picks the highest quality below them, or the smallest acceptable
                    option.
                  </p>
                  <div className="mt-3 grid gap-3 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-max-size`}>Maximum file size (MB)</Label>
                      <Input
                        id={`${ids}-max-size`}
                        type="number"
                        min={0}
                        max={1000000}
                        value={smart.maxFilesizeMB || ""}
                        onChange={(event) => patchSmart({ maxFilesizeMB: Number(event.target.value) || 0 })}
                        placeholder="0 = no limit"
                      />
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-max-height`}>Maximum height</Label>
                      <Select value={String(smart.maxHeight)} onValueChange={(value) => patchSmart({ maxHeight: Number(value) })}>
                        <SelectTrigger id={`${ids}-max-height`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {SMART_HEIGHTS.map((height) => (
                            <SelectItem key={height} value={String(height)}>
                              {height === 0 ? "No height limit" : `${height}p and below`}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-smart-codec`}>Prefer codec</Label>
                      <Select value={smart.preferredCodec} onValueChange={(value) => patchSmart({ preferredCodec: value })}>
                        <SelectTrigger id={`${ids}-smart-codec`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {VIDEO_CODECS.map((item) => (
                            <SelectItem key={item.value} value={item.value}>
                              {item.value === "any" ? "Any codec" : item.value.toUpperCase()}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor={`${ids}-smart-container`}>Prefer container</Label>
                      <Select value={smart.preferredContainer} onValueChange={(value) => patchSmart({ preferredContainer: value })}>
                        <SelectTrigger id={`${ids}-smart-container`}>
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {CONTAINERS.map((item) => (
                            <SelectItem key={item.value} value={item.value === "original" ? "mkv" : item.value}>
                              {item.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                  </div>
                </div>
              )}
            </fieldset>

            <fieldset className="rounded-lg border border-border/70 bg-muted/15 p-3.5">
              <legend className="px-1 text-xs font-medium">Post-processing</legend>
              <div className="grid gap-2.5 sm:grid-cols-2">
                <ToggleRow
                  id={`${ids}-embed-subs`}
                  label="Embed subtitles"
                  hint="Mux available subtitle tracks into supported containers."
                  checked={config.embedSubtitles}
                  onChange={(checked) => patchConfig({ embedSubtitles: checked })}
                />
                <ToggleRow
                  id={`${ids}-write-subs`}
                  label="Write subtitle files"
                  hint="Save .vtt/.srt sidecars next to the media."
                  checked={config.writeSubtitles}
                  onChange={(checked) => patchConfig({ writeSubtitles: checked })}
                />
                <ToggleRow
                  id={`${ids}-auto-subs`}
                  label="Auto-generated subtitles"
                  hint="Allow automatically generated captions when no manual track exists."
                  checked={config.autoSubtitles}
                  onChange={(checked) => patchConfig({ autoSubtitles: checked })}
                />
                <ToggleRow
                  id={`${ids}-embed-thumb`}
                  label="Embed thumbnail"
                  hint="Add cover art to audio files and some video containers when the source provides an image."
                  checked={config.embedThumbnail}
                  onChange={(checked) => patchConfig({ embedThumbnail: checked })}
                />
                <ToggleRow
                  id={`${ids}-write-thumb`}
                  label="Write thumbnail"
                  hint="Save the platform poster image beside the media when available."
                  checked={config.writeThumbnail}
                  onChange={(checked) => patchConfig({ writeThumbnail: checked })}
                />
                <ToggleRow
                  id={`${ids}-embed-meta`}
                  label="Embed metadata"
                  hint="Write title, artist, and description into the file."
                  checked={config.embedMetadata}
                  onChange={(checked) => patchConfig({ embedMetadata: checked })}
                />
                <ToggleRow
                  id={`${ids}-write-info`}
                  label="Write info JSON"
                  hint="Save a metadata JSON file beside the media."
                  checked={config.writeInfoJson}
                  onChange={(checked) => patchConfig({ writeInfoJson: checked })}
                />
              </div>
            </fieldset>

            <fieldset className="rounded-lg border border-border/70 bg-muted/15 p-3.5">
              <legend className="px-1 text-xs font-medium">Naming &amp; destination</legend>
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="space-y-1.5 sm:col-span-2">
                  <Label htmlFor={`${ids}-template`}>Filename template</Label>
                  <Input
                    id={`${ids}-template`}
                    value={config.filenameTemplate}
                    onChange={(event) => patchConfig({ filenameTemplate: event.target.value })}
                    placeholder="Leave empty to use the global template"
                    className="font-mono text-xs"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Output template. Must end in <code className="font-mono">.%(ext)s</code>; path separators are not allowed.
                  </p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-destination`}>Destination subfolder</Label>
                  <Input
                    id={`${ids}-destination`}
                    value={config.destination}
                    onChange={(event) => patchConfig({ destination: event.target.value })}
                    placeholder="Download root"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor={`${ids}-category`}>Default category</Label>
                  <Input
                    id={`${ids}-category`}
                    value={config.category}
                    onChange={(event) => patchConfig({ category: event.target.value })}
                    placeholder="e.g. Lectures"
                    maxLength={80}
                  />
                </div>
              </div>
            </fieldset>

            {formError && (
              <p
                role="alert"
                className="rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground"
              >
                {formError}
              </p>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setEditorOpen(false)} disabled={busy !== null}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy !== null}>
                {busy === "save" ? <Loader2 className="animate-spin" /> : null}
                {editing ? "Save profile" : "Create profile"}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog
        open={deleteTarget !== null}
        onOpenChange={(open) => {
          if (!open) setDeleteTarget(null);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Delete “{deleteTarget?.name}”?</DialogTitle>
            <DialogDescription>
              New downloads can no longer use this profile. Jobs that already queued with it keep their saved format choices. This can't be
              undone.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setDeleteTarget(null)} disabled={busy !== null}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" onClick={() => void remove()} disabled={busy !== null}>
              {busy === "delete" ? <Loader2 className="animate-spin" /> : <Trash2 />} Delete profile
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function ToggleRow({
  id,
  label,
  hint,
  checked,
  onChange,
}: {
  id: string;
  label: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/40 px-3 py-2.5">
      <div>
        <Label htmlFor={id} className="text-[12.5px]">
          {label}
        </Label>
        <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{hint}</p>
      </div>
      <Switch id={id} checked={checked} onCheckedChange={onChange} />
    </div>
  );
}

function SummaryLine({ label, value }: { label: string; value: string }) {
  return (
    <div className="flex items-start gap-2">
      <dt className="w-20 shrink-0 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="min-w-0 truncate text-foreground/80">{value}</dd>
    </div>
  );
}
