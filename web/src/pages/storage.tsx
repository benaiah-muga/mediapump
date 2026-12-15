import * as React from "react";
import { Link, useNavigate } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  ChevronRight,
  Copy,
  File,
  FileAudio,
  FileText,
  FileVideo,
  Folder,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Loader2,
  MoreHorizontal,
  Pencil,
  RefreshCcw,
  Search,
  Trash2,
  TriangleAlert,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryThumbnailUrl } from "@/api";
import { PageHeader, SectionHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Progress } from "@/components/ui/progress";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { useDebouncedValue, useFileRoots, useStorage } from "@/hooks/use-api";
import { formatBytes, formatDate, formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { FileEntry } from "@/types";

type FileDialog =
  | { kind: "newFolder" }
  | { kind: "rename"; entry: FileEntry }
  | { kind: "move" | "copy"; entries: FileEntry[] }
  | { kind: "delete"; entries: FileEntry[] }
  | { kind: "properties"; entry: FileEntry }
  | null;

const SORTS = [
  { value: "name_asc", label: "Name A–Z" },
  { value: "name_desc", label: "Name Z–A" },
  { value: "size_desc", label: "Largest first" },
  { value: "modified_desc", label: "Newest modified" },
  { value: "kind", label: "Kind" },
] as const;

type SortKey = (typeof SORTS)[number]["value"];

function entryIcon(entry: FileEntry) {
  if (entry.type === "folder") return Folder;
  if (entry.isMedia) return entry.mediaKind === "audio" ? FileAudio : FileVideo;
  if (entry.extension && /^(png|jpe?g|webp|gif|avif)$/i.test(entry.extension)) return File;
  return entry.extension && /^(vtt|srt|ass|lrc)$/i.test(entry.extension) ? FileText : File;
}

function sortEntries(entries: FileEntry[], sort: SortKey): FileEntry[] {
  const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });
  return [...entries].sort((a, b) => {
    if (a.type !== b.type) return a.type === "folder" ? -1 : 1;
    if (sort === "name_desc") return collator.compare(b.name, a.name);
    if (sort === "size_desc") return b.size - a.size;
    if (sort === "modified_desc") return (b.modifiedAt || "").localeCompare(a.modifiedAt || "");
    if (sort === "kind") return (a.extension || a.type).localeCompare(b.extension || b.type) || collator.compare(a.name, b.name);
    return collator.compare(a.name, b.name);
  });
}

