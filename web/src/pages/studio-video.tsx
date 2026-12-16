import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Clapperboard, FolderOpen, Loader2, Pause, Play, Plus, Scissors, Search, Trash2, Type } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryStreamUrl, libraryThumbnailUrl } from "@/api";
import { PageHeader } from "@/components/page-header";
import { Thumbnail } from "@/components/thumbnail";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { FolderPickerDialog } from "@/components/studio/folder-picker-dialog";
import { MediaUpload } from "@/components/studio/media-upload";
import { ProjectBar } from "@/components/studio/project-bar";
import { StudioQueue } from "@/components/studio/studio-queue";
import { useDebouncedValue, useLibrary, useLibraryItem, useSettings } from "@/hooks/use-api";
import {
  clamp,
  defaultAudioClip,
  defaultAudioTrack,
  defaultVideoClip,
  defaultVideoProject,
  fileKind,
  imageEditorSupports,
  newStudioId,
  timecode,
  type AudioClip,
  type AudioTrack,
  type VideoClip,
  type VideoOverlay,
  type VideoProjectDocument,
} from "@/lib/studio";
import { formatDuration } from "@/lib/format";
import type { LibraryFile, StudioProject } from "@/types";

type Selection =
  | { kind: "video"; id: string }
  | { kind: "audio"; trackId: string; id: string }
  | { kind: "overlay"; id: string }
  | { kind: "subtitle"; id: string };

function projectTotal(project: VideoProjectDocument): number {
  const videoEnd = project.clips.reduce((max, clip) => Math.max(max, clip.timelineStart + clip.duration), 0);
  const audioEnd = project.audioTracks.reduce(
    (total, track) => Math.max(total, ...track.clips.map((clip) => clip.timelineStart + clip.duration)),
    0,
  );
  const overlayEnd = project.overlays.reduce((max, overlay) => Math.max(max, overlay.start + overlay.duration), 0);
  const subtitleEnd = project.subtitles.reduce((max, subtitle) => Math.max(max, subtitle.start + subtitle.duration), 0);
  return Math.max(videoEnd, audioEnd, overlayEnd, subtitleEnd);
}

function clipStyle(
  filters: { brightness: number; contrast: number; saturation: number; grayscale: boolean; sepia: boolean; blur: number },
  rotate: number,
  flipH: boolean,
  flipV: boolean,
) {
  const parts = [
    `brightness(${Math.max(0, 1 + filters.brightness / 100)})`,
    `contrast(${Math.max(0, filters.contrast)})`,
    `saturate(${Math.max(0, filters.saturation)})`,
    filters.blur > 0 ? `blur(${filters.blur}px)` : "",
    filters.grayscale ? "grayscale(1)" : "",
    filters.sepia ? "sepia(1)" : "",
  ].filter(Boolean);
  return {
    filter: parts.join(" "),
    transform: `rotate(${rotate}deg) scale(${flipH ? -1 : 1}, ${flipV ? -1 : 1})`,
  } as React.CSSProperties;
}

