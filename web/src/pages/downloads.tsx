import * as React from "react";
import { useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { ArrowUp, Download, ListChecks, Loader2, Pause, Play, Trash2, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { PageHeader, SectionHeader } from "@/components/page-header";
import { JobRow } from "@/components/job-row";
import { EmptyState } from "@/components/empty-state";
import { Button } from "@/components/ui/button";
import { FilterTabs } from "@/components/ui/filter-tabs";
import { useJobs, useSettings } from "@/hooks/use-api";
import type { Job } from "@/types";

type TabKey = "queue" | "completed" | "failed" | "all";
const ACTIVE = ["analyzing", "downloading", "processing"];

function sortWaiting(jobs: Job[]): Job[] {
  return [...jobs].sort((a, b) => b.priority - a.priority || a.queueOrder - b.queueOrder || a.createdAt.localeCompare(b.createdAt));
}

export default function DownloadsPage() {
  const queryClient = useQueryClient();
  const { data, isLoading, isError, refetch } = useJobs();
  const { data: settingsData } = useSettings();
  const [tab, setTab] = React.useState<TabKey>("queue");
  const [busy, setBusy] = React.useState<string | null>(null);
  const jobs = data?.items ?? [];
  const stats = data?.stats;
  const concurrency = settingsData?.settings.downloads.concurrentDownloads ?? stats?.concurrency ?? 1;

  const active = jobs.filter((job) => ACTIVE.includes(job.status)).sort((a, b) => b.priority - a.priority || a.queueOrder - b.queueOrder);
  const waiting = sortWaiting(jobs.filter((job) => job.status === "queued"));
  const paused = jobs.filter((job) => job.status === "paused");
  const completed = jobs
    .filter((job) => job.status === "completed")
    .sort((a, b) => (b.finishedAt ?? b.updatedAt).localeCompare(a.finishedAt ?? a.updatedAt));
  const failed = jobs
    .filter((job) => job.status === "failed" || job.status === "cancelled")
    .sort((a, b) => (b.finishedAt ?? b.updatedAt).localeCompare(a.finishedAt ?? a.updatedAt));
  const queueCount = active.length + waiting.length + paused.length;
  const queuePaused = stats?.queuePaused ?? false;

  const invalidate = async () => {
    await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    await queryClient.invalidateQueries({ queryKey: ["history"] });
  };

  const toggleQueue = async () => {
    setBusy("queue");
    try {
      if (queuePaused) await api.jobs.resumeQueue();
      else await api.jobs.pauseQueue();
      toast.success(queuePaused ? "Queue resumed" : "Queue held", {
        description: queuePaused
          ? "Waiting downloads will start when a slot is free."
          : "Active downloads keep running; nothing new starts until you resume.",
      });
      await invalidate();
    } catch (error) {
      toast.error("Couldn't change the queue", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const clear = async (status: "completed" | "failed") => {
    setBusy(`clear-${status}`);
    try {
      const result = await api.jobs.clear(status);
      toast.success(status === "completed" ? "Completed queue items cleared" : "Failed items cleared", {
        description: `${result.removed} record${result.removed === 1 ? "" : "s"} removed. Your files and library stay untouched.`,
      });
      await invalidate();
    } catch (error) {
      toast.error("Couldn't clear those records", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const moveWaiting = async (index: number, direction: -1 | 1) => {
    const targetIndex = index + direction;
    const moving = waiting[index];
    const target = waiting[targetIndex];
    if (!moving || !target) return;
    if (moving.priority !== target.priority) {
      toast.info("Different priority levels", { description: "Use Move to front in the job menu to jump ahead of another priority tier." });
      return;
    }
    const next = [...waiting];
    next[index] = target;
    next[targetIndex] = moving;
    setBusy("reorder");
    try {
      await api.jobs.reorder(next.map((job) => job.id));
      await invalidate();
    } catch (error) {
      toast.error("Couldn't reorder the queue", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const clearState = (
    <EmptyState
      compact
      icon={Download}
      title={queuePaused ? "The queue is held" : "Nothing is waiting"}
      description={
        queuePaused
          ? "Resume the queue above and waiting jobs will continue in order. Active downloads keep running while the queue is held."
          : "Paste a link on Overview, or download videos from a playlist and channel to fill the queue."
      }
      action={
        <Button asChild variant="outline" size="sm">
          <Link to="/">Go to Overview</Link>
        </Button>
      }
    />
  );

  const list = (items: Job[], compact = false) => (
    <ul className="divide-y divide-border/60 px-3 sm:px-4">
      {items.map((job) => (
        <JobRow key={job.id} job={job} compact={compact} />
      ))}
    </ul>
  );

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Queue"
        title="Downloads"
        description="Every transfer runs inside the daemon and survives closing this window. Pause, reorder, retry, or clear records here."
        actions={
          <>
            <Button variant="outline" onClick={() => void toggleQueue()} disabled={busy !== null || isLoading}>
              {busy === "queue" ? <Loader2 className="animate-spin" /> : queuePaused ? <Play /> : <Pause />}
              {queuePaused ? "Resume queue" : "Hold queue"}
            </Button>
            <Button asChild variant="ghost">
              <Link to="/settings">Concurrency &amp; limits</Link>
            </Button>
          </>
        }
      />

      <div className="mb-6 grid gap-3 sm:grid-cols-3 lg:grid-cols-4">
        <Metric
          label="In motion"
          value={active.length}
          detail={`${concurrency} slot${concurrency === 1 ? "" : "s"} configured`}
          accent={active.length > 0}
        />
        <Metric label="Waiting" value={waiting.length} detail={queuePaused ? "queue held" : "next up when a slot opens"} />
        <Metric label="Paused" value={paused.length} detail="resume whenever you like" />
        <Metric
          label="Needs attention"
          value={failed.filter((job) => job.status === "failed").length}
          detail="failed downloads"
          tone={failed.some((job) => job.status === "failed") ? "danger" : undefined}
        />
      </div>

      <div className="mb-5 flex flex-wrap items-center justify-between gap-3">
        <FilterTabs
          value={tab}
          onChange={(value) => setTab(value)}
          label="Download queue views"
          options={[
            { value: "queue", label: `Queue${queueCount > 0 ? ` · ${queueCount}` : ""}` },
            { value: "completed", label: `Completed${stats?.completed ? ` · ${stats.completed}` : ""}` },
            { value: "failed", label: `Failed${stats?.failed ? ` · ${stats.failed}` : ""}` },
            { value: "all", label: "All" },
          ]}
        />
        <div className="flex items-center gap-2">
          {tab === "completed" && completed.length > 0 && (
            <Button variant="outline" size="sm" onClick={() => void clear("completed")} disabled={busy !== null}>
              <Trash2 /> Clear completed
            </Button>
          )}
          {tab === "failed" && failed.length > 0 && (
            <Button variant="outline" size="sm" onClick={() => void clear("failed")} disabled={busy !== null}>
              <Trash2 /> Clear failed
            </Button>
          )}
        </div>
      </div>

      {isError && (
        <div className="mb-5 flex items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> The queue couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      )}

      {isLoading ? (
        <div className="space-y-3 rounded-lg border border-border/70 bg-card/50 p-4">
          {[0, 1, 2].map((index) => (
            <div key={index} className="skeleton h-24 rounded-md" />
          ))}
        </div>
      ) : tab === "queue" ? (
        <div className="space-y-7">
          {active.length > 0 && (
            <section aria-label="Active downloads">
              <SectionHeader
                label="Live"
                title="In progress"
                action={<span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">{active.length} active</span>}
              />
              <div className="mt-3 rounded-lg border border-border/70 bg-card/50">{list(active)}</div>
            </section>
          )}
          {paused.length > 0 && (
            <section aria-label="Paused downloads">
              <SectionHeader label="On hold" title="Paused" />
              <div className="mt-3 rounded-lg border border-border/70 bg-card/50">{list(paused)}</div>
            </section>
          )}
          {waiting.length > 0 && (
            <section aria-label="Waiting downloads">
              <SectionHeader
                label="Next up"
                title="Waiting"
                action={
                  waiting.length > 1 ? (
                    <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                      reorder with arrows · jobs in different priority tiers stay ahead
                    </span>
                  ) : undefined
                }
              />
              <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
                <ul className="divide-y divide-border/60 px-3 sm:px-4">
                  {waiting.map((job, index) => (
                    <JobRow
                      key={job.id}
                      job={job}
                      showReorder
                      canMoveUp={index > 0 && waiting[index - 1].priority === job.priority && busy === null}
                      canMoveDown={index < waiting.length - 1 && waiting[index + 1].priority === job.priority && busy === null}
                      onMoveUp={() => void moveWaiting(index, -1)}
                      onMoveDown={() => void moveWaiting(index, 1)}
                    />
                  ))}
                </ul>
              </div>
            </section>
          )}
          {active.length === 0 && paused.length === 0 && waiting.length === 0 && !queuePaused && (
            <div className="rounded-lg border border-border/70 bg-card/50">{clearState}</div>
          )}
        </div>
      ) : tab === "completed" ? (
        completed.length === 0 ? (
          <EmptyState
            compact
            icon={ListChecks}
            title="No completed downloads yet"
            description="When a job finishes, its file is added to your library and its record appears here."
          />
        ) : (
          <div className="rounded-lg border border-border/70 bg-card/50">{list(completed)}</div>
        )
      ) : tab === "failed" ? (
        failed.length === 0 ? (
          <EmptyState
            compact
            icon={ListChecks}
            title="No failed or cancelled downloads"
            description="Failures appear here with a plain-language diagnosis and a suggested fix. Cleared records never delete your files."
          />
        ) : (
          <div className="rounded-lg border border-border/70 bg-card/50">{list(failed)}</div>
        )
      ) : jobs.length === 0 ? (
        <EmptyState
          compact
          icon={Download}
          title="No download history yet"
          description="Your queue records live in the local daemon and stay here across restarts."
        />
      ) : (
        <div className="rounded-lg border border-border/70 bg-card/50">
          <ul className="divide-y divide-border/60 px-3 sm:px-4">
            {[...jobs]
              .sort((a, b) => b.createdAt.localeCompare(a.createdAt))
              .map((job) => (
                <JobRow key={job.id} job={job} />
              ))}
          </ul>
        </div>
      )}

      <div className="mt-6 flex flex-wrap items-center justify-between gap-3 border-t border-border/60 pt-4 text-xs text-muted-foreground">
        <span>Completed records never delete files. Manage local files from the Library or Storage.</span>
        <Link to="/history" className="inline-flex items-center gap-1 hover:text-foreground">
          Open full history <ArrowUp className="size-3.5" />
        </Link>
      </div>
    </div>
  );
}

function Metric({
  label,
  value,
  detail,
  accent,
  tone,
}: {
  label: string;
  value: number;
  detail: string;
  accent?: boolean;
  tone?: "danger";
}) {
  return (
    <div className="rounded-lg border border-border/70 bg-card/50 px-4 py-3.5">
      <p className="mono-label text-[9px]">{label}</p>
      <div className="mt-1 flex items-baseline gap-2">
        <span
          className={`data-value text-2xl font-medium leading-none ${accent ? "text-brand" : tone === "danger" ? "text-destructive" : "text-foreground"}`}
        >
          {value}
        </span>
      </div>
      <p className="mt-1.5 text-[11px] leading-tight text-muted-foreground">{detail}</p>
    </div>
  );
}
