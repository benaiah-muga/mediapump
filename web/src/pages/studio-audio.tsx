import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { AudioLines, FolderOpen, Loader2, Music2, Pause, Play, Plus, Scissors, Search, Trash2, Volume2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryStreamUrl, libraryThumbnailUrl } from "@/api";
import { PageHeader } from "@/components/page-header";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { FolderPickerDialog } from "@/components/studio/folder-picker-dialog";
import { MediaUpload } from "@/components/studio/media-upload";
import { ProjectBar } from "@/components/studio/project-bar";
import { StudioQueue } from "@/components/studio/studio-queue";
import { WaveformCanvas } from "@/components/studio/waveform-canvas";
import { useDebouncedValue, useLibrary, useLibraryItem, useSettings, useWaveform } from "@/hooks/use-api";
import {
  clamp,
  defaultAudioClip,
  defaultAudioProject,
  defaultAudioTrack,
  fileKind,
  newStudioId,
  timecode,
  type AudioClip,
  type AudioProjectDocument,
  type AudioTrack,
} from "@/lib/studio";
import { formatDuration } from "@/lib/format";
import type { LibraryFile, StudioProject } from "@/types";

interface Selection {
  trackId: string;
  clipId: string;
}

function totalDuration(project: AudioProjectDocument): number {
  return project.audioTracks.reduce((total, track) => {
    const clipEnd = track.clips.reduce((max, clip) => Math.max(max, clip.timelineStart + clip.duration), 0);
    return Math.max(total, clipEnd);
  }, 0);
}

