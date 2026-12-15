import * as React from "react";
import { toast } from "sonner";
import { useQueryClient } from "@tanstack/react-query";
import {
  BookmarkPlus,
  Check,
  ChevronLeft,
  ChevronRight,
  Download,
  Inbox,
  Loader2,
  RadioTower,
  Search,
  SlidersHorizontal,
  X,
} from "lucide-react";
import { ApiError, api, proxyImage } from "@/api";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Thumbnail } from "@/components/thumbnail";
import { EmptyState } from "@/components/empty-state";
import { formatDate, formatDuration } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { CreateJobInput, DownloadProfile, MediaInfo, PlaylistEntry, Settings } from "@/types";

const PAGE_SIZE = 25;

function entryKey(entry: PlaylistEntry): string {
  return entry.id || entry.url;
}

function isUnavailable(entry: PlaylistEntry): boolean {
  return !entry.url || entry.downloaded || entry.queued;
}

type SortKey = "position" | "title" | "date" | "duration";

interface CollectionReviewProps {
  info: MediaInfo;
  settings: Settings;
  profiles: DownloadProfile[];
}

export function CollectionReview({ info, settings, profiles }: CollectionReviewProps) {
  const queryClient = useQueryClient();
  const ids = React.useId();
  const isPlaylist = info.type === "playlist";
  const entries = React.useMemo(() => info.entries ?? [], [info.entries]);
  const [profileId, setProfileId] = React.useState(settings.downloads.defaultProfileId);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [queuedLocally, setQueuedLocally] = React.useState<Set<string>>(new Set());
  const [search, setSearch] = React.useState("");
  const [hideDone, setHideDone] = React.useState(true);
  const [minMinutes, setMinMinutes] = React.useState("");
  const [maxMinutes, setMaxMinutes] = React.useState("");
  const [afterDate, setAfterDate] = React.useState("");
  const [sort, setSort] = React.useState<SortKey>("position");
  const [rangeFrom, setRangeFrom] = React.useState("");
  const [rangeTo, setRangeTo] = React.useState("");
  const [page, setPage] = React.useState(1);
  const [busy, setBusy] = React.useState<string | null>(null);
  const [queuedCount, setQueuedCount] = React.useState(0);
  const [error, setError] = React.useState<{ message: string; details: string[] } | null>(null);
  const [notice, setNotice] = React.useState<string | null>(null);
  const [savedPlaylistId, setSavedPlaylistId] = React.useState<string | null>(null);
  const [savedItems, setSavedItems] = React.useState<Record<string, string>>({});
  const [monitored, setMonitored] = React.useState(false);

  const profileExists = profiles.some((profile) => profile.id === profileId);
  React.useEffect(() => {
    if (!profileExists && profiles.length > 0) setProfileId(profiles[0].id);
  }, [profileExists, profiles]);

  const filtered = React.useMemo(() => {
    const q = search.trim().toLowerCase();
    const minSeconds = minMinutes.trim() === "" ? null : Number(minMinutes) * 60;
    const maxSeconds = maxMinutes.trim() === "" ? null : Number(maxMinutes) * 60;
    const list = entries.filter((entry) => {
      const key = entryKey(entry);
      const duration = entry.duration ?? 0;
      if (hideDone && (entry.downloaded || entry.queued || queuedLocally.has(key))) return false;
      if (q && !`${entry.title} ${entry.uploader ?? ""}`.toLowerCase().includes(q)) return false;
      if (minSeconds !== null) {
        if (!Number.isFinite(minSeconds) || duration <= 0 || duration < minSeconds) return false;
      }
      if (maxSeconds !== null) {
        if (!Number.isFinite(maxSeconds) || duration <= 0 || duration > maxSeconds) return false;
      }
      if (afterDate && (!entry.uploadDate || entry.uploadDate.slice(0, 10) < afterDate)) return false;
      return true;
    });
    return [...list].sort((a, b) => {
      if (sort === "title") return a.title.localeCompare(b.title);
      if (sort === "date") return (b.uploadDate ?? "").localeCompare(a.uploadDate ?? "");
      if (sort === "duration") return (b.duration ?? 0) - (a.duration ?? 0);
      return a.position - b.position;
    });
  }, [entries, search, hideDone, minMinutes, maxMinutes, afterDate, sort, queuedLocally]);

  React.useEffect(() => setPage(1), [search, hideDone, minMinutes, maxMinutes, afterDate, sort]);
  const totalPages = Math.max(1, Math.ceil(filtered.length / PAGE_SIZE));
  React.useEffect(() => {
    if (page > totalPages) setPage(totalPages);
  }, [page, totalPages]);
  const pageStart = (Math.min(page, totalPages) - 1) * PAGE_SIZE;
  const pageEntries = filtered.slice(pageStart, pageStart + PAGE_SIZE);
  const selectedEntries = React.useMemo(
    () =>
      entries
        .filter((entry) => selected.has(entryKey(entry)) && !isUnavailable(entry) && !queuedLocally.has(entryKey(entry)))
        .sort((a, b) => a.position - b.position),
    [entries, selected, queuedLocally],
  );

  const updateSearch = (value: string) => setSearch(value);
  const selectableOnPage = pageEntries.filter((entry) => !isUnavailable(entry) && !queuedLocally.has(entryKey(entry)));
  const allSelectableFiltered = filtered.filter((entry) => !isUnavailable(entry) && !queuedLocally.has(entryKey(entry)));

  const toggle = (key: string) => {
    setSelected((previous) => {
      const next = new Set(previous);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  };

  const selectKeys = (keys: string[]) => {
    setSelected((previous) => new Set([...previous, ...keys]));
  };
  const clearSelection = () => setSelected(new Set());
  const selectPage = () => selectKeys(selectableOnPage.map(entryKey));
  const selectAll = () => selectKeys(allSelectableFiltered.map(entryKey));
  const applyRange = () => {
    const from = Number(rangeFrom);
    const to = Number(rangeTo);
    if (!Number.isFinite(from) || !Number.isFinite(to) || from <= 0 || to <= 0) {
      setError({ message: "Enter a valid start and end position to select a range.", details: [] });
      return;
    }
    const start = Math.min(from, to);
    const end = Math.max(from, to);
    const keys = entries
      .filter((entry) => entry.position >= start && entry.position <= end && !isUnavailable(entry) && !queuedLocally.has(entryKey(entry)))
      .map(entryKey);
    selectKeys(keys);
    setError(null);
    toast.success(`${keys.length} video${keys.length === 1 ? "" : "s"} selected from positions ${start}–${end}`);
  };

  const savePlaylist = async () => {
    setBusy("save");
    setError(null);
    setNotice(null);
    try {
      const saved = await api.playlists.add({
        url: info.url,
        autoSync: false,
        syncIntervalMinutes: 360,
        autoDownloadNew: false,
        profileId,
      });
      setSavedPlaylistId(saved.id);
      const map: Record<string, string> = {};
      for (const item of saved.items ?? []) map[item.videoId] = item.id;
      setSavedItems(map);
      setNotice("Playlist saved. Enable automatic checks from the Playlists page whenever you're ready.");
      toast.success("Playlist saved to your library");
      await queryClient.invalidateQueries({ queryKey: ["playlists"] });
    } catch (caught) {
      if (caught instanceof ApiError && caught.code === "already_saved") {
        setError({
          message: "This playlist is already saved. You can still download videos from here or manage sync options on the Playlists page.",
          details: [],
        });
      } else {
        setError({
          message: caught instanceof ApiError ? caught.message : "The playlist couldn't be saved.",
          details: caught instanceof ApiError && caught.recommendation ? [caught.recommendation] : [],
        });
      }
    } finally {
      setBusy(null);
    }
  };

  const monitorChannel = async () => {
    setBusy("monitor");
    setError(null);
    setNotice(null);
    try {
      await api.channels.add({
        url: info.url,
        autoDownload: false,
        checkIntervalMinutes: 360,
        profileId,
        destination: "",
        ignoreShorts: true,
        minDurationSeconds: 0,
        maxDurationSeconds: 0,
        subtitlesMode: "profile",
        subtitleLanguages: "",
        notify: true,
      });
      setMonitored(true);
      setNotice(
        "Channel is being monitored. Automatic downloads are off by default; enable them in Channel Monitor whenever you're ready.",
      );
      toast.success("Channel added to your monitor");
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
    } catch (caught) {
      if (caught instanceof ApiError && caught.code === "already_saved") {
        setMonitored(true);
        setError({ message: "This channel is already monitored. You can still download selected uploads from here.", details: [] });
      } else {
        setError({
          message: caught instanceof ApiError ? caught.message : "The channel couldn't be added.",
          details: caught instanceof ApiError && caught.recommendation ? [caught.recommendation] : [],
        });
      }
    } finally {
      setBusy(null);
    }
  };

  const downloadSelected = async () => {
    if (selectedEntries.length === 0) return;
    setBusy("download");
    setError(null);
    setNotice(null);
    const requests: CreateJobInput[] = selectedEntries.map((entry) => ({
      url: entry.url,
      videoId: entry.id || undefined,
      title: entry.title,
      uploader: entry.uploader || info.uploader,
      thumbnail: entry.thumbnail,
      duration: entry.duration,
      uploadDate: entry.uploadDate,
      playlistId: savedPlaylistId ?? undefined,
      playlistTitle: isPlaylist ? info.title : undefined,
      playlistItemId: savedItems[entryKey(entry)],
      profileId,
      applyProfile: true,
      allowDuplicate: true,
    }));
    try {
      const result = await api.jobs.createBulk(requests);
      const keys: string[] = [];
      for (const job of result.jobs) {
        const match = entries.find((entry) => entry.url === job.url || (entry.id && entry.id === job.videoId));
        if (match) keys.push(entryKey(match));
      }
      if (keys.length > 0) {
        setQueuedLocally((previous) => new Set([...previous, ...keys]));
        setSelected((previous) => {
          const next = new Set(previous);
          keys.forEach((key) => next.delete(key));
          return next;
        });
        setQueuedCount((count) => count + keys.length);
      }
      if (result.errors.length > 0) {
        setError({
          message: `${result.jobs.length} of ${selectedEntries.length} videos were queued. Some entries couldn't be added.`,
          details: result.errors.slice(0, 4).map((item) => item.message),
        });
      } else {
        setNotice(
          `${result.jobs.length} video${result.jobs.length === 1 ? "" : "s"} added to the queue. They'll continue downloading in the daemon.`,
        );
      }
      toast.success(`${result.jobs.length} added to the queue`, { description: "Track progress on the Downloads page." });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (caught) {
      setError({
        message: caught instanceof ApiError ? caught.message : "The selected videos couldn't be queued.",
        details: caught instanceof ApiError && caught.recommendation ? [caught.recommendation] : [],
      });
    } finally {
      setBusy(null);
    }
  };

  const resetFilters = () => {
    setSearch("");
    setHideDone(true);
    setMinMinutes("");
    setMaxMinutes("");
    setAfterDate("");
    setSort("position");
    setPage(1);
  };

  const selectedLabel = `${selectedEntries.length} selected`;
  const entryCountLabel =
    info.playlistCount > entries.length
      ? `Showing ${entries.length} of ${info.playlistCount} entries. The daemon fetches up to 500 preview entries.`
      : `${entries.length} video${entries.length === 1 ? "" : "s"} in this ${isPlaylist ? "playlist" : "channel"}.`;

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto px-5 py-5 sm:px-6">
        <div className="flex flex-col gap-4 sm:flex-row">
          <div className="w-full shrink-0 sm:w-[200px]">
            <Thumbnail src={proxyImage(info.thumbnail)} alt="" eager />
          </div>
          <div className="min-w-0 flex-1">
            <div className="flex flex-wrap items-center gap-2">
              <Badge variant="secondary">{isPlaylist ? "Playlist" : "Channel"}</Badge>
              {queuedCount > 0 && <Badge variant="brand">{queuedCount} queued this session</Badge>}
            </div>
            <h2 className="mt-2 font-display text-xl font-semibold leading-tight tracking-[-0.025em] text-foreground sm:text-2xl">
              {info.title}
            </h2>
            <p className="mt-1.5 text-sm text-muted-foreground">{info.uploader}</p>
            <p className="mt-2 text-xs leading-relaxed text-muted-foreground">{entryCountLabel}</p>
            {info.description && (
              <details className="group mt-3">
                <summary className="cursor-pointer text-xs font-medium text-muted-foreground hover:text-foreground">Description</summary>
                <p className="mt-2 max-h-36 overflow-y-auto whitespace-pre-line pr-2 text-sm leading-relaxed text-muted-foreground">
                  {info.description}
                </p>
              </details>
            )}
          </div>
        </div>

        <div className="mt-5 space-y-3">
          <div className="flex flex-col gap-3 sm:flex-row sm:items-end">
            <div className="min-w-0 flex-1 space-y-1">
              <Label htmlFor={`${ids}-search`} className="text-[11px] text-muted-foreground">
                Search videos
              </Label>
              <div className="relative">
                <Search
                  className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                  aria-hidden="true"
                />
                <Input
                  id={`${ids}-search`}
                  value={search}
                  onChange={(event) => updateSearch(event.target.value)}
                  placeholder="Filter by title or creator"
                  className="pl-8"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
              </div>
            </div>
            <div className="w-full space-y-1 sm:w-[170px]">
              <Label htmlFor={`${ids}-sort`} className="text-[11px] text-muted-foreground">
                Sort by
              </Label>
              <Select value={sort} onValueChange={(value) => setSort(value as SortKey)}>
                <SelectTrigger id={`${ids}-sort`}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="position">Original playlist order</SelectItem>
                  <SelectItem value="title">Title A–Z</SelectItem>
                  <SelectItem value="date">Newest upload first</SelectItem>
                  <SelectItem value="duration">Longest first</SelectItem>
                </SelectContent>
              </Select>
            </div>
            <div className="flex h-9 items-center gap-2 sm:w-[205px] sm:justify-end">
              <Switch id={`${ids}-hide`} checked={hideDone} onCheckedChange={setHideDone} />
              <Label htmlFor={`${ids}-hide`} className="cursor-pointer leading-snug">
                Hide downloaded &amp; queued
              </Label>
            </div>
          </div>

          <details className="group rounded-md border border-border/70 bg-muted/20">
            <summary className="flex cursor-pointer items-center gap-2 px-3 py-2.5 text-xs font-medium text-muted-foreground hover:text-foreground">
              <SlidersHorizontal className="size-3.5" aria-hidden="true" /> Duration, upload date &amp; range selection
            </summary>
            <div className="grid gap-3 border-t border-border/60 p-3 sm:grid-cols-2 lg:grid-cols-5">
              <div className="space-y-1">
                <Label htmlFor={`${ids}-min`} className="text-[11px] text-muted-foreground">
                  Min minutes
                </Label>
                <Input
                  id={`${ids}-min`}
                  type="number"
                  min={0}
                  step="0.5"
                  value={minMinutes}
                  onChange={(event) => setMinMinutes(event.target.value)}
                  placeholder="Any"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-max`} className="text-[11px] text-muted-foreground">
                  Max minutes
                </Label>
                <Input
                  id={`${ids}-max`}
                  type="number"
                  min={0}
                  step="0.5"
                  value={maxMinutes}
                  onChange={(event) => setMaxMinutes(event.target.value)}
                  placeholder="Any"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-after`} className="text-[11px] text-muted-foreground">
                  Uploaded after
                </Label>
                <Input
                  id={`${ids}-after`}
                  type="date"
                  value={afterDate}
                  onChange={(event) => setAfterDate(event.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-from`} className="text-[11px] text-muted-foreground">
                  From position
                </Label>
                <Input
                  id={`${ids}-from`}
                  type="number"
                  min={1}
                  value={rangeFrom}
                  onChange={(event) => setRangeFrom(event.target.value)}
                  placeholder="1"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="space-y-1">
                <Label htmlFor={`${ids}-to`} className="text-[11px] text-muted-foreground">
                  To position
                </Label>
                <div className="flex gap-1.5">
                  <Input
                    id={`${ids}-to`}
                    type="number"
                    min={1}
                    value={rangeTo}
                    onChange={(event) => setRangeTo(event.target.value)}
                    placeholder="10"
                    className="h-8 font-mono text-xs"
                  />
                  <Button type="button" variant="outline" size="sm" className="h-8 shrink-0 px-2.5" onClick={applyRange}>
                    Select
                  </Button>
                </div>
              </div>
            </div>
          </details>

          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex flex-wrap items-center gap-1.5">
              <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">{selectedLabel}</span>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs"
                onClick={selectPage}
                disabled={selectableOnPage.length === 0}
              >
                Select page
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs"
                onClick={selectAll}
                disabled={allSelectableFiltered.length === 0}
              >
                Select all {allSelectableFiltered.length}
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="h-7 px-2 text-xs"
                onClick={clearSelection}
                disabled={selected.size === 0}
              >
                Clear
              </Button>
            </div>
            {(search || minMinutes || maxMinutes || afterDate) && (
              <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground" onClick={resetFilters}>
                <X className="size-3.5" /> Reset filters
              </Button>
            )}
          </div>
        </div>

        {filtered.length === 0 ? (
          <EmptyState
            compact
            icon={Inbox}
            title="No videos match"
            description={
              entries.length === 0
                ? "This collection didn't return any video entries. It may be empty, private, or unavailable."
                : "Try broadening your search, clearing the duration filters, or showing videos you've already downloaded."
            }
            action={
              <Button variant="outline" size="sm" onClick={resetFilters}>
                Clear filters
              </Button>
            }
            className="mt-4"
          />
        ) : (
          <ul className="mt-4 divide-y divide-border/60 overflow-hidden rounded-lg border border-border/70 bg-background/25">
            {pageEntries.map((entry) => {
              const key = entryKey(entry);
              const disabled = isUnavailable(entry) || queuedLocally.has(key);
              const checked = selected.has(key) && !disabled;
              const thumbnailSrc = proxyImage(entry.thumbnail);
              return (
                <li
                  key={key}
                  className={cn("flex items-start gap-3 px-3 py-2.5 transition-colors sm:gap-4", checked && "bg-brand/[0.045]")}
                >
                  <label className="flex size-8 shrink-0 cursor-pointer items-center justify-center">
                    <input
                      type="checkbox"
                      className="size-4 cursor-pointer accent-[hsl(var(--brand))] disabled:cursor-not-allowed disabled:opacity-40"
                      checked={checked}
                      disabled={disabled}
                      onChange={() => toggle(key)}
                      aria-label={`Select ${entry.title}`}
                    />
                  </label>
                  <div className="hidden w-[88px] shrink-0 sm:block">
                    <Thumbnail src={thumbnailSrc} alt="" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-1.5">
                      <span className="font-mono text-[10px] text-muted-foreground">#{entry.position}</span>
                      {entry.downloaded && <Badge variant="success">In library</Badge>}
                      {(entry.queued || queuedLocally.has(key)) && !entry.downloaded && <Badge variant="brand">Queued</Badge>}
                      {entry.isLive && <Badge variant="warning">Live</Badge>}
                      {!entry.url && <Badge variant="destructive">Unavailable</Badge>}
                    </div>
                    <p className="mt-1 line-clamp-2 text-[13px] font-medium leading-snug text-foreground" title={entry.title}>
                      {entry.title}
                    </p>
                    <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                      <span>{entry.uploader || info.uploader}</span>
                      <span aria-hidden="true">·</span>
                      <span>{formatDuration(entry.duration)}</span>
                      {entry.uploadDate && (
                        <>
                          <span aria-hidden="true">·</span>
                          <span>{formatDate(entry.uploadDate, { month: "short", day: "numeric", year: "numeric" })}</span>
                        </>
                      )}
                    </p>
                  </div>
                </li>
              );
            })}
          </ul>
        )}

        {filtered.length > 0 && (
          <div className="mt-3 flex items-center justify-between gap-3">
            <p className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
              Showing {filtered.length === 0 ? 0 : pageStart + 1}–{Math.min(pageStart + PAGE_SIZE, filtered.length)} of {filtered.length}
            </p>
            <div className="flex items-center gap-1">
              <Button
                variant="outline"
                size="iconSm"
                aria-label="Previous page"
                onClick={() => setPage((value) => Math.max(1, value - 1))}
                disabled={page <= 1 || busy !== null}
              >
                <ChevronLeft />
              </Button>
              <span className="min-w-16 text-center font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                {Math.min(page, totalPages)} / {totalPages}
              </span>
              <Button
                variant="outline"
                size="iconSm"
                aria-label="Next page"
                onClick={() => setPage((value) => Math.min(totalPages, value + 1))}
                disabled={page >= totalPages || busy !== null}
              >
                <ChevronRight />
              </Button>
            </div>
          </div>
        )}
      </div>

      <div className="border-t border-border/70 bg-popover/95 px-5 py-4 sm:px-6">
        {error && (
          <div
            role="alert"
            className="mb-3 rounded-md border border-destructive/25 bg-destructive/[0.06] px-3 py-2 text-xs leading-relaxed text-destructive"
          >
            <p className="font-medium">{error.message}</p>
            {error.details.slice(0, 3).map((detail, index) => (
              <p key={index} className="mt-0.5 text-muted-foreground">
                {detail}
              </p>
            ))}
          </div>
        )}
        {notice && (
          <div
            role="status"
            className="mb-3 flex items-start gap-2 rounded-md border border-success/25 bg-success/[0.06] px-3 py-2 text-xs leading-relaxed"
          >
            <Check className="mt-0.5 size-3.5 shrink-0 text-success" />
            <p className="text-muted-foreground">{notice}</p>
          </div>
        )}
        <div className="flex flex-col gap-3 lg:flex-row lg:items-end lg:justify-between">
          <div className="flex flex-wrap items-end gap-2">
            <div className="min-w-[190px] space-y-1">
              <Label htmlFor={`${ids}-profile`} className="text-[11px] text-muted-foreground">
                Profile for downloads
              </Label>
              <Select value={profileId} onValueChange={setProfileId}>
                <SelectTrigger id={`${ids}-profile`} className="h-8 w-[190px] text-xs">
                  <SelectValue placeholder="Choose a profile" />
                </SelectTrigger>
                <SelectContent>
                  {profiles.map((profile) => (
                    <SelectItem key={profile.id} value={profile.id}>
                      {profile.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            {isPlaylist ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8"
                onClick={() => void savePlaylist()}
                disabled={busy !== null || Boolean(savedPlaylistId)}
              >
                {busy === "save" ? <Loader2 className="animate-spin" /> : savedPlaylistId ? <Check /> : <BookmarkPlus />}
                {savedPlaylistId ? "Playlist saved" : "Save playlist"}
              </Button>
            ) : (
              <Button
                type="button"
                variant="outline"
                size="sm"
                className="h-8"
                onClick={() => void monitorChannel()}
                disabled={busy !== null || monitored}
              >
                {busy === "monitor" ? <Loader2 className="animate-spin" /> : monitored ? <Check /> : <RadioTower />}
                {monitored ? "Monitoring" : "Monitor channel"}
              </Button>
            )}
          </div>
          <Button type="button" size="lg" onClick={() => void downloadSelected()} disabled={selectedEntries.length === 0 || busy !== null}>
            {busy === "download" ? <Loader2 className="animate-spin" /> : <Download />}
            {busy === "download"
              ? "Adding to queue…"
              : selectedEntries.length > 0
                ? `Download ${selectedEntries.length} selected`
                : "Select videos to download"}
          </Button>
        </div>
      </div>
    </div>
  );
}
