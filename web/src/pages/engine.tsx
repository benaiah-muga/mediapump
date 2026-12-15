import type { ComponentType } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Activity, AlertTriangle, CheckCircle2, KeyRound, Loader2, RefreshCcw, ShieldCheck, Terminal, Wrench } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { PageHeader } from "@/components/page-header";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useEngineStatus } from "@/hooks/use-api";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";
import type { EngineUpdateResult, ToolInfo } from "@/types";

interface FailurePattern {
  code: string;
  message: string;
  count: number;
}

interface DiagnosticsLike {
  recentFailures?: FailurePattern[];
  jobCounts?: Record<string, number>;
}

const FAILURE_GUIDE = [
  {
    code: "Sign-in check",
    title: "YouTube asks for a sign-in check",
    body: "Import cookies from a browser where you're already signed in. Mediapump won't solve CAPTCHAs or circumvent platform checks.",
  },
  {
    code: "Temporary limits",
    title: "Rate limiting or network drops",
    body: "The daemon retries with increasing delays. Lower simultaneous downloads or set a speed limit if it keeps happening.",
  },
  {
    code: "Access",
    title: "Private, members-only, age-restricted, or DRM",
    body: "Import legitimate cookies with the right access, or choose another video. DRM-protected titles are not supported.",
  },
  {
    code: "Format",
    title: "The requested quality isn't offered",
    body: "Choose Best available or another container. Mediapump automatically falls back to a compatible source where it can.",
  },
];

