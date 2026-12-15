import type { ComponentType } from "react";
import { Link } from "react-router-dom";
import { ArrowUpRight, CheckCircle2, Download, Film, HardDrive, RadioTower, Server, Sparkles, TriangleAlert } from "lucide-react";
import { UrlComposer } from "@/components/url-composer";
import { FlowGauge } from "@/components/flow-gauge";
import { JobRow } from "@/components/job-row";
import { EmptyState } from "@/components/empty-state";
import { SectionHeader } from "@/components/page-header";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useChannels, useEngineStatus, useJobs, useLibrary, useProfiles, useSettings, useStorage } from "@/hooks/use-api";
import { proxyImage, libraryThumbnailUrl } from "@/api";
import { compactNumber, formatBytes, formatSpeed, timeAgo, timeUntil } from "@/lib/format";
import { useDaemon } from "@/providers/daemon";
import { cn } from "@/lib/utils";
import type { Job } from "@/types";

const STATUS_ORDER: Record<string, number> = { downloading: 0, processing: 1, analyzing: 2, paused: 3, queued: 4 };

function activeJobs(jobs: Job[] | undefined): Job[] {
  return (jobs ?? [])
    .filter((job) => ["downloading", "processing", "analyzing", "paused", "queued"].includes(job.status))
    .sort(
      (a, b) => (STATUS_ORDER[a.status] ?? 9) - (STATUS_ORDER[b.status] ?? 9) || b.priority - a.priority || a.queueOrder - b.queueOrder,
    );
}

