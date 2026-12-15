import { Badge, type BadgeProps } from "@/components/ui/badge";
import type { Job, JobStatus } from "@/types";

const LABELS: Record<JobStatus, string> = {
  queued: "Queued",
  analyzing: "Analyzing",
  downloading: "Downloading",
  processing: "Processing",
  paused: "Paused",
  completed: "Completed",
  failed: "Failed",
  cancelled: "Cancelled",
};

const VARIANTS: Record<JobStatus, NonNullable<BadgeProps["variant"]>> = {
  queued: "outline",
  analyzing: "brand",
  downloading: "brand",
  processing: "brand",
  paused: "warning",
  completed: "success",
  failed: "destructive",
  cancelled: "outline",
};

export function jobStatusLabel(status: JobStatus | string): string {
  return LABELS[status as JobStatus] ?? status;
}

export function JobStatusBadge({ status, className }: { status: JobStatus; className?: string }) {
  const active = status === "analyzing" || status === "downloading" || status === "processing";
  return (
    <Badge variant={VARIANTS[status]} className={className}>
      {active && (
        <span className="relative flex size-1.5">
          <span className="absolute inline-flex size-full animate-ping rounded-full bg-current opacity-50" />
          <span className="relative inline-flex size-1.5 rounded-full bg-current" />
        </span>
      )}
      {jobStatusLabel(status)}
    </Badge>
  );
}

export function isActiveJob(job: Job): boolean {
  return job.status === "analyzing" || job.status === "downloading" || job.status === "processing";
}

export function isWaitingJob(job: Job): boolean {
  return job.status === "queued" || job.status === "paused";
}
