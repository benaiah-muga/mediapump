import * as React from "react";
import { Link } from "react-router-dom";
import { Check, Copy, KeyRound, RefreshCw, Server, ShieldCheck, Terminal, Wrench } from "lucide-react";
import { toast } from "sonner";
import { PageHeader, SectionHeader } from "@/components/page-header";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { useDaemonInfo, useEngineStatus } from "@/hooks/use-api";
import { formatDateTime, formatSpeed } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useDaemon } from "@/providers/daemon";

function uptimeText(seconds: number | undefined): string {
  const total = Math.max(0, Math.floor(seconds ?? 0));
  const days = Math.floor(total / 86400);
  const hours = Math.floor((total % 86400) / 3600);
  const minutes = Math.floor((total % 3600) / 60);
  const secs = total % 60;
  if (days > 0) return `${days}d ${hours}h ${minutes}m`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes}m ${secs}s`;
  return `${secs}s`;
}

export default function DaemonPage() {
  const { status, retry, error } = useDaemon();
  const daemonQuery = useDaemonInfo();
  const engineQuery = useEngineStatus();
  const info = daemonQuery.data;
  const engine = engineQuery.data?.diagnostics;
  const [copied, setCopied] = React.useState<string | null>(null);

  const copy = async (key: string, text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(key);
      toast.success(`${label} copied`);
      window.setTimeout(() => setCopied((current) => (current === key ? null : current)), 1800);
    } catch {
      toast.error("Clipboard access was blocked", { description: "Select the text and copy it manually." });
    }
  };

  const online = status === "online";
  const security = info?.security ?? {};

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="System"
        title="Daemon status"
        description="Mediapump's Go daemon does the downloading, extraction, processing, and filesystem work. The app window is only its control surface."
        actions={
          <Button variant="outline" onClick={retry}>
            <RefreshCw /> Re-check connection
          </Button>
        }
      />

      <section className="overflow-hidden rounded-xl border border-border/80 bg-card/60">
        <div className="flex flex-col gap-5 p-5 sm:flex-row sm:items-center sm:justify-between sm:p-6">
          <div className="flex items-start gap-4">
            <span
              className={cn(
                "inline-flex size-11 shrink-0 items-center justify-center rounded-lg border",
                online ? "border-success/25 bg-success/[0.08] text-success" : "border-warning/25 bg-warning/[0.08] text-warning",
              )}
            >
              <Server className="size-5" />
            </span>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="font-display text-xl font-semibold tracking-[-0.025em]">
                  {online ? "Daemon online" : status === "reconnecting" ? "Reconnecting" : "Daemon offline"}
                </h2>
                <Badge variant={online ? "success" : "warning"}>{online ? "Live" : status}</Badge>
              </div>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                {online
                  ? "The local API, event stream, and background schedulers are reachable."
                  : error || "The app is trying to reach the local service. Queued and scheduled work stays in SQLite."}
              </p>
              <p className="mt-2 font-mono text-[9.5px] uppercase tracking-[0.12em] text-muted-foreground">
                {window.location.origin} · API v{info?.version.apiVersion ?? "n/a"} · UI local session
              </p>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button asChild variant="outline" size="sm">
              <Link to="/engine">
                <Wrench /> Engine diagnostics
              </Link>
            </Button>
            <Button asChild variant="outline" size="sm">
              <Link to="/history">History</Link>
            </Button>
          </div>
        </div>
        <div className="grid grid-cols-2 gap-px border-t border-border/70 bg-border/60 sm:grid-cols-4">
          <Fact
            label="Version"
            value={info?.version.version ?? "n/a"}
            detail={info?.version.commit ? `commit ${info.version.commit.slice(0, 8)}` : "build pending"}
          />
          <Fact
            label="Uptime"
            value={uptimeText(info?.uptimeSeconds)}
            detail={
              info ? `started ${formatDateTime(new Date(Date.now() - info.uptimeSeconds * 1000).toISOString())}` : "waiting for daemon"
            }
          />
          <Fact
            label="Process"
            value={info?.pid ? `PID ${info.pid}` : "n/a"}
            detail={`${info?.version.goVersion ?? "Go"} · ${info?.version.platform ?? "n/a"}`}
          />
          <Fact
            label="Live updates"
            value={online ? "Connected" : "Paused"}
            detail={`${(security.sseConnections as number | undefined) ?? 0} SSE client${(security.sseConnections as number | undefined) === 1 ? "" : "s"}`}
          />
        </div>
      </section>

      {daemonQuery.isError && (
        <p className="mt-4 rounded-lg border border-warning/30 bg-warning/[0.06] px-4 py-3 text-xs text-muted-foreground">
          Detailed daemon information couldn't be fetched right now. The next successful reconnect refreshes it.
        </p>
      )}

      <div className="mt-8 grid gap-8 xl:grid-cols-[minmax(0,1.15fr)_minmax(0,0.85fr)]">
        <section aria-label="Daemon information">
          <SectionHeader label="Runtime" title="Where things live" />
          <div className="mt-3 divide-y divide-border/60 overflow-hidden rounded-lg border border-border/70 bg-card/50">
            <PathRow label="Data directory" value={info?.dataDir ?? "n/a"} />
            <PathRow label="Download directory" value={info?.downloadDir ?? "n/a"} />
            <PathRow label="SQLite database" value={info?.databasePath ?? "n/a"} />
            <PathRow label="Structured logs" value={info?.logDirectory ?? "n/a"} />
            <PathRow label="API token file" value={info?.apiTokenFile ?? "n/a"} />
          </div>

          <div className="mt-6">
            <SectionHeader label="Throughput" title="Queue and engine right now" />
            <div className="mt-3 rounded-lg border border-border/70 bg-card/50 p-4">
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
                <Readout label="Active" value={String(info?.queue.active ?? 0)} />
                <Readout label="Waiting" value={String(info?.queue.queued ?? 0)} />
                <Readout label="Aggregate" value={formatSpeed(info?.queue.aggregateSpeed ?? 0)} compact />
                <Readout label="Concurrency" value={String(info?.queue.concurrency ?? 1)} />
              </div>
              <div className="mt-4 flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-border/60 pt-3 text-xs">
                <span className="inline-flex items-center gap-2">
                  <span
                    className={cn("size-1.5 rounded-full", engine?.healthy ? "bg-success" : engine ? "bg-warning" : "bg-muted-foreground")}
                    aria-hidden="true"
                  />{" "}
                  {engine?.healthy ? "Engine chain ready" : engine ? "Engine needs attention" : "Engine status loading"}
                </span>
                <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                  Native engine {engine?.engine.version ?? "unknown"} · FFmpeg {engine?.ffmpeg.available ? "ready" : "missing"}
                </span>
              </div>
            </div>
          </div>

          <div className="mt-6">
            <SectionHeader label="Setup" title="Keep the daemon running" />
            <div className="mt-3 space-y-3 rounded-lg border border-border/70 bg-card/50 p-4">
              <p className="text-xs leading-relaxed text-muted-foreground">
                Closing the Mediapump window doesn't stop active jobs, schedules, playlist checks, or channel monitoring, as long as the
                daemon process remains running. Register it as a login service so a restart doesn't leave your queue idle.
              </p>
              <CommandLine
                label="Install start-at-login service"
                command="mediapumpd install-service"
                copied={copied}
                onCopy={copy}
                id="install"
              />
              <CommandLine
                label="Check folders, engine tools, and port"
                command="mediapumpd doctor"
                copied={copied}
                onCopy={copy}
                id="doctor"
              />
              <p className="text-[11px] leading-relaxed text-muted-foreground">
                {info?.service.autostartHint ?? "Run mediapumpd install-service to start the daemon at login."} Linux uses a systemd user
                unit, macOS a LaunchAgent, and Windows a sign-in task. Remove it any time with{" "}
                <code className="font-mono text-[10px]">mediapumpd uninstall-service</code>.
              </p>
              <div className="flex flex-wrap gap-2 border-t border-border/60 pt-3">
                <Button asChild variant="outline" size="sm">
                  <Link to="/storage">Storage &amp; files</Link>
                </Button>
                <Button asChild variant="outline" size="sm">
                  <Link to="/settings?tab=access">Access settings</Link>
                </Button>
              </div>
            </div>
          </div>
        </section>

        <section aria-label="Security and API access">
          <SectionHeader label="Security" title="Locked to this machine" />
          <div className="mt-3 space-y-3 rounded-lg border border-border/70 bg-card/50 p-4">
            <div className="flex items-start gap-3">
              <span className="mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-success/25 bg-success/[0.06] text-success">
                <ShieldCheck className="size-4" />
              </span>
              <div>
                <p className="text-xs font-medium">Local-only by design</p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  The daemon binds to loopback, validates the Host header against DNS rebinding, and rejects cross-site requests to the API.
                  The PWA and API share one origin, so no CORS is open to other websites.
                </p>
              </div>
            </div>
            <ul className="divide-y divide-border/60 overflow-hidden rounded-md border border-border/70 text-xs">
              <SecurityRow label="Host validation" value={String(security.hostGuard ?? true)} />
              <SecurityRow label="Origin validation" value={String(security.originGuard ?? true)} />
              <SecurityRow label="Request marker" value={String(security.csrf ?? "required")} />
              <SecurityRow label="Browser session" value={String(security.sessionCookie ?? "HttpOnly; SameSite=Strict")} />
              <SecurityRow label="API authentication" value="Bearer token or signed session" />
              <SecurityRow label="Token location" value={info?.apiTokenFile ? "private data directory" : "n/a"} />
            </ul>
            <p className="text-xs leading-relaxed text-muted-foreground">
              Browser sessions use an HttpOnly, SameSite=Strict cookie. CLI tools and future remote clients can use the bearer token from{" "}
              <code className="font-mono text-[10.5px] text-foreground">mediapumpd token</code>; treat it like a password.
            </p>
            <div className="flex items-start gap-3 rounded-md border border-border/70 bg-background/40 p-3">
              <KeyRound className="mt-0.5 size-4 shrink-0 text-brand" />
              <div>
                <p className="text-xs font-medium">Remote headless mode</p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  Mediapump intentionally accepts local requests only. The versioned REST API and bearer authentication are structured so a
                  future TLS remote mode can be added without loosening today's protections.
                </p>
              </div>
            </div>
          </div>

          <div className="mt-6">
            <SectionHeader label="API" title="For scripts and power users" />
            <div className="mt-3 rounded-lg border border-border/70 bg-card/50 p-4 text-xs">
              <p className="leading-relaxed text-muted-foreground">
                The documented, versioned API is reachable at this same origin. Browser-origin requests will be blocked for your safety;
                scripted requests can authenticate with the daemon bearer token.
              </p>
              <pre className="mt-3 overflow-x-auto rounded-md border border-border/70 bg-background/60 p-3 font-mono text-[10px] leading-relaxed text-muted-foreground">{`curl -H "Authorization: Bearer $(mediapumpd token)" \\\n  ${window.location.origin}/api/v1/jobs`}</pre>
              <div className="mt-3 flex flex-wrap gap-2">
                <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                  API version {info?.version.apiVersion ?? 1}
                </span>
                <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">· SSE /api/v1/events</span>
              </div>
            </div>
          </div>
        </section>
      </div>
    </div>
  );
}

function Fact({ label, value, detail }: { label: string; value: string; detail: string }) {
  return (
    <div className="bg-card/60 px-4 py-4">
      <p className="mono-label text-[9px]">{label}</p>
      <p className="data-value mt-1.5 text-base font-medium leading-none text-foreground">{value}</p>
      <p className="mt-1.5 truncate text-[11px] text-muted-foreground" title={detail}>
        {detail}
      </p>
    </div>
  );
}

function PathRow({ label, value }: { label: string; value: string }) {
  return (
    <div className="grid gap-1 px-4 py-3 sm:grid-cols-[160px_minmax(0,1fr)] sm:items-center sm:gap-4">
      <span className="mono-label text-[9px]">{label}</span>
      <code className="break-all font-mono text-[11px] leading-relaxed text-muted-foreground">{value}</code>
    </div>
  );
}

function Readout({ label, value, compact = false }: { label: string; value: string; compact?: boolean }) {
  return (
    <div>
      <p className="mono-label text-[9px]">{label}</p>
      <p className={cn("data-value mt-1 font-medium leading-none", compact ? "text-[15px]" : "text-xl")}>{value}</p>
    </div>
  );
}

function SecurityRow({ label, value }: { label: string; value: string }) {
  return (
    <li className="flex items-start justify-between gap-3 px-3 py-2.5">
      <span className="text-muted-foreground">{label}</span>
      <span className="max-w-[60%] break-words text-right font-mono text-[10px] leading-relaxed text-foreground/80">{value}</span>
    </li>
  );
}

function CommandLine({
  label,
  command,
  copied,
  onCopy,
  id,
}: {
  label: string;
  command: string;
  copied: string | null;
  onCopy: (id: string, command: string, label: string) => void;
  id: string;
}) {
  return (
    <div>
      <p className="mb-1.5 flex items-center gap-1.5 text-xs font-medium">
        <Terminal className="size-3.5 text-muted-foreground" /> {label}
      </p>
      <div className="flex items-center gap-2">
        <code className="min-w-0 flex-1 overflow-x-auto rounded-md border border-border/70 bg-background/60 px-3 py-2 font-mono text-[11px] text-foreground">
          {command}
        </code>
        <Button type="button" variant="outline" size="sm" onClick={() => onCopy(id, command, "Command")}>
          {copied === id ? <Check /> : <Copy />} Copy
        </Button>
      </div>
    </div>
  );
}