export default function StoragePage() {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const ids = React.useId();
  const rootsQuery = useFileRoots();
  const storageQuery = useStorage();
  const roots = React.useMemo(() => rootsQuery.data?.roots ?? [], [rootsQuery.data?.roots]);
  const storage = storageQuery.data;
  const [root, setRoot] = React.useState("");
  const [path, setPath] = React.useState("");
  const [search, setSearch] = React.useState("");
  const [extension, setExtension] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const debouncedExtension = useDebouncedValue(extension, 250);
  const [sort, setSort] = React.useState<SortKey>("name_asc");
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [dialog, setDialog] = React.useState<FileDialog>(null);
  const [dialogValue, setDialogValue] = React.useState("");
  const [busy, setBusy] = React.useState<string | null>(null);
  const [reconciling, setReconciling] = React.useState(false);

  React.useEffect(() => {
    if (roots.length === 0) {
      if (root) setRoot("");
      return;
    }
    if (!root || !roots.some((item) => item.path === root)) {
      const preferred = roots.find((item) => item.path === rootsQuery.data?.downloadDir)?.path ?? roots[0].path;
      setRoot(preferred);
      setPath("");
    }
  }, [roots, rootsQuery.data?.downloadDir, root]);

  const isSearching = Boolean(debouncedSearch.trim() || debouncedExtension.trim());

  const listingQuery = useQuery({
    queryKey: ["files", "list", root, path],
    queryFn: () => api.files.list(root, path),
    enabled: Boolean(root) && !isSearching,
  });
  const searchQuery = useQuery({
    queryKey: ["files", "search", root, debouncedSearch, debouncedExtension],
    queryFn: () => api.files.search(root, debouncedSearch, debouncedExtension.trim() || undefined),
    enabled: Boolean(root) && isSearching,
  });

  const listing = listingQuery.data;
  const activeQuery = isSearching ? searchQuery : listingQuery;
  const rawEntries = React.useMemo(
    () => (isSearching ? (searchQuery.data?.entries ?? []) : (listing?.entries ?? [])),
    [isSearching, searchQuery.data?.entries, listing?.entries],
  );
  const entries = React.useMemo(() => sortEntries(rawEntries, sort), [rawEntries, sort]);
  const selectedEntries = entries.filter((entry) => selected.has(entry.path));
  const truncated = isSearching && Boolean(searchQuery.data?.truncated);
  const currentPath = listing?.path ?? path;

  const navigateTo = (nextPath: string) => {
    setPath(nextPath);
    setSearch("");
    setExtension("");
    setSelected(new Set());
  };

  const selectRoot = (nextRoot: string) => {
    setRoot(nextRoot);
    setPath("");
    setSearch("");
    setExtension("");
    setSelected(new Set());
  };

  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ["files"] });
    await queryClient.invalidateQueries({ queryKey: ["library"] });
    await queryClient.invalidateQueries({ queryKey: ["storage"] });
  };

  const openDialog = (next: Exclude<FileDialog, null>, initial = "") => {
    setDialog(next);
    setDialogValue(initial);
  };

  const refresh = async () => {
    setBusy("refresh");
    try {
      await invalidate();
    } finally {
      setBusy(null);
    }
  };

  const openNative = async (entry: FileEntry, mode: "open" | "reveal") => {
    try {
      await api.files.open(root, entry.path, mode);
    } catch (error) {
      toast.error(mode === "open" ? "The system couldn't open that file" : "The system couldn't reveal that item", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    }
  };

  const reconcile = async () => {
    setReconciling(true);
    try {
      const summary = await api.library.reconcile();
      toast.success("Library reconciled", {
        description: `${summary.imported} imported · ${summary.moved} moved · ${summary.found} restored · ${summary.missing} missing`,
      });
      await invalidate();
    } catch (error) {
      toast.error("Couldn't reconcile the library", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setReconciling(false);
    }
  };

  const submitDialog = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!dialog || dialog.kind === "properties") return;
    const value = dialogValue.trim();
    if ((dialog.kind === "newFolder" || dialog.kind === "rename") && !value) {
      toast.error("Enter a name.");
      return;
    }
    setBusy(dialog.kind);
    try {
      if (dialog.kind === "newFolder") {
        if (!root) return;
        await api.files.createFolder(root, currentPath, value);
        toast.success("Folder created");
      } else if (dialog.kind === "rename") {
        await api.files.rename(root, dialog.entry.path, value);
        toast.success("Renamed");
      } else if (dialog.kind === "move" || dialog.kind === "copy") {
        const action = dialog.kind === "move" ? api.files.move : api.files.copy;
        const results = await Promise.allSettled(dialog.entries.map((entry) => action(root, entry.path, value)));
        const ok = results.filter((result) => result.status === "fulfilled").length;
        const failed = results.length - ok;
        if (ok > 0)
          toast.success(dialog.kind === "move" ? "Move finished" : "Copy finished", {
            description: `${ok} item${ok === 1 ? "" : "s"} ${dialog.kind === "move" ? "moved" : "copied"}${failed ? ` · ${failed} failed` : ""}.`,
          });
        if (failed > 0 && ok === 0) {
          const first = results.find((result) => result.status === "rejected") as PromiseRejectedResult | undefined;
          throw first?.reason ?? new Error("The action failed.");
        }
      } else if (dialog.kind === "delete") {
        const result = await api.files.remove(
          root,
          dialog.entries.map((entry) => entry.path),
        );
        toast.success("Deleted", { description: `${result.removed} item${result.removed === 1 ? "" : "s"} removed from disk.` });
      }
      await invalidate();
      setDialog(null);
      setSelected(new Set());
    } catch (error) {
      toast.error("That file operation failed", {
        description: error instanceof ApiError ? error.message : error instanceof Error ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Filesystem"
        title="Storage & files"
        description="See where the disk goes and manage the files inside your managed folders. Files moved outside Mediapump can be reconciled back into the library."
        actions={
          <>
            <Button variant="outline" onClick={() => void reconcile()} disabled={reconciling}>
              {reconciling ? <Loader2 className="animate-spin" /> : <RefreshCcw />} Reconcile library
            </Button>
            <Button asChild variant="ghost">
              <Link to="/settings?tab=downloads">Download folders</Link>
            </Button>
          </>
        }
      />

      <section aria-label="Storage overview">
        <div className="grid gap-4 lg:grid-cols-[1.15fr_1fr_1fr]">
          <div className="rounded-lg border border-border/70 bg-card/50 p-4">
            <div className="flex items-start justify-between gap-3">
              <div>
                <p className="mono-label mb-1">Managed volume</p>
                <p className="font-display text-2xl font-semibold tracking-[-0.03em]">
                  {storage ? formatBytes(storage.freeBytes) : "n/a"}{" "}
                  <span className="font-sans text-xs font-normal tracking-normal text-muted-foreground">free</span>
                </p>
              </div>
              <span className="inline-flex size-9 items-center justify-center rounded-md border border-border/70 bg-muted/30 text-muted-foreground">
                <HardDrive className="size-4" />
              </span>
            </div>
            <Progress
              value={
                storage && storage.totalBytes > 0 ? Math.min(100, ((storage.totalBytes - storage.freeBytes) / storage.totalBytes) * 100) : 0
              }
              className="mt-4"
              aria-label="Disk space used"
            />
            <div className="mt-2 flex items-center justify-between font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
              <span>{storage ? `${formatBytes(storage.totalBytes - storage.freeBytes)} used` : "Reading volume"}</span>
              <span>{storage ? formatBytes(storage.totalBytes) : ""}</span>
            </div>
            <p className="mt-3 text-xs leading-relaxed text-muted-foreground">
              Volume usage includes the rest of your disk. The Media Library currently holds{" "}
              <span className="font-medium text-foreground">{storage ? formatBytes(storage.library.totalBytes) : "n/a"}</span> across{" "}
              {storage?.library.fileCount ?? "n/a"} {storage?.library.fileCount === 1 ? "file" : "files"}.
            </p>
          </div>
          <UsageList title="Library by format" total={storage?.library.totalBytes ?? 0} rows={storage?.library.byFormat ?? []} />
          <UsageList
            title="Library by category"
            total={storage?.library.totalBytes ?? 0}
            rows={storage?.library.byCategory ?? []}
            empty="No categories assigned yet."
          />
        </div>
      </section>

      <section className="mt-8" aria-label="File browser">
        <SectionHeader
          label="File browser"
          title="Browse managed folders"
          action={
            <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
              {roots.find((item) => item.path === root)?.name ?? "No folder"}
            </span>
          }
        />
        <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
          <div className="space-y-3 border-b border-border/60 p-3 sm:p-4">
            <div className="grid gap-3 sm:grid-cols-[minmax(0,1fr)_minmax(0,1fr)_minmax(0,160px)_minmax(0,180px)]">
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-root`} className="text-[11px] text-muted-foreground">
                  Managed folder
                </Label>
                <Select value={root} onValueChange={selectRoot}>
                  <SelectTrigger id={`${ids}-root`}>
                    <SelectValue placeholder="Choose a folder" />
                  </SelectTrigger>
                  <SelectContent>
                    {roots.map((item) => (
                      <SelectItem key={item.path} value={item.path}>
                        {item.name}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-search`} className="text-[11px] text-muted-foreground">
                  Find files
                </Label>
                <div className="relative">
                  <Search
                    className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                    aria-hidden="true"
                  />
                  <Input
                    id={`${ids}-search`}
                    value={search}
                    onChange={(event) => {
                      setSearch(event.target.value);
                      setSelected(new Set());
                    }}
                    placeholder="Name contains…"
                    className="pl-8"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                </div>
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-ext`} className="text-[11px] text-muted-foreground">
                  Extension
                </Label>
                <Input
                  id={`${ids}-ext`}
                  value={extension}
                  onChange={(event) => {
                    setExtension(event.target.value);
                    setSelected(new Set());
                  }}
                  placeholder="mp4"
                  className="font-mono text-xs"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
              </div>
              <div className="space-y-1.5">
                <Label htmlFor={`${ids}-sort`} className="text-[11px] text-muted-foreground">
                  Sort
                </Label>
                <Select value={sort} onValueChange={(value) => setSort(value as SortKey)}>
                  <SelectTrigger id={`${ids}-sort`}>
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    {SORTS.map((item) => (
                      <SelectItem key={item.value} value={item.value}>
                        {item.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex min-w-0 flex-wrap items-center gap-2">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => openDialog({ kind: "newFolder" })}
                  disabled={!root || busy !== null || isSearching || listingQuery.isError}
                >
                  <FolderPlus /> New folder
                </Button>
                <Button type="button" variant="outline" size="sm" onClick={() => void refresh()} disabled={busy !== null}>
                  {busy === "refresh" ? <Loader2 className="animate-spin" /> : <RefreshCcw />} Refresh
                </Button>
                {isSearching && <Badge variant="outline">Search results{truncated ? " · truncated" : ""}</Badge>}
              </div>
              {selectedEntries.length > 0 && (
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                    {selectedEntries.length} selected
                  </span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => openDialog({ kind: "move", entries: selectedEntries }, listing?.parent ?? "")}
                    disabled={busy !== null}
                  >
                    Move
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => openDialog({ kind: "copy", entries: selectedEntries }, listing?.parent ?? "")}
                    disabled={busy !== null}
                  >
                    Copy
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                    onClick={() => openDialog({ kind: "delete", entries: selectedEntries })}
                    disabled={busy !== null}
                  >
                    Delete
                  </Button>
                  <Button type="button" variant="ghost" size="iconSm" aria-label="Clear selection" onClick={() => setSelected(new Set())}>
                    <X />
                  </Button>
                </div>
              )}
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border/60 px-3 py-2.5 sm:px-4">
            {isSearching ? (
              <p className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
                <Search className="size-3.5 shrink-0" /> Searching{" "}
                <span className="truncate font-mono text-[10px] text-foreground">{root}</span>{" "}
                {debouncedSearch && <span>for “{debouncedSearch}”</span>}{" "}
                {debouncedExtension && <span>· .{debouncedExtension.replace(/^\./, "")}</span>}
              </p>
            ) : (
              <nav aria-label="Breadcrumb" className="flex min-w-0 flex-wrap items-center gap-0.5 text-xs">
                {(listing?.breadcrumbs ?? [{ name: roots.find((item) => item.path === root)?.name ?? "Root", path: "" }]).map(
                  (crumb, index, all) => (
                    <React.Fragment key={`${crumb.path}-${index}`}>
                      {index > 0 && <ChevronRight className="size-3 shrink-0 text-muted-foreground/50" aria-hidden="true" />}
                      {index === all.length - 1 ? (
                        <span className="max-w-[240px] truncate rounded bg-muted/50 px-1.5 py-0.5 font-mono text-[10px] text-foreground">
                          {crumb.name}
                        </span>
                      ) : (
                        <button
                          type="button"
                          onClick={() => navigateTo(crumb.path)}
                          className="max-w-[200px] truncate rounded px-1.5 py-0.5 font-mono text-[10px] text-muted-foreground outline-offset-1 hover:bg-accent hover:text-foreground focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand"
                        >
                          {crumb.name}
                        </button>
                      )}
                    </React.Fragment>
                  ),
                )}
              </nav>
            )}
            <span className="shrink-0 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
              {activeQuery.isFetching ? "Refreshing…" : `${entries.length} item${entries.length === 1 ? "" : "s"}`}
            </span>
          </div>

          {rootsQuery.isLoading ? (
            <div className="space-y-2 p-4">
              {[0, 1, 2].map((index) => (
                <div key={index} className="skeleton h-12 rounded-md" />
              ))}
            </div>
          ) : rootsQuery.isError || !root ? (
            <div className="p-4">
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
                <span className="flex items-center gap-2 text-destructive">
                  <TriangleAlert className="size-4" /> No managed folder could be loaded.
                </span>
                <Button variant="outline" size="sm" onClick={() => void rootsQuery.refetch()}>
                  Try again
                </Button>
              </div>
            </div>
          ) : activeQuery.isError ? (
            <div className="p-4">
              <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
                <span className="flex items-center gap-2 text-destructive">
                  <TriangleAlert className="size-4" /> {isSearching ? "Search failed." : "This folder couldn't be read."}
                </span>
                <Button variant="outline" size="sm" onClick={() => void activeQuery.refetch()}>
                  Try again
                </Button>
              </div>
            </div>
          ) : activeQuery.isLoading ? (
            <div className="space-y-2 p-4">
              {[0, 1, 2, 3].map((index) => (
                <div key={index} className="skeleton h-12 rounded-md" />
              ))}
            </div>
          ) : entries.length === 0 ? (
            isSearching ? (
              <EmptyState
                compact
                icon={Search}
                title="No files match that search"
                description="Try a shorter name, remove the extension filter, or search a different managed folder."
                action={
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => {
                      setSearch("");
                      setExtension("");
                    }}
                  >
                    Clear search
                  </Button>
                }
              />
            ) : (
              <EmptyState
                compact
                icon={FolderOpen}
                title="This folder is empty"
                description="Add a file through Mediapump or drop one in on disk, then refresh. New folders created here are visible to the library reconciler."
              />
            )
          ) : (
            <ul className="divide-y divide-border/60">
              {entries.map((entry) => {
                const Icon = entryIcon(entry);
                const isSelected = selected.has(entry.path);
                return (
                  <li
                    key={entry.path}
                    className={cn(
                      "flex items-center gap-2.5 px-3 py-2.5 transition-colors sm:gap-3 sm:px-4",
                      isSelected && "bg-brand/[0.035]",
                    )}
                  >
                    <input
                      type="checkbox"
                      checked={isSelected}
                      onChange={() =>
                        setSelected((previous) => {
                          const next = new Set(previous);
                          if (next.has(entry.path)) next.delete(entry.path);
                          else next.add(entry.path);
                          return next;
                        })
                      }
                      aria-label={`Select ${entry.name}`}
                      className="size-4 shrink-0 cursor-pointer accent-[hsl(var(--brand))]"
                    />
                    <div className="w-10 shrink-0">
                      {entry.libraryId ? (
                        <Thumbnail
                          src={libraryThumbnailUrl(entry.libraryId)}
                          kind={entry.mediaKind === "audio" ? "audio" : "video"}
                          alt=""
                        />
                      ) : (
                        <span
                          className={cn(
                            "flex aspect-video w-full items-center justify-center rounded-sm border border-border/70 bg-muted/30 text-muted-foreground",
                            entry.type === "folder" && "text-brand",
                          )}
                        >
                          <Icon className="size-4" aria-hidden="true" />
                        </span>
                      )}
                    </div>
                    <button
                      type="button"
                      className="min-w-0 flex-1 text-left outline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand"
                      onClick={() => {
                        if (entry.type === "folder") navigateTo(entry.path);
                        else if (entry.libraryId) navigate(`/library?file=${entry.libraryId}`);
                        else openDialog({ kind: "properties", entry });
                      }}
                    >
                      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                        <span className="truncate text-[13px] font-medium leading-snug">{entry.name}</span>
                        {entry.type === "folder" ? (
                          <Badge variant="outline">Folder</Badge>
                        ) : entry.libraryId ? (
                          <Badge variant="secondary">In library</Badge>
                        ) : entry.isMedia ? (
                          <Badge variant="outline">Media</Badge>
                        ) : null}
                        {entry.type === "file" && entry.extension && (
                          <span className="font-mono text-[9px] uppercase tracking-wide text-muted-foreground">{entry.extension}</span>
                        )}
                      </div>
                      <p className="mt-0.5 truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                        {isSearching ? entry.path : entry.type === "folder" ? "Open folder" : entry.extension || "file"}
                        {entry.type === "file" && ` · ${formatBytes(entry.size)}`}
                        {entry.modifiedAt && ` · ${formatDate(entry.modifiedAt)}`}
                      </p>
                    </button>
                    <div className="hidden shrink-0 text-right sm:block">
                      <p className="w-20 truncate font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                        {entry.type === "folder" ? "n/a" : formatBytes(entry.size)}
                      </p>
                      <p
                        className="mt-0.5 w-20 truncate font-mono text-[9px] uppercase tracking-wide text-muted-foreground/70"
                        title={entry.modifiedAt}
                      >
                        {entry.type === "folder" ? "" : formatDate(entry.modifiedAt)}
                      </p>
                    </div>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button type="button" variant="ghost" size="iconSm" aria-label={`Actions for ${entry.name}`} className="shrink-0">
                          <MoreHorizontal />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end" className="w-52">
                        {entry.type === "folder" ? (
                          <DropdownMenuItem onSelect={() => navigateTo(entry.path)}>
                            <FolderOpen /> Open folder
                          </DropdownMenuItem>
                        ) : entry.libraryId ? (
                          <DropdownMenuItem onSelect={() => navigate(`/library?file=${entry.libraryId}`)}>
                            <FileVideo /> Open in library
                          </DropdownMenuItem>
                        ) : null}
                        {entry.type === "file" && entry.isMedia && (
                          <DropdownMenuItem onSelect={() => void openNative(entry, "open")}>
                            <FileVideo /> Open with system app
                          </DropdownMenuItem>
                        )}
                        <DropdownMenuItem onSelect={() => void openNative(entry, "reveal")}>
                          <FolderOpen /> Show in folder
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => openDialog({ kind: "properties", entry })}>
                          <File /> Properties
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem onSelect={() => openDialog({ kind: "rename", entry }, entry.name)}>
                          <Pencil /> Rename
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => openDialog({ kind: "copy", entries: [entry] }, listing?.parent ?? "")}>
                          <Copy /> Copy to…
                        </DropdownMenuItem>
                        <DropdownMenuItem onSelect={() => openDialog({ kind: "move", entries: [entry] }, listing?.parent ?? "")}>
                          <FolderOpen /> Move to…
                        </DropdownMenuItem>
                        <DropdownMenuSeparator />
                        <DropdownMenuItem
                          onSelect={() => openDialog({ kind: "delete", entries: [entry] })}
                          className="text-destructive focus:text-destructive"
                        >
                          <Trash2 /> Delete…
                        </DropdownMenuItem>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </li>
                );
              })}
            </ul>
          )}
          {truncated && (
            <p className="border-t border-border/60 px-4 py-2.5 text-[11px] text-muted-foreground">
              Search results are capped. Narrow your search with a name or extension filter to see more.
            </p>
          )}
        </div>
      </section>

      <Dialog
        open={dialog !== null}
        onOpenChange={(open) => {
          if (!open) setDialog(null);
        }}
      >
        <DialogContent className={dialog?.kind === "properties" || dialog?.kind === "delete" ? "max-w-md" : "max-w-lg"}>
          {dialog?.kind === "properties" ? (
            <>
              <DialogHeader>
                <DialogTitle className="break-all text-lg">{dialog.entry.name}</DialogTitle>
                <DialogDescription>Filesystem details for this item.</DialogDescription>
              </DialogHeader>
              <dl className="grid grid-cols-[110px_minmax(0,1fr)] gap-x-3 gap-y-2.5 rounded-md border border-border/70 bg-muted/15 p-3 text-xs">
                <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">Kind</dt>
                <dd>
                  {dialog.entry.type === "folder"
                    ? "Folder"
                    : dialog.entry.isMedia
                      ? `Media (${dialog.entry.mediaKind || "unknown"})`
                      : "File"}
                </dd>
                <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">Size</dt>
                <dd>{dialog.entry.type === "folder" ? "n/a" : formatBytes(dialog.entry.size)}</dd>
                <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">Modified</dt>
                <dd>{dialog.entry.modifiedAt ? formatDateTime(dialog.entry.modifiedAt) : "n/a"}</dd>
                <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">Extension</dt>
                <dd>{dialog.entry.extension ? `.${dialog.entry.extension.replace(/^\./, "")}` : "n/a"}</dd>
                <dt className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">Relative path</dt>
                <dd className="break-all font-mono text-[10px]">{dialog.entry.path}</dd>
              </dl>
              <DialogFooter>
                {dialog.entry.libraryId && (
                  <Button asChild variant="outline" size="sm">
                    <Link to={`/library?file=${dialog.entry.libraryId}`}>Open in library</Link>
                  </Button>
                )}
                <Button type="button" variant="outline" size="sm" onClick={() => void openNative(dialog.entry, "reveal")}>
                  <FolderOpen /> Show in folder
                </Button>
                <Button type="button" size="sm" onClick={() => setDialog(null)}>
                  Close
                </Button>
              </DialogFooter>
            </>
          ) : dialog?.kind === "delete" ? (
            <form onSubmit={submitDialog}>
              <DialogHeader className="pr-8">
                <DialogTitle>
                  Delete {dialog.entries.length} item{dialog.entries.length === 1 ? "" : "s"}?
                </DialogTitle>
                <DialogDescription>
                  This removes the selected items from disk. If any are library media, those library records and their tags are removed too.
                  This can't be undone.
                </DialogDescription>
              </DialogHeader>
              <ul className="mt-4 max-h-40 space-y-1 overflow-y-auto rounded-md border border-border/70 bg-muted/15 p-3 text-xs">
                {dialog.entries.slice(0, 20).map((entry) => (
                  <li key={entry.path} className="truncate font-mono text-[10px] text-muted-foreground">
                    {entry.type === "folder" ? "📁 " : ""}
                    {entry.name}
                  </li>
                ))}
                {dialog.entries.length > 20 && <li className="text-muted-foreground">…and {dialog.entries.length - 20} more</li>}
              </ul>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setDialog(null)} disabled={busy !== null}>
                  Cancel
                </Button>
                <Button type="submit" variant="destructive" disabled={busy !== null}>
                  {busy === "delete" ? <Loader2 className="animate-spin" /> : <Trash2 />} Delete permanently
                </Button>
              </DialogFooter>
            </form>
          ) : dialog ? (
            <form onSubmit={submitDialog}>
              <DialogHeader className="pr-8">
                <DialogTitle>
                  {dialog.kind === "newFolder"
                    ? "New folder"
                    : dialog.kind === "rename"
                      ? "Rename item"
                      : dialog.kind === "move"
                        ? "Move to folder"
                        : "Copy to folder"}
                </DialogTitle>
                <DialogDescription>
                  {dialog.kind === "newFolder"
                    ? "Create a folder inside the folder you're browsing. It appears on disk immediately and in the library after a reconcile."
                    : dialog.kind === "rename"
                      ? "Enter a new name. The extension can be changed, but Mediapump may treat a changed extension as a different media type."
                      : `Destination is relative to “${roots.find((item) => item.path === root)?.name ?? "this managed folder"}”. Leave empty to use the root folder. Existing files at the destination are never overwritten.`}
                </DialogDescription>
              </DialogHeader>
              <div className="mt-4 space-y-1.5">
                <Label htmlFor={`${ids}-dialog-value`}>
                  {dialog.kind === "newFolder" ? "Folder name" : dialog.kind === "rename" ? "New name" : "Destination folder"}
                </Label>
                <Input
                  id={`${ids}-dialog-value`}
                  value={dialogValue}
                  onChange={(event) => setDialogValue(event.target.value)}
                  placeholder={
                    dialog.kind === "newFolder"
                      ? "e.g. Season 1"
                      : dialog.kind === "rename"
                        ? "New name"
                        : "e.g. Archive/2025 (leave empty for the root)"
                  }
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                  autoFocus
                />
                {dialog.kind === "move" && (
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Moving a folder also updates any library records inside it. Active downloads writing to one of these files could fail.
                  </p>
                )}
                {dialog.kind === "copy" && (
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Copies are imported into the library when they appear in a managed media folder. Duplicate copies may be flagged.
                  </p>
                )}
              </div>
              <DialogFooter>
                <Button type="button" variant="outline" onClick={() => setDialog(null)} disabled={busy !== null}>
                  Cancel
                </Button>
                <Button type="submit" disabled={busy !== null}>
                  {busy === dialog.kind ? (
                    <Loader2 className="animate-spin" />
                  ) : dialog.kind === "newFolder" ? (
                    <FolderPlus />
                  ) : dialog.kind === "rename" ? (
                    <Pencil />
                  ) : dialog.kind === "move" ? (
                    <FolderOpen />
                  ) : (
                    <Copy />
                  )}
                  {busy === dialog.kind
                    ? "Working…"
                    : dialog.kind === "newFolder"
                      ? "Create folder"
                      : dialog.kind === "rename"
                        ? "Rename"
                        : dialog.kind === "move"
                          ? "Move"
                          : "Copy"}
                </Button>
              </DialogFooter>
            </form>
          ) : null}
        </DialogContent>
      </Dialog>
    </div>
  );
}

function UsageList({
  title,
  total,
  rows,
  empty = "No library files yet.",
}: {
  title: string;
  total: number;
  rows: { name: string; bytes: number; count: number }[];
  empty?: string;
}) {
  const sorted = [...rows].sort((a, b) => b.bytes - a.bytes).slice(0, 5);
  return (
    <div className="rounded-lg border border-border/70 bg-card/50 p-4">
      <p className="mono-label mb-3">{title}</p>
      {sorted.length === 0 ? (
        <p className="text-xs leading-relaxed text-muted-foreground">{empty}</p>
      ) : (
        <ul className="space-y-3">
          {sorted.map((row) => (
            <li key={row.name}>
              <div className="flex items-center justify-between gap-2 text-xs">
                <span className="truncate uppercase text-foreground/85">{row.name || "Uncategorized"}</span>
                <span className="shrink-0 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                  {formatBytes(row.bytes)}
                </span>
              </div>
              <div className="mt-1.5 h-1.5 overflow-hidden rounded-full bg-muted/70">
                <div
                  className="h-full rounded-full bg-brand/80"
                  style={{ width: `${total > 0 ? Math.max(3, Math.min(100, (row.bytes / total) * 100)) : 0}%` }}
                />
              </div>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
