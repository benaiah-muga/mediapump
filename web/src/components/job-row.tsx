import * as React from "react";
import { useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  AlertCircle,
  ArrowUpToLine,
  CalendarClock,
  ChevronDown,
  ChevronUp,
  Copy,
  ExternalLink,
  FileText,
  Link as LinkIcon,
  Loader2,
  MoreHorizontal,
  Pause,
  Play,
  RotateCcw,
  Square,
  Trash2,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, libraryThumbnailUrl, proxyImage } from "@/api";
import { Button } from "@/components/ui/button";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { Progress } from "@/components/ui/progress";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { Label } from "@/components/ui/label";
import { Input } from "@/components/ui/input";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { JobStatusBadge, isActiveJob, jobStatusLabel } from "@/components/job-status";
import { Thumbnail } from "@/components/thumbnail";
import { formatDate, formatDateTime, formatDuration, formatEta, formatSpeed, timeUntil } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { Job } from "@/types";

function localDateTimeInput(iso?: string): string {
  const date = iso ? new Date(iso) : new Date(Date.now() + 60 * 60 * 1000);
  const offset = date.getTimezoneOffset();
  return new Date(date.getTime() - offset * 60_000).toISOString().slice(0, 16);
}

function IconAction({
  label,
  icon: Icon,
  onClick,
  disabled,
  busy,
}: {
  label: string;
  icon: React.ComponentType<{ className?: string }>;
  onClick: () => void;
  disabled?: boolean;
  busy?: boolean;
}) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <Button
          type="button"
          variant="ghost"
          size="iconSm"
          aria-label={label}
          onClick={onClick}
          disabled={disabled || busy}
          className="text-muted-foreground hover:text-foreground"
        >
          {busy ? <Loader2 className="animate-spin" /> : <Icon />}
        </Button>
      </TooltipTrigger>
      <TooltipContent>{label}</TooltipContent>
    </Tooltip>
  );
}

interface JobRowProps {
  job: Job;
  compact?: boolean;
  showReorder?: boolean;
  canMoveUp?: boolean;
  canMoveDown?: boolean;
  onMoveUp?: () => void;
  onMoveDown?: () => void;
  className?: string;
}

