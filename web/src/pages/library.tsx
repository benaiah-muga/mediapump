import * as React from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  BookmarkPlus,
  FolderPlus,
  Grid3X3,
  LibraryBig,
  List as ListIcon,
  Loader2,
  RefreshCcw,
  Search,
  Star,
  Trash2,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryThumbnailUrl } from "@/api";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { LibraryDetailDialog } from "@/components/library-detail-dialog";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Textarea } from "@/components/ui/textarea";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { FilterTabs } from "@/components/ui/filter-tabs";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useCollections, useDebouncedValue, useLibrary } from "@/hooks/use-api";
import { formatBytes, formatDuration, timeAgo } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { LibraryFile, ReconcileSummary } from "@/types";

const VIEWS = [
  { key: "all", label: "All" },
  { key: "favorites", label: "Favorites" },
  { key: "recent", label: "Recent" },
  { key: "continue", label: "Continue" },
  { key: "duplicates", label: "Duplicates" },
] as const;

const MEDIA_TYPES = [
  { value: "video", label: "Video" },
  { value: "audio", label: "Audio" },
  { value: "image", label: "Images" },
] as const;

const SORTS = [
  { value: "downloaded_desc", label: "Newest first", sort: "downloaded_at", order: "desc" },
  { value: "downloaded_asc", label: "Oldest first", sort: "downloaded_at", order: "asc" },
  { value: "title_asc", label: "Title A–Z", sort: "title", order: "asc" },
  { value: "size_desc", label: "Largest first", sort: "size", order: "desc" },
  { value: "duration_desc", label: "Longest first", sort: "duration", order: "desc" },
] as const;

type ViewKey = (typeof VIEWS)[number]["key"];
type SortKey = (typeof SORTS)[number]["value"];
type BulkDialog = "collection" | "remove" | "delete" | null;

function fileKind(file: LibraryFile): "video" | "audio" | "image" {
  if (file.kind === "video" || file.kind === "audio" || file.kind === "image") return file.kind;
  if (["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico"].includes((file.container ?? "").toLowerCase()))
    return "image";
  return ["mp3", "m4a", "opus", "flac", "wav", "ogg", "aac"].includes((file.container ?? "").toLowerCase()) && !file.width
    ? "audio"
    : "video";
}

function formatMeta(file: LibraryFile): string {
  const parts = [];
  if (file.height) parts.push(`${file.height}p`);
  if (file.container) parts.push(file.container.toUpperCase());
  if (file.size) parts.push(formatBytes(file.size));
  return parts.join(" · ");
}

