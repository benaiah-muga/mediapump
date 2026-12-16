import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { AlertTriangle, Copy, ExternalLink, FolderOpen, Loader2, PlayCircle, Save, Star, Trash2 } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryStreamUrl, librarySubtitleUrl, libraryThumbnailUrl } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Textarea } from "@/components/ui/textarea";
import { Thumbnail } from "@/components/thumbnail";
import { useCollections, useLibraryItem } from "@/hooks/use-api";
import { formatBytes, formatDateTime, formatDuration } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { Collection, LibraryFile } from "@/types";

interface LibraryDetailDialogProps {
  fileId: string | null;
  onOpenChange: (open: boolean) => void;
}

function relativeToRoot(file: LibraryFile): string {
  const root = file.root.replace(/[\\/]+$/, "");
  if (!root || !file.path.startsWith(root)) return file.path.split(/[\\/]/).pop() ?? "";
  return file.path.slice(root.length).replace(/^[\\/]+/, "");
}

function fileKind(file: LibraryFile): "video" | "audio" | "image" {
  if (file.kind === "video" || file.kind === "audio" || file.kind === "image") return file.kind;
  const container = (file.container ?? "").toLowerCase();
  if (["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico"].includes(container)) return "image";
  if (["mp3", "m4a", "opus", "flac", "wav", "ogg", "aac"].includes(container) && !file.width) return "audio";
  return "video";
}

export function LibraryDetailDialog({ fileId, onOpenChange }: LibraryDetailDialogProps) {
  const fileQuery = useLibraryItem(fileId ?? undefined);
  const collectionsQuery = useCollections();
  const loading = fileQuery.isLoading || collectionsQuery.isLoading;

  return (
    <Dialog open={Boolean(fileId)} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-4xl">
        {loading && (
          <>
            <DialogTitle className="sr-only">Loading media</DialogTitle>
            <DialogDescription className="sr-only">Loading the selected library item and collections.</DialogDescription>
            <div className="space-y-3">
              <div className="skeleton h-5 w-2/3 rounded" />
              <div className="skeleton aspect-video w-full rounded-lg" />
              <div className="skeleton h-24 w-full rounded-lg" />
            </div>
          </>
        )}
        {!loading && (fileQuery.isError || collectionsQuery.isError) && (
          <>
            <DialogTitle>Couldn't open that item</DialogTitle>
            <DialogDescription>The library record may have been removed. Close this dialog and refresh the library.</DialogDescription>
            <Button variant="outline" onClick={() => onOpenChange(false)}>
              Close
            </Button>
          </>
        )}
        {!loading && fileQuery.data && collectionsQuery.data && (
          <LibraryDetailContent
            key={fileQuery.data.id}
            file={fileQuery.data}
            collections={collectionsQuery.data.items}
            onClose={() => onOpenChange(false)}
          />
        )}
      </DialogContent>
    </Dialog>
  );
}

const SPEEDS = ["0.5", "0.75", "1", "1.25", "1.5", "1.75", "2"];