export function JobRow({
  job,
  compact = false,
  showReorder = false,
  canMoveUp = false,
  canMoveDown = false,
  onMoveUp,
  onMoveDown,
  className,
}: JobRowProps) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const [busy, setBusy] = React.useState<string | null>(null);
  const [scheduleOpen, setScheduleOpen] = React.useState(false);
  const [scheduleValue, setScheduleValue] = React.useState(() => localDateTimeInput(job.scheduledAt));
  const [priority, setPriority] = React.useState(String(job.priority ?? 0));

  const run = async (key: string, action: () => Promise<unknown>, success?: string) => {
    setBusy(key);
    try {
      await action();
      if (success) toast.success(success);
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
      await queryClient.invalidateQueries({ queryKey: ["job", job.id] });
      await queryClient.invalidateQueries({ queryKey: ["history"] });
    } catch (error) {
      toast.error("Couldn't update the download", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const pause = () => run("pause", () => api.jobs.pause(job.id), "Download paused");
  const resume = () => run("resume", () => api.jobs.resume(job.id), "Download resumed");
  const cancel = () => run("cancel", () => api.jobs.cancel(job.id), "Download cancelled");
  const retry = () => run("retry", () => api.jobs.retry(job.id), "Download queued again");
  const prioritize = () => run("prioritize", () => api.jobs.prioritize(job.id), "Moved to the front of the queue");
  const remove = () => run("remove", () => api.jobs.remove(job.id), "Removed from queue history");
  const openSchedule = () => {
    setScheduleValue(localDateTimeInput(job.scheduledAt));
    setPriority(String(job.priority ?? 0));
    setScheduleOpen(true);
  };
  const saveSchedule = async (scheduledAt = scheduleValue) => {
    let iso = "";
    if (scheduledAt) {
      const date = new Date(scheduledAt);
      if (Number.isNaN(date.getTime())) {
        toast.error("Choose a valid date and time.");
        return;
      }
      iso = date.toISOString();
    }
    await run("schedule", () => api.jobs.schedule(job.id, iso, Number(priority)), iso ? "Download scheduled" : "Schedule cleared");
    setScheduleOpen(false);
  };

  const active = isActiveJob(job);
  const paused = job.status === "paused";
  const waiting = job.status === "queued" || paused;
  const running = active || paused;
  const title = job.title || "Untitled download";
  const thumbSrc = job.fileId && job.status === "completed" ? libraryThumbnailUrl(job.fileId, job.updatedAt) : proxyImage(job.thumbnail);
  const percent = Math.max(0, Math.min(100, job.progress || 0));
  const showsProgress = active || paused;
  const showScheduleInfo = job.status === "queued" && job.scheduledAt && new Date(job.scheduledAt).getTime() > Date.now();

  return (
    <li className={cn("group flex gap-3 sm:gap-4", compact ? "py-3" : "px-3 py-4 sm:px-4", className)}>
      <div className="relative w-[74px] shrink-0 sm:w-[108px]">
        <Thumbnail src={thumbSrc} kind={job.request.audioOnly ? "audio" : "video"} alt="" className="aspect-video" />
        {job.duration > 0 && (
          <span className="absolute bottom-1 right-1 rounded bg-black/75 px-1 py-0.5 font-mono text-[9px] leading-none text-white">
            {formatDuration(job.duration)}
          </span>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-start justify-between gap-2">
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <JobStatusBadge status={job.status} />
              {job.status === "queued" && job.priority > 0 && (
                <span className="font-mono text-[10px] uppercase tracking-wider text-brand">Priority {job.priority}</span>
              )}
              {job.playlistTitle && (
                <span className="hidden truncate font-mono text-[10px] uppercase tracking-wider text-muted-foreground sm:inline">
                  {job.playlistTitle}
                </span>
              )}
            </div>
            <h3 className="mt-1.5 line-clamp-2 text-[13.5px] font-medium leading-snug tracking-[-0.005em] text-foreground" title={title}>
              {title}
            </h3>
            <p className="mt-0.5 truncate text-xs text-muted-foreground">
              {job.uploader || "Unknown creator"}
              {job.request.audioOnly ? " · Audio only" : job.request.container ? ` · ${job.request.container.toUpperCase()}` : ""}
            </p>
          </div>
          {!compact && (
            <div className="flex shrink-0 items-center">
              {showReorder && (
                <>
                  <IconAction label="Move up" icon={ChevronUp} onClick={() => onMoveUp?.()} disabled={!canMoveUp} />
                  <IconAction label="Move down" icon={ChevronDown} onClick={() => onMoveDown?.()} disabled={!canMoveDown} />
                </>
              )}
              {job.status === "queued" && <IconAction label="Pause" icon={Pause} onClick={pause} busy={busy === "pause"} />}
              {paused && <IconAction label="Resume" icon={Play} onClick={resume} busy={busy === "resume"} />}
              {active && <IconAction label="Pause download" icon={Pause} onClick={pause} busy={busy === "pause"} />}
              {running && <IconAction label="Cancel download" icon={Square} onClick={cancel} busy={busy === "cancel"} />}
              {job.status === "failed" && <IconAction label="Retry download" icon={RotateCcw} onClick={retry} busy={busy === "retry"} />}
              {job.status === "cancelled" && <IconAction label="Queue again" icon={RotateCcw} onClick={retry} busy={busy === "retry"} />}
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="iconSm"
                    aria-label={`More actions for ${title}`}
                    className="text-muted-foreground hover:text-foreground"
                  >
                    <MoreHorizontal />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-52">
                  <DropdownMenuLabel>Download actions</DropdownMenuLabel>
                  {waiting && (
                    <>
                      <DropdownMenuItem onSelect={prioritize} disabled={busy !== null}>
                        <ArrowUpToLine /> Move to front
                      </DropdownMenuItem>
                      <DropdownMenuItem onSelect={openSchedule} disabled={busy !== null}>
                        <CalendarClock /> Schedule…
                      </DropdownMenuItem>
                    </>
                  )}
                  {job.status === "completed" && job.fileId && (
                    <DropdownMenuItem onSelect={() => navigate(`/library?file=${job.fileId}`)}>
                      <ExternalLink /> Open in library
                    </DropdownMenuItem>
                  )}
                  {job.outputPath && (
                    <DropdownMenuItem
                      onSelect={() => {
                        void navigator.clipboard?.writeText(job.outputPath ?? "");
                        toast.success("File path copied");
                      }}
                    >
                      <Copy /> Copy file path
                    </DropdownMenuItem>
                  )}
                  {job.errorDetail && (
                    <DropdownMenuItem
                      onSelect={() => {
                        void navigator.clipboard?.writeText(job.errorDetail ?? "");
                        toast.success("Technical details copied");
                      }}
                    >
                      <FileText /> Copy error details
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem
                    onSelect={() => {
                      void navigator.clipboard?.writeText(job.url);
                      toast.success("Source link copied");
                    }}
                  >
                    <LinkIcon /> Copy source link
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem
                    onSelect={remove}
                    disabled={busy !== null || active}
                    className="text-destructive focus:text-destructive"
                  >
                    {active ? <Loader2 className="animate-spin" /> : <Trash2 />}
                    {active ? "Cancel before removing" : "Remove from history"}
                  </DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          )}
        </div>

        {showsProgress && (
          <div className="mt-2.5 space-y-1.5">
            <Progress value={percent} aria-label={`${title} progress`} />
            <div className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
              <span className="text-foreground/85">
                {Math.round(percent)}%{active && job.speed > 0 ? ` · ${formatSpeed(job.speed)}` : ""}
                {active && job.eta > 0 ? ` · ETA ${formatEta(job.eta)}` : ""}
              </span>
              <span className="truncate">
                {job.stage || jobStatusLabel(job.status)}
                {job.attempts > 1 ? ` · attempt ${job.attempts}/${job.maxAttempts}` : ""}
              </span>
            </div>
          </div>
        )}

        {job.status === "queued" && !paused && (
          <p className="mt-2 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
            {showScheduleInfo
              ? `Scheduled · ${formatDateTime(job.scheduledAt)} (${timeUntil(job.scheduledAt)})`
              : job.stage || "Waiting for a download slot"}
            {job.errorMessage ? ` · retrying after: ${job.errorMessage}` : ""}
          </p>
        )}

        {job.status === "failed" && (
          <div className="mt-2.5 rounded-md border border-destructive/20 bg-destructive/[0.055] px-3 py-2 text-xs">
            <div className="flex items-start gap-2">
              <AlertCircle className="mt-0.5 size-3.5 shrink-0 text-destructive" aria-hidden="true" />
              <div className="min-w-0">
                <p className="font-medium text-destructive">{job.errorMessage || "The download didn't finish."}</p>
                {job.recommendation && <p className="mt-1 leading-relaxed text-muted-foreground">{job.recommendation}</p>}
                {job.errorDetail && (
                  <details className="mt-1.5">
                    <summary className="cursor-pointer font-mono text-[10px] uppercase tracking-wide text-muted-foreground hover:text-foreground">
                      Technical detail
                    </summary>
                    <pre className="mt-1 max-h-28 overflow-auto whitespace-pre-wrap break-words font-mono text-[10px] leading-relaxed text-muted-foreground">
                      {job.errorDetail}
                    </pre>
                  </details>
                )}
              </div>
            </div>
          </div>
        )}

        {compact && (
          <p className="mt-1 font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
            {job.status === "completed" ? `Finished ${formatDate(job.finishedAt)}` : job.stage || jobStatusLabel(job.status)}
          </p>
        )}
      </div>

      <Dialog open={scheduleOpen} onOpenChange={setScheduleOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Schedule download</DialogTitle>
            <DialogDescription>
              Choose when the daemon should start this queued job. Leaving the date empty starts it as soon as a slot is free.
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor={`schedule-${job.id}`}>Start at</Label>
              <Input
                id={`schedule-${job.id}`}
                type="datetime-local"
                value={scheduleValue}
                onChange={(event) => setScheduleValue(event.target.value)}
              />
              <p className="text-xs text-muted-foreground">Times use your computer's local timezone.</p>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor={`priority-${job.id}`}>Queue priority</Label>
              <Select value={priority} onValueChange={setPriority}>
                <SelectTrigger id={`priority-${job.id}`}>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="0">Normal</SelectItem>
                  <SelectItem value="1">High</SelectItem>
                  <SelectItem value="2">Urgent</SelectItem>
                  <SelectItem value="5">Top</SelectItem>
                </SelectContent>
              </Select>
            </div>
          </div>
          <DialogFooter>
            <Button type="button" variant="ghost" onClick={() => void saveSchedule("")} disabled={busy !== null}>
              Clear schedule
            </Button>
            <Button type="button" onClick={() => void saveSchedule()} disabled={busy !== null}>
              {busy === "schedule" && <Loader2 className="animate-spin" />}
              Save schedule
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </li>
  );
}