export default function LibraryPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const ids = React.useId();
  const [search, setSearch] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const [view, setView] = React.useState<ViewKey>("all");
  const [sort, setSort] = React.useState<SortKey>("downloaded_desc");
  const [kind, setKind] = React.useState("");
  const [channel, setChannel] = React.useState("");
  const [category, setCategory] = React.useState("");
  const [tag, setTag] = React.useState("");
  const [collectionId, setCollectionId] = React.useState("");
  const [layout, setLayout] = React.useState<"grid" | "list">("grid");
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const [selectedId, setSelectedId] = React.useState<string | null>(() => searchParams.get("file"));
  const [bulkDialog, setBulkDialog] = React.useState<BulkDialog>(null);
  const [bulkCollectionId, setBulkCollectionId] = React.useState("");
  const [busy, setBusy] = React.useState<string | null>(null);
  const [reconcileSummary, setReconcileSummary] = React.useState<ReconcileSummary | null>(null);
  const [collectionDialogOpen, setCollectionDialogOpen] = React.useState(false);
  const [newCollectionName, setNewCollectionName] = React.useState("");
  const [newCollectionDescription, setNewCollectionDescription] = React.useState("");
  const sortSpec = SORTS.find((item) => item.value === sort) ?? SORTS[0];

  const collectionsQuery = useCollections();
  const collections = collectionsQuery.data?.items ?? [];

  React.useEffect(() => {
    const linkedFile = searchParams.get("file");
    if (linkedFile && linkedFile !== selectedId) setSelectedId(linkedFile);
  }, [searchParams, selectedId]);

  const params = React.useMemo(
    () => ({
      q: debouncedSearch.trim() || undefined,
      view: view === "all" ? undefined : view,
      sort: sortSpec.sort,
      order: sortSpec.order,
      kind: kind || undefined,
      channel: channel || undefined,
      category: category || undefined,
      tag: tag || undefined,
      collectionId: collectionId || undefined,
      limit: 200,
    }),
    [debouncedSearch, view, sortSpec, kind, channel, category, tag, collectionId],
  );

  const { data, isLoading, isFetching, isError, refetch } = useLibrary(params);
  const items = data?.items ?? [];
  const facets = data?.facets;
  const hasFilters = Boolean(debouncedSearch.trim() || kind || channel || category || tag || collectionId || view !== "all");

  React.useEffect(() => {
    if (!data) return;
    setSelected((previous) => {
      const present = new Set(data.items.map((file) => file.id));
      return new Set([...previous].filter((id) => present.has(id)));
    });
  }, [data]);

  const clearFilters = () => {
    setSearch("");
    setKind("");
    setChannel("");
    setCategory("");
    setTag("");
    setCollectionId("");
  };

  const openDetail = (id: string) => {
    setSelectedId(id);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set("file", id);
        return next;
      },
      { replace: true },
    );
  };

  const closeDetail = (open: boolean) => {
    if (open) return;
    setSelectedId(null);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.delete("file");
        return next;
      },
      { replace: true },
    );
  };

  const toggleSelected = (id: string) => {
    setSelected((previous) => {
      const next = new Set(previous);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const selectAllVisible = () => setSelected(new Set(items.map((file) => file.id)));
  const clearSelection = () => setSelected(new Set());

  const reconcile = async () => {
    setBusy("reconcile");
    try {
      const summary = await api.library.reconcile();
      setReconcileSummary(summary);
      toast.success("Library reconciled with disk", {
        description: `${summary.imported} imported · ${summary.moved} moved · ${summary.missing} missing · ${summary.found} restored`,
      });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["storage"] });
    } catch (error) {
      toast.error("Couldn't reconcile the library", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const createCollection = async () => {
    if (!newCollectionName.trim()) {
      toast.error("Enter a collection name.");
      return;
    }
    setBusy("collection");
    try {
      const created = await api.collections.create({ name: newCollectionName.trim(), description: newCollectionDescription.trim() });
      toast.success("Collection created");
      await queryClient.invalidateQueries({ queryKey: ["collections"] });
      setCollectionDialogOpen(false);
      setNewCollectionName("");
      setNewCollectionDescription("");
      setCollectionId(created.id);
    } catch (error) {
      toast.error("Couldn't create the collection", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const addSelectedToCollection = async () => {
    if (!bulkCollectionId) {
      toast.error("Choose a collection.");
      return;
    }
    setBusy("bulk");
    try {
      const result = await api.collections.addFiles(bulkCollectionId, [...selected]);
      toast.success("Added to collection", { description: `${result.added} file${result.added === 1 ? "" : "s"} added.` });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["collections"] });
      setBulkDialog(null);
      setSelected(new Set());
    } catch (error) {
      toast.error("Couldn't add those files", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const removeSelected = async (deleteFiles: boolean) => {
    setBusy("bulk");
    const idsToRemove = [...selected];
    let removed = 0;
    let failed = 0;
    try {
      // Small sequential chunks keep the local SQLite connection and filesystem responsive.
      for (let index = 0; index < idsToRemove.length; index += 8) {
        const chunk = idsToRemove.slice(index, index + 8);
        const results = await Promise.allSettled(chunk.map((id) => api.library.remove(id, deleteFiles)));
        for (const result of results) {
          if (result.status === "fulfilled") removed += 1;
          else failed += 1;
        }
      }
      toast.success(deleteFiles ? "Files deleted" : "Removed from library", {
        description: `${removed} file${removed === 1 ? "" : "s"} ${deleteFiles ? "deleted from disk" : "removed; the files stay on disk"}${failed ? `, ${failed} failed` : ""}.`,
      });
      setBulkDialog(null);
      setSelected(new Set());
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["storage"] });
      await queryClient.invalidateQueries({ queryKey: ["collections"] });
    } catch (error) {
      toast.error("Couldn't complete that action", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Collection"
        title="Media library"
        description="Your local files: searchable, taggable, playable, and organized. Nothing here lives in a cloud account."
        actions={
          <>
            <Button variant="outline" onClick={() => setCollectionDialogOpen(true)} disabled={busy !== null}>
              <FolderPlus /> New collection
            </Button>
            <Button variant="outline" onClick={() => void reconcile()} disabled={busy !== null}>
              {busy === "reconcile" ? <Loader2 className="animate-spin" /> : <RefreshCcw />} Reconcile with disk
            </Button>
          </>
        }
      />

      {reconcileSummary && (
        <div
          className="mb-5 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-brand/25 bg-brand/[0.05] px-4 py-3 text-xs"
          role="status"
        >
          <span>
            <strong className="font-medium text-foreground">Reconciled.</strong>{" "}
            <span className="text-muted-foreground">
              {reconcileSummary.checked} records checked · {reconcileSummary.imported} new media imported · {reconcileSummary.moved} moved ·{" "}
              {reconcileSummary.found} restored · {reconcileSummary.missing} missing.
            </span>
          </span>
          <Button
            type="button"
            variant="ghost"
            size="iconSm"
            aria-label="Dismiss reconciliation result"
            onClick={() => setReconcileSummary(null)}
          >
            <X />
          </Button>
        </div>
      )}

      <div className="mb-4">
        <FilterTabs
          value={view}
          onChange={setView}
          label="Library view"
          options={VIEWS.map((entry) => ({ value: entry.key, label: entry.label }))}
        />
      </div>

      <div className="mb-4 space-y-3 rounded-lg border border-border/70 bg-card/40 p-3 sm:p-4">
        <div className="flex flex-col gap-3 lg:flex-row lg:items-end">
          <div className="min-w-0 flex-1 space-y-1.5">
            <Label htmlFor={`${ids}-search`} className="text-[11px] text-muted-foreground">
              Search library
            </Label>
            <div className="relative">
              <Search
                className="pointer-events-none absolute left-2.5 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
                aria-hidden="true"
              />
              <Input
                id={`${ids}-search`}
                value={search}
                onChange={(event) => setSearch(event.target.value)}
                placeholder="Title, channel, tag, path…"
                className="pl-8"
                autoCapitalize="none"
                autoCorrect="off"
                spellCheck={false}
              />
            </div>
          </div>
          <div className="w-full space-y-1.5 sm:w-[190px]">
            <Label htmlFor={`${ids}-sort`} className="text-[11px] text-muted-foreground">
              Sort
            </Label>
            <Select value={sort} onValueChange={(value) => setSort(value as SortKey)}>
              <SelectTrigger id={`${ids}-sort`}>
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {SORTS.map((entry) => (
                  <SelectItem key={entry.value} value={entry.value}>
                    {entry.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="flex items-center gap-1 self-end rounded-md border border-border/70 bg-background/40 p-1">
            <Button
              type="button"
              variant={layout === "grid" ? "secondary" : "ghost"}
              size="iconSm"
              aria-label="Grid view"
              aria-pressed={layout === "grid"}
              onClick={() => setLayout("grid")}
            >
              <Grid3X3 />
            </Button>
            <Button
              type="button"
              variant={layout === "list" ? "secondary" : "ghost"}
              size="iconSm"
              aria-label="List view"
              aria-pressed={layout === "list"}
              onClick={() => setLayout("list")}
            >
              <ListIcon />
            </Button>
          </div>
        </div>
        <div className="grid gap-3 border-t border-border/60 pt-3 sm:grid-cols-2 lg:grid-cols-5">
          <FilterSelect
            id={`${ids}-kind`}
            label="Media type"
            value={kind}
            onChange={setKind}
            options={[...MEDIA_TYPES]}
            allLabel="All media"
          />
          <FilterSelect
            id={`${ids}-channel`}
            label="Channel"
            value={channel}
            onChange={setChannel}
            options={facets?.channels ?? []}
            allLabel="All channels"
          />
          <FilterSelect
            id={`${ids}-category`}
            label="Category"
            value={category}
            onChange={setCategory}
            options={facets?.categories ?? []}
            allLabel="All categories"
          />
          <FilterSelect id={`${ids}-tag`} label="Tag" value={tag} onChange={setTag} options={facets?.tags ?? []} allLabel="All tags" />
          <FilterSelect
            id={`${ids}-collection`}
            label="Collection"
            value={collectionId}
            onChange={setCollectionId}
            options={collections.map((collection) => ({ value: collection.id, label: collection.name }))}
            allLabel="All collections"
          />
        </div>
      </div>

      <div className="mb-4 flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
            {data ? `${data.total} file${data.total === 1 ? "" : "s"}${hasFilters ? " match" : ""}` : "Loading…"}
          </span>
          {isFetching && <Loader2 className="size-3.5 animate-spin text-brand" aria-label="Refreshing library" />}
          {hasFilters && (
            <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground" onClick={clearFilters}>
              <X /> Clear filters
            </Button>
          )}
        </div>
        <div className="flex items-center gap-2">
          {items.length > 0 && (
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="h-7 px-2 text-xs text-muted-foreground"
              onClick={selected.size === items.length ? clearSelection : selectAllVisible}
            >
              {selected.size === items.length && items.length > 0 ? "Deselect all" : `Select all ${items.length}`}
            </Button>
          )}
        </div>
      </div>

      {selected.size > 0 && (
        <div className="sticky top-[3.75rem] z-20 mb-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-brand/30 bg-popover/95 px-3 py-2.5 shadow-float backdrop-blur">
          <div className="flex items-center gap-2 text-xs">
            <span className="inline-flex size-5 items-center justify-center rounded-full bg-brand/15 font-mono text-[10px] text-brand">
              {selected.size}
            </span>
            <span className="font-medium">selected</span>
            <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs text-muted-foreground" onClick={clearSelection}>
              <X /> Clear
            </Button>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={() => setBulkDialog("collection")} disabled={busy !== null}>
              <BookmarkPlus /> Add to collection
            </Button>
            <Button type="button" variant="outline" size="sm" onClick={() => setBulkDialog("remove")} disabled={busy !== null}>
              <Trash2 /> Remove
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="text-destructive hover:bg-destructive/10 hover:text-destructive"
              onClick={() => setBulkDialog("delete")}
              disabled={busy !== null}
            >
              <Trash2 /> Delete files…
            </Button>
          </div>
        </div>
      )}

      {isError && !data ? (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="text-destructive">The library couldn't be loaded.</span>
          <Button type="button" variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : isLoading && !data ? (
        <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {[0, 1, 2, 3, 4, 5].map((index) => (
            <div key={index} className="skeleton aspect-[16/12] rounded-lg" />
          ))}
        </div>
      ) : items.length === 0 ? (
        hasFilters ? (
          <EmptyState
            icon={LibraryBig}
            title="No files match these filters"
            description="Try a different search, clear a filter, or reconcile if you added files to your download folder outside Mediapump."
            action={
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  clearFilters();
                  setView("all");
                }}
              >
                Clear filters
              </Button>
            }
          />
        ) : (
          <EmptyState
            icon={LibraryBig}
            title="Your library is ready for its first file"
            description="Finished downloads appear here automatically with thumbnails, formats, tags, and a built-in player."
            action={
              <Button asChild size="sm">
                <Link to="/">Paste a link on Overview</Link>
              </Button>
            }
          />
        )
      ) : layout === "grid" ? (
        <ul className="grid gap-3 sm:grid-cols-2 xl:grid-cols-3">
          {items.map((file, index) => (
            <li key={file.id}>
              <LibraryCard
                file={file}
                selected={selected.has(file.id)}
                onToggle={() => toggleSelected(file.id)}
                onOpen={() => openDetail(file.id)}
                eager={index < 3}
              />
            </li>
          ))}
        </ul>
      ) : (
        <ul className="divide-y divide-border/60 overflow-hidden rounded-lg border border-border/70 bg-card/40">
          {items.map((file) => (
            <LibraryListItem
              key={file.id}
              file={file}
              selected={selected.has(file.id)}
              onToggle={() => toggleSelected(file.id)}
              onOpen={() => openDetail(file.id)}
            />
          ))}
        </ul>
      )}

      <LibraryDetailDialog fileId={selectedId} onOpenChange={closeDetail} />

      <Dialog open={collectionDialogOpen} onOpenChange={setCollectionDialogOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>New collection</DialogTitle>
            <DialogDescription>
              Group files by project, topic, course, or anything else. A file can belong to several collections.
            </DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(event) => {
              event.preventDefault();
              void createCollection();
            }}
            className="space-y-4"
          >
            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-new-collection`}>Name</Label>
              <Input
                id={`${ids}-new-collection`}
                value={newCollectionName}
                onChange={(event) => setNewCollectionName(event.target.value)}
                maxLength={80}
                placeholder="e.g. TypeScript talks"
                autoFocus
              />
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-new-collection-description`}>
                Description <span className="font-normal text-muted-foreground">(optional)</span>
              </Label>
              <Textarea
                id={`${ids}-new-collection-description`}
                value={newCollectionDescription}
                onChange={(event) => setNewCollectionDescription(event.target.value)}
                rows={2}
                className="min-h-[64px]"
                maxLength={600}
              />
            </div>
            <DialogFooter>
              <Button type="button" variant="outline" onClick={() => setCollectionDialogOpen(false)} disabled={busy !== null}>
                Cancel
              </Button>
              <Button type="submit" disabled={busy !== null || !newCollectionName.trim()}>
                {busy === "collection" ? <Loader2 className="animate-spin" /> : <FolderPlus />} Create collection
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      <Dialog
        open={bulkDialog === "collection"}
        onOpenChange={(open) => {
          if (!open) setBulkDialog(null);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Add to collection</DialogTitle>
            <DialogDescription>
              {selected.size} selected file{selected.size === 1 ? "" : "s"} will be added. Files keep their current collections too.
            </DialogDescription>
          </DialogHeader>
          {collections.length === 0 ? (
            <p className="text-sm leading-relaxed text-muted-foreground">
              No collections yet. Close this dialog and create one with <span className="font-medium text-foreground">New collection</span>.
            </p>
          ) : (
            <div className="space-y-1.5">
              <Label htmlFor={`${ids}-bulk-collection`}>Collection</Label>
              <Select value={bulkCollectionId} onValueChange={setBulkCollectionId}>
                <SelectTrigger id={`${ids}-bulk-collection`}>
                  <SelectValue placeholder="Choose a collection" />
                </SelectTrigger>
                <SelectContent>
                  {collections.map((collection) => (
                    <SelectItem key={collection.id} value={collection.id}>
                      {collection.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setBulkDialog(null)} disabled={busy !== null}>
              Cancel
            </Button>
            <Button type="button" onClick={() => void addSelectedToCollection()} disabled={busy !== null || !bulkCollectionId}>
              {busy === "bulk" ? <Loader2 className="animate-spin" /> : <BookmarkPlus />} Add to collection
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={bulkDialog === "remove" || bulkDialog === "delete"}
        onOpenChange={(open) => {
          if (!open) setBulkDialog(null);
        }}
      >
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>{bulkDialog === "delete" ? "Delete files permanently?" : "Remove from library?"}</DialogTitle>
            <DialogDescription>
              {bulkDialog === "delete"
                ? `This deletes ${selected.size} file${selected.size === 1 ? "" : "s"} from your download folder. This can't be undone. Any collection assignments for those files are removed too.`
                : `This removes ${selected.size} record${selected.size === 1 ? "" : "s"} from the library. The files stay on disk and can be re-imported with Reconcile.`}
            </DialogDescription>
          </DialogHeader>
          <div
            className={cn(
              "rounded-md border p-3 text-xs leading-relaxed",
              bulkDialog === "delete"
                ? "border-destructive/25 bg-destructive/[0.05] text-muted-foreground"
                : "border-border/70 bg-muted/20 text-muted-foreground",
            )}
          >
            {bulkDialog === "delete"
              ? "Downloaded files and any embedded metadata will be gone. If these files are part of a playlist sync, they'll be considered new only if the source still offers them."
              : "Reconciling your download folder will import the files again if they're still there."}
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setBulkDialog(null)} disabled={busy !== null}>
              Cancel
            </Button>
            <Button
              type="button"
              variant="destructive"
              onClick={() => void removeSelected(bulkDialog === "delete")}
              disabled={busy !== null}
            >
              {busy === "bulk" ? <Loader2 className="animate-spin" /> : <Trash2 />}
              {bulkDialog === "delete" ? "Delete files permanently" : "Remove from library"}
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function FilterSelect({
  id,
  label,
  value,
  onChange,
  options,
  allLabel,
}: {
  id: string;
  label: string;
  value: string;
  onChange: (value: string) => void;
  options: (string | { value: string; label: string })[];
  allLabel: string;
}) {
  return (
    <div className="space-y-1.5">
      <Label htmlFor={id} className="text-[11px] text-muted-foreground">
        {label}
      </Label>
      <Select value={value || "__all__"} onValueChange={(next) => onChange(next === "__all__" ? "" : next)}>
        <SelectTrigger id={id}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          <SelectItem value="__all__">{allLabel}</SelectItem>
          {options.map((option) => {
            const entry = typeof option === "string" ? { value: option, label: option } : option;
            return (
              <SelectItem key={entry.value} value={entry.value}>
                {entry.label}
              </SelectItem>
            );
          })}
        </SelectContent>
      </Select>
    </div>
  );
}

function SelectBox({ checked, onChange, label }: { checked: boolean; onChange: () => void; label: string }) {
  return (
    <label className="flex size-8 cursor-pointer items-center justify-center rounded-md bg-black/45 text-white backdrop-blur-sm transition-colors hover:bg-black/65">
      <input
        type="checkbox"
        checked={checked}
        onChange={onChange}
        aria-label={label}
        className="size-4 cursor-pointer accent-[hsl(var(--brand))]"
      />
    </label>
  );
}

function FileBadges({ file }: { file: LibraryFile }) {
  return (
    <>
      {fileKind(file) === "image" && <Badge variant="outline">Image</Badge>}
      {file.favorite && (
        <Badge variant="brand">
          <Star className="size-3" /> Favorite
        </Badge>
      )}
      {file.missing && <Badge variant="destructive">Missing</Badge>}
      {(file.duplicateCount ?? 0) > 1 && <Badge variant="warning">Duplicate</Badge>}
      {file.watched && <Badge variant="success">Watched</Badge>}
    </>
  );
}

function LibraryCard({
  file,
  selected,
  onToggle,
  onOpen,
  eager,
}: {
  file: LibraryFile;
  selected: boolean;
  onToggle: () => void;
  onOpen: () => void;
  eager?: boolean;
}) {
  return (
    <article
      className={cn(
        "group relative overflow-hidden rounded-lg border bg-card/50 transition-colors",
        selected ? "border-brand/45 bg-brand/[0.035]" : "border-border/70 hover:border-foreground/20",
      )}
    >
      <div className="absolute left-2 top-2 z-10">
        <SelectBox checked={selected} onChange={onToggle} label={`Select ${file.title}`} />
      </div>
      <button type="button" onClick={onOpen} className="block w-full text-left">
        <div className="relative">
          <Thumbnail
            src={libraryThumbnailUrl(file.id, file.updatedAt)}
            kind={fileKind(file)}
            alt=""
            eager={eager}
            rounded={false}
            className="rounded-t-lg"
          />
          {file.duration > 0 && (
            <span className="absolute bottom-2 right-2 rounded bg-black/75 px-1.5 py-0.5 font-mono text-[10px] leading-none text-white">
              {formatDuration(file.duration)}
            </span>
          )}
          {file.favorite && (
            <span
              className="absolute bottom-2 left-2 inline-flex size-7 items-center justify-center rounded-full bg-black/60 text-brand backdrop-blur-sm"
              aria-hidden="true"
            >
              <Star className="size-3.5 fill-current" />
            </span>
          )}
        </div>
        <div className="p-3">
          <div className="flex flex-wrap items-center gap-1.5">
            {file.missing && <Badge variant="destructive">Missing</Badge>}
            {(file.duplicateCount ?? 0) > 1 && <Badge variant="warning">Duplicate</Badge>}
            {file.watched && <Badge variant="success">Watched</Badge>}
          </div>
          <h3 className="mt-1.5 line-clamp-2 text-[13px] font-medium leading-snug text-foreground">{file.title}</h3>
          <p className="mt-1 truncate text-xs text-muted-foreground">{file.channel || "Unknown creator"}</p>
          <p className="mt-2 flex items-center justify-between gap-2 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
            <span className="truncate">{formatMeta(file)}</span>
            <span className="shrink-0">{timeAgo(file.downloadedAt)}</span>
          </p>
        </div>
      </button>
    </article>
  );
}

function LibraryListItem({
  file,
  selected,
  onToggle,
  onOpen,
}: {
  file: LibraryFile;
  selected: boolean;
  onToggle: () => void;
  onOpen: () => void;
}) {
  return (
    <li className={cn("flex items-center gap-3 px-3 py-2.5 transition-colors", selected && "bg-brand/[0.035]")}>
      <label className="flex size-8 shrink-0 cursor-pointer items-center justify-center">
        <input
          type="checkbox"
          checked={selected}
          onChange={onToggle}
          aria-label={`Select ${file.title}`}
          className="size-4 cursor-pointer accent-[hsl(var(--brand))]"
        />
      </label>
      <button type="button" onClick={onOpen} className="flex min-w-0 flex-1 items-center gap-3 text-left">
        <div className="w-20 shrink-0 sm:w-24">
          <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={fileKind(file)} alt="" />
        </div>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-1.5">
            <FileBadges file={file} />
          </div>
          <h3 className="mt-1 line-clamp-2 text-[13px] font-medium leading-snug text-foreground sm:line-clamp-1">{file.title}</h3>
          <p className="mt-0.5 truncate text-xs text-muted-foreground">{file.channel || "Unknown creator"}</p>
        </div>
        <div className="hidden w-28 shrink-0 text-right md:block">
          <p className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">{formatMeta(file)}</p>
          <p className="mt-1 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground/75">
            {formatDuration(file.duration)} · {timeAgo(file.downloadedAt)}
          </p>
        </div>
      </button>
    </li>
  );
}
