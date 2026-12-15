import * as React from "react";
import { useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ArrowUpRight, Clock3, Link2, ListMusic, Loader2, RefreshCcw, Trash2, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, proxyImage } from "@/api";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { usePlaylist, usePlaylists, useProfiles } from "@/hooks/use-api";
import { extractUrls } from "@/lib/urls";
import { formatDateTime, timeAgo, timeUntil } from "@/lib/format";
import { useReview } from "@/providers/review";
import type { Playlist, SyncRun } from "@/types";

function intervalLabel(minutes: number): string {
  if (!minutes) return "Not scheduled";
  if (minutes < 60) return `Every ${minutes} min`;
  if (minutes % 1440 === 0) return `Every ${minutes / 1440} day${minutes / 1440 === 1 ? "" : "s"}`;
  if (minutes % 60 === 0) return `Every ${minutes / 60} hour${minutes / 60 === 1 ? "" : "s"}`;
  return `Every ${minutes} min`;
}

function triggerLabel(trigger: string): string {
  if (trigger === "auto") return "Automatic";
  if (trigger === "manual") return "Manual";
  return trigger || "Manual";
}

function SyncRunList({ runs }: { runs: SyncRun[] | undefined }) {
  if (!runs || runs.length === 0)
    return <p className="text-xs text-muted-foreground">No sync history yet. Run a sync to see results here.</p>;
  return (
    <ul className="divide-y divide-border/60 overflow-hidden rounded-md border border-border/70">
      {runs.slice(0, 8).map((run) => (
        <li key={run.id} className="flex items-start justify-between gap-3 px-3 py-2.5 text-xs">
          <div className="min-w-0">
            <p className="flex flex-wrap items-center gap-1.5">
              <Badge variant={run.status === "success" ? "success" : run.status === "failed" ? "destructive" : "outline"}>
                {run.status === "success" ? "Synced" : run.status === "failed" ? "Failed" : run.status}
              </Badge>
              <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                {triggerLabel(run.trigger)} · {formatDateTime(run.startedAt)}
              </span>
            </p>
            <p className="mt-1 text-muted-foreground">
              {run.newItems} new · {run.queued} queued
              {run.error ? ` · ${run.error}` : run.details ? ` · ${run.details}` : ""}
            </p>
          </div>
        </li>
      ))}
    </ul>
  );
}