export default function VideoEditorPage() {
  const queryClient = useQueryClient();
  const settings = useSettings().data?.settings;
  const [project, setProject] = React.useState<VideoProjectDocument>(() => defaultVideoProject("Untitled video project"));
  const [projectName, setProjectName] = React.useState("Untitled video project");
  const [projectId, setProjectId] = React.useState<string | null>(null);
  const [selection, setSelection] = React.useState<Selection | null>(null);
  const [activeTrackId, setActiveTrackId] = React.useState<string>("");
  const [time, setTime] = React.useState(0);
  const [playing, setPlaying] = React.useState(false);
  const [zoom, setZoom] = React.useState(70);
  const [search, setSearch] = React.useState("");
  const [seekVersion, setSeekVersion] = React.useState(0);
  const [videoError, setVideoError] = React.useState(false);
  const [outputRoot, setOutputRoot] = React.useState("");
  const [outputDirectory, setOutputDirectory] = React.useState("Studio/Projects");
  const [targetFormat, setTargetFormat] = React.useState("mp4");
  const [videoCodec, setVideoCodec] = React.useState("h264");
  const [audioCodec, setAudioCodec] = React.useState("aac");
  const [exportMode, setExportMode] = React.useState("high");
  const [exportWidth, setExportWidth] = React.useState("1280");
  const [exportHeight, setExportHeight] = React.useState("720");
  const [exportFps, setExportFps] = React.useState("30");
  const [folderPickerOpen, setFolderPickerOpen] = React.useState(false);
  const [busy, setBusy] = React.useState(false);
  const debouncedSearch = useDebouncedValue(search, 250);
  const ids = React.useId();
  const videoRef = React.useRef<HTMLVideoElement>(null);
  const timeRef = React.useRef(0);
  const playingRef = React.useRef(false);
  const rafRef = React.useRef<number | null>(null);
  const playOriginRef = React.useRef({ wall: 0, timeline: 0 });
  const audioElements = React.useRef(new Map<string, HTMLAudioElement>());

  const sourcesQuery = useLibrary({ q: debouncedSearch.trim() || undefined, limit: 120, sort: "title", order: "asc" });
  const sources = (sourcesQuery.data?.items ?? []).filter(
    (file) => !file.missing && (fileKind(file) !== "image" || imageEditorSupports(file)),
  );
  const activeTrack = project.audioTracks.find((track) => track.id === activeTrackId) ?? project.audioTracks[0];
  const total = projectTotal(project);
  const timelineDuration = Math.max(10, total + 4);
  const timelineWidth = timelineDuration * zoom;

  const activeVideoClip =
    project.clips
      .filter((clip) => time >= clip.timelineStart && time < clip.timelineStart + clip.duration)
      .sort((left, right) => right.timelineStart - left.timelineStart)[0] ?? null;
  const activeOverlays = project.overlays.filter((overlay) => time >= overlay.start && time < overlay.start + overlay.duration);
  const selectedVideoClip = selection?.kind === "video" ? project.clips.find((clip) => clip.id === selection.id) : undefined;
  const selectedAudioTrack = selection?.kind === "audio" ? project.audioTracks.find((track) => track.id === selection.trackId) : undefined;
  const selectedAudioClip = selectedAudioTrack?.clips.find((clip) => clip.id === selection?.id);
  const selectedOverlay = selection?.kind === "overlay" ? project.overlays.find((overlay) => overlay.id === selection.id) : undefined;
  const selectedSubtitle = selection?.kind === "subtitle" ? project.subtitles.find((subtitle) => subtitle.id === selection.id) : undefined;
  const selectedVideoFileQuery = useLibraryItem(selectedVideoClip?.fileId);
  const activeVideoFile = selectedVideoFileQuery.data;
  const activeVideoFileForPlayback = activeVideoClip ? sources.find((file) => file.id === activeVideoClip.fileId) : undefined;

  const someSolo = project.audioTracks.some((track) => track.solo);
  const audibleAudio = React.useMemo(
    () =>
      project.audioTracks.flatMap((track) => {
        if (track.muted || track.volume <= 0 || (someSolo && !track.solo)) return [];
        return track.clips.filter((clip) => !clip.muted && clip.volume > 0).map((clip) => ({ clip, volume: track.volume * clip.volume }));
      }),
    [project.audioTracks, someSolo],
  );

  const stopAudio = React.useCallback(() => {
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
      for (const { clip, volume } of audibleAudio) {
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
          void audio.play().catch(() => undefined);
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
    [audibleAudio],
  );

  const stopPlayback = React.useCallback(() => {
    playingRef.current = false;
    setPlaying(false);
    if (rafRef.current !== null) {
      cancelAnimationFrame(rafRef.current);
      rafRef.current = null;
    }
    stopAudio();
    videoRef.current?.pause();
  }, [stopAudio]);

  const startPlayback = React.useCallback(
    (at: number) => {
      if (total <= 0) {
        toast.error("Add a video clip before playing the timeline.");
        return;
      }
      const start = at >= total ? 0 : Math.max(0, at);
      stopAudio();
      playingRef.current = true;
      setPlaying(true);
      playOriginRef.current = { wall: performance.now(), timeline: start };
      setTime(start);
      timeRef.current = start;
      syncAudio(start);
      setSeekVersion((value) => value + 1);
      const tick = () => {
        if (!playingRef.current) return;
        const next = playOriginRef.current.timeline + (performance.now() - playOriginRef.current.wall) / 1000;
        if (next >= total) {
          setTime(total);
          timeRef.current = total;
          stopPlayback();
          return;
        }
        setTime(next);
        timeRef.current = next;
        syncAudio(next);
        rafRef.current = requestAnimationFrame(tick);
      };
      rafRef.current = requestAnimationFrame(tick);
    },
    [stopAudio, stopPlayback, syncAudio, total],
  );

  const seek = React.useCallback(
    (next: number) => {
      const at = clamp(next, 0, Math.max(total, 0));
      if (playingRef.current) {
        stopAudio();
        playOriginRef.current = { wall: performance.now(), timeline: at };
        setTime(at);
        timeRef.current = at;
        syncAudio(at);
        setSeekVersion((value) => value + 1);
      } else {
        setTime(at);
        timeRef.current = at;
        setSeekVersion((value) => value + 1);
      }
    },
    [stopAudio, syncAudio, total],
  );

  const togglePlayback = () => {
    if (playing) stopPlayback();
    else startPlayback(time);
  };

  React.useEffect(() => {
    timeRef.current = time;
  }, [time]);

  React.useEffect(() => {
    return () => {
      playingRef.current = false;
      if (rafRef.current !== null) cancelAnimationFrame(rafRef.current);
      stopAudio();
    };
  }, [stopAudio]);

  const projectSignature = React.useMemo(
    () =>
      JSON.stringify({ clips: project.clips, audioTracks: project.audioTracks, overlays: project.overlays, subtitles: project.subtitles }),
    [project],
  );
  React.useEffect(() => {
    if (playingRef.current) stopPlayback();
  }, [projectSignature, stopPlayback]);

  React.useEffect(() => {
    const video = videoRef.current;
    if (!video || !activeVideoClip) return;
    video.playbackRate = Math.max(0.25, Math.min(4, activeVideoClip.speed));
    video.volume = clamp(activeVideoClip.volume, 0, 1);
    const target = activeVideoClip.sourceStart + Math.max(0, timeRef.current - activeVideoClip.timelineStart) * activeVideoClip.speed;
    try {
      video.currentTime = Math.max(0, target);
    } catch {
      // Metadata may still be loading; onLoadedMetadata covers that case.
    }
    if (playingRef.current) void video.play().catch(() => undefined);
    else video.pause();
  }, [
    activeVideoClip,
    activeVideoClip?.id,
    activeVideoClip?.sourceStart,
    activeVideoClip?.timelineStart,
    activeVideoClip?.speed,
    activeVideoClip?.volume,
    playing,
    seekVersion,
  ]);

  React.useEffect(() => {
    setVideoError(false);
  }, [activeVideoClip?.id]);

  const splitVideoClip = () => {
    if (!selectedVideoClip) return;
    if (time <= selectedVideoClip.timelineStart + 0.05 || time >= selectedVideoClip.timelineStart + selectedVideoClip.duration - 0.05) {
      toast.error("Place the playhead inside the selected video clip to split it.");
      return;
    }
    const firstDuration = time - selectedVideoClip.timelineStart;
    const second: VideoClip = {
      ...selectedVideoClip,
      id: newStudioId("clip"),
      sourceStart: selectedVideoClip.sourceStart + firstDuration * selectedVideoClip.speed,
      duration: selectedVideoClip.duration - firstDuration,
      timelineStart: time,
    };
    updateVideoClip(selectedVideoClip.id, { duration: firstDuration });
    setProject((previous) => ({ ...previous, clips: [...previous.clips, second] }));
    setSelection({ kind: "video", id: second.id });
    toast.success("Video clip split at the playhead");
  };

  const splitAudioClip = () => {
    if (!selectedAudioClip || !selectedAudioTrack) return;
    if (time <= selectedAudioClip.timelineStart + 0.05 || time >= selectedAudioClip.timelineStart + selectedAudioClip.duration - 0.05) {
      toast.error("Place the playhead inside the selected audio clip to split it.");
      return;
    }
    const firstDuration = time - selectedAudioClip.timelineStart;
    const second: AudioClip = {
      ...selectedAudioClip,
      id: newStudioId("audio"),
      sourceStart: selectedAudioClip.sourceStart + firstDuration * selectedAudioClip.speed,
      duration: selectedAudioClip.duration - firstDuration,
      timelineStart: time,
    };
    updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { duration: firstDuration });
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) =>
        track.id === selectedAudioTrack.id ? { ...track, clips: [...track.clips, second] } : track,
      ),
    }));
    setSelection({ kind: "audio", trackId: selectedAudioTrack.id, id: second.id });
    toast.success("Audio clip split at the playhead");
  };

  const updateProject = (patch: Partial<VideoProjectDocument>) => setProject((previous) => ({ ...previous, ...patch }));
  const updateVideoClip = (id: string, patch: Partial<VideoClip>) =>
    setProject((previous) => ({ ...previous, clips: previous.clips.map((clip) => (clip.id === id ? { ...clip, ...patch } : clip)) }));
  const updateAudioTrack = (trackId: string, patch: Partial<AudioTrack>) =>
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) => (track.id === trackId ? { ...track, ...patch } : track)),
    }));
  const updateAudioClip = (trackId: string, clipId: string, patch: Partial<AudioClip>) =>
    setProject((previous) => ({
      ...previous,
      audioTracks: previous.audioTracks.map((track) =>
        track.id === trackId ? { ...track, clips: track.clips.map((clip) => (clip.id === clipId ? { ...clip, ...patch } : clip)) } : track,
      ),
    }));
  const updateOverlay = (id: string, patch: Partial<VideoOverlay>) =>
    setProject((previous) => ({
      ...previous,
      overlays: previous.overlays.map((overlay) => (overlay.id === id ? { ...overlay, ...patch } : overlay)),
    }));
  const updateSubtitle = (id: string, patch: Partial<VideoProjectDocument["subtitles"][number]>) =>
    setProject((previous) => ({
      ...previous,
      subtitles: previous.subtitles.map((subtitle) => (subtitle.id === id ? { ...subtitle, ...patch } : subtitle)),
    }));

  const addVideoClip = (file: LibraryFile) => {
    const clip = defaultVideoClip(file, time);
    setProject((previous) => ({ ...previous, clips: [...previous.clips, clip] }));
    setSelection({ kind: "video", id: clip.id });
    toast.success("Video clip added", { description: file.title });
  };

  const addAudioClip = (file: LibraryFile) => {
    const track = activeTrack ?? defaultAudioTrack();
    const clip = defaultAudioClip(file, time);
    setProject((previous) => {
      const tracks = previous.audioTracks.length > 0 ? previous.audioTracks : [track];
      const target = tracks.find((item) => item.id === track.id) ?? tracks[0];
      return {
        ...previous,
        audioTracks: tracks.map((item) => (item.id === target.id ? { ...item, clips: [...item.clips, clip] } : item)),
      };
    });
    if (!activeTrack) setActiveTrackId(track.id);
    setSelection({ kind: "audio", trackId: track.id, id: clip.id });
    toast.success("Audio clip added to the timeline", { description: file.title });
  };

  const addImageOverlay = (file: LibraryFile) => {
    const overlay: VideoOverlay = {
      id: newStudioId("overlay"),
      kind: "image",
      fileId: file.id,
      start: time,
      duration: Math.max(1, Math.min(5, file.duration || 4)),
      x: 0.7,
      y: 0.1,
      width: 0.2,
      font: "sans",
      fontSize: 48,
      color: "#ffffff",
      background: "",
      padding: 0,
      opacity: 1,
      align: "left",
    };
    setProject((previous) => ({ ...previous, overlays: [...previous.overlays, overlay] }));
    setSelection({ kind: "overlay", id: overlay.id });
    toast.success("Image overlay added", { description: file.title });
  };

  const addTextOverlay = () => {
    const overlay: VideoOverlay = {
      id: newStudioId("overlay"),
      kind: "text",
      text: "New title",
      start: time,
      duration: 3,
      x: 0.08,
      y: 0.8,
      width: 0.2,
      font: "sans",
      fontSize: 56,
      color: "#ffffff",
      background: "#000000",
      padding: 12,
      opacity: 1,
      align: "left",
    };
    setProject((previous) => ({ ...previous, overlays: [...previous.overlays, overlay] }));
    setSelection({ kind: "overlay", id: overlay.id });
  };

  const addSubtitleFromSelected = () => {
    if (!selectedVideoClip) {
      toast.error("Select a video clip first so Mediapump knows which subtitle files to use.");
      return;
    }
    const file = activeVideoFile;
    if (!file || file.subtitleFiles.length === 0) {
      toast.error("That video has no sidecar subtitle files yet. Add subtitle files in the library first.");
      return;
    }
    const already = new Set(project.subtitles.map((subtitle) => `${subtitle.fileId}:${subtitle.subtitleIndex}`));
    const next = file.subtitleFiles.find((_, index) => !already.has(`${file.id}:${index}`));
    if (!next) {
      toast.error("Every subtitle file for this video is already on the timeline.");
      return;
    }
    const index = file.subtitleFiles.indexOf(next);
    const subtitle = {
      id: newStudioId("subtitle"),
      fileId: file.id,
      subtitleIndex: index,
      start: 0,
      duration: Math.max(1, projectTotal(project)),
    };
    setProject((previous) => ({ ...previous, subtitles: [...previous.subtitles, subtitle] }));
    setSelection({ kind: "subtitle", id: subtitle.id });
  };

  const addTrack = () => {
    const track = defaultAudioTrack(`Audio ${project.audioTracks.length + 1}`);
    setProject((previous) => ({ ...previous, audioTracks: [...previous.audioTracks, track] }));
    setActiveTrackId(track.id);
  };

  const removeTrack = (trackId: string) => {
    setProject((previous) => ({ ...previous, audioTracks: previous.audioTracks.filter((track) => track.id !== trackId) }));
    if (selection?.kind === "audio" && selection.trackId === trackId) setSelection(null);
    if (activeTrackId === trackId) setActiveTrackId(project.audioTracks.find((track) => track.id !== trackId)?.id ?? "");
  };

  const removeSelection = () => {
    if (!selection) return;
    if (selection.kind === "video") {
      setProject((previous) => ({ ...previous, clips: previous.clips.filter((clip) => clip.id !== selection.id) }));
    } else if (selection.kind === "audio") {
      setProject((previous) => ({
        ...previous,
        audioTracks: previous.audioTracks.map((track) =>
          track.id === selection.trackId ? { ...track, clips: track.clips.filter((clip) => clip.id !== selection.id) } : track,
        ),
      }));
    } else if (selection.kind === "overlay") {
      setProject((previous) => ({ ...previous, overlays: previous.overlays.filter((overlay) => overlay.id !== selection.id) }));
    } else {
      setProject((previous) => ({ ...previous, subtitles: previous.subtitles.filter((subtitle) => subtitle.id !== selection.id) }));
    }
    setSelection(null);
  };

  const startDrag = (event: React.PointerEvent, target: Selection, mode: "move" | "resize") => {
    if (event.button !== 0) return;
    event.preventDefault();
    event.stopPropagation();
    stopPlayback();
    setSelection(target);
    const startX = event.clientX;
    let originalStart = 0;
    let originalDuration = 0;
    if (target.kind === "video") {
      const clip = project.clips.find((item) => item.id === target.id);
      originalStart = clip?.timelineStart ?? 0;
      originalDuration = clip?.duration ?? 0;
    } else if (target.kind === "audio") {
      const clip = project.audioTracks.find((track) => track.id === target.trackId)?.clips.find((item) => item.id === target.id);
      originalStart = clip?.timelineStart ?? 0;
      originalDuration = clip?.duration ?? 0;
    } else if (target.kind === "overlay") {
      const overlay = project.overlays.find((item) => item.id === target.id);
      originalStart = overlay?.start ?? 0;
      originalDuration = overlay?.duration ?? 0;
    } else {
      const subtitle = project.subtitles.find((item) => item.id === target.id);
      originalStart = subtitle?.start ?? 0;
      originalDuration = subtitle?.duration ?? 0;
    }
    const onMove = (moveEvent: PointerEvent) => {
      const delta = (moveEvent.clientX - startX) / zoom;
      const value = mode === "move" ? Math.max(0, originalStart + delta) : Math.max(0.1, originalDuration + delta);
      if (target.kind === "video") updateVideoClip(target.id, mode === "move" ? { timelineStart: value } : { duration: value });
      else if (target.kind === "audio")
        updateAudioClip(target.trackId, target.id, mode === "move" ? { timelineStart: value } : { duration: value });
      else if (target.kind === "overlay") updateOverlay(target.id, mode === "move" ? { start: value } : { duration: value });
      else updateSubtitle(target.id, mode === "move" ? { start: value } : { duration: value });
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
    };
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  };

  const handleLoad = (loaded: StudioProject) => {
    const document = loaded.document as Partial<VideoProjectDocument>;
    const next: VideoProjectDocument = {
      ...defaultVideoProject(loaded.name),
      ...document,
      clips: document.clips ?? [],
      audioTracks: document.audioTracks ?? [],
      overlays: document.overlays ?? [],
      subtitles: document.subtitles ?? [],
    };
    setProject(next);
    setProjectName(loaded.name);
    setSelection(null);
    setActiveTrackId(next.audioTracks[0]?.id ?? "");
    setTime(0);
    stopPlayback();
    setExportWidth(String(next.width));
    setExportHeight(String(next.height));
    setExportFps(String(next.fps));
  };

  const handleNew = () => {
    const next = defaultVideoProject("Untitled video project");
    setProject(next);
    setProjectName("Untitled video project");
    setSelection(null);
    setActiveTrackId("");
    setTime(0);
    stopPlayback();
    setExportWidth(String(next.width));
    setExportHeight(String(next.height));
    setExportFps(String(next.fps));
  };

  const ensureSaved = async () => {
    const name = projectName.trim() || "Untitled video project";
    if (projectId) {
      await api.studio.projects.update(projectId, { kind: "video", name, document: project as unknown as Record<string, unknown> });
      return projectId;
    }
    const saved = await api.studio.projects.create({ kind: "video", name, document: project as unknown as Record<string, unknown> });
    setProjectId(saved.id);
    return saved.id;
  };

  const exportProject = async () => {
    if (project.clips.length === 0) {
      toast.error("Add at least one video clip before exporting.");
      return;
    }
    setBusy(true);
    try {
      const id = await ensureSaved();
      await queryClient.invalidateQueries({ queryKey: ["studio", "projects"] });
      const job = await api.studio.jobs.create({
        operation: "video_export",
        projectId: id,
        outputRoot: outputRoot || undefined,
        outputDirectory: outputDirectory.trim(),
        config: {
          export: {
            targetFormat,
            width: Number(exportWidth) || project.width,
            height: Number(exportHeight) || project.height,
            fps: Number(exportFps) || project.fps,
            videoCodec,
            audioCodec,
            mode: exportMode,
          },
        },
      });
      toast.success("Video export queued", { description: `${projectName} · ${job.operation ?? "video_export"}` });
      await queryClient.invalidateQueries({ queryKey: ["conversions"] });
    } catch (error) {
      toast.error("Couldn't queue the video export", {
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

  const activeFade = activeVideoClip
    ? Math.max(
        0,
        Math.min(
          1,
          activeVideoClip.fadeIn > 0 ? (time - activeVideoClip.timelineStart) / activeVideoClip.fadeIn : 1,
          activeVideoClip.fadeOut > 0 ? (activeVideoClip.timelineStart + activeVideoClip.duration - time) / activeVideoClip.fadeOut : 1,
        ),
      )
    : 1;

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Studio"
        title="Video Editor"
        description="Arrange video clips, separate dialogue and music tracks, add text or image overlays, and export a rendered file without touching the originals."
        actions={
          <>
            <Button asChild variant="outline" size="sm">
              <Link to="/converter">
                <Clapperboard /> Universal Converter
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/studio/queue">
                <Scissors /> Processing Queue
              </Link>
            </Button>
          </>
        }
      />

      <ProjectBar
        kind="video"
        label="Video project"
        name={projectName}
        onNameChange={setProjectName}
        document={project as unknown as Record<string, unknown>}
        projectId={projectId}
        onProjectIdChange={setProjectId}
        onLoad={handleLoad}
        onNew={handleNew}
        actions={
          <Button type="button" variant="brand" size="sm" onClick={() => void exportProject()} disabled={busy}>
            {busy ? <Loader2 className="animate-spin" /> : <Clapperboard />} Queue export
          </Button>
        }
      />

      <div className="mt-4 grid gap-4 xl:grid-cols-[230px_minmax(0,1fr)_330px]">
        <aside className="space-y-3" aria-label="Video source bin">
          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Source bin</p>
            <p className="mt-1 text-xs text-muted-foreground">
              Click a video or audio file to add it at the playhead. Images become overlays.
            </p>
            <div className="relative mt-3">
              <Search
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder="Search media"
                aria-label="Search source media"
                className="h-8 pl-8 text-xs"
              />
            </div>
            <div className="mt-3 max-h-[46vh] space-y-1.5 overflow-y-auto pr-1">
              {sourcesQuery.isLoading ? (
                <div className="flex items-center gap-2 py-6 text-xs text-muted-foreground" role="status">
                  <Loader2 className="size-3.5 animate-spin" /> Reading media
                </div>
              ) : sources.length === 0 ? (
                <p className="rounded-md border border-dashed border-border/80 px-3 py-6 text-center text-xs leading-relaxed text-muted-foreground">
                  No media yet. Import something below.
                </p>
              ) : (
                sources.map((file) => {
                  const kind = fileKind(file);
                  return (
                    <div key={file.id} className="flex items-center gap-2 rounded-md border border-border/60 bg-background/35 p-1.5">
                      <div className="w-14 shrink-0">
                        <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={kind} alt="" />
                      </div>
                      <div className="min-w-0 flex-1">
                        <p className="line-clamp-2 text-[11px] font-medium leading-snug">{file.title}</p>
                        <p className="mt-0.5 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                          {kind} · {formatDuration(file.duration)}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="ghost"
                        size="iconSm"
                        onClick={() =>
                          kind === "video" ? addVideoClip(file) : kind === "audio" ? addAudioClip(file) : addImageOverlay(file)
                        }
                        aria-label={`Add ${file.title} to the timeline`}
                      >
                        <Plus />
                      </Button>
                    </div>
                  );
                })
              )}
            </div>
            <MediaUpload
              className="mt-3"
              compact
              accept="video/*,audio/*,image/*"
              label="Import media"
              description="Adds to the local library."
            />
            <Button type="button" variant="outline" size="sm" className="mt-2 w-full" onClick={addTextOverlay}>
              <Type /> Add text overlay
            </Button>
          </div>
        </aside>

        <section className="min-w-0 space-y-3" aria-label="Video preview">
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

          <div
            className="studio-canvas-checker relative mx-auto w-full overflow-hidden rounded-lg border border-border/80 bg-black"
            style={{
              aspectRatio: `${project.width} / ${project.height}`,
              backgroundColor: project.background || "#000000",
              containerType: "inline-size",
            }}
          >
            {activeVideoClip ? (
              <video
                ref={videoRef}
                key={activeVideoClip.id}
                src={libraryStreamUrl(activeVideoClip.fileId)}
                playsInline
                muted={activeVideoClip.muted}
                aria-label={`Preview of ${activeVideoClip.title || "current video clip"}`}
                className="absolute inset-0 size-full"
                style={{
                  objectFit: activeVideoClip.fit === "cover" ? "cover" : activeVideoClip.fit === "stretch" ? "fill" : "contain",
                  ...clipStyle(activeVideoClip, activeVideoClip.rotate, activeVideoClip.flipHorizontal, activeVideoClip.flipVertical),
                  opacity: activeFade,
                }}
                onLoadedMetadata={(event) => {
                  const video = event.currentTarget;
                  if (!activeVideoClip) return;
                  const target =
                    activeVideoClip.sourceStart + Math.max(0, timeRef.current - activeVideoClip.timelineStart) * activeVideoClip.speed;
                  video.playbackRate = Math.max(0.25, Math.min(4, activeVideoClip.speed));
                  try {
                    video.currentTime = Math.max(0, target);
                  } catch {
                    /* metadata race */
                  }
                  if (playingRef.current) void video.play().catch(() => undefined);
                }}
                onError={() => setVideoError(true)}
              />
            ) : (
              <div className="absolute inset-0 flex items-center justify-center text-sm text-muted-foreground">
                {videoError ? "This clip can't be previewed in the browser." : "No video clip at the playhead."}
              </div>
            )}
            {activeOverlays.map((overlay) => {
              if (overlay.kind === "image") {
                return (
                  <img
                    key={overlay.id}
                    src={libraryStreamUrl(overlay.fileId ?? "")}
                    alt=""
                    className="pointer-events-none absolute"
                    style={{
                      left: `${overlay.x * 100}%`,
                      top: `${overlay.y * 100}%`,
                      width: `${(overlay.width ?? 0.2) * 100}%`,
                      opacity: overlay.opacity,
                    }}
                  />
                );
              }
              return (
                <div
                  key={overlay.id}
                  className="pointer-events-none absolute max-w-[90%] whitespace-pre-wrap"
                  style={{
                    left: `${overlay.x * 100}%`,
                    top: `${overlay.y * 100}%`,
                    transform:
                      overlay.align === "center" ? "translateX(-50%)" : overlay.align === "right" ? "translateX(-100%)" : undefined,
                    color: overlay.color,
                    backgroundColor: overlay.background || "transparent",
                    padding: overlay.padding ? `${(overlay.padding / project.width) * 100}cqw` : undefined,
                    fontSize: `${(overlay.fontSize / project.width) * 100}cqw`,
                    fontFamily:
                      overlay.font === "serif"
                        ? '"Bricolage Grotesque Variable", serif'
                        : overlay.font === "mono"
                          ? '"JetBrains Mono Variable", monospace'
                          : '"Instrument Sans Variable", sans-serif',
                    lineHeight: 1.22,
                    opacity: overlay.opacity,
                  }}
                >
                  {overlay.text}
                </div>
              );
            })}
            {project.subtitles.length > 0 && (
              <span className="absolute bottom-2 right-2 rounded bg-black/70 px-2 py-1 font-mono text-[9px] uppercase tracking-wide text-white">
                Subtitles render on export
              </span>
            )}
          </div>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Preview plays the active video clip and separate audio tracks. Overlays, subtitles, fades, and the final mix are rendered by
            Rust and FFmpeg at export.
          </p>
        </section>

        <aside className="space-y-3" aria-label="Video inspector">
          {selectedVideoClip ? (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <div className="flex items-start justify-between gap-2">
                <div className="min-w-0">
                  <p className="mono-label">Video clip</p>
                  <p className="mt-1 line-clamp-1 text-xs font-medium">
                    {selectedVideoClip.title || activeVideoFileForPlayback?.title || selectedVideoClip.fileId}
                  </p>
                </div>
                <Button type="button" variant="ghost" size="iconSm" onClick={removeSelection} aria-label="Remove video clip">
                  <Trash2 />
                </Button>
              </div>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-start`} className="text-[10px]">
                    Timeline start
                  </Label>
                  <Input
                    id={`${ids}-v-start`}
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedVideoClip.timelineStart}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { timelineStart: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-dur`} className="text-[10px]">
                    Duration
                  </Label>
                  <Input
                    id={`${ids}-v-dur`}
                    type="number"
                    min={0.1}
                    step={0.1}
                    value={selectedVideoClip.duration}
                    onChange={(event) =>
                      updateVideoClip(selectedVideoClip.id, { duration: Math.max(0.1, Number(event.target.value) || 0.1) })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-src`} className="text-[10px]">
                    Source start
                  </Label>
                  <Input
                    id={`${ids}-v-src`}
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedVideoClip.sourceStart}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { sourceStart: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-speed`} className="text-[10px]">
                    Speed
                  </Label>
                  <Input
                    id={`${ids}-v-speed`}
                    type="number"
                    min={0.25}
                    max={4}
                    step={0.05}
                    value={selectedVideoClip.speed}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { speed: Number(event.target.value) || 1 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-volume`} className="text-[10px]">
                    Volume
                  </Label>
                  <Input
                    id={`${ids}-v-volume`}
                    type="number"
                    min={0}
                    max={2}
                    step={0.05}
                    value={selectedVideoClip.volume}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { volume: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-v-fit`} className="text-[10px]">
                    Fit
                  </Label>
                  <Select
                    value={selectedVideoClip.fit}
                    onValueChange={(value) => updateVideoClip(selectedVideoClip.id, { fit: value as VideoClip["fit"] })}
                  >
                    <SelectTrigger id={`${ids}-v-fit`} className="h-7 text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="contain">Contain</SelectItem>
                      <SelectItem value="cover">Cover</SelectItem>
                      <SelectItem value="stretch">Stretch</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
              </div>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label className="text-[10px]">Rotate</Label>
                  <Select
                    value={String(selectedVideoClip.rotate)}
                    onValueChange={(value) => updateVideoClip(selectedVideoClip.id, { rotate: Number(value) })}
                  >
                    <SelectTrigger className="h-7 text-xs" aria-label="Video clip rotation">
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
                <div className="space-y-1">
                  <Label className="text-[10px]">Fade in / out (s)</Label>
                  <div className="flex gap-1">
                    <Input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedVideoClip.fadeIn}
                      onChange={(event) => updateVideoClip(selectedVideoClip.id, { fadeIn: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                      aria-label="Fade in seconds"
                    />
                    <Input
                      type="number"
                      min={0}
                      step={0.1}
                      value={selectedVideoClip.fadeOut}
                      onChange={(event) => updateVideoClip(selectedVideoClip.id, { fadeOut: Number(event.target.value) || 0 })}
                      className="h-7 text-xs"
                      aria-label="Fade out seconds"
                    />
                  </div>
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Brightness ({selectedVideoClip.brightness})</Label>
                  <input
                    type="range"
                    min={-100}
                    max={100}
                    value={selectedVideoClip.brightness}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { brightness: Number(event.target.value) })}
                    className="w-full accent-[hsl(var(--brand))]"
                    aria-label="Video clip brightness"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Contrast ({selectedVideoClip.contrast.toFixed(2)})</Label>
                  <input
                    type="range"
                    min={0.1}
                    max={2.5}
                    step={0.05}
                    value={selectedVideoClip.contrast}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { contrast: Number(event.target.value) })}
                    className="w-full accent-[hsl(var(--brand))]"
                    aria-label="Video clip contrast"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Saturation ({selectedVideoClip.saturation.toFixed(2)})</Label>
                  <input
                    type="range"
                    min={0}
                    max={2.5}
                    step={0.05}
                    value={selectedVideoClip.saturation}
                    onChange={(event) => updateVideoClip(selectedVideoClip.id, { saturation: Number(event.target.value) })}
                    className="w-full accent-[hsl(var(--brand))]"
                    aria-label="Video clip saturation"
                  />
                </div>
              </div>
              <div className="mt-3 flex flex-wrap gap-3">
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedVideoClip.flipHorizontal}
                    onCheckedChange={(checked) => updateVideoClip(selectedVideoClip.id, { flipHorizontal: checked })}
                  />{" "}
                  Flip H
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedVideoClip.flipVertical}
                    onCheckedChange={(checked) => updateVideoClip(selectedVideoClip.id, { flipVertical: checked })}
                  />{" "}
                  Flip V
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedVideoClip.muted}
                    onCheckedChange={(checked) => updateVideoClip(selectedVideoClip.id, { muted: checked })}
                  />{" "}
                  Mute
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedVideoClip.grayscale}
                    onCheckedChange={(checked) => updateVideoClip(selectedVideoClip.id, { grayscale: checked })}
                  />{" "}
                  Grayscale
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedVideoClip.sepia}
                    onCheckedChange={(checked) => updateVideoClip(selectedVideoClip.id, { sepia: checked })}
                  />{" "}
                  Sepia
                </label>
              </div>
              <div className="mt-3 flex flex-wrap gap-2">
                <Button type="button" variant="outline" size="sm" onClick={splitVideoClip}>
                  <Scissors /> Split at playhead
                </Button>
                {activeVideoFile?.subtitleFiles.length ? (
                  <Button type="button" variant="outline" size="sm" onClick={addSubtitleFromSelected}>
                    <Type /> Add subtitle track
                  </Button>
                ) : null}
              </div>
            </div>
          ) : selectedAudioClip && selectedAudioTrack ? (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <p className="mono-label">Audio clip</p>
                  <p className="mt-1 line-clamp-1 text-xs font-medium">{selectedAudioClip.title || selectedAudioClip.fileId}</p>
                </div>
                <Button type="button" variant="ghost" size="iconSm" onClick={removeSelection} aria-label="Remove audio clip">
                  <Trash2 />
                </Button>
              </div>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label className="text-[10px]">Timeline start</Label>
                  <Input
                    aria-label="Timeline start"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedAudioClip.timelineStart}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { timelineStart: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Duration</Label>
                  <Input
                    aria-label="Duration"
                    type="number"
                    min={0.1}
                    step={0.1}
                    value={selectedAudioClip.duration}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, {
                        duration: Math.max(0.1, Number(event.target.value) || 0.1),
                      })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Source start</Label>
                  <Input
                    aria-label="Source start"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedAudioClip.sourceStart}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { sourceStart: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Volume</Label>
                  <Input
                    aria-label="Volume"
                    type="number"
                    min={0}
                    max={2}
                    step={0.05}
                    value={selectedAudioClip.volume}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { volume: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Speed</Label>
                  <Input
                    aria-label="Speed"
                    type="number"
                    min={0.25}
                    max={4}
                    step={0.05}
                    value={selectedAudioClip.speed}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { speed: Number(event.target.value) || 1 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Pitch</Label>
                  <Input
                    aria-label="Pitch"
                    type="number"
                    min={-24}
                    max={24}
                    step={1}
                    value={selectedAudioClip.pitch}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { pitch: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Fade in (s)</Label>
                  <Input
                    aria-label="Fade in (s)"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedAudioClip.fadeIn}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { fadeIn: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Fade out (s)</Label>
                  <Input
                    aria-label="Fade out (s)"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedAudioClip.fadeOut}
                    onChange={(event) =>
                      updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { fadeOut: Number(event.target.value) || 0 })
                    }
                    className="h-7 text-xs"
                  />
                </div>
              </div>
              <div className="mt-3 flex flex-wrap gap-3">
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedAudioClip.reverse}
                    onCheckedChange={(checked) => updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { reverse: checked })}
                  />{" "}
                  Reverse
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedAudioClip.noiseReduction}
                    onCheckedChange={(checked) => updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { noiseReduction: checked })}
                  />{" "}
                  Noise reduction
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedAudioClip.removeSilence}
                    onCheckedChange={(checked) => updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { removeSilence: checked })}
                  />{" "}
                  Remove silence
                </label>
                <label className="flex items-center gap-2 text-[11px]">
                  <Switch
                    checked={selectedAudioClip.muted}
                    onCheckedChange={(checked) => updateAudioClip(selectedAudioTrack.id, selectedAudioClip.id, { muted: checked })}
                  />{" "}
                  Muted
                </label>
              </div>
              <Button type="button" variant="outline" size="sm" className="mt-3" onClick={splitAudioClip}>
                <Scissors /> Split at playhead
              </Button>
            </div>
          ) : selectedOverlay ? (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <p className="mono-label">{selectedOverlay.kind === "text" ? "Text overlay" : "Image overlay"}</p>
                  <p className="mt-1 text-xs font-medium">{selectedOverlay.text || selectedOverlay.fileId}</p>
                </div>
                <Button type="button" variant="ghost" size="iconSm" onClick={removeSelection} aria-label="Remove overlay">
                  <Trash2 />
                </Button>
              </div>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label className="text-[10px]">Start</Label>
                  <Input
                    aria-label="Start"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedOverlay.start}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { start: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Duration</Label>
                  <Input
                    aria-label="Duration"
                    type="number"
                    min={0.1}
                    step={0.1}
                    value={selectedOverlay.duration}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { duration: Math.max(0.1, Number(event.target.value) || 0.1) })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">X (0-1)</Label>
                  <Input
                    aria-label="X (0-1)"
                    type="number"
                    min={0}
                    max={1}
                    step={0.01}
                    value={selectedOverlay.x}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { x: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Y (0-1)</Label>
                  <Input
                    aria-label="Y (0-1)"
                    type="number"
                    min={0}
                    max={1}
                    step={0.01}
                    value={selectedOverlay.y}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { y: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Width (0-1)</Label>
                  <Input
                    aria-label="Width (0-1)"
                    type="number"
                    min={0.01}
                    max={1}
                    step={0.01}
                    value={selectedOverlay.width ?? 0.2}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { width: Number(event.target.value) || 0.2 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Opacity</Label>
                  <Input
                    aria-label="Opacity"
                    type="number"
                    min={0}
                    max={1}
                    step={0.05}
                    value={selectedOverlay.opacity}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { opacity: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
              </div>
              {selectedOverlay.kind === "text" && (
                <div className="mt-3 space-y-2">
                  <Textarea
                    value={selectedOverlay.text ?? ""}
                    onChange={(event) => updateOverlay(selectedOverlay.id, { text: event.target.value })}
                    rows={2}
                    className="min-h-[52px] text-xs"
                    aria-label="Overlay text"
                  />
                  <div className="grid grid-cols-3 gap-2">
                    <div className="space-y-1">
                      <Label className="text-[10px]">Font size</Label>
                      <Input
                        aria-label="Font size"
                        type="number"
                        min={4}
                        max={400}
                        value={selectedOverlay.fontSize}
                        onChange={(event) => updateOverlay(selectedOverlay.id, { fontSize: Number(event.target.value) || 48 })}
                        className="h-7 text-xs"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Color</Label>
                      <Input
                        aria-label="Color"
                        value={selectedOverlay.color}
                        onChange={(event) => updateOverlay(selectedOverlay.id, { color: event.target.value })}
                        className="h-7 font-mono text-[10px]"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Background</Label>
                      <Input
                        aria-label="Background"
                        value={selectedOverlay.background ?? ""}
                        onChange={(event) => updateOverlay(selectedOverlay.id, { background: event.target.value })}
                        className="h-7 font-mono text-[10px]"
                      />
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Font</Label>
                      <Select
                        value={selectedOverlay.font}
                        onValueChange={(value) => updateOverlay(selectedOverlay.id, { font: value as VideoOverlay["font"] })}
                      >
                        <SelectTrigger className="h-7 text-xs" aria-label="Font">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="sans">Sans</SelectItem>
                          <SelectItem value="serif">Serif</SelectItem>
                          <SelectItem value="mono">Mono</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Align</Label>
                      <Select
                        value={selectedOverlay.align}
                        onValueChange={(value) => updateOverlay(selectedOverlay.id, { align: value as VideoOverlay["align"] })}
                      >
                        <SelectTrigger className="h-7 text-xs" aria-label="Align">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="left">Left</SelectItem>
                          <SelectItem value="center">Center</SelectItem>
                          <SelectItem value="right">Right</SelectItem>
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1">
                      <Label className="text-[10px]">Padding</Label>
                      <Input
                        aria-label="Padding"
                        type="number"
                        min={0}
                        value={selectedOverlay.padding}
                        onChange={(event) => updateOverlay(selectedOverlay.id, { padding: Number(event.target.value) || 0 })}
                        className="h-7 text-xs"
                      />
                    </div>
                  </div>
                </div>
              )}
            </div>
          ) : selectedSubtitle ? (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <div className="flex items-start justify-between gap-2">
                <div>
                  <p className="mono-label">Subtitle track</p>
                  <p className="mt-1 text-xs font-medium">Track {selectedSubtitle.subtitleIndex + 1}</p>
                </div>
                <Button type="button" variant="ghost" size="iconSm" onClick={removeSelection} aria-label="Remove subtitle track">
                  <Trash2 />
                </Button>
              </div>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label className="text-[10px]">Start</Label>
                  <Input
                    aria-label="Start"
                    type="number"
                    min={0}
                    step={0.1}
                    value={selectedSubtitle.start}
                    onChange={(event) => updateSubtitle(selectedSubtitle.id, { start: Number(event.target.value) || 0 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label className="text-[10px]">Duration</Label>
                  <Input
                    aria-label="Duration"
                    type="number"
                    min={0.1}
                    step={0.1}
                    value={selectedSubtitle.duration}
                    onChange={(event) =>
                      updateSubtitle(selectedSubtitle.id, { duration: Math.max(0.1, Number(event.target.value) || 0.1) })
                    }
                    className="h-7 text-xs"
                  />
                </div>
              </div>
            </div>
          ) : (
            <div className="rounded-lg border border-border/70 bg-card/40 p-3">
              <p className="mono-label">Project settings</p>
              <div className="mt-3 grid grid-cols-2 gap-2">
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-p-width`} className="text-[10px]">
                    Width
                  </Label>
                  <Input
                    id={`${ids}-p-width`}
                    type="number"
                    min={16}
                    value={project.width}
                    onChange={(event) => updateProject({ width: Number(event.target.value) || 1280 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-p-height`} className="text-[10px]">
                    Height
                  </Label>
                  <Input
                    id={`${ids}-p-height`}
                    type="number"
                    min={16}
                    value={project.height}
                    onChange={(event) => updateProject({ height: Number(event.target.value) || 720 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-p-fps`} className="text-[10px]">
                    FPS
                  </Label>
                  <Input
                    id={`${ids}-p-fps`}
                    type="number"
                    min={1}
                    max={120}
                    value={project.fps}
                    onChange={(event) => updateProject({ fps: Number(event.target.value) || 30 })}
                    className="h-7 text-xs"
                  />
                </div>
                <div className="space-y-1">
                  <Label htmlFor={`${ids}-p-bg`} className="text-[10px]">
                    Background
                  </Label>
                  <Input
                    id={`${ids}-p-bg`}
                    value={project.background}
                    onChange={(event) => updateProject({ background: event.target.value })}
                    className="h-7 font-mono text-[10px]"
                  />
                </div>
              </div>
              <p className="mt-3 text-[11px] leading-relaxed text-muted-foreground">
                Select a clip, overlay, or subtitle to edit it. Add audio tracks in the timeline and set the mix in the inspector.
              </p>
            </div>
          )}

          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Audio tracks</p>
            {project.audioTracks.length === 0 ? (
              <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
                No audio tracks yet. Add one in the timeline or add an audio clip from the source bin.
              </p>
            ) : (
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
                      <span className="font-mono text-[9px] uppercase text-muted-foreground">{track.clips.length} clips</span>
                    </button>
                    <div className="mt-2 flex items-center gap-2">
                      <Button
                        type="button"
                        variant={track.muted ? "secondary" : "ghost"}
                        size="sm"
                        className="h-7 px-2 text-[10px]"
                        onClick={() => updateAudioTrack(track.id, { muted: !track.muted })}
                      >
                        Mute
                      </Button>
                      <Button
                        type="button"
                        variant={track.solo ? "secondary" : "ghost"}
                        size="sm"
                        className="h-7 px-2 text-[10px]"
                        onClick={() => updateAudioTrack(track.id, { solo: !track.solo })}
                      >
                        Solo
                      </Button>
                      <input
                        type="range"
                        min={0}
                        max={1.5}
                        step={0.05}
                        value={track.volume}
                        onChange={(event) => updateAudioTrack(track.id, { volume: Number(event.target.value) })}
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
              </div>
            )}
            <Button type="button" variant="outline" size="sm" className="mt-2" onClick={addTrack}>
              <Plus /> Add audio track
            </Button>
          </div>

          <div className="rounded-lg border border-border/70 bg-card/40 p-3">
            <p className="mono-label">Export</p>
            <div className="mt-3 grid grid-cols-2 gap-2">
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-format`} className="text-[10px]">
                  Format
                </Label>
                <Select value={targetFormat} onValueChange={setTargetFormat}>
                  <SelectTrigger id={`${ids}-export-format`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {["mp4", "webm", "mkv", "mov"].map((format) => (
                      <SelectItem key={format} value={format}>
                        {format.toUpperCase()}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-quality`} className="text-[10px]">
                  Quality
                </Label>
                <Select value={exportMode} onValueChange={setExportMode}>
                  <SelectTrigger id={`${ids}-export-quality`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="high">High</SelectItem>
                    <SelectItem value="balanced">Balanced</SelectItem>
                    <SelectItem value="small">Small</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-vcodec`} className="text-[10px]">
                  Video codec
                </Label>
                <Select value={videoCodec} onValueChange={setVideoCodec}>
                  <SelectTrigger id={`${ids}-export-vcodec`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="h264">H.264</SelectItem>
                    <SelectItem value="hevc">H.265 / HEVC</SelectItem>
                    <SelectItem value="vp9">VP9</SelectItem>
                    <SelectItem value="av1">AV1</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-acodec`} className="text-[10px]">
                  Audio codec
                </Label>
                <Select value={audioCodec} onValueChange={setAudioCodec}>
                  <SelectTrigger id={`${ids}-export-acodec`} className="h-8 text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value="aac">AAC</SelectItem>
                    <SelectItem value="opus">Opus</SelectItem>
                    <SelectItem value="mp3">MP3</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-width`} className="text-[10px]">
                  Width
                </Label>
                <Input
                  id={`${ids}-export-width`}
                  type="number"
                  value={exportWidth}
                  onChange={(event) => setExportWidth(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-height`} className="text-[10px]">
                  Height
                </Label>
                <Input
                  id={`${ids}-export-height`}
                  type="number"
                  value={exportHeight}
                  onChange={(event) => setExportHeight(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-export-fps`} className="text-[10px]">
                  FPS
                </Label>
                <Input
                  id={`${ids}-export-fps`}
                  type="number"
                  value={exportFps}
                  onChange={(event) => setExportFps(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
            </div>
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
                <Label htmlFor={`${ids}-outdir`} className="text-[11px]">
                  Subfolder
                </Label>
                <Input
                  id={`${ids}-outdir`}
                  value={outputDirectory}
                  onChange={(event) => setOutputDirectory(event.target.value)}
                  className="h-8 text-xs"
                />
              </div>
            </div>
          </div>
        </aside>
      </div>

      <section className="mt-5 rounded-lg border border-border/70 bg-card/40 p-3" aria-label="Video timeline">
        <div className="flex flex-wrap items-end justify-between gap-2">
          <div>
            <p className="mono-label">Timeline</p>
            <p className="mt-1 text-xs text-muted-foreground">
              Drag clips to move them, drag the right edge to trim, click the ruler to seek, and press Delete in the inspector to remove.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={addTextOverlay}>
              <Type /> Text
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={addSubtitleFromSelected}>
              <Type /> Subtitle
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
            <div className="flex border-b border-border/50">
              <div className="sticky left-0 z-20 flex w-[150px] shrink-0 items-center border-r border-border/60 bg-card/95 px-2 py-2 text-[11px] font-medium">
                Video
              </div>
              <div className="relative h-16 flex-1 overflow-hidden" style={{ width: timelineWidth, minWidth: timelineWidth }}>
                {project.clips.map((clip) => (
                  <div
                    key={clip.id}
                    className="absolute top-3 h-10"
                    style={{ left: clip.timelineStart * zoom, width: Math.max(12, clip.duration * zoom) }}
                  >
                    <button
                      type="button"
                      onPointerDown={(event) => startDrag(event, { kind: "video", id: clip.id }, "move")}
                      onClick={() => setSelection({ kind: "video", id: clip.id })}
                      aria-pressed={selection?.kind === "video" && selection.id === clip.id}
                      className={`block h-full w-full overflow-hidden rounded-md border px-1.5 text-left text-[10px] ${selection?.kind === "video" && selection.id === clip.id ? "border-brand bg-brand/25" : "border-brand/30 bg-brand/10"}`}
                    >
                      <span className="block truncate">{clip.title || "Video clip"}</span>
                      <span className="mt-0.5 block truncate font-mono text-[9px] text-muted-foreground">
                        {clip.sourceStart.toFixed(1)}s · {clip.speed}×
                      </span>
                    </button>
                    <button
                      type="button"
                      onPointerDown={(event) => startDrag(event, { kind: "video", id: clip.id }, "resize")}
                      className="absolute -right-1 top-0 h-full w-2 cursor-ew-resize"
                      aria-label="Trim video clip"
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
            {project.audioTracks.map((track) => (
              <div key={track.id} className="flex border-b border-border/50">
                <div
                  className={`sticky left-0 z-20 w-[150px] shrink-0 border-r border-border/60 bg-card/95 px-2 py-2 ${track.id === activeTrack?.id ? "bg-brand/[0.05]" : ""}`}
                >
                  <button
                    type="button"
                    className="block w-full truncate text-left text-[11px] font-medium"
                    onClick={() => setActiveTrackId(track.id)}
                  >
                    {track.name}
                  </button>
                  <div className="mt-1 flex items-center gap-1">
                    <button
                      type="button"
                      className={`rounded px-1 text-[9px] ${track.muted ? "bg-warning/20 text-warning" : "text-muted-foreground"}`}
                      onClick={() => updateAudioTrack(track.id, { muted: !track.muted })}
                    >
                      M
                    </button>
                    <button
                      type="button"
                      className={`rounded px-1 text-[9px] ${track.solo ? "bg-brand/20 text-brand" : "text-muted-foreground"}`}
                      onClick={() => updateAudioTrack(track.id, { solo: !track.solo })}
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
                        onPointerDown={(event) => startDrag(event, { kind: "audio", trackId: track.id, id: clip.id }, "move")}
                        onClick={() => setSelection({ kind: "audio", trackId: track.id, id: clip.id })}
                        aria-pressed={selection?.kind === "audio" && selection.id === clip.id}
                        className={`block h-full w-full overflow-hidden rounded-md border px-1.5 text-left text-[10px] ${selection?.kind === "audio" && selection.id === clip.id ? "border-brand bg-brand/25" : "border-brand/30 bg-brand/10"}`}
                      >
                        <span className="block truncate">{clip.title || "Audio clip"}</span>
                        <span className="mt-0.5 block truncate font-mono text-[9px] text-muted-foreground">
                          {clip.sourceStart.toFixed(1)}s · {clip.speed}×
                        </span>
                      </button>
                      <button
                        type="button"
                        onPointerDown={(event) => startDrag(event, { kind: "audio", trackId: track.id, id: clip.id }, "resize")}
                        className="absolute -right-1 top-0 h-full w-2 cursor-ew-resize"
                        aria-label="Trim audio clip"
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
            ))}
            <div className="flex border-b border-border/50">
              <div className="sticky left-0 z-20 flex w-[150px] shrink-0 items-center border-r border-border/60 bg-card/95 px-2 py-2 text-[11px] font-medium">
                Overlays
              </div>
              <div className="relative h-12 flex-1 overflow-hidden" style={{ width: timelineWidth, minWidth: timelineWidth }}>
                {project.overlays.map((overlay) => (
                  <div
                    key={overlay.id}
                    className="absolute top-3 h-6"
                    style={{ left: overlay.start * zoom, width: Math.max(10, overlay.duration * zoom) }}
                  >
                    <button
                      type="button"
                      onPointerDown={(event) => startDrag(event, { kind: "overlay", id: overlay.id }, "move")}
                      onClick={() => setSelection({ kind: "overlay", id: overlay.id })}
                      aria-pressed={selection?.kind === "overlay" && selection.id === overlay.id}
                      className={`block h-full w-full overflow-hidden rounded border px-1 text-left text-[9px] ${selection?.kind === "overlay" && selection.id === overlay.id ? "border-brand bg-brand/25" : "border-border bg-background/50"}`}
                    >
                      <span className="block truncate">{overlay.kind === "text" ? overlay.text || "Text" : "Image"}</span>
                    </button>
                  </div>
                ))}
              </div>
            </div>
            <div className="flex">
              <div className="sticky left-0 z-20 flex w-[150px] shrink-0 items-center border-r border-border/60 bg-card/95 px-2 py-2 text-[11px] font-medium">
                Subtitles
              </div>
              <div className="relative h-12 flex-1 overflow-hidden" style={{ width: timelineWidth, minWidth: timelineWidth }}>
                {project.subtitles.map((subtitle) => (
                  <div
                    key={subtitle.id}
                    className="absolute top-3 h-6"
                    style={{ left: subtitle.start * zoom, width: Math.max(10, subtitle.duration * zoom) }}
                  >
                    <button
                      type="button"
                      onPointerDown={(event) => startDrag(event, { kind: "subtitle", id: subtitle.id }, "move")}
                      onClick={() => setSelection({ kind: "subtitle", id: subtitle.id })}
                      aria-pressed={selection?.kind === "subtitle" && selection.id === subtitle.id}
                      className={`block h-full w-full overflow-hidden rounded border px-1 text-left text-[9px] ${selection?.kind === "subtitle" && selection.id === subtitle.id ? "border-brand bg-brand/25" : "border-border bg-background/50"}`}
                    >
                      <span className="block truncate">Subtitles {subtitle.subtitleIndex + 1}</span>
                    </button>
                  </div>
                ))}
              </div>
            </div>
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
