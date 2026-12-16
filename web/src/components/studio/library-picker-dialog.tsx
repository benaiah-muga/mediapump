import * as React from "react";
import { Check, Loader2, Search } from "lucide-react";
import { libraryThumbnailUrl } from "@/api";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { NativeDialog } from "@/components/ui/native-dialog";
import { useDebouncedValue, useLibrary } from "@/hooks/use-api";
import { cn } from "@/lib/utils";
import { formatDuration } from "@/lib/format";
import type { LibraryFile } from "@/types";

type PickerKind = "video" | "audio" | "image" | "any";

interface LibraryPickerDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onSelect: (files: LibraryFile[]) => void;
  kind?: PickerKind;
  multiple?: boolean;
  title?: string;
  filter?: (file: LibraryFile) => boolean;
}

const KIND_LABEL: Record<PickerKind, string> = {
  video: "video",
  audio: "audio",
  image: "image",
  any: "media",
};

function fileKind(file: LibraryFile): "video" | "audio" | "image" {
  if (file.kind === "image" || file.kind === "audio" || file.kind === "video") return file.kind;
  if (["jpg", "jpeg", "png", "webp", "avif", "gif", "bmp", "tiff", "tif", "ico"].includes((file.container ?? "").toLowerCase()))
    return "image";
  if (!file.width && ["mp3", "m4a", "opus", "flac", "wav", "ogg", "aac"].includes((file.container ?? "").toLowerCase())) return "audio";
  return "video";
}

export function LibraryPickerDialog({
  open,
  onOpenChange,
  onSelect,
  kind = "any",
  multiple = false,
  title,
  filter,
}: LibraryPickerDialogProps) {
  const [search, setSearch] = React.useState("");
  const debouncedSearch = useDebouncedValue(search, 250);
  const [selected, setSelected] = React.useState<Set<string>>(new Set());
  const query = useLibrary({
    q: debouncedSearch.trim() || undefined,
    kind: kind === "any" ? undefined : kind,
    limit: 80,
    sort: "title",
    order: "asc",
  });
  const items = (query.data?.items ?? []).filter((file) => !file.missing && (!filter || filter(file)));

  React.useEffect(() => {
    if (!open) return;
    setSelected(new Set());
  }, [open]);

  const choose = (file: LibraryFile) => {
    if (multiple) {
      setSelected((previous) => {
        const next = new Set(previous);
        if (next.has(file.id)) next.delete(file.id);
        else next.add(file.id);
        return next;
      });
      return;
    }
    onSelect([file]);
    onOpenChange(false);
  };

  const confirm = () => {
    const files = items.filter((file) => selected.has(file.id));
    if (files.length === 0) return;
    onSelect(files);
    onOpenChange(false);
  };

  return (
    <NativeDialog
      open={open}
      onOpenChange={onOpenChange}
      title={title ?? `Choose ${KIND_LABEL[kind]}`}
      description="Pick from the local library. Use Import files to add something new from this computer."
      closeOnBackdrop
      footer={
        <>
          <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          {multiple && (
            <Button type="button" variant="brand" onClick={confirm} disabled={selected.size === 0}>
              Choose {selected.size > 0 ? selected.size : ""}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="library-picker-search">Search the library</Label>
          <div className="relative">
            <Search
              className="pointer-events-none absolute left-3 top-1/2 size-3.5 -translate-y-1/2 text-muted-foreground"
              aria-hidden="true"
            />
            <Input
              id="library-picker-search"
              autoFocus
              value={search}
              onChange={(event) => setSearch(event.target.value)}
              placeholder={`Search ${KIND_LABEL[kind]} by title`}
              className="pl-9"
            />
          </div>
        </div>
        {query.isLoading ? (
          <div className="flex items-center gap-2 py-8 text-sm text-muted-foreground" role="status">
            <Loader2 className="size-4 animate-spin" /> Reading the library
          </div>
        ) : query.isError ? (
          <p className="rounded-md border border-destructive/25 bg-destructive/[0.06] px-3 py-2 text-xs text-destructive">
            The library could not be read. Close the dialog and try again.
          </p>
        ) : items.length === 0 ? (
          <div className="rounded-lg border border-dashed border-border px-4 py-10 text-center">
            <p className="text-sm font-medium">No matching {KIND_LABEL[kind]}</p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              Import a file from this computer or reconcile the library if it was added outside Mediapump.
            </p>
          </div>
        ) : (
          <ul className="grid gap-2 sm:grid-cols-2">
            {items.map((file) => {
              const selectedItem = selected.has(file.id);
              return (
                <li key={file.id}>
                  <button
                    type="button"
                    onClick={() => choose(file)}
                    aria-pressed={multiple ? selectedItem : undefined}
                    className={cn(
                      "flex w-full items-center gap-3 rounded-lg border p-2 text-left transition-colors",
                      selectedItem ? "border-brand/60 bg-brand/[0.06]" : "border-border/70 bg-background/40 hover:border-foreground/25",
                    )}
                  >
                    <div className="w-20 shrink-0">
                      <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={fileKind(file)} alt="" />
                    </div>
                    <div className="min-w-0 flex-1">
                      <p className="line-clamp-2 text-[12px] font-medium leading-snug">{file.title}</p>
                      <p className="mt-1 flex flex-wrap items-center gap-1.5 font-mono text-[9px] uppercase tracking-wide text-muted-foreground">
                        <Badge variant="outline" className="px-1.5 py-0 text-[8px]">
                          {fileKind(file)}
                        </Badge>
                        {file.duration > 0 && <span>{formatDuration(file.duration)}</span>}
                        {file.width && file.height && (
                          <span>
                            {file.width}×{file.height}
                          </span>
                        )}
                      </p>
                    </div>
                    {multiple && (
                      <span
                        className={cn(
                          "inline-flex size-5 shrink-0 items-center justify-center rounded border",
                          selectedItem ? "border-brand bg-brand text-brand-foreground" : "border-border text-transparent",
                        )}
                        aria-hidden="true"
                      >
                        <Check className="size-3.5" />
                      </span>
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        )}
        {kind === "any" && (
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            The picker shows titles and metadata already indexed by the daemon. Nothing is uploaded to an external service.
          </p>
        )}
      </div>
    </NativeDialog>
  );
}
