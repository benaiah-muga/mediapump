import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Captions, Download, Loader2, RefreshCcw, Search, Trash2, TriangleAlert, X } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, librarySubtitleUrl, libraryThumbnailUrl } from "@/api";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useDebouncedValue, useSubtitles } from "@/hooks/use-api";
import { formatBytes } from "@/lib/format";

interface DeleteTarget {
  fileId: string;
  index: number;
  label: string;
  title: string;
}

export default function SubtitlesPage() {
  const queryClient = useQueryClient();
  const { data, isLoading, isError, refetch } = useSubtitles();
  const [search, setSearch] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const [scanning, setScanning] = React.useState(false);
  const [deleting, setDeleting] = React.useState<DeleteTarget | null>(null);
  const [busy, setBusy] = React.useState(false);

  const query = debouncedSearch.trim().toLowerCase();
  const items = (data?.items ?? [])
    .map((file) => ({
      file,
      tracks: file.subtitleFiles
        .map((track, index) => ({ track, index }))
        .filter(({ track }) => {
          if (!query) return true;
          return (
            file.title.toLowerCase().includes(query) ||
            (file.channel ?? "").toLowerCase().includes(query) ||
            (track.language ?? "").toLowerCase().includes(query) ||
            (track.label ?? "").toLowerCase().includes(query)
          );
        }),
    }))
    .filter((entry) => entry.tracks.length > 0);

  const scan = async () => {
    setScanning(true);
    try {
      const result = await api.subtitles.scan();
      toast.success("Subtitle scan finished", {
        description: `${result.checked} files checked · ${result.tracks} tracks · ${result.updated} updated.`,
      });
      await queryClient.invalidateQueries({ queryKey: ["subtitles"] });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
    } catch (error) {
      toast.error("Couldn't scan for subtitles", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setScanning(false);
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setBusy(true);
    try {
      await api.subtitles.remove(deleting.fileId, deleting.index);
      toast.success("Subtitle removed", { description: `The ${deleting.label} sidecar file was deleted from disk.` });
      await queryClient.invalidateQueries({ queryKey: ["subtitles"] });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      setDeleting(null);
    } catch (error) {
      toast.error("Couldn't remove the subtitle", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Library"
        title="Subtitles"
        description="Subtitle sidecars detected beside your media. Download them for study or offline reading, or remove a track from both disk and the library record."
        actions={
          <Button variant="outline" onClick={() => void scan()} disabled={scanning}>
            {scanning ? <Loader2 className="animate-spin" /> : <RefreshCcw />} {scanning ? "Scanning…" : "Scan for subtitles"}
          </Button>
        }
      />

      <div className="mb-4 flex flex-col gap-3 rounded-lg border border-border/70 bg-card/40 p-3 sm:flex-row sm:items-end sm:p-4">
        <div className="min-w-0 flex-1 space-y-1.5">
          <label htmlFor="subtitle-search" className="text-[11px] font-medium text-muted-foreground">
            Search tracks
          </label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id="subtitle-search"
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder="Title, channel, language, or label"
              className="pl-8"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
          </div>
        </div>
        <div className="flex items-center gap-2">
          <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
            {data
              ? `${data.trackCount} track${data.trackCount === 1 ? "" : "s"} · ${data.total} file${data.total === 1 ? "" : "s"}`
              : "Loading tracks"}
          </span>
          {search && (
            <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => setSearch("")}>
              <X /> Clear
            </Button>
          )}
        </div>
      </div>

      {isError ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> Subtitles couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : isLoading ? (
        <div className="space-y-3">
          {[0, 1, 2].map((index) => (
            <div key={index} className="skeleton h-36 rounded-lg" />
          ))}
        </div>
      ) : (data?.items.length ?? 0) === 0 ? (
        <EmptyState
          icon={Captions}
          title="No subtitle sidecars in your library"
          description="Download subtitles when you render a video — choose Embed or Write subtitle files in the review's Output tab, or set it in the download profile. Existing .vtt and .srt files beside downloaded media are discovered automatically."
          action={
            <Button asChild variant="outline" size="sm">
              <Link to="/settings?tab=downloads">Subtitle defaults</Link>
            </Button>
          }
        />
      ) : items.length === 0 ? (
        <EmptyState
          compact
          icon={Search}
          title="No tracks match that search"
          description="Try a different language code, title, or channel."
          action={
            <Button variant="outline" size="sm" onClick={() => setSearch("")}>
              Clear search
            </Button>
          }
        />
      ) : (
        <div className="space-y-3">
          {items.map(({ file, tracks }) => (
            <article key={file.id} className="overflow-hidden rounded-lg border border-border/70 bg-card/50">
              <div className="flex items-center gap-3 border-b border-border/60 p-3 sm:p-4">
                <div className="w-24 shrink-0">
                  <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={file.width ? "video" : "audio"} alt="" />
                </div>
                <div className="min-w-0 flex-1">
                  <p className="line-clamp-2 text-sm font-medium leading-snug">{file.title}</p>
                  <p className="mt-1 truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                    {file.channel || "Unknown creator"} · {file.container?.toUpperCase()} · {file.subtitleFiles.length} track
                    {file.subtitleFiles.length === 1 ? "" : "s"}
                  </p>
                </div>
                <Button asChild variant="ghost" size="sm" className="shrink-0">
                  <Link to={`/library?file=${file.id}`}>Open library item</Link>
                </Button>
              </div>
              <ul className="divide-y divide-border/60">
                {tracks.map(({ track, index }) => {
                  const label = track.label || track.language || `Track ${index + 1}`;
                  return (
                    <li key={`${track.path ?? track.label}-${index}`} className="flex flex-wrap items-center gap-3 px-3 py-3 sm:px-4">
                      <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border/70 bg-muted/30 font-mono text-[9px] uppercase text-muted-foreground">
                        {track.language || "und"}
                      </span>
                      <div className="min-w-0 flex-1">
                        <p className="truncate text-[13px] font-medium">{label}</p>
                        <p className="mt-0.5 flex flex-wrap items-center gap-1.5 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                          <span>{track.format?.toUpperCase() || "VTT"}</span>
                          {track.size ? (
                            <>
                              <span>·</span>
                              <span>{formatBytes(track.size)}</span>
                            </>
                          ) : null}
                          {track.source && (
                            <>
                              <span>·</span>
                              <span>{track.source}</span>
                            </>
                          )}
                        </p>
                      </div>
                      <div className="flex items-center gap-1.5">
                        <Button asChild variant="outline" size="sm">
                          <a href={librarySubtitleUrl(file.id, index, true)} download>
                            <Download /> Download
                          </a>
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="iconSm"
                          aria-label={`Delete ${label}`}
                          className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
                          onClick={() => setDeleting({ fileId: file.id, index, label, title: file.title })}
                        >
                          <Trash2 />
                        </Button>
                      </div>
                    </li>
                  );
                })}
              </ul>
            </article>
          ))}
        </div>
      )}

      <div className="mt-5 rounded-lg border border-border/70 bg-muted/15 px-4 py-3 text-xs leading-relaxed text-muted-foreground">
        <p className="font-medium text-foreground/90">Sidecars vs. embedded tracks</p>
        <p className="mt-1">
          This page manages subtitle files stored beside your media. Tracks muxed inside an MKV or MP4 appear in the Library player's
          subtitle picker. If a download didn't request subtitles, you can create a new job with subtitles enabled — or use a profile that
          writes sidecars by default.
        </p>
      </div>

      <Dialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Delete subtitle track?</DialogTitle>
            <DialogDescription>
              {deleting
                ? `The ${deleting.label} subtitle file for “${deleting.title}” will be deleted from disk. The video itself stays untouched.`
                : ""}
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setDeleting(null)} disabled={busy}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" onClick={() => void remove()} disabled={busy}>
              {busy ? <Loader2 className="animate-spin" /> : <Trash2 />} Delete subtitle
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}