function LibraryDetailContent({ file, collections, onClose }: { file: LibraryFile; collections: Collection[]; onClose: () => void }) {
  const queryClient = useQueryClient();
  const mediaRef = React.useRef<HTMLMediaElement | null>(null);
  const lastSavedRef = React.useRef(0);
  const resumedRef = React.useRef(false);
  const captionRef = React.useRef<string>("off");
  const [mediaError, setMediaError] = React.useState(false);
  const [speed, setSpeed] = React.useState("1");
  const [captions, setCaptions] = React.useState("off");
  const [title, setTitle] = React.useState(file.title);
  const [description, setDescription] = React.useState(file.description ?? "");
  const [category, setCategory] = React.useState(file.category ?? "");
  const [tags, setTags] = React.useState(file.tags.join(", "));
  const [favorite, setFavorite] = React.useState(file.favorite);
  const [collectionIds, setCollectionIds] = React.useState<Set<string>>(
    () => new Set(collections.filter((collection) => file.collections?.includes(collection.name)).map((collection) => collection.id)),
  );
  const [busy, setBusy] = React.useState<string | null>(null);
  const [confirm, setConfirm] = React.useState<"record" | "file" | null>(null);
  const kind = fileKind(file);
  const video = kind === "video";
  const image = kind === "image";
  const rel = relativeToRoot(file);
  const subtitleTracks = file.subtitleFiles ?? [];

  const applyCaptions = React.useCallback((value: string) => {
    const media = mediaRef.current;
    if (!(media instanceof HTMLVideoElement)) return;
    for (let index = 0; index < media.textTracks.length; index += 1) {
      media.textTracks[index].mode = value === String(index) ? "showing" : "disabled";
    }
  }, []);

  React.useEffect(() => {
    captionRef.current = captions;
    applyCaptions(captions);
  }, [captions, applyCaptions]);

  React.useEffect(() => {
    if (mediaRef.current) mediaRef.current.playbackRate = Number(speed);
  }, [speed]);

  const applySpeed = (value: string) => {
    setSpeed(value);
    if (mediaRef.current) mediaRef.current.playbackRate = Number(value);
  };

  const persistProgress = async (force = false) => {
    const media = mediaRef.current;
    if (!media || !media.duration || !Number.isFinite(media.duration)) return;
    const now = Date.now();
    if (!force && now - lastSavedRef.current < 5000) return;
    lastSavedRef.current = now;
    try {
      await api.library.watch(file.id, media.currentTime, media.ended || undefined);
    } catch {
      // Saving watch progress is best-effort; it should never interrupt playback.
    }
  };

  const handleLoadedMetadata = () => {
    const media = mediaRef.current;
    if (!media) return;
    if (!resumedRef.current) {
      resumedRef.current = true;
      if (file.watchPosition > 5 && file.duration > 0 && file.watchPosition < file.duration - 5) {
        media.currentTime = file.watchPosition;
      }
    }
    media.playbackRate = Number(speed);
    applyCaptions(captionRef.current);
  };

  const handleEnded = () => {
    const media = mediaRef.current;
    void api.library
      .watch(file.id, media?.duration || file.duration || 0, true)
      .then(() => {
        void queryClient.invalidateQueries({ queryKey: ["library"] });
      })
      .catch(() => undefined);
  };

  const openNative = async (mode: "open" | "reveal") => {
    if (!rel) {
      toast.error("The file path can't be resolved.");
      return;
    }
    setBusy(mode);
    try {
      await api.files.open(file.root, rel, mode);
    } catch (error) {
      toast.error("The system couldn't open that item", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const saveMetadata = async () => {
    if (!title.trim()) {
      toast.error("Title cannot be empty.");
      return;
    }
    setBusy("save");
    try {
      const cleanedTags = tags
        .split(",")
        .map((tag) => tag.trim())
        .filter(Boolean);
      await api.library.update(file.id, {
        title: title.trim(),
        description: description.trim(),
        category: category.trim(),
        tags: cleanedTags,
        favorite,
        collectionIds: [...collectionIds],
      });
      toast.success("Library details saved");
      await queryClient.invalidateQueries({ queryKey: ["library"] });
    } catch (error) {
      toast.error("Couldn't save those details", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const remove = async (deleteFile: boolean) => {
    setBusy(deleteFile ? "delete-file" : "remove-record");
    try {
      await api.library.remove(file.id, deleteFile);
      toast.success(deleteFile ? "File deleted" : "Removed from library", {
        description: deleteFile
          ? "The media file was deleted from disk. Other library records are untouched."
          : "The file is still on disk and can be re-imported by reconciling.",
      });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["storage"] });
      onClose();
    } catch (error) {
      toast.error("Couldn't remove that item", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const poster = libraryThumbnailUrl(file.id, file.updatedAt);
  const tagsList = file.tags ?? [];

  return (
    <div className="space-y-5">
      <DialogHeader className="pr-8">
        <div className="flex flex-wrap items-center gap-2">
          <Badge variant={video ? "secondary" : "outline"}>{image ? "Image" : video ? "Video" : "Audio"}</Badge>
          {file.favorite && (
            <Badge variant="brand">
              <Star className="size-3" /> Favorite
            </Badge>
          )}
          {file.missing && <Badge variant="destructive">File missing</Badge>}
          {(file.duplicateCount ?? 0) > 1 && <Badge variant="warning">Duplicate ×{file.duplicateCount}</Badge>}
          {file.watched && <Badge variant="success">Watched</Badge>}
        </div>
        <DialogTitle className="mt-2 text-xl leading-tight sm:text-2xl">{file.title}</DialogTitle>
        <DialogDescription>
          {file.channel || "Unknown creator"} · added {formatDateTime(file.downloadedAt)}
        </DialogDescription>
      </DialogHeader>

      {file.missing ? (
        <div className="flex items-start gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] p-4 text-sm">
          <AlertTriangle className="mt-0.5 size-4 shrink-0 text-destructive" />
          <div>
            <p className="font-medium text-foreground">The media file is missing from disk</p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              It may have been moved outside Mediapump. Put it back at its original location and reconcile the library, or remove this
              record.
            </p>
            <code className="mt-2 block break-all font-mono text-[10px] text-muted-foreground">{file.path}</code>
          </div>
        </div>
      ) : mediaError ? (
        <div className="flex items-start gap-3 rounded-lg border border-warning/30 bg-warning/[0.06] p-4">
          <AlertTriangle className="mt-0.5 size-4 shrink-0 text-warning" />
          <div className="min-w-0">
            <p className="text-sm font-medium text-foreground">
              {image ? "This image couldn't be displayed" : "This browser can't play this format"}
            </p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              {image
                ? "The image may be unavailable or use a format this browser doesn't support. Open it in your default app or edit it in Image Studio."
                : "The container or codecs may not be supported by your browser's media engine. Open it in your default player, or convert it to MP4 for in-app playback."}
            </p>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => void openNative("open")}>
                <ExternalLink /> Open in default player
              </Button>
              <Button asChild variant="outline" size="sm">
                <Link to={image ? `/studio/image?file=${file.id}` : `/converter?file=${file.id}`} onClick={onClose}>
                  {image ? "Edit in Image Studio" : "Convert to MP4"}
                </Link>
              </Button>
            </div>
          </div>
        </div>
      ) : (
        <div className="relative overflow-hidden rounded-lg border border-border/80 bg-black">
          {image ? (
            <img
              src={libraryStreamUrl(file.id)}
              alt={file.title}
              className="max-h-[70vh] w-full bg-black object-contain"
              onError={() => setMediaError(true)}
            />
          ) : video ? (
            <video
              ref={(node) => {
                mediaRef.current = node;
              }}
              src={libraryStreamUrl(file.id)}
              poster={poster || undefined}
              controls
              playsInline
              preload="metadata"
              width={1280}
              height={720}
              className="aspect-video w-full bg-black"
              onLoadedMetadata={handleLoadedMetadata}
              onTimeUpdate={() => void persistProgress()}
              onPause={() => void persistProgress(true)}
              onEnded={handleEnded}
              onError={() => setMediaError(true)}
            >
              {subtitleTracks.map((track, index) => (
                <track
                  key={`${track.language}-${index}`}
                  kind="subtitles"
                  src={librarySubtitleUrl(file.id, index)}
                  srcLang={track.language || "und"}
                  label={track.label || track.language || `Track ${index + 1}`}
                />
              ))}
            </video>
          ) : (
            <div className="flex flex-col items-center gap-3 bg-[radial-gradient(circle_at_top,hsl(var(--muted))_0,transparent_65%)] px-5 py-7">
              <Thumbnail src={poster} kind="audio" alt="" className="max-w-[220px]" />
              <audio
                ref={(node) => {
                  mediaRef.current = node;
                }}
                src={libraryStreamUrl(file.id)}
                controls
                preload="metadata"
                className="w-full max-w-xl"
                onLoadedMetadata={handleLoadedMetadata}
                onTimeUpdate={() => void persistProgress()}
                onPause={() => void persistProgress(true)}
                onEnded={handleEnded}
                onError={() => setMediaError(true)}
              />
            </div>
          )}
        </div>
      )}

      {!file.missing && (video || (!image && subtitleTracks.length > 0)) && (
        <div className="flex flex-wrap items-center gap-4 rounded-md border border-border/70 bg-muted/20 px-3 py-2.5">
          <div className="flex items-center gap-2">
            <Label htmlFor={`speed-${file.id}`} className="text-[11px] text-muted-foreground">
              Playback speed
            </Label>
            <Select value={speed} onValueChange={applySpeed}>
              <SelectTrigger id={`speed-${file.id}`} className="h-8 w-[84px] font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SPEEDS.map((value) => (
                  <SelectItem key={value} value={value}>
                    {value}×
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {video && subtitleTracks.length > 0 && (
            <div className="flex items-center gap-2">
              <Label htmlFor={`captions-${file.id}`} className="text-[11px] text-muted-foreground">
                Subtitles
              </Label>
              <Select value={captions} onValueChange={setCaptions}>
                <SelectTrigger id={`captions-${file.id}`} className="h-8 w-[170px] text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="off">Off</SelectItem>
                  {subtitleTracks.map((track, index) => (
                    <SelectItem key={`${track.language}-${index}`} value={String(index)}>
                      {track.label || track.language || `Track ${index + 1}`}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          {file.watchPosition > 5 && !file.watched && (
            <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
              Resumes at {formatDuration(file.watchPosition)}
            </span>
          )}
        </div>
      )}

      <div className="grid gap-5 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.05fr)]">
        <section aria-label="File details" className="space-y-3">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">About this file</h3>
          <dl className="grid grid-cols-[92px_minmax(0,1fr)] gap-x-3 gap-y-2 text-xs">
            <Detail label="Format" value={file.formatLabel || file.container?.toUpperCase() || "Unknown"} />
            <Detail
              label={image ? "Dimensions" : "Resolution"}
              value={
                file.width && file.height
                  ? `${file.width} × ${file.height}${file.fps && !image ? ` · ${file.fps.toFixed(2)} fps` : ""}`
                  : image
                    ? "Unknown"
                    : "Audio only"
              }
            />
            <Detail label="Codecs" value={image ? "Image" : [file.videoCodec, file.audioCodec].filter(Boolean).join(" / ") || "Unknown"} />
            {!image && <Detail label="Duration" value={formatDuration(file.duration)} />}
            <Detail label="Size" value={formatBytes(file.size)} />
            <Detail label="Added" value={formatDateTime(file.downloadedAt)} />
            {file.uploadDate && <Detail label="Uploaded" value={file.uploadDate} />}
            {file.playlistTitle && <Detail label="Playlist" value={file.playlistTitle} />}
          </dl>
          {tagsList.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {tagsList.map((tag) => (
                <Badge key={tag} variant="outline">
                  {tag}
                </Badge>
              ))}
            </div>
          )}
          <div className="rounded-md border border-border/70 bg-background/40 p-3">
            <div className="flex items-center justify-between gap-2">
              <p className="mono-label">File location</p>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 gap-1.5 px-2 text-xs"
                onClick={() => {
                  void navigator.clipboard?.writeText(file.path);
                  toast.success("Path copied");
                }}
              >
                <Copy className="size-3.5" /> Copy
              </Button>
            </div>
            <code className="mt-1.5 block break-all font-mono text-[10px] leading-relaxed text-muted-foreground">{file.path}</code>
            {file.sourceUrl && (
              <a
                href={file.sourceUrl}
                target="_blank"
                rel="noreferrer"
                className="mt-2 inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
              >
                <ExternalLink className="size-3.5" /> Source link
              </a>
            )}
          </div>
          <div className="flex flex-wrap gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void openNative("open")}
              disabled={file.missing || busy !== null}
            >
              <PlayCircle /> Open with system app
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              onClick={() => void openNative("reveal")}
              disabled={file.missing || busy !== null}
            >
              <FolderOpen /> Show in folder
            </Button>
            <Button asChild variant="ghost" size="sm">
              <Link to={image ? `/studio/image?file=${file.id}` : `/converter?file=${file.id}`} onClick={onClose}>
                {image ? "Edit in Image Studio" : "Convert…"}
              </Link>
            </Button>
          </div>
        </section>

        <section aria-label="Edit library details" className="space-y-4 rounded-lg border border-border/70 bg-muted/15 p-4">
          <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Organize</h3>
          <div className="space-y-1.5">
            <Label htmlFor={`title-${file.id}`}>Title</Label>
            <Input id={`title-${file.id}`} value={title} onChange={(event) => setTitle(event.target.value)} maxLength={500} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor={`description-${file.id}`}>Description</Label>
            <Textarea
              id={`description-${file.id}`}
              value={description}
              onChange={(event) => setDescription(event.target.value)}
              rows={2}
              className="min-h-[60px] text-xs"
              maxLength={10000}
              placeholder="Add your own notes"
            />
          </div>
          <div className="grid gap-4 sm:grid-cols-2">
            <div className="space-y-1.5">
              <Label htmlFor={`category-${file.id}`}>Category</Label>
              <Input
                id={`category-${file.id}`}
                value={category}
                onChange={(event) => setCategory(event.target.value)}
                maxLength={80}
                placeholder="e.g. Education"
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={`tags-${file.id}`}>Tags</Label>
              <Input
                id={`tags-${file.id}`}
                value={tags}
                onChange={(event) => setTags(event.target.value)}
                placeholder="typescript, lecture"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
              />
              <p className="text-[11px] text-muted-foreground">Separate tags with commas.</p>
            </div>
          </div>
          <div className="flex items-center justify-between rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
            <div className="flex items-center gap-2">
              <Star className={cn("size-4", favorite ? "fill-brand text-brand" : "text-muted-foreground")} aria-hidden="true" />
              <Label htmlFor={`favorite-${file.id}`} className="text-[13px]">
                Favorite
              </Label>
            </div>
            <Switch id={`favorite-${file.id}`} checked={favorite} onCheckedChange={setFavorite} />
          </div>
          <fieldset>
            <legend className="text-xs font-medium">Collections</legend>
            {collections.length === 0 ? (
              <p className="mt-1.5 text-[11px] leading-relaxed text-muted-foreground">
                No collections yet. Create one from the library filters, then assign files here.
              </p>
            ) : (
              <div className="mt-2 flex flex-wrap gap-x-4 gap-y-2">
                {collections.map((collection) => (
                  <label key={collection.id} className="flex cursor-pointer items-center gap-2 text-xs text-muted-foreground">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[hsl(var(--brand))]"
                      checked={collectionIds.has(collection.id)}
                      onChange={(event) => {
                        setCollectionIds((previous) => {
                          const next = new Set(previous);
                          if (event.target.checked) next.add(collection.id);
                          else next.delete(collection.id);
                          return next;
                        });
                      }}
                    />
                    {collection.name}
                  </label>
                ))}
              </div>
            )}
          </fieldset>
          <Button type="button" size="sm" onClick={() => void saveMetadata()} disabled={busy !== null}>
            {busy === "save" ? <Loader2 className="animate-spin" /> : <Save />}
            {busy === "save" ? "Saving…" : "Save details"}
          </Button>
        </section>
      </div>

      <div className="border-t border-border/70 pt-4">
        {confirm ? (
          <div className="rounded-lg border border-destructive/30 bg-destructive/[0.055] p-3">
            <p className="text-sm font-medium text-foreground">
              {confirm === "file" ? "Delete this file from disk?" : "Remove this item from the library?"}
            </p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              {confirm === "file"
                ? "The media file is permanently deleted from your download folder. This can't be undone."
                : "The media file stays on disk. You can bring it back later with Reconcile."}
            </p>
            <div className="mt-3 flex flex-wrap gap-2">
              <Button
                type="button"
                variant="destructive"
                size="sm"
                onClick={() => void remove(confirm === "file")}
                disabled={busy !== null}
              >
                {busy === "file" || busy === "remove-record" ? <Loader2 className="animate-spin" /> : <Trash2 />}
                {confirm === "file" ? "Delete file permanently" : "Remove from library"}
              </Button>
              <Button type="button" variant="outline" size="sm" onClick={() => setConfirm(null)} disabled={busy !== null}>
                Cancel
              </Button>
            </div>
          </div>
        ) : (
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="font-mono text-[9.5px] uppercase tracking-[0.12em] text-muted-foreground">
              File ID <span className="normal-case tracking-normal">{file.id.slice(0, 8)}</span>
            </p>
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="outline" size="sm" onClick={() => setConfirm("record")}>
                <Trash2 /> Remove from library
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                onClick={() => setConfirm("file")}
              >
                <Trash2 /> Delete file…
              </Button>
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

function Detail({ label, value }: { label: string; value: string }) {
  return (
    <>
      <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">{label}</dt>
      <dd className="min-w-0 break-words text-foreground/90">{value}</dd>
    </>
  );
}
