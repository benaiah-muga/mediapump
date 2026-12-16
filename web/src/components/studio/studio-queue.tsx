import * as React from "react";
import { Link } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  ArrowRightLeft,
  CheckCircle2,
  CircleX,
  Clock3,
  Clapperboard,
  Film,
  Images,
  LayoutGrid,
  Loader2,
  Music2,
  Pause,
  PauseCircle,
  Play,
  RefreshCw,
  RotateCcw,
  Scissors,
  Trash2,
  Wand2,
  XCircle,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { EmptyState } from "@/components/empty-state";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { NativeProgress } from "@/components/ui/native-progress";
import { Switch } from "@/components/ui/switch";
import { useConversions } from "@/hooks/use-api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { Conversion } from "@/types";

const STATUS_RANK: Record<string, number> = {
  running: 0,
  queued: 1,
  paused: 2,
  failed: 3,
  completed: 4,
  cancelled: 5,
};

function operationLabel(operation?: string): string {
  switch (operation) {
    case "image_edit":
      return "Image edit";
    case "image_batch":
      return "Image batch";
    case "image_collage":
      return "Contact sheet";
    case "image_gif_frames":
      return "GIF frames";
    case "extract_frames":
      return "Extract frames";
    case "video_export":
      return "Video export";
    case "audio_export":
      return "Audio export";
    default:
      return "Conversion";
  }
}

function operationIcon(operation?: string) {
  switch (operation) {
    case "image_edit":
      return Wand2;
    case "image_batch":
    case "image_gif_frames":
      return Images;
    case "image_collage":
      return LayoutGrid;
    case "extract_frames":
      return Scissors;
    case "video_export":
      return Clapperboard;
    case "audio_export":
      return Music2;
    case "convert":
      return ArrowRightLeft;
    default:
      return Film;
  }
}

function statusLabel(status: string): string {
  switch (status) {
    case "running":
      return "Processing";
    case "queued":
      return "Queued";
    case "paused":
      return "Paused";
    case "completed":
      return "Ready";
    case "failed":
      return "Failed";
    case "cancelled":
      return "Cancelled";
    default:
      return status;
  }
}

function statusTone(status: string): {
  variant: "outline" | "brand" | "success" | "destructive" | "warning";
  icon: React.ComponentType<{ className?: string }>;
} {
  switch (status) {
    case "running":
      return { variant: "brand", icon: Loader2 };
    case "queued":
      return { variant: "outline", icon: Clock3 };
    case "paused":
      return { variant: "warning", icon: PauseCircle };
    case "completed":
      return { variant: "success", icon: CheckCircle2 };
    case "failed":
      return { variant: "destructive", icon: CircleX };
    case "cancelled":
      return { variant: "outline", icon: XCircle };
    default:
      return { variant: "outline", icon: Clock3 };
  }
}

function targetLabel(job: Conversion): string {
  if (job.targetKind === "project") return "Project";
  return [job.targetFormat?.toUpperCase(), job.targetKind].filter(Boolean).join(" · ");
}

function sortJobs(items: Conversion[]): Conversion[] {
  return [...items].sort((left, right) => {
    const rank = (STATUS_RANK[left.status] ?? 9) - (STATUS_RANK[right.status] ?? 9);
    if (rank !== 0) return rank;
    if (left.status === "queued" || left.status === "running" || left.status === "paused") {
      const priority = (right.priority ?? 0) - (left.priority ?? 0);
      if (priority !== 0) return priority;
    }
    return Date.parse(right.createdAt) - Date.parse(left.createdAt);
  });
}

interface StudioQueueProps {
  limit?: number;
  showHeader?: boolean;
  showViewAll?: boolean;
  className?: string;
}

