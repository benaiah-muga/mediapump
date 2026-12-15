import * as React from "react";
import { AlertTriangle, Film, ListVideo, Loader2, RadioTower, RotateCcw } from "lucide-react";
import { Button } from "@/components/ui/button";
import { Badge } from "@/components/ui/badge";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { VideoReview } from "@/components/video-review";
import { CollectionReview } from "@/components/collection-review";
import { useProfiles, useSettings } from "@/hooks/use-api";
import { useReview } from "@/providers/review";
import { cn } from "@/lib/utils";
import type { MediaInfo } from "@/types";

function hostOf(raw: string): string {
  try {
    return new URL(raw).hostname.replace(/^www\./, "");
  } catch {
    return raw;
  }
}

function typeIcon(info?: MediaInfo) {
  if (!info) return Film;
  if (info.type === "channel") return RadioTower;
  if (info.type === "playlist") return ListVideo;
  return Film;
}

function typeLabel(info?: MediaInfo): string {
  if (!info) return "Link";
  if (info.type === "channel") return "Channel";
  if (info.type === "playlist") return "Playlist";
  return "Video";
}

export function ReviewDialog() {
  const { open, setOpen, items, retryItem, isAnalyzing } = useReview();
  const settingsQuery = useSettings();
  const profilesQuery = useProfiles();
  const [selectedKey, setSelectedKey] = React.useState("");

  React.useEffect(() => {
    if (items.length > 0 && !items.some((item) => item.key === selectedKey)) {
      setSelectedKey(items[0].key);
    }
    if (items.length === 0) setSelectedKey("");
  }, [items, selectedKey]);

  const selected = items.find((item) => item.key === selectedKey) ?? items[0];
  const settings = settingsQuery.data?.settings;
  const profiles = profilesQuery.data?.items;
  const loadingSettings = settingsQuery.isLoading || profilesQuery.isLoading;
  const settingsError = settingsQuery.isError || profilesQuery.isError;

  const sourceButton = (item: (typeof items)[number], compact: boolean) => {
    const Icon = item.status === "loading" ? Loader2 : item.status === "error" ? AlertTriangle : typeIcon(item.info);
    const active = item.key === selected?.key;
    const label =
      item.status === "ready" && item.info
        ? item.info.title
        : item.status === "error"
          ? "Couldn't read this link"
          : `Reading ${hostOf(item.url)}`;
    return (
      <button
        key={`${compact ? "mobile" : "rail"}-${item.key}`}
        type="button"
        onClick={() => setSelectedKey(item.key)}
        aria-current={active ? "true" : undefined}
        className={cn(
          "flex w-full min-w-0 items-start gap-2.5 rounded-md border px-2.5 py-2.5 text-left transition-colors",
          active ? "border-brand/35 bg-brand/[0.07]" : "border-transparent hover:bg-accent/60",
          compact && "w-auto max-w-[200px] shrink-0",
        )}
      >
        <Icon
          className={cn(
            "mt-0.5 size-4 shrink-0",
            item.status === "error" ? "text-destructive" : item.status === "loading" ? "animate-spin text-brand" : "text-muted-foreground",
          )}
          aria-hidden="true"
        />
        <span className="min-w-0">
          <span className="block truncate text-xs font-medium text-foreground">{label}</span>
          <span className="mt-0.5 block truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
            {item.status === "ready" ? typeLabel(item.info) : item.status === "loading" ? "Analyzing" : "Needs attention"} ·{" "}
            {hostOf(item.url)}
          </span>
        </span>
      </button>
    );
  };

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="flex h-[min(92dvh,940px)] max-w-5xl flex-col gap-0 overflow-hidden p-0">
        <DialogHeader className="shrink-0 border-b border-border/70 px-5 py-4 pr-12 sm:px-6 sm:pr-14">
          <div className="flex flex-wrap items-center gap-2">
            <DialogTitle>Review downloads</DialogTitle>
            {items.length > 1 && <Badge variant="outline">{items.length} links</Badge>}
            {isAnalyzing && (
              <Badge variant="brand">
                <Loader2 className="size-3 animate-spin" /> Reading links
              </Badge>
            )}
          </div>
          <DialogDescription>
            Check the metadata, format, and destination before adding jobs. Nothing downloads until you press the button.
          </DialogDescription>
        </DialogHeader>

        {items.length > 1 && (
          <div
            className="flex shrink-0 gap-2 overflow-x-auto border-b border-border/60 bg-muted/20 px-3 py-2 no-scrollbar md:hidden"
            aria-label="Links in this review"
          >
            {items.map((item) => sourceButton(item, true))}
          </div>
        )}

        <div className="flex min-h-0 flex-1">
          {items.length > 1 && (
            <aside
              className="hidden w-60 shrink-0 flex-col overflow-y-auto border-r border-border/60 bg-muted/20 p-2 md:flex"
              aria-label="Links in this review"
            >
              <p className="mono-label px-2.5 pb-2 pt-1">Sources</p>
              <div className="space-y-1">{items.map((item) => sourceButton(item, false))}</div>
            </aside>
          )}
          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            {!selected && (
              <div className="flex h-full items-center justify-center p-8 text-sm text-muted-foreground">No links in this review.</div>
            )}
            {selected?.status === "loading" && (
              <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center">
                <span className="inline-flex size-10 items-center justify-center rounded-md border border-border/80 bg-muted/40 text-brand">
                  <Loader2 className="size-5 animate-spin" />
                </span>
                <div>
                  <p className="text-sm font-medium text-foreground">Reading {hostOf(selected.url)}</p>
                  <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                    Mediapump is fetching the title, thumbnail, available formats, and subtitle tracks. This usually takes a few seconds.
                  </p>
                </div>
              </div>
            )}
            {selected?.status === "error" && selected.failure && (
              <div className="flex h-full items-center justify-center p-6">
                <div className="w-full max-w-lg rounded-lg border border-destructive/25 bg-destructive/[0.045] p-5">
                  <div className="flex items-start gap-3">
                    <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-destructive/30 bg-destructive/10 text-destructive">
                      <AlertTriangle className="size-4" />
                    </span>
                    <div className="min-w-0">
                      <p className="mono-label text-destructive">{selected.failure.code.replace(/_/g, " ")}</p>
                      <p className="mt-1.5 text-sm font-medium text-foreground">{selected.failure.message}</p>
                      {selected.failure.recommendation && (
                        <p className="mt-1.5 text-xs leading-relaxed text-muted-foreground">{selected.failure.recommendation}</p>
                      )}
                      {selected.failure.detail && (
                        <details className="mt-3">
                          <summary className="cursor-pointer font-mono text-[10px] uppercase tracking-wide text-muted-foreground hover:text-foreground">
                            Technical detail
                          </summary>
                          <pre className="mt-1.5 max-h-32 overflow-y-auto whitespace-pre-wrap break-words rounded bg-background/50 p-2 font-mono text-[10px] leading-relaxed text-muted-foreground">
                            {selected.failure.detail}
                          </pre>
                        </details>
                      )}
                      <div className="mt-4 flex flex-wrap gap-2">
                        <Button type="button" size="sm" onClick={() => retryItem(selected.key)}>
                          <RotateCcw /> Try again
                        </Button>
                      </div>
                    </div>
                  </div>
                </div>
              </div>
            )}
            {selected?.status === "ready" &&
              selected.info &&
              (loadingSettings ? (
                <div className="flex h-full flex-col items-center justify-center gap-3 p-8 text-center text-sm text-muted-foreground">
                  <Loader2 className="size-5 animate-spin text-brand" />
                  Loading your download profiles…
                </div>
              ) : settingsError || !settings || !profiles ? (
                <div className="flex h-full items-center justify-center p-8">
                  <div className="text-center">
                    <p className="text-sm font-medium">Your settings and profiles couldn't be loaded.</p>
                    <p className="mt-1 text-xs text-muted-foreground">Mediapump needs them to calculate format and destination options.</p>
                    <Button
                      variant="outline"
                      size="sm"
                      className="mt-4"
                      onClick={() => {
                        void settingsQuery.refetch();
                        void profilesQuery.refetch();
                      }}
                    >
                      Try again
                    </Button>
                  </div>
                </div>
              ) : selected.info.type === "playlist" || selected.info.type === "channel" ? (
                <CollectionReview key={selected.key} info={selected.info} settings={settings} profiles={profiles} />
              ) : (
                <VideoReview key={selected.key} info={selected.info} settings={settings} profiles={profiles} />
              ))}
          </div>
        </div>
      </DialogContent>
    </Dialog>
  );
}