export default function PlaylistsPage() {
  const queryClient = useQueryClient();
  const { openReview } = useReview();
  const [searchParams, setSearchParams] = useSearchParams();
  const { data, isLoading, isError, refetch } = usePlaylists();
  const { data: profilesData } = useProfiles();
  const [url, setUrl] = React.useState("");
  const [busyId, setBusyId] = React.useState<string | null>(null);
  const [selectedId, setSelectedId] = React.useState<string | null>(() => searchParams.get("playlist"));
  const playlists = data?.items ?? [];
  const profiles = profilesData?.items ?? [];

  React.useEffect(() => {
    const linked = searchParams.get("playlist");
    if (linked && linked !== selectedId) setSelectedId(linked);
  }, [searchParams, selectedId]);

  const openPlaylist = (id: string) => {
    setSelectedId(id);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set("playlist", id);
        return next;
      },
      { replace: true },
    );
  };
  const closePlaylist = () => {
    setSelectedId(null);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.delete("playlist");
        return next;
      },
      { replace: true },
    );
  };

  const analyze = (event: React.FormEvent) => {
    event.preventDefault();
    if (!extractUrls(url).length) {
      toast.error("Paste a playlist link to continue", { description: "For example: https://www.youtube.com/playlist?list=…" });
      return;
    }
    const text = url;
    setUrl("");
    openReview(text);
  };

  const reviewPlaylist = (playlist: Playlist) => {
    openReview(playlist.url);
  };

  const syncNow = async (playlist: Playlist) => {
    setBusyId(playlist.id);
    try {
      const run = await api.playlists.sync(playlist.id, playlist.autoDownloadNew);
      toast.success("Playlist sync finished", {
        description: `${run.newItems} new video${run.newItems === 1 ? "" : "s"} found · ${run.queued} queued${run.details ? ` · ${run.details}` : ""}`,
      });
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      await queryClient.invalidateQueries({ queryKey: ["playlist", playlist.id] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      toast.error("Playlist sync failed", {
        description:
          error instanceof ApiError
            ? `${error.message}${error.recommendation ? ` ${error.recommendation}` : ""}`
            : "The daemon didn't respond.",
      });
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      await queryClient.invalidateQueries({ queryKey: ["playlist", playlist.id] });
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Automation"
        title="Playlists"
        description="Save playlists you care about, review their videos before downloading, and let the daemon check for new uploads on a schedule."
      />

      <form onSubmit={analyze} className="mb-6 rounded-lg border border-border/70 bg-card/50 p-4">
        <Label htmlFor="playlist-review-url" className="text-xs font-medium">
          Review a playlist link
        </Label>
        <div className="mt-2 flex flex-col gap-2 sm:flex-row">
          <div className="relative min-w-0 flex-1">
            <Link2
              className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id="playlist-review-url"
              value={url}
              onChange={(event) => setUrl(event.target.value)}
              placeholder="Paste a YouTube playlist URL to preview its videos"
              className="pl-9"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
          </div>
          <Button type="submit" variant="outline">
            Review playlist
          </Button>
        </div>
        <p className="mt-2 text-[11px] leading-relaxed text-muted-foreground">
          Reviewing a playlist lets you select videos and formats, then save it for scheduled checks. A saved playlist is what powers
          automatic sync.
        </p>
      </form>

      {isError ? (
        <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> Saved playlists couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : isLoading ? (
        <div className="grid gap-3 xl:grid-cols-2">
          {[0, 1].map((index) => (
            <div key={index} className="skeleton h-48 rounded-lg" />
          ))}
        </div>
      ) : playlists.length === 0 ? (
        <EmptyState
          icon={ListMusic}
          title="No playlists saved yet"
          description="Paste a playlist link above and choose Save playlist in the review. Saved playlists can check for new uploads automatically and queue only the videos you haven't downloaded."
        />
      ) : (
        <div className="grid gap-3 xl:grid-cols-2">
          {playlists.map((playlist) => {
            const profile = profiles.find((item) => item.id === playlist.profileId);
            return (
              <article key={playlist.id} className="flex flex-col rounded-lg border border-border/70 bg-card/50 p-4">
                <div className="flex gap-4">
                  <div className="w-32 shrink-0 sm:w-40">
                    <Thumbnail src={proxyImage(playlist.thumbnail)} alt="" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      {playlist.autoSync ? <Badge variant="brand">Auto sync</Badge> : <Badge variant="outline">Manual</Badge>}
                      {playlist.autoDownloadNew && <Badge variant="success">Auto download new</Badge>}
                      {playlist.lastSyncStatus === "failed" && <Badge variant="destructive">Last sync failed</Badge>}
                    </div>
                    <h2 className="mt-1.5 line-clamp-2 font-display text-base font-semibold leading-snug tracking-[-0.015em]">
                      {playlist.title}
                    </h2>
                    <p className="mt-1 truncate text-xs text-muted-foreground">{playlist.uploader || "Unknown creator"}</p>
                    <p className="mt-2 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                      {playlist.itemCount} videos{profile ? ` · ${profile.name}` : ""}
                    </p>
                  </div>
                </div>
                <div className="mt-3 flex flex-wrap gap-1.5">
                  {playlist.lastSyncError && (
                    <Badge variant="destructive" className="normal-case tracking-normal">
                      <TriangleAlert className="size-3" />
                      {playlist.lastSyncError}
                    </Badge>
                  )}
                </div>
                <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                  <span className="inline-flex items-center gap-1">
                    <Clock3 className="size-3" /> {playlist.autoSync ? intervalLabel(playlist.syncIntervalMinutes) : "Sync off"}
                  </span>
                  <span>Last {timeAgo(playlist.lastSyncedAt)}</span>
                  {playlist.autoSync && <span>Next {timeUntil(playlist.nextSyncAt)}</span>}
                </div>
                <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3">
                  <div className="flex flex-wrap gap-2">
                    <Button type="button" variant="outline" size="sm" onClick={() => reviewPlaylist(playlist)}>
                      Review &amp; download
                    </Button>
                    <Button type="button" variant="ghost" size="sm" onClick={() => openPlaylist(playlist.id)}>
                      Manage sync
                    </Button>
                  </div>
                  <Button type="button" variant="ghost" size="sm" onClick={() => void syncNow(playlist)} disabled={busyId === playlist.id}>
                    {busyId === playlist.id ? <Loader2 className="animate-spin" /> : <RefreshCcw />}
                    {busyId === playlist.id ? "Syncing…" : "Sync now"}
                  </Button>
                </div>
              </article>
            );
          })}
        </div>
      )}

      <p className="mt-5 text-xs leading-relaxed text-muted-foreground">
        Need a new playlist? Paste its link above. You can also save one from any playlist review. Automatic checks run while the daemon is
        running, even if this app window is closed.
      </p>

      <PlaylistDetailDialog playlistId={selectedId} onClose={closePlaylist} />
    </div>
  );
}

function PlaylistDetailDialog({ playlistId, onClose }: { playlistId: string | null; onClose: () => void }) {
  const query = usePlaylist(playlistId ?? undefined);
  return (
    <Dialog
      open={Boolean(playlistId)}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-w-2xl">
        {query.isLoading && (
          <>
            <DialogTitle className="sr-only">Loading playlist</DialogTitle>
            <DialogDescription className="sr-only">Loading playlist details and sync history.</DialogDescription>
            <div className="space-y-3">
              <div className="skeleton h-6 w-2/3 rounded" />
              <div className="skeleton h-24 rounded-lg" />
            </div>
          </>
        )}
        {query.isError && (
          <>
            <DialogTitle>Couldn't load that playlist</DialogTitle>
            <DialogDescription>It may have been removed. Close this dialog and refresh your playlists.</DialogDescription>
            <Button variant="outline" onClick={onClose}>
              Close
            </Button>
          </>
        )}
        {query.data && <PlaylistDetailContent key={query.data.id} playlist={query.data} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  );
}

function PlaylistDetailContent({ playlist, onClose }: { playlist: Playlist; onClose: () => void }) {
  const queryClient = useQueryClient();
  const { openReview } = useReview();
  const { data: profilesData } = useProfiles();
  const profiles = profilesData?.items ?? [];
  const [autoSync, setAutoSync] = React.useState(playlist.autoSync);
  const [autoDownloadNew, setAutoDownloadNew] = React.useState(playlist.autoDownloadNew);
  const [intervalMinutes, setIntervalMinutes] = React.useState(String(playlist.syncIntervalMinutes || 360));
  const [profileId, setProfileId] = React.useState(playlist.profileId || "");
  const [busy, setBusy] = React.useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = React.useState(false);
  const [syncError, setSyncError] = React.useState<string | null>(null);

  const save = async () => {
    setBusy("save");
    try {
      await api.playlists.update(playlist.id, { autoSync, autoDownloadNew, syncIntervalMinutes: Number(intervalMinutes), profileId });
      toast.success("Playlist settings saved");
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      await queryClient.invalidateQueries({ queryKey: ["playlist", playlist.id] });
    } catch (error) {
      toast.error("Couldn't save playlist settings", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const syncNow = async () => {
    setBusy("sync");
    setSyncError(null);
    try {
      const run = await api.playlists.sync(playlist.id, autoDownloadNew);
      toast.success("Playlist sync finished", { description: `${run.newItems} new · ${run.queued} queued` });
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      await queryClient.invalidateQueries({ queryKey: ["playlist", playlist.id] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      const message =
        error instanceof ApiError
          ? `${error.message}${error.recommendation ? ` ${error.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setSyncError(message);
      toast.error("Playlist sync failed", { description: message });
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      await queryClient.invalidateQueries({ queryKey: ["playlist", playlist.id] });
    } finally {
      setBusy(null);
    }
  };

  const remove = async () => {
    setBusy("delete");
    try {
      await api.playlists.remove(playlist.id);
      toast.success("Playlist removed", { description: "Its local records were removed. Downloaded files stay in your library." });
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
      onClose();
    } catch (error) {
      toast.error("Couldn't remove the playlist", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const reviewVideos = () => {
    onClose();
    window.setTimeout(() => openReview(playlist.url), 140);
  };

  return (
    <div className="space-y-5">
      <DialogHeader className="pr-8">
        <div className="flex flex-wrap items-center gap-1.5">
          {playlist.autoSync ? <Badge variant="brand">Auto sync</Badge> : <Badge variant="outline">Manual sync</Badge>}
          {playlist.autoDownloadNew && <Badge variant="success">Auto download new</Badge>}
          {playlist.lastSyncStatus === "failed" && <Badge variant="destructive">Last sync failed</Badge>}
        </div>
        <DialogTitle className="mt-2 text-xl leading-tight">{playlist.title}</DialogTitle>
        <DialogDescription>
          {playlist.uploader || "Unknown creator"} · {playlist.itemCount} videos · last synced {timeAgo(playlist.lastSyncedAt)}
        </DialogDescription>
      </DialogHeader>

      <div className="rounded-lg border border-border/70 bg-muted/20 p-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <p className="text-sm font-medium">Sync settings</p>
            <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">
              Automatic sync compares the remote playlist with your local copy and only queues videos it hasn't seen before.
            </p>
          </div>
          <Button type="button" variant="outline" size="sm" onClick={reviewVideos}>
            <ListMusic /> Review videos
          </Button>
        </div>
        <div className="mt-4 grid gap-4 sm:grid-cols-2">
          <div className="flex items-center justify-between gap-3 rounded-md border border-border/70 bg-background/40 px-3 py-2.5 sm:col-span-2">
            <div>
              <Label htmlFor="playlist-auto-sync" className="text-[13px]">
                Check for new videos automatically
              </Label>
              <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                The daemon runs checks on its own while it is running.
              </p>
            </div>
            <Switch id="playlist-auto-sync" checked={autoSync} onCheckedChange={setAutoSync} />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="playlist-interval">Check interval (minutes)</Label>
            <Input
              id="playlist-interval"
              type="number"
              min={5}
              max={10080}
              value={intervalMinutes}
              onChange={(event) => setIntervalMinutes(event.target.value)}
              disabled={!autoSync}
            />
            <p className="text-[11px] text-muted-foreground">{intervalLabel(Number(intervalMinutes) || 360)} · minimum 5 minutes.</p>
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="playlist-profile">Profile for new downloads</Label>
            <Select value={profileId || "__default__"} onValueChange={(value) => setProfileId(value === "__default__" ? "" : value)}>
              <SelectTrigger id="playlist-profile">
                <SelectValue placeholder="Use the default profile" />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="__default__">Use the default profile</SelectItem>
                {profiles.map((profile) => (
                  <SelectItem key={profile.id} value={profile.id}>
                    {profile.name}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center justify-between gap-3 rounded-md border border-border/70 bg-background/40 px-3 py-2.5 sm:col-span-2">
            <div>
              <Label htmlFor="playlist-auto-download" className="text-[13px]">
                Download newly discovered videos
              </Label>
              <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                They're added to the queue with the selected profile. Videos already in your library are skipped.
              </p>
            </div>
            <Switch id="playlist-auto-download" checked={autoDownloadNew} onCheckedChange={setAutoDownloadNew} />
          </div>
        </div>
        <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-border/60 pt-3">
          <Button type="button" size="sm" onClick={() => void save()} disabled={busy !== null}>
            {busy === "save" && <Loader2 className="animate-spin" />} Save settings
          </Button>
          <Button type="button" variant="outline" size="sm" onClick={() => void syncNow()} disabled={busy !== null}>
            {busy === "sync" ? <Loader2 className="animate-spin" /> : <RefreshCcw />} {busy === "sync" ? "Syncing…" : "Sync now"}
          </Button>
        </div>
        {syncError && (
          <p
            role="alert"
            className="mt-3 rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground"
          >
            {syncError}
          </p>
        )}
      </div>

      <div>
        <h3 className="mono-label mb-2">Sync history</h3>
        <SyncRunList runs={playlist.syncRuns} />
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border/70 pt-4">
        {confirmDelete ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs text-muted-foreground">Remove the saved playlist? Downloaded files stay in your library.</span>
            <Button type="button" variant="destructive" size="sm" onClick={() => void remove()} disabled={busy !== null}>
              {busy === "delete" ? <Loader2 className="animate-spin" /> : <Trash2 />} Remove playlist
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={() => setConfirmDelete(false)} disabled={busy !== null}>
              Cancel
            </Button>
          </div>
        ) : (
          <>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-destructive hover:bg-destructive/10 hover:text-destructive"
              onClick={() => setConfirmDelete(true)}
            >
              <Trash2 /> Remove playlist
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={onClose}>
              <ArrowUpRight /> Close
            </Button>
          </>
        )}
      </div>
    </div>
  );
}