export default function AudioEditorPage() {
  const queryClient = useQueryClient();
  const settings = useSettings().data?.settings;
  const [project, setProject] = React.useState<AudioProjectDocument>(() => defaultAudioProject("Untitled audio project"));
  const [projectName, setProjectName] = React.useState("Untitled audio project");
  const [projectId, setProjectId] = React.useState<string | null>(null);
  const [selection, setSelection] = React.useState<Selection | null>(null);
  const [activeTrackId, setActiveTrackId] = React.useState(project.audioTracks[0]?.id ?? "");
  const [time, setTime] = React.useState(0);
  const [playing, setPlaying] = React.useState(false);
  const [zoom, setZoom] = React.useState(80);
  const [search, setSearch] = React.useState("");
  const [outputRoot, setOutputRoot] = React.useState("");
  const [outputDirectory, setOutputDirectory] = React.useState("Studio/Projects");
  const [targetFormat, setTargetFormat] = React.useState("mp3");
  const [bitrate, setBitrate] = React.useState("192");
  const [sampleRate, setSampleRate] = React.useState("48000");
  const [channels, setChannels] = React.useState("2");
  const [normalize, setNormalize] = React.useState(true);
  const [folderPickerOpen, setFolderPickerOpen] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const debouncedSearch = useDebouncedValue(search, 250);
  const ids = React.useId();

  const sourcesQuery = useLibrary({
    q: debouncedSearch.trim() || undefined,
    limit: 120,
    sort: "title",
    order: "asc",
  });
  const sources = (sourcesQuery.data?.items ?? []).filter((file) => {
    if (file.missing) return false;
    const kind = fileKind(file);
    return kind === "audio" || kind === "video";
  });

  const selectedTrack = selection ? project.audioTracks.find((track) => track.id === selection.trackId) : undefined;
  const selectedClip = selectedTrack?.clips.find((clip) => clip.id === selection?.clipId);
  const selectedFileQuery = useLibraryItem(selectedClip?.fileId);
  const selectedFile = selectedFileQuery.data;
  const waveformQuery = useWaveform(selectedClip?.fileId, 1200);
  const activeTrack = project.audioTracks.find((track) => track.id === activeTrackId) ?? project.audioTracks[0];
  const total = totalDuration(project);
  const timelineDuration = Math.max(10, total + 4);
  const timelineWidth = timelineDuration * zoom;

  const someSolo = project.audioTracks.some((track) => track.solo);
  const audible = React.useMemo(
    () =>
      project.audioTracks.flatMap((track) => {
        if (track.muted || track.volume <= 0 || (someSolo && !track.solo)) return [];
        return track.clips.filter((clip) => !clip.muted && clip.volume > 0).map((clip) => ({ clip, volume: track.volume * clip.volume }));
      }),
    [project.audioTracks, someSolo],
  );
  const audioElements = React.useRef(new Map<string, HTMLAudioElement>());
  const rafRef = React.useRef<number | null>(null);
  const playingRef = React.useRef(false);
  const playOriginRef = React.useRef({ wall: 0, timeline: 0 });

  const stopAllAudio = React.useCallback(() => {
    for (const audio of audioElements.current.values()) {
      audio.pause();
      audio.removeAttribute("src");
      audio.load();
    }
    audioElements.current.clear();
  }, []);

  const syncAudio = React.useCallback(
    (at: number) => {
      const active = new Set<string>();
      for (const { clip, volume } of audible) {
        if (at < clip.timelineStart || at >= clip.timelineStart + clip.duration) continue;
        active.add(clip.id);
        let audio = audioElements.current.get(clip.id);
        if (!audio) {
          audio = new Audio(libraryStreamUrl(clip.fileId));
          audio.preload = "auto";
          audio.volume = clamp(volume, 0, 1);
          audio.playbackRate = Math.max(0.25, Math.min(4, clip.speed));
          audio.currentTime = Math.max(0, clip.sourceStart + (at - clip.timelineStart) * clip.speed);
          audioElements.current.set(clip.id, audio);
          void audio.play().catch(() => {
            // Autoplay can be refused before a user gesture; the play button is the gesture.
          });
        }
      }
      for (const [id, audio] of audioElements.current) {
        if (!active.has(id)) {
          audio.pause();
          audio.removeAttribute("src");
          audio.load();
          audioElements.current.delete(id);
        }
      }
    },
    [audible],
  );

  const stopPlayback = React.useCallback(() => {
    playingRef.current = false;
    setPlaying(false);
    if (rafRef.current !== null) {
      cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
    }
    stopAllAudio();
  }, [stopAllAudio]);

  const startPlayback = React.useCallback(
    (at: number) => {
      if (total <= 0) {
        toast.error("Add an audio clip before playing the timeline.");
        return;
      }
      const start = at >= total ? 0 : Math.max(0, at);
      stopAllAudio();
      playingRef.current = true;
      setPlaying(true);
      playOriginRef.current = { wall: performance.now(), timeline: start };
      setTime(start);
      syncAudio(start);
      const tick = () => {
        if (!playingRef.current) return;
        const next = playOriginRef.current.timeline + (performance.now() - playOriginRef.current.wall) / 1000;
        if (next >= total) {
          setTime(total);
          stopPlayback();
          return;
        }
        setTime(next);
        syncAudio(next);
        rafRef.current = requestAnimationFrame(tick);
      };
      rafRef.current = requestAnimationFrame(tick);
    },
    [stopAllAudio, stopPlayback, syncAudio, total],
  );

  const seek = React.useCallback(
    (next: number) => {
      const at = clamp(next, 0, Math.max(total, 0));
      if (playingRef.current) {
        stopAllAudio();
        playOriginRef.current = { wall: performance.now(), timeline: at };
        setTime(at);
        syncAudio(at);
      } else {
        setTime(at);
      }
    },
    [stopAllAudio, syncAudio, total],
  );

  const togglePlayback = () => {
    if (playing) {
      stopPlayback();
    } else {
      startPlayback(time);
    }
  };

  React.useEffect(() => {
    return () => {
      playingRef.current = false;
      if (rafRef.current !== null) cancelAnimationFrame(rafRef.current);
      stopAllAudio();
    };
  }, [stopAllAudio]);

  const projectSignature = React.useMemo(() => JSON.stringify(project.audioTracks), [project.audioTracks]);
  React.useEffect(() => {
    if (playingRef.current) stopPlayback();
  }, [projectSignature, stopPlayback]);

  const updateTrack = (trackId: string, patch: Partial<AudioTrack>) => {
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) => (track.id === trackId ? { ...track, ...patch } : track)),
    }));
  };

  const updateClip = (trackId: string, clipId: string, patch: Partial<AudioClip>) => {
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) =>
        track.id === trackId ? { ...track, clips: track.clips.map((clip) => (clip.id === clipId ? { ...clip, ...patch } : clip)) } : track,
      ),
    }));
  };

  const addTrack = () => {
    const track = defaultAudioTrack(`Audio ${project.audioTracks.length + 1}`);
    setProject((previous) => ({ ...previous, audioTracks: [...previous.audioTracks, track] }));
    setActiveTrackId(track.id);
  };

  const removeTrack = (trackId: string) => {
    setProject((previous) => {
      const nextTracks = previous.audioTracks.filter((track) => track.id !== trackId);
      return { ...previous, audioTracks: nextTracks.length > 0 ? nextTracks : [defaultAudioTrack("Audio 1")] };
    });
    if (selection?.trackId === trackId) setSelection(null);
    if (activeTrackId === trackId) setActiveTrackId(project.audioTracks.find((track) => track.id !== trackId)?.id ?? "");
  };

  const addClip = (file: LibraryFile) => {
    const track = activeTrack ?? project.audioTracks[0];
    if (!track) {
      addTrack();
      return;
    }
    const clip = defaultAudioClip(file, time);
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((item) => (item.id === track.id ? { ...item, clips: [...item.clips, clip] } : item)),
    }));
    setSelection({ trackId: track.id, clipId: clip.id });
    setActiveTrackId(track.id);
    toast.success("Clip added at the playhead", { description: file.title });
  };

  const removeClip = (trackId: string, clipId: string) => {
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) =>
        track.id === trackId ? { ...track, clips: track.clips.filter((clip) => clip.id !== clipId) } : track,
      ),
    }));
    if (selection?.clipId === clipId) setSelection(null);
  };

  const splitClip = () => {
    if (!selection || !selectedClip || !selectedTrack) return;
    const cutAt = time;
    if (cutAt <= selectedClip.timelineStart + 0.05 || cutAt >= selectedClip.timelineStart + selectedClip.duration - 0.05) {
      toast.error("Place the playhead inside the selected clip to split it.");
      return;
    }
    const firstDuration = cutAt - selectedClip.timelineStart;
    const second: AudioClip = {
      ...selectedClip,
      id: newStudioId("audio"),
      sourceStart: selectedClip.sourceStart + firstDuration * selectedClip.speed,
      duration: selectedClip.duration - firstDuration,
      timelineStart: cutAt,
    };
    updateClip(selectedTrack.id, selectedClip.id, { duration: firstDuration });
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) =>
        track.id === selectedTrack.id ? { ...track, clips: [...track.clips, second] } : track,
      ),
    }));
    setSelection({ trackId: selectedTrack.id, clipId: second.id });
    toast.success("Clip split at the playhead");
  };

  const startDrag = (event: React.PointerEvent, trackId: string, clip: AudioClip, mode: "move" | "resize") => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    stopPlayback();
    setSelection({ trackId, clipId: clip.id });
    const startX = event.clientX;
    const originalStart = clip.timelineStart;
    const originalDuration = clip.duration;
    const onMove = (moveEvent: PointerEvent) => {
      const delta = (moveEvent.clientX - startX) / zoom;
      if (mode === "move") {
        updateClip(trackId, clip.id, { timelineStart: Math.max(0, originalStart + delta) });
      } else {
        updateClip(trackId, clip.id, { duration: Math.max(0.1, originalDuration + delta) });
      }
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  const handleLoad = (loaded: StudioProject) => {
    const document = loaded.document as Partial<AudioProjectDocument>;
    const tracks = Array.isArray(document.audioTracks) && document.audioTracks.length > 0 ? document.audioTracks : [defaultAudioTrack()];
    const next = { ...defaultAudioProject(loaded.name), ...document, audioTracks: tracks };
    setProject(next);
    setProjectName(loaded.name);
    setSelection(null);
    setActiveTrackId(tracks[0]?.id ?? "");
    setTime(0);
    stopPlayback();
  };

  const handleNew = () => {
    const next = defaultAudioProject("Untitled audio project");
    setProject(next);
    setProjectName("Untitled audio project");
    setSelection(null);
    setActiveTrackId(next.audioTracks[0]?.id ?? "");
    setTime(0);
    stopPlayback();
  };

  const ensureSaved = async () => {
    const name = projectName.trim() || "Untitled audio project";
    const document = { ...project } as unknown as Record<string, unknown>;
    if (projectId) {
      await api.studio.projects.update(projectId, { kind: "audio", name, document });
      return projectId;
    }
    const saved = await api.studio.projects.create({ kind: "audio", name, document });
    setProjectId(saved.id);
    return saved.id;
  };

  const exportProject = async () => {
    if (project.audioTracks.every((track) => track.clips.length === 0)) {
      toast.error("Add at least one audio clip before exporting.");
      return;
    }
    setBusy(true);
    try {
      const id = await ensureSaved();
      await queryClient.invalidateQueries({ queryKey: ["studio", "projects"] });
      const job = await api.studio.jobs.create({
        operation: "audio_export",
        projectId: id,
        outputRoot: outputRoot || undefined,
        outputDirectory: outputDirectory.trim(),
        config: {
          export: {
            targetFormat,
            bitrateKbps: Number(bitrate) || 192,
            sampleRate: Number(sampleRate) || 48000,
            channels: Number(channels) || 2,
            normalize,
          },
        },
      });
      toast.success("Audio export queued", { description: `${projectName} · ${job.operation ?? "audio_export"}` });
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
    } catch (error) {
      toast.error("Couldn't queue the audio export", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(false);
    }
  };

  const rulerTicks = React.useMemo(() => {
    const step = zoom >= 120 ? 1 : zoom >= 60 ? 2 : 5;
    const ticks: number[] = [];
    for (let tick = 0; tick <= timelineDuration; tick += step) ticks.push(tick);
    return ticks;
  }, [timelineDuration, zoom]);

  const selectedPlayheadSource =
    selectedClip && time >= selectedClip.timelineStart && time <= selectedClip.timelineStart + selectedClip.duration
      ? selectedClip.sourceStart + (time - selectedClip.timelineStart) * selectedClip.speed
      : undefined;

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Studio"
        title="Audio Editor"
        description="Trim, split, reverse, pitch, add fades and noise reduction, and mix tracks. The browser plays the active clips; Rust renders the final mix."
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to="/converter">
                <AudioLines /> Universal Converter
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/queue">
                <Music2 /> Processing Queue
              </Link>
            </Button>
          </>
        }
      />

      <ProjectBar
        kind="audio"
        label="Audio project"
        name={projectName}
        onNameChange={setProjectName}
        document={project as unknown as Record<string, unknown>}
        projectId={projectId}
        onProjectIdChange={setProjectId}
        onLoad={handleLoad}
        onNew={handleNew}
        actions={
          <Button type="button" variant="brand" size="sm" onClick={() => void exportProject()} disabled={busy}>
            {busy ? <Loader2 className="animate-spin" /> : <Music2 />} Queue export
          </Button>
        }
      />

      <div className="mt-4 grid gap-4 xl:grid-cols-[230px_minmax(0,1fr)_330px]">
        <aside className="space-y-3" aria-label="Audio sources">
          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Source bin</p>
            <p className="mt-1 text-xs text-muted-foreground">Audio files and videos with audio.</p>
            <div className="relative mt-3">
              <Search
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder="Search audio"
                aria-label="Search audio sources"
                className="h-8 pl-8 text-xs"
              />
            </div>
            <div className="mt-3 max-h-[50vh] space-y-1.5 overflow-y-auto pr-1">
              {sourcesQuery.isLoading ? (
                <div className="flex items-center gap-2 py-6 text-xs text-muted-foreground" role="status">
                  <Loader2 className="size-3.5 animate-spin" /> Reading audio
                </div>
              ) : sources.length === 0 ? (
                <p className="rounded-md border border-dashed border-border/80 px-3 py-6 text-center text-xs leading-relaxed text-muted-foreground">
                  No audio sources yet. Import audio or video below.
                </p>
              ) : (
                sources.map((file) => (
                  <button
                    key={file.id}
                    type="button"
                    onClick={() => addClip(file)}
                    className="flex w-full items-center gap-2 rounded-md border border-border/60 bg-background/35 p-1.5 text-left transition-colors hover:border-foreground/20"
                    title={`Add ${file.title} at ${timecode(time)}`}
                  >
                    <div className="w-12 shrink-0">
                      <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind="audio" alt="" />
                    </div>
                    <div className="min-w-0 flex-1">
                      <p className="line-clamp-2 text-[11px] font-medium leading-snug">{file.title}</p>
                      <p className="mt-0.5 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                        {formatDuration(file.duration)}
                      </p>
                    </div>
                    <Plus className="size-3.5 shrink-0 text-muted-foreground" aria-hidden="true" />
                  </button>
                ))
              )}
            </div>
            <MediaUpload
              className="mt-3"
              compact
              accept="audio/*,video/*"
              label="Import audio"
              description="Adds to the local library."
              onUploaded={(files) => {
                const first = files.find((file) => fileKind(file) !== "image");
                if (first) addClip(first);
              }}
            />
          </div>
        </aside>

        <section className="min-w-0 space-y-3" aria-label="Audio preview">
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border/70 bg-card/40 p-3">
            <div className="flex items-center gap-2">
              <Button
                type="button"
                variant="brand"
                size="sm"
                onClick={togglePlayback}
                disabled={total <= 0}
                aria-label={playing ? "Pause preview" : "Play preview"}
              >
                {playing ? <Pause /> : <Play />} {playing ? "Pause" : "Play"}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => seek(0)} aria-label="Return to start">
                <Scissors /> Start
              </Button>
              <span className="data-value text-sm">
                {timecode(time)} <span className="text-muted-foreground">/ {timecode(total)}</span>
              </span>
            </div>
            <label className="flex items-center gap-2 text-[11px] text-muted-foreground">
              Zoom
              <input
                type="range"
                min={40}
                max={240}
                step={10}
                value={zoom}
                onChange={(event) => setZoom(Number(event.target.value))}
                className="w-28 accent-[hsl(var(--brand))]"
                aria-label="Timeline zoom"
              />
            </label>
          </div>

          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <div className="min-w-0">
                <p className="mono-label">Waveform</p>
                <p className="mt-1 truncate text-sm font-medium">
                  {selectedClip ? selectedFile?.title || "Selected clip" : "Select a clip to inspect its waveform"}
                </p>
              </div>
              {selectedClip && (
                <Badge variant="outline">
                  {selectedClip.duration.toFixed(1)}s · {selectedClip.speed}×
                </Badge>
              )}
            </div>
            {selectedClip ? (
              <WaveformCanvas
                className="mt-3 studio-waveform block h-[150px] w-full rounded-md border border-border/70"
                peaks={waveformQuery.data?.peaks ?? []}
                duration={waveformQuery.data?.metadata.duration ?? selectedFile?.duration ?? 0}
                label={`Waveform of ${selectedFile?.title ?? "selected clip"}`}
                regionStart={selectedClip.sourceStart}
                regionDuration={selectedClip.duration * selectedClip.speed}
                playhead={selectedPlayheadSource}
              />
            ) : (
              <div className="mt-3 flex h-[150px] items-center justify-center rounded-md border border-dashed border-border/80 text-xs text-muted-foreground">
                Timeline clips appear here. Select one to view its waveform and edit it.
              </div>
            )}
            {selectedClip && (
              <div className="mt-3 flex flex-wrap items-center gap-2">
                <Button type="button" variant="outline" size="sm" onClick={splitClip}>
                  <Scissors /> Split at playhead
                </Button>
                <Button type="button" variant="ghost" size="sm" onClick={() => removeClip(selection!.trackId, selection!.clipId)}>
                  <Trash2 /> Remove clip
                </Button>
              </div>
            )}
          </div>
        </section>

        <aside className="space-y-3" aria-label="Track inspector">
          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Tracks</p>
            <div className="mt-2 space-y-2">
              {project.audioTracks.map((track) => (
                <div
                  key={track.id}
                  className={`rounded-md border p-2 ${track.id === activeTrack?.id ? "border-brand/50 bg-brand/[0.05]" : "border-border/60"}`}
                >
                  <button
                    type="button"
                    className="flex w-full items-center justify-between gap-2 text-left"
                    onClick={() => setActiveTrackId(track.id)}
                  >
                    <span className="truncate text-xs font-medium">{track.name}</span>
                    <span className="font-mono text-[9px] uppercase tracking-wide text-muted-foreground">{track.clips.length} clips</span>
                  </button>
                  <div className="mt-2 flex items-center gap-2">
                    <Button
                      type="button"
                      variant={track.muted ? "secondary" : "ghost"}
                      size="sm"
                      className="h-7 px-2 text-[10px]"
                      onClick={() => updateTrack(track.id, { muted: !track.muted })}
                    >
                      Mute
                    </Button>
                    <Button
                      type="button"
                      variant={track.solo ? "secondary" : "ghost"}
                      size="sm"
                      className="h-7 px-2 text-[10px]"
                      onClick={() => updateTrack(track.id, { solo: !track.solo })}
                    >
                      Solo
                    </Button>
                    <input
                      type="range"
                      min={0}
                      max={1.5}
                      step={0.05}
                      value={track.volume}
                      onChange={(event) => updateTrack(track.id, { volume: Number(event.target.value) })}
                      className="min-w-0 flex-1 accent-[hsl(var(--brand))]"
                      aria-label={`${track.name} volume`}
                    />
                    <button
                      type="button"
                      onClick={() => removeTrack(track.id)}
                      className="text-muted-foreground hover:text-destructive"
                      aria-label={`Remove ${track.name}`}
                    >
                      <Trash2 className="size-3.5" />
                    </button>
                  </div>
                </div>
              ))}
              <Button type="button" variant="outline" size="sm" onClick={addTrack}>
                <Plus /> Add track
              </Button>
            </div>
          </div>

          {selectedClip && selectedTrack ? (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <p className="mono-label">Clip settings</p>
              <p className="mt-1 line-clamp-1 text-xs font-medium">{selectedFile?.title || selectedClip.fileId}</p>
              <div className="mt-3 space-y-3">
                <div className="grid grid-cols-2 gap-2">
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-start`} className="text-[10px]">
                      Timeline start
                    </Label>
                    <Input
                      id={`${ids}-clip-start`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClip.timelineStart}
                      onChange={(event) =>
                        updateClip(selectedTrack.id, selectedClip.id, { timelineStart: Number(event.target.value) || 0 })
                      }
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-duration`} className="text-[10px]">
                      Duration
                    </Label>
                    <Input
                      id={`${ids}-clip-duration`}
                      type="number"
                      min={0.1}
                      step={0.1}
                      value={selectedClip.duration}
                      onChange={(event) =>
                        updateClip(selectedTrack.id, selectedClip.id, { duration: Math.max(0.1, Number(event.target.value) || 0.1) })
                      }
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-source`} className="text-[10px]">
                      Source start
                    </Label>
                    <Input
                      id={`${ids}-clip-source`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClip.sourceStart}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { sourceStart: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-speed`} className="text-[10px]">
                      Speed
                    </Label>
                    <Input
                      id={`${ids}-clip-speed`}
                      type="number"
                      min={0.25}
                      max={4}
                      step={0.05}
                      value={selectedClip.speed}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { speed: Number(event.target.value) || 1 })}
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-volume`} className="text-[10px]">
                      Volume
                    </Label>
                    <Input
                      id={`${ids}-clip-volume`}
                      type="number"
                      min={0}
                      max={2}
                      step={0.05}
                      value={selectedClip.volume}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { volume: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-pitch`} className="text-[10px]">
                      Pitch (semitones)
                    </Label>
                    <Input
                      id={`${ids}-clip-pitch`}
                      type="number"
                      min={-24}
                      max={24}
                      step={1}
                      value={selectedClip.pitch}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { pitch: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-fadein`} className="text-[10px]">
                      Fade in (s)
                    </Label>
                    <Input
                      id={`${ids}-clip-fadein`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClip.fadeIn}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { fadeIn: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                    />
                  </div>
                  <div className="space-y-1">
                    <Label htmlFor={`${ids}-clip-fadeout`} className="text-[10px]">
                      Fade out (s)
                    </Label>
                    <Input
                      id={`${ids}-clip-fadeout`}
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedClip.fadeOut}
                      onChange={(event) => updateClip(selectedTrack.id, selectedClip.id, { fadeOut: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                    />
                  </div>
                </div>
                <div className="flex flex-wrap gap-3">
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch
                      checked={selectedClip.reverse}
                      onCheckedChange={(checked) => updateClip(selectedTrack.id, selectedClip.id, { reverse: checked })}
                    />{" "}
                    Reverse
                  </label>
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch
                      checked={selectedClip.noiseReduction}
                      onCheckedChange={(checked) => updateClip(selectedTrack.id, selectedClip.id, { noiseReduction: checked })}
                    />{" "}
                    Noise reduction
                  </label>
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch
                      checked={selectedClip.removeSilence}
                      onCheckedChange={(checked) => updateClip(selectedTrack.id, selectedClip.id, { removeSilence: checked })}
                    />{" "}
                    Remove silence
                  </label>
                  <label className="flex items-center gap-2 text-[11px]">
                    <Switch
                      checked={selectedClip.muted}
                      onCheckedChange={(checked) => updateClip(selectedTrack.id, selectedClip.id, { muted: checked })}
                    />{" "}
                    Muted
                  </label>
                </div>
              </div>
            </div>
          ) : (
            <div className="rounded-lg border border-dashed border-border/80 p-4 text-xs leading-relaxed text-muted-foreground">
              Select a timeline clip to edit its timing, speed, pitch, fades, reverse, silence removal, and noise reduction.
            </div>
          )}

          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Export mix</p>
            <div className="mt-3 grid grid-cols-2 gap-2">
              <div className="space-y-1">
                <Label htmlFor={`${ids}-format`} className="text-[10px]">
                  Format
                </Label>
                <Select value={targetFormat} onValueChange={setTargetFormat}>
                  <SelectTrigger id={`${ids}-format`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["mp3", "wav", "flac", "m4a", "opus", "ogg"].map((format) => (
                      <SelectItem key={format} value={format}>
                        {format.toUpperCase()}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-bitrate`} className="text-[10px]">
                  Bitrate (kbps)
                </Label>
                <Input
                  id={`${ids}-bitrate`}
                  type="number"
                  min={64}
                  max={320}
                  value={bitrate}
                  onChange={(event) => setBitrate(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-rate`} className="text-[10px]">
                  Sample rate
                </Label>
                <Input
                  id={`${ids}-rate`}
                  type="number"
                  value={sampleRate}
                  onChange={(event) => setSampleRate(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-channels`} className="text-[10px]">
                  Channels
                </Label>
                <Input
                  id={`${ids}-channels`}
                  type="number"
                  min={1}
                  max={2}
                  value={channels}
                  onChange={(event) => setChannels(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
            </div>
            <label className="mt-3 flex items-center justify-between gap-2 text-[11px]">
              <span>Normalize loudness</span>
              <Switch checked={normalize} onCheckedChange={setNormalize} aria-label="Normalize loudness" />
            </label>
            <div className="mt-3 space-y-2 border-t border-border/60 pt-3">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="mono-label">Output folder</p>
                  <p className="mt-1 break-all font-mono text-[10px] leading-relaxed text-muted-foreground">
                    {outputRoot || settings?.downloads.directory || "Download folder"} / {outputDirectory}
                  </p>
                </div>
                <Button type="button" variant="outline" size="sm" onClick={() => setFolderPickerOpen(true)}>
                  <FolderOpen /> Change
                </Button>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-output-dir`} className="text-[11px]">
                  Subfolder
                </Label>
                <Input
                  id={`${ids}-output-dir`}
                  value={outputDirectory}
                  onChange={(event) => setOutputDirectory(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
            </div>
          </div>
        </aside>
      </div>

      <section className="mt-5 rounded-lg border border-border/70 bg-card/40 p-3" aria-label="Multitrack timeline">
        <div className="flex flex-wrap items-end justify-between gap-2">
          <div>
            <p className="mono-label">Timeline</p>
            <p className="mt-1 text-xs text-muted-foreground">
              Drag clips to move them, drag the right edge to trim, and click the ruler to seek.
            </p>
          </div>
          <div className="flex items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => setTime(0)}>
              <Volume2 /> Start
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={addTrack}>
              <Plus /> Track
            </Button>
          </div>
        </div>
        <div className="mt-3 overflow-x-auto pb-2">
          <div style={{ width: timelineWidth + 150, minWidth: "100%" }}>
            <div className="flex">
              <div className="sticky left-0 z-20 w-[150px] shrink-0 border-b border-border/60 bg-card/95 px-2 py-1 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                Tracks
              </div>
              <div
                className="studio-timeline-grid relative h-7 flex-1 border-b border-border/60 bg-background/30 text-left"
                style={{ width: timelineWidth, minWidth: timelineWidth, ["--timeline-step" as string]: `${zoom * 5}px` }}
              >
                <button
                  type="button"
                  className="absolute inset-0 z-0 cursor-pointer"
                  onPointerDown={(event) => seek((event.clientX - event.currentTarget.getBoundingClientRect().left) / zoom)}
                  aria-label="Seek in timeline"
                />
                {rulerTicks.map((tick) => (
                  <span
                    key={tick}
                    className="pointer-events-none absolute top-1 font-mono text-[9px] text-muted-foreground"
                    style={{ left: tick * zoom + 3 }}
                  >
                    {timecode(tick)}
                  </span>
                ))}
                <span
                  className="pointer-events-none absolute bottom-0 top-0 w-px bg-brand"
                  style={{ left: time * zoom }}
                  aria-hidden="true"
                />
              </div>
            </div>
            {project.audioTracks.map((track) => {
              const active = track.id === activeTrack?.id;
              return (
                <div key={track.id} className="flex border-b border-border/50 last:border-b-0">
                  <div
                    className={`sticky left-0 z-20 w-[150px] shrink-0 border-r border-border/60 bg-card/95 px-2 py-2 ${active ? "bg-brand/[0.05]" : ""}`}
                  >
                    <button
                      type="button"
                      onClick={() => setActiveTrackId(track.id)}
                      className="block w-full truncate text-left text-[11px] font-medium"
                    >
                      {track.name}
                    </button>
                    <div className="mt-1 flex items-center gap-1">
                      <button
                        type="button"
                        className={`rounded px-1 text-[9px] ${track.muted ? "bg-warning/20 text-warning" : "text-muted-foreground"}`}
                        onClick={() => updateTrack(track.id, { muted: !track.muted })}
                      >
                        M
                      </button>
                      <button
                        type="button"
                        className={`rounded px-1 text-[9px] ${track.solo ? "bg-brand/20 text-brand" : "text-muted-foreground"}`}
                        onClick={() => updateTrack(track.id, { solo: !track.solo })}
                      >
                        S
                      </button>
                      <span className="ml-auto font-mono text-[9px] text-muted-foreground">{track.volume.toFixed(2)}</span>
                    </div>
                  </div>
                  <div className="relative h-16 flex-1 overflow-hidden" style={{ width: timelineWidth, minWidth: timelineWidth }}>
                    {track.clips.map((clip) => (
                      <div
                        key={clip.id}
                        className="absolute top-3 h-10"
                        style={{ left: clip.timelineStart * zoom, width: Math.max(12, clip.duration * zoom) }}
                      >
                        <button
                          type="button"
                          onPointerDown={(event) => startDrag(event, track.id, clip, "move")}
                          onClick={() => setSelection({ trackId: track.id, clipId: clip.id })}
                          aria-pressed={selection?.clipId === clip.id}
                          onKeyDown={(event) => {
                            if (event.key === "ArrowLeft" || event.key === "ArrowRight") {
                              event.preventDefault();
                              const delta = (event.shiftKey ? 1 : 0.1) * (event.key === "ArrowRight" ? 1 : -1);
                              updateClip(track.id, clip.id, { timelineStart: Math.max(0, clip.timelineStart + delta) });
                            }
                          }}
                          className={`block h-full w-full overflow-hidden rounded-md border px-1.5 text-left text-[10px] transition-colors ${
                            selection?.clipId === clip.id
                              ? "border-brand bg-brand/25 text-foreground"
                              : "border-brand/30 bg-brand/10 text-foreground/80 hover:bg-brand/15"
                          } ${clip.muted ? "opacity-45" : ""}`}
                        >
                          <span className="block truncate">{clip.title || "Audio clip"}</span>
                          <span className="mt-0.5 block truncate font-mono text-[9px] text-muted-foreground">
                            {clip.sourceStart.toFixed(1)}s · {clip.speed}×
                          </span>
                        </button>
                        <button
                          type="button"
                          onPointerDown={(event) => startDrag(event, track.id, clip, "resize")}
                          className="absolute -right-1 top-0 h-full w-2 cursor-ew-resize rounded-r-md border-r-2 border-brand/70"
                          aria-label={`Trim clip ${clip.fileId}`}
                        />
                      </div>
                    ))}
                    <span
                      className="pointer-events-none absolute bottom-0 top-0 z-10 w-px bg-brand"
                      style={{ left: time * zoom }}
                      aria-hidden="true"
                    />
                  </div>
                </div>
              );
            })}
          </div>
        </div>
      </section>

      <div className="mt-8">
        <StudioQueue limit={4} showViewAll />
      </div>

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