export default function OverviewPage() {
  const { status } = useDaemon();
  const jobsQuery = useJobs();
  const libraryQuery = useLibrary({ limit: 4, sort: "downloaded_at", order: "desc" });
  const channelsQuery = useChannels();
  const storageQuery = useStorage();
  const settingsQuery = useSettings();
  const profilesQuery = useProfiles();
  const engineQuery = useEngineStatus();
  const stats = jobsQuery.data?.stats;
  const moving = activeJobs(jobsQuery.data?.items);
  const library = libraryQuery.data?.items ?? [];
  const channels = channelsQuery.data?.items ?? [];
  const storage = storageQuery.data;
  const engine = engineQuery.data?.diagnostics;
  const settings = settingsQuery.data?.settings;
  const profiles = profilesQuery.data?.items ?? [];
  const defaultProfile = profiles.find((profile) => profile.id === (settings?.downloads.defaultProfileId ?? "best-quality"));

  return (
    <div className="animate-fade-up">
      <header className="mb-6">
        <p className="mono-label mb-2">Overview</p>
        <div className="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
          <div className="max-w-2xl">
            <h1 className="font-display text-[2.35rem] font-semibold leading-[0.98] tracking-[-0.05em] sm:text-[3rem]">Bring it down.</h1>
            <p className="mt-3 max-w-xl text-sm leading-relaxed text-muted-foreground sm:text-[15px]">
              Paste a YouTube link to inspect formats, preview playlists, and send it to your queue. Everything runs on your machine — the
              daemon keeps going when this window doesn't.
            </p>
          </div>
          <div className="flex shrink-0 items-center gap-2">
            <Link to="/settings" className="text-xs text-muted-foreground transition-colors hover:text-foreground">
              {settings ? `Default profile: ${defaultProfile?.name ?? "Best quality"}` : "Loading settings"}
            </Link>
          </div>
        </div>
      </header>

      <section
        className="grid overflow-hidden rounded-xl border border-border/80 bg-card shadow-float lg:grid-cols-[minmax(0,1.55fr)_minmax(300px,0.85fr)]"
        aria-label="Start a download and live throughput"
      >
        <div className="min-w-0 border-b border-border/70 p-5 sm:p-7 lg:border-b-0 lg:border-r">
          <UrlComposer />
        </div>
        <div className="flex min-w-0 flex-col justify-between gap-6 bg-background/35 p-5 sm:p-7">
          <FlowGauge
            speed={stats?.aggregateSpeed ?? 0}
            active={stats?.active ?? 0}
            paused={stats?.queuePaused ?? false}
            capKbps={settings?.bandwidth.maxRateKbps ?? 0}
          />
          <div className="grid grid-cols-3 gap-3 border-t border-border/60 pt-4">
            <QueueReadout label="Active" value={stats?.active ?? "—"} accent={(stats?.active ?? 0) > 0} />
            <QueueReadout label="Waiting" value={stats?.queued ?? "—"} />
            <QueueReadout label="Done" value={stats?.completed ?? "—"} />
          </div>
          <div className="flex items-center justify-between gap-3">
            <p className="font-mono text-[9.5px] uppercase tracking-[0.12em] text-muted-foreground">
              {stats?.queuePaused
                ? "Queue held by you"
                : moving.length > 0
                  ? `${moving.length} job${moving.length === 1 ? "" : "s"} in motion`
                  : "Queue is idle"}
            </p>
            <Button asChild variant="outline" size="sm" className="h-8 gap-1.5 text-xs">
              <Link to="/downloads">
                Queue <ArrowUpRight className="size-3.5" />
              </Link>
            </Button>
          </div>
        </div>
      </section>

      <div className="mt-4 grid grid-cols-2 overflow-hidden rounded-lg border border-border/70 bg-card/50 sm:grid-cols-4 sm:divide-x sm:divide-border/60">
        <RibbonStat
          icon={Film}
          label="Library"
          value={storage ? `${compactNumber(storage.library.fileCount)} ${storage.library.fileCount === 1 ? "file" : "files"}` : "—"}
          detail={storage ? formatBytes(storage.library.totalBytes) : "reading storage"}
        />
        <RibbonStat
          icon={RadioTower}
          label="Channels"
          value={channelsQuery.isLoading ? "—" : `${channels.length}`}
          detail={channels.length ? "monitored" : "none yet"}
        />
        <RibbonStat
          icon={HardDrive}
          label="Free space"
          value={storage ? formatBytes(storage.freeBytes) : "—"}
          detail={storage ? `of ${formatBytes(storage.totalBytes)}` : "reading disk"}
        />
        <RibbonStat
          icon={engine?.healthy ? CheckCircle2 : TriangleAlert}
          label="Engine"
          value={engine ? (engine.healthy ? "Ready" : "Needs attention") : engineQuery.isError ? "Unavailable" : "—"}
          detail={engine?.engine.version ? `yt-dlp ${engine.engine.version}` : "checking tools"}
          tone={engine ? (engine.healthy ? "success" : "warning") : undefined}
        />
      </div>

      <div className="mt-8 grid gap-8 xl:grid-cols-[minmax(0,1.5fr)_minmax(300px,0.85fr)]">
        <section aria-label="Downloads in motion">
          <SectionHeader
            label="Live"
            title="In motion"
            action={
              <Link
                to="/downloads"
                className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
              >
                All downloads <ArrowUpRight className="size-3.5" />
              </Link>
            }
          />
          <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
            {jobsQuery.isLoading ? (
              <div className="space-y-3 p-4">
                {[0, 1].map((index) => (
                  <div key={index} className="skeleton h-20 rounded-md" />
                ))}
              </div>
            ) : jobsQuery.isError ? (
              <EmptyState
                compact
                icon={TriangleAlert}
                title="The queue couldn't be loaded"
                description="The daemon didn't return your jobs. Check the connection banner above, or open Downloads to retry."
              />
            ) : moving.length === 0 ? (
              <EmptyState
                compact
                icon={Download}
                title="The queue is quiet"
                description="Paste a link above and review it. Anything you queue will show up here with live progress."
              />
            ) : (
              <ul className="divide-y divide-border/60 px-3 sm:px-4">
                {moving.slice(0, 4).map((job) => (
                  <JobRow key={job.id} job={job} compact />
                ))}
              </ul>
            )}
            {moving.length > 4 && (
              <div className="border-t border-border/60 px-4 py-2.5">
                <Link to="/downloads" className="text-xs text-muted-foreground hover:text-foreground">
                  + {moving.length - 4} more in the queue
                </Link>
              </div>
            )}
          </div>
        </section>

        <section aria-label="Recently added media">
          <SectionHeader
            label="Library"
            title="Recently added"
            action={
              <Link
                to="/library"
                className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
              >
                Browse all <ArrowUpRight className="size-3.5" />
              </Link>
            }
          />
          <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
            {libraryQuery.isLoading ? (
              <div className="space-y-2 p-4">
                {[0, 1, 2].map((index) => (
                  <div key={index} className="skeleton h-14 rounded-md" />
                ))}
              </div>
            ) : library.length === 0 ? (
              <EmptyState
                compact
                icon={Sparkles}
                title="Your library is empty"
                description="Finished downloads land here with thumbnails, formats, tags, and playback controls."
              />
            ) : (
              <ul className="divide-y divide-border/60">
                {library.map((file) => (
                  <li key={file.id}>
                    <Link
                      to={`/library?file=${file.id}`}
                      className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-accent/40"
                    >
                      <div className="w-16 shrink-0">
                        <Thumbnail src={libraryThumbnailUrl(file.id, file.updatedAt)} kind={file.videoCodec ? "video" : "audio"} alt="" />
                      </div>
                      <div className="min-w-0 flex-1">
                        <p className="line-clamp-1 text-[13px] font-medium leading-snug">{file.title}</p>
                        <p className="mt-0.5 truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                          {file.channel || file.platform} · {file.height ? `${file.height}p` : file.container} ·{" "}
                          {timeAgo(file.downloadedAt)}
                        </p>
                      </div>
                    </Link>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </section>
      </div>

      <div className="mt-8 grid gap-8 xl:grid-cols-[minmax(0,1.5fr)_minmax(300px,0.85fr)]">
        <section aria-label="Channel monitor">
          <SectionHeader
            label="Monitor"
            title="Creator watchlist"
            action={
              <Link
                to="/channels"
                className="inline-flex items-center gap-1 text-xs text-muted-foreground transition-colors hover:text-foreground"
              >
                Manage channels <ArrowUpRight className="size-3.5" />
              </Link>
            }
          />
          <div className="mt-3 rounded-lg border border-border/70 bg-card/50">
            {channelsQuery.isLoading ? (
              <div className="skeleton m-4 h-16 rounded-md" />
            ) : channels.length === 0 ? (
              <EmptyState
                compact
                icon={RadioTower}
                title="No channels monitored yet"
                description="Follow a creator and Mediapump can check for new uploads on a schedule — and download them if you want."
                action={
                  <Button asChild variant="outline" size="sm">
                    <Link to="/channels">Add a channel</Link>
                  </Button>
                }
              />
            ) : (
              <ul className="divide-y divide-border/60">
                {channels.slice(0, 3).map((channel) => {
                  const latest = channel.videos?.[0];
                  return (
                    <li key={channel.id}>
                      <Link to="/channels" className="flex items-center gap-3 px-4 py-3 transition-colors hover:bg-accent/40">
                        <div className="w-16 shrink-0">
                          <Thumbnail src={proxyImage(channel.thumbnail)} alt="" />
                        </div>
                        <div className="min-w-0 flex-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <p className="truncate text-[13px] font-medium">{channel.name}</p>
                            {channel.autoDownload && <Badge variant="brand">Auto</Badge>}
                            {channel.lastCheckStatus === "failed" && <Badge variant="destructive">Check failed</Badge>}
                          </div>
                          <p className="mt-0.5 line-clamp-1 text-xs text-muted-foreground">
                            {latest ? latest.title : "No uploads detected yet"}
                          </p>
                          <p className="mt-0.5 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground/80">
                            Checked {timeAgo(channel.lastCheckedAt)} · next {timeUntil(channel.nextCheckAt)}
                          </p>
                        </div>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}
          </div>
        </section>

        <section aria-label="System status">
          <SectionHeader label="System" title="Pump health" />
          <div className="mt-3 rounded-lg border border-border/70 bg-card/50 p-4">
            <div className="space-y-3">
              <SystemRow
                icon={Server}
                label="Daemon"
                value={status === "online" ? "Online" : "Reconnecting"}
                detail={engineQuery.data ? `${engineQuery.data.provider} provider` : "local API"}
                tone={status === "online" ? "success" : "warning"}
                href="/daemon"
              />
              <SystemRow
                icon={Download}
                label="yt-dlp"
                value={engine?.engine.available ? engine.engine.version : engineQuery.isLoading ? "Checking…" : "Unavailable"}
                detail="extraction engine"
                tone={engine?.engine.available ? "success" : engineQuery.isLoading ? undefined : "warning"}
                href="/engine"
              />
              <SystemRow
                icon={Film}
                label="FFmpeg"
                value={engine?.ffmpeg.available ? "Available" : engineQuery.isLoading ? "Checking…" : "Unavailable"}
                detail="merge · convert · audio"
                tone={engine?.ffmpeg.available ? "success" : engineQuery.isLoading ? undefined : "warning"}
                href="/engine"
              />
            </div>
            <div className="mt-4 flex items-center justify-between border-t border-border/60 pt-3">
              <span className="font-mono text-[9.5px] uppercase tracking-[0.12em] text-muted-foreground">
                {stats?.aggregateSpeed ? formatSpeed(stats.aggregateSpeed) : "0 B/s"} aggregate now
              </span>
              <Link to="/engine" className="text-xs text-muted-foreground hover:text-foreground">
                Diagnostics
              </Link>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}

function QueueReadout({ label, value, accent }: { label: string; value: number | string; accent?: boolean }) {
  return (
    <div>
      <p className="font-mono text-[9px] uppercase tracking-[0.14em] text-muted-foreground">{label}</p>
      <p className={cn("data-value mt-0.5 text-lg font-medium leading-none", accent && "text-brand")}>{value}</p>
    </div>
  );
}

function RibbonStat({
  icon: Icon,
  label,
  value,
  detail,
  tone,
}: {
  icon: ComponentType<{ className?: string }>;
  label: string;
  value: string;
  detail: string;
  tone?: "success" | "warning";
}) {
  return (
    <div className="flex items-start gap-3 px-4 py-3.5">
      <Icon
        className={cn(
          "mt-0.5 size-4 shrink-0 text-muted-foreground",
          tone === "success" && "text-success",
          tone === "warning" && "text-warning",
        )}
        aria-hidden="true"
      />
      <div className="min-w-0">
        <p className="mono-label text-[9px]">{label}</p>
        <p className="mt-1 truncate text-sm font-medium leading-tight">{value}</p>
        <p className="mt-0.5 truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">{detail}</p>
      </div>
    </div>
  );
}

function SystemRow({
  icon: Icon,
  label,
  value,
  detail,
  tone,
  href,
}: {
  icon: ComponentType<{ className?: string }>;
  label: string;
  value: string;
  detail: string;
  tone?: "success" | "warning";
  href: string;
}) {
  return (
    <div className="flex items-center gap-3">
      <span
        className={cn(
          "inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border/70 bg-background/40 text-muted-foreground",
          tone === "success" && "text-success",
          tone === "warning" && "text-warning",
        )}
      >
        <Icon className="size-3.5" aria-hidden="true" />
      </span>
      <div className="min-w-0 flex-1">
        <p className="text-xs font-medium">{label}</p>
        <p className="truncate font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">{detail}</p>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        <span className="max-w-[130px] truncate text-right text-xs text-muted-foreground">{value}</span>
        <Link to={href} className="text-muted-foreground transition-colors hover:text-foreground" aria-label={`Open ${label} details`}>
          <ArrowUpRight className="size-3.5" />
        </Link>
      </div>
    </div>
  );
}