export default function EnginePage() {
  const queryClient = useQueryClient();
  const engineQuery = useEngineStatus();
  const diagnosticsQuery = useQuery({ queryKey: ["diagnostics"], queryFn: api.diagnostics, staleTime: 0 });
  const diagnostics = diagnosticsQuery.data as DiagnosticsLike | undefined;
  const engine = engineQuery.data?.diagnostics;
  const access = engineQuery.data?.access;

  const runCheck = async () => {
    try {
      const fresh = await api.engine.check();
      queryClient.setQueryData(["engine"], fresh);
      await queryClient.invalidateQueries({ queryKey: ["diagnostics"] });
      toast.success("Diagnostics refreshed");
    } catch (error) {
      toast.error("Diagnostics failed", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    }
  };

  const updateEngine = async () => {
    try {
      const response: EngineUpdateResult = await api.engine.update();
      toast(response.result.updated ? "yt-dlp updated" : "Update check finished", { description: response.result.message });
      queryClient.setQueryData(["engine"], (previous: typeof engineQuery.data) =>
        previous ? { ...previous, diagnostics: response.diagnostics } : previous,
      );
      await queryClient.invalidateQueries({ queryKey: ["diagnostics"] });
    } catch (error) {
      toast.error("Couldn't update yt-dlp", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="System health"
        title="Engine diagnostics"
        description="yt-dlp extracts video and metadata; FFmpeg muxes, converts, and processes subtitles; FFprobe reads technical details. Check their health and update when needed."
        actions={
          <>
            <Button variant="outline" onClick={() => void runCheck()} disabled={engineQuery.isFetching}>
              {engineQuery.isFetching ? <Loader2 className="animate-spin" /> : <RefreshCcw />} Run diagnostics
            </Button>
            <Button variant="outline" onClick={() => void updateEngine()} disabled={engineQuery.isFetching}>
              <Wrench /> Update yt-dlp
            </Button>
          </>
        }
      />

      <div className="grid gap-4 lg:grid-cols-3">
        <ToolCard tool={engine?.engine} name="yt-dlp" role="Extraction & download engine" icon={Terminal} loading={engineQuery.isLoading} />
        <ToolCard
          tool={engine?.ffmpeg}
          name="FFmpeg"
          role="Merge, audio, subtitles, conversion"
          icon={Activity}
          loading={engineQuery.isLoading}
        />
        <ToolCard
          tool={engine?.ffprobe}
          name="FFprobe"
          role="Technical metadata & subtitle inspection"
          icon={Activity}
          loading={engineQuery.isLoading}
        />
      </div>

      <div className="mt-4 flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border/70 bg-card/40 px-4 py-3 text-xs">
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-muted-foreground">
          <span className="inline-flex items-center gap-1.5">
            <span
              className={cn("size-1.5 rounded-full", engine?.healthy ? "bg-success" : engine ? "bg-warning" : "bg-muted-foreground")}
              aria-hidden="true"
            />
            {engine ? (engine.healthy ? "Engine chain ready" : "Needs attention") : "Checking engine chain"}
          </span>
          <span className="font-mono text-[9.5px] uppercase tracking-wide">Checked {engine ? formatDateTime(engine.checkedAt) : "—"}</span>
          <span>Provider: {engineQuery.data?.provider ?? "yt-dlp"}</span>
        </div>
        <Link to="/settings?tab=engine" className="text-xs text-muted-foreground hover:text-foreground">
          Engine paths in Settings →
        </Link>
      </div>

      <div className="mt-8 grid gap-8 xl:grid-cols-[minmax(0,1.1fr)_minmax(0,0.9fr)]">
        <section aria-label="Access and reliability">
          <div className="mb-3 flex items-end justify-between gap-3">
            <div>
              <p className="mono-label mb-1">Access &amp; reliability</p>
              <h2 className="font-display text-lg font-semibold tracking-[-0.02em]">How Mediapump handles extraction challenges</h2>
            </div>
            <Link to="/settings?tab=access" className="text-xs text-muted-foreground hover:text-foreground">
              Configure →
            </Link>
          </div>
          <div className="space-y-3 rounded-lg border border-border/70 bg-card/50 p-4">
            <div className="flex items-start gap-3 rounded-md border border-border/70 bg-background/40 p-3">
              <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border/70 bg-muted/40 text-brand">
                <KeyRound className="size-4" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="text-xs font-medium">Legitimate cookies</p>
                <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{access?.message ?? "Loading access configuration…"}</p>
                {access && (
                  <div className="mt-2 flex flex-wrap items-center gap-1.5">
                    <Badge
                      variant={
                        access.mode === "none" ? "outline" : access.cookieFilePresent || access.mode === "browser" ? "success" : "warning"
                      }
                    >
                      {access.mode === "browser"
                        ? `Browser: ${access.browser}${access.browserProfile ? ` (${access.browserProfile})` : ""}`
                        : access.mode === "file"
                          ? access.cookieFilePresent
                            ? "Cookies file uploaded"
                            : "Cookie file missing"
                          : "No cookies in use"}
                    </Badge>
                    {access.mode === "file" && access.cookieFilePresent && (
                      <span className="font-mono text-[9.5px] text-muted-foreground">{(access.cookieFileSize / 1024).toFixed(1)} KB</span>
                    )}
                  </div>
                )}
              </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              <div className="rounded-md border border-border/70 bg-background/30 p-3">
                <p className="flex items-center gap-1.5 text-xs font-medium">
                  <ShieldCheck className="size-3.5 text-success" /> Respects access controls
                </p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  No CAPTCHA solving, DRM bypassing, or platform evasion. Private, members-only, and age-restricted videos need a browser
                  session with legitimate access.
                </p>
              </div>
              <div className="rounded-md border border-border/70 bg-background/30 p-3">
                <p className="flex items-center gap-1.5 text-xs font-medium">
                  <RefreshCcw className="size-3.5 text-brand" /> Adaptive retries
                </p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  Transient network errors and rate limits are retried with exponential backoff and jitter. Attempts, codes, and remedies
                  are recorded per job.
                </p>
              </div>
            </div>
            <div className="grid gap-2 sm:grid-cols-2">
              {FAILURE_GUIDE.map((item) => (
                <div key={item.code} className="rounded-md border border-border/70 bg-background/30 p-3">
                  <p className="mono-label text-[9px]">{item.code}</p>
                  <p className="mt-1 text-xs font-medium">{item.title}</p>
                  <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{item.body}</p>
                </div>
              ))}
            </div>
          </div>
        </section>

        <section aria-label="Diagnostics and recent failures">
          <div className="mb-3 flex items-end justify-between gap-3">
            <div>
              <p className="mono-label mb-1">Diagnostics</p>
              <h2 className="font-display text-lg font-semibold tracking-[-0.02em]">Recent failure patterns</h2>
            </div>
            <Link to="/history" className="text-xs text-muted-foreground hover:text-foreground">
              Open history →
            </Link>
          </div>
          <div className="rounded-lg border border-border/70 bg-card/50 p-4">
            {diagnosticsQuery.isLoading ? (
              <div className="space-y-2">
                {[0, 1, 2].map((index) => (
                  <div key={index} className="skeleton h-12 rounded-md" />
                ))}
              </div>
            ) : diagnostics?.recentFailures && diagnostics.recentFailures.length > 0 ? (
              <ul className="divide-y divide-border/60">
                {diagnostics.recentFailures.map((failure) => (
                  <li key={failure.code} className="flex items-start gap-3 py-2.5">
                    <span className="mt-0.5 inline-flex size-7 shrink-0 items-center justify-center rounded-md border border-destructive/20 bg-destructive/[0.06] text-destructive">
                      <AlertTriangle className="size-3.5" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <p className="flex items-center gap-2 text-xs font-medium">
                        <span className="font-mono text-[10px] uppercase tracking-wide text-muted-foreground">
                          {failure.code.replace(/_/g, " ")}
                        </span>
                        <span className="text-muted-foreground">×{failure.count}</span>
                      </p>
                      <p className="mt-0.5 text-xs leading-relaxed text-muted-foreground">{failure.message}</p>
                    </div>
                  </li>
                ))}
              </ul>
            ) : (
              <div className="flex flex-col items-center px-4 py-8 text-center">
                <span className="mb-3 inline-flex size-9 items-center justify-center rounded-md border border-success/25 bg-success/[0.06] text-success">
                  <CheckCircle2 className="size-4" />
                </span>
                <p className="text-sm font-medium">No failed downloads recorded</p>
                <p className="mt-1 max-w-xs text-xs leading-relaxed text-muted-foreground">
                  If a future download fails, its plain-language explanation, suggested remedy, and raw extractor detail appear on the job
                  and here.
                </p>
              </div>
            )}
            {diagnostics?.jobCounts && (
              <div className="mt-3 grid grid-cols-3 gap-2 border-t border-border/60 pt-3 sm:grid-cols-4">
                {Object.entries(diagnostics.jobCounts).map(([status, count]) => (
                  <div key={status}>
                    <p className="mono-label text-[9px]">{status}</p>
                    <p className="data-value mt-0.5 text-base">{count}</p>
                  </div>
                ))}
              </div>
            )}
          </div>
        </section>
      </div>

      <div className="mt-8 rounded-lg border border-border/70 bg-muted/15 p-4 sm:p-5">
        <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
          <div className="max-w-2xl">
            <p className="text-sm font-medium">Keeping yt-dlp current matters</p>
            <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
              YouTube changes its site regularly. If many videos fail with the same access or extraction error, update yt-dlp first. Updates
              that come from pip or a system package manager can't self-update from Mediapump; the button reports the right command when
              that happens.
            </p>
          </div>
          <code className="shrink-0 self-start rounded-md border border-border/70 bg-background/70 px-3 py-2 font-mono text-[11px]">
            mediapumpd doctor
          </code>
        </div>
      </div>
    </div>
  );
}

function ToolCard({
  tool,
  name,
  role,
  icon: Icon,
  loading,
}: {
  tool?: ToolInfo;
  name: string;
  role: string;
  icon: ComponentType<{ className?: string }>;
  loading: boolean;
}) {
  return (
    <article className="rounded-lg border border-border/70 bg-card/50 p-4">
      <div className="flex items-start justify-between gap-3">
        <span
          className={cn(
            "inline-flex size-9 shrink-0 items-center justify-center rounded-md border border-border/70 bg-muted/30",
            tool?.available ? "text-brand" : "text-muted-foreground",
          )}
        >
          <Icon className="size-4" />
        </span>
        {loading ? (
          <Loader2 className="size-4 animate-spin text-muted-foreground" />
        ) : tool?.available ? (
          <Badge variant="success">
            <CheckCircle2 className="size-3" /> Ready
          </Badge>
        ) : (
          <Badge variant="warning">
            <AlertTriangle className="size-3" /> Missing
          </Badge>
        )}
      </div>
      <h2 className="mt-3 font-display text-base font-semibold tracking-[-0.01em]">{name}</h2>
      <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{role}</p>
      <div className="mt-3 rounded-md border border-border/70 bg-background/40 px-2.5 py-2">
        <p className="break-all font-mono text-[10px] leading-relaxed text-foreground/80">
          {tool?.version || (loading ? "Checking…" : tool?.error || "Not available")}
        </p>
        {tool?.path && <p className="mt-1 break-all font-mono text-[9px] leading-relaxed text-muted-foreground">{tool.path}</p>}
      </div>
      {tool?.message && <p className="mt-2.5 text-[11px] leading-relaxed text-muted-foreground">{tool.message}</p>}
      {tool?.error && !tool.available && <p className="mt-2.5 break-words text-[11px] leading-relaxed text-warning">{tool.error}</p>}
    </article>
  );
}