export function StudioQueue({ limit, showHeader = true, showViewAll = true, className }: StudioQueueProps) {
  const queryClient = useQueryClient();
  const query = useConversions();
  const [busy, setBusy] = React.useState<string | null>(null);
  const [showFinished, setShowFinished] = React.useState(true);
  const allItems = query.data?.items ?? [];
  const sorted = sortJobs(allItems);
  const filtered = showFinished ? sorted : sorted.filter((job) => !["completed", "failed", "cancelled"].includes(job.status));
  const items = limit ? filtered.slice(0, limit) : filtered;
  const activeCount = allItems.filter((job) => ["running", "queued", "paused"].includes(job.status)).length;

  const refresh = async () => {
    await queryClient.invalidateQueries({ queryKey: ["conversions"] });
    await queryClient.invalidateQueries({ queryKey: ["library"] });
  };

  const act = async (job: Conversion, action: string, run: () => Promise<unknown>, message: string) => {
    setBusy(`${job.id}:${action}`);
    try {
      await run();
      toast.success(message);
      await refresh();
    } catch (error) {
      toast.error("Couldn't update that job", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const runNext = async (job: Conversion) => {
    const queued = allItems.filter((item) => item.status === "queued").map((item) => item.id);
    await act(
      job,
      "next",
      () => api.studio.jobs.reorder([job.id, ...queued.filter((id) => id !== job.id)]),
      "Moved to the front of the queue",
    );
  };

  return (
    <section aria-label="Processing queue" className={className}>
      {showHeader && (
        <div className="flex flex-wrap items-end justify-between gap-3">
          <div>
            <p className="mono-label mb-1">Shared worker</p>
            <h2 className="font-display text-[1.05rem] font-semibold tracking-[-0.02em]">Jobs</h2>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              Conversions, image edits, frame extraction, and project exports share one persistent queue.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            {activeCount > 0 && <Badge variant="brand">{activeCount} active</Badge>}
            <Button type="button" variant="ghost" size="sm" onClick={() => void refresh()} aria-label="Refresh processing queue">
              <RefreshCw className={cn("size-3.5", query.isFetching && "animate-spin")} />
            </Button>
            {showViewAll && (
              <Button asChild variant="outline" size="sm">
                <Link to="/studio/queue">Open queue</Link>
              </Button>
            )}
          </div>
        </div>
      )}

      <div className="mt-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-border/70 bg-background/35 px-3 py-2">
        <div className="flex items-center gap-2">
          <Switch id="queue-show-finished" checked={showFinished} onCheckedChange={setShowFinished} />
          <label htmlFor="queue-show-finished" className="text-xs text-muted-foreground">
            Show finished jobs
          </label>
        </div>
        <p className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
          {allItems.filter((job) => job.status === "running").length} running · {allItems.filter((job) => job.status === "queued").length}{" "}
          queued
        </p>
      </div>

      {query.isLoading ? (
        <div className="mt-3 space-y-2">
          {[0, 1, 2].map((item) => (
            <div key={item} className="skeleton h-[74px] rounded-lg" />
          ))}
        </div>
      ) : query.isError ? (
        <div className="mt-3 rounded-lg border border-destructive/25 bg-destructive/[0.06] px-4 py-3 text-sm text-destructive">
          The processing queue could not be loaded.
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          className="mt-3"
          compact
          icon={ArrowRightLeft}
          title={showFinished ? "The queue is empty" : "No active processing"}
          description={
            showFinished
              ? "Start a conversion, image edit, or project export and it will appear here. Jobs continue in the daemon after you close this window."
              : "Turn on finished jobs to review completed conversions and exports."
          }
        />
      ) : (
        <ul className="mt-3 space-y-2">
          {items.map((job) => {
            const tone = statusTone(job.status);
            const Icon = operationIcon(job.operation);
            const StatusIcon = tone.icon;
            const active = job.status === "running";
            const detail = job.error || job.stage || "";
            const canPause = job.status === "running" || job.status === "queued";
            const canResume = job.status === "paused";
            const canCancel = ["running", "queued", "paused"].includes(job.status);
            const canRetry = ["failed", "cancelled"].includes(job.status);
            const canDelete = ["completed", "failed", "cancelled", "paused"].includes(job.status);
            const isBusy = busy?.startsWith(`${job.id}:`);
            return (
              <li key={job.id} className="rounded-lg border border-border/70 bg-card/50 p-3">
                <div className="flex items-start gap-3">
                  <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border/70 bg-muted/50 text-brand">
                    <Icon className="size-4" aria-hidden="true" />
                  </span>
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      <p className="min-w-0 truncate text-[13px] font-medium text-foreground">
                        {job.sourceTitle || "Untitled processing job"}
                      </p>
                      <Badge variant={tone.variant}>
                        <StatusIcon className={cn("size-3", active && "animate-spin")} />
                        {statusLabel(job.status)}
                      </Badge>
                    </div>
                    <p className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                      <span>{operationLabel(job.operation)}</span>
                      <span aria-hidden="true">·</span>
                      <span>{targetLabel(job)}</span>
                      {job.outputRoot ? (
                        <>
                          <span aria-hidden="true">·</span>
                          <span className="normal-case tracking-normal">{job.outputRoot}</span>
                        </>
                      ) : null}
                    </p>
                    {(active || job.status === "paused") && (
                      <div className="mt-2 space-y-1">
                        <NativeProgress value={job.progress} label={`${operationLabel(job.operation)} progress for ${job.sourceTitle}`} />
                        <p className="flex flex-wrap items-center gap-x-2 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                          <span>{Math.round(job.progress)}%</span>
                          {job.stage && <span>{job.stage}</span>}
                          {job.speed && <span>{job.speed}</span>}
                        </p>
                      </div>
                    )}
                    {detail && (
                      <p
                        className={cn(
                          "mt-2 line-clamp-2 text-[11px] leading-relaxed",
                          job.status === "failed" ? "text-destructive" : "text-muted-foreground",
                        )}
                        title={detail}
                      >
                        {detail}
                      </p>
                    )}
                    <p className="mt-2 flex flex-wrap items-center gap-2 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                      <span>{formatDateTime(job.createdAt)}</span>
                      {job.attempts ? <span>attempt {job.attempts}</span> : null}
                      {job.outputPaths && job.outputPaths.length > 1 ? <span>{job.outputPaths.length} files</span> : null}
                    </p>
                  </div>
                  <div className="flex shrink-0 flex-wrap items-center justify-end gap-1">
                    {job.status === "completed" && job.outputFileId && (
                      <Button asChild variant="outline" size="sm">
                        <Link to={`/library?file=${job.outputFileId}`}>Open</Link>
                      </Button>
                    )}
                    {job.status === "queued" && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void runNext(job)}
                        title="Run this job next"
                        aria-label={`Run ${job.sourceTitle} next`}
                      >
                        <Play className="size-3.5" />
                      </Button>
                    )}
                    {canPause && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void act(job, "pause", () => api.studio.jobs.pause(job.id), "Job paused")}
                        aria-label={`Pause ${job.sourceTitle}`}
                      >
                        <Pause className="size-3.5" />
                      </Button>
                    )}
                    {canResume && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void act(job, "resume", () => api.studio.jobs.resume(job.id), "Job resumed")}
                        aria-label={`Resume ${job.sourceTitle}`}
                      >
                        <Play className="size-3.5" />
                      </Button>
                    )}
                    {canRetry && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void act(job, "retry", () => api.studio.jobs.retry(job.id), "Job retried")}
                        aria-label={`Retry ${job.sourceTitle}`}
                      >
                        <RotateCcw className="size-3.5" />
                      </Button>
                    )}
                    {canCancel && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void act(job, "cancel", () => api.studio.jobs.cancel(job.id), "Job cancelled")}
                        aria-label={`Cancel ${job.sourceTitle}`}
                      >
                        <XCircle className="size-3.5" />
                      </Button>
                    )}
                    {canDelete && (
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        disabled={isBusy}
                        onClick={() => void act(job, "delete", () => api.studio.jobs.remove(job.id), "Job removed from history")}
                        aria-label={`Delete ${job.sourceTitle}`}
                      >
                        <Trash2 className="size-3.5" />
                      </Button>
                    )}
                  </div>
                </div>
              </li>
            );
          })}
        </ul>
      )}
      {limit && filtered.length > limit && (
        <p className="mt-3 text-center text-xs text-muted-foreground">
          {filtered.length - limit} more job{filtered.length - limit === 1 ? "" : "s"} in the{" "}
          <Link to="/studio/queue" className="link-quiet">
            full queue
          </Link>
          .
        </p>
      )}
    </section>
  );
}
