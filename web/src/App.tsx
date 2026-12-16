import * as React from "react";
import { Route, Routes } from "react-router-dom";
import { Check, Copy, Loader2, RefreshCw, ServerCrash } from "lucide-react";
import { Toaster, toast } from "sonner";
import { Button } from "@/components/ui/button";
import { BrandLockup, BrandMark } from "@/components/brand";
import { AppShell } from "@/components/app-shell";
import { useDaemon } from "@/providers/daemon";
import { useTheme } from "@/providers/theme";
const OverviewPage = React.lazy(() => import("@/pages/overview"));
const DownloadsPage = React.lazy(() => import("@/pages/downloads"));
const PlaylistsPage = React.lazy(() => import("@/pages/playlists"));
const LibraryPage = React.lazy(() => import("@/pages/library"));
const ChannelsPage = React.lazy(() => import("@/pages/channels"));
const ConverterPage = React.lazy(() => import("@/pages/converter"));
const StudioImagePage = React.lazy(() => import("@/pages/studio-image"));
const StudioVideoPage = React.lazy(() => import("@/pages/studio-video"));
const StudioAudioPage = React.lazy(() => import("@/pages/studio-audio"));
const StudioQueuePage = React.lazy(() => import("@/pages/studio-queue"));
const SubtitlesPage = React.lazy(() => import("@/pages/subtitles"));
const HistoryPage = React.lazy(() => import("@/pages/history"));
const EnginePage = React.lazy(() => import("@/pages/engine"));
const SettingsPage = React.lazy(() => import("@/pages/settings"));
const DaemonPage = React.lazy(() => import("@/pages/daemon"));
const StoragePage = React.lazy(() => import("@/pages/storage"));
const NotFoundPage = React.lazy(() => import("@/pages/not-found"));

const APP_API_VERSION = 1;

function BootScreen() {
  return (
    <div className="flex min-h-dvh items-center justify-center bg-background px-6">
      <div className="flex flex-col items-center text-center" role="status" aria-live="polite">
        <div className="relative">
          <BrandMark className="size-14" />
          <span className="absolute -inset-2 -z-10 animate-pulse-soft rounded-2xl bg-brand/10 blur-xl" aria-hidden="true" />
        </div>
        <p className="mt-5 font-display text-2xl font-semibold tracking-[-0.03em]">Mediapump</p>
        <p className="mt-2 flex items-center gap-2 font-mono text-[10px] uppercase tracking-[0.18em] text-muted-foreground">
          <Loader2 className="size-3.5 animate-spin text-brand" aria-hidden="true" /> Connecting to the local daemon
        </p>
      </div>
    </div>
  );
}

function OfflineScreen({ error, onRetry }: { error: string | null; onRetry: () => void }) {
  const [copied, setCopied] = React.useState(false);
  const windows = /Windows/i.test(navigator.userAgent);
  const command = windows ? "mediapumpd.exe serve" : "mediapumpd serve";
  const installCommand = windows ? "mediapumpd.exe install-service" : "mediapumpd install-service";
  const copy = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text);
      setCopied(true);
      toast.success("Command copied");
      window.setTimeout(() => setCopied(false), 1800);
    } catch {
      toast.error("Clipboard access was blocked", { description: "Select the command and copy it manually." });
    }
  };

  return (
    <div className="flex min-h-dvh flex-col bg-background">
      <header className="flex h-14 items-center border-b border-border/60 px-5">
        <BrandLockup />
      </header>
      <main className="mx-auto flex w-full max-w-3xl flex-1 flex-col justify-center px-5 py-10 sm:px-8">
        <p className="mono-label mb-3">Connection lost</p>
        <h1 className="font-display text-4xl font-semibold leading-[1.02] tracking-[-0.045em] sm:text-5xl">The daemon isn't answering.</h1>
        <p className="mt-4 max-w-xl text-[15px] leading-relaxed text-muted-foreground">
          This app window is still here because its shell is cached for offline use. Downloads, schedules, and files live in the local Go
          daemon, so nothing can move until it's running again.
        </p>
        {error && (
          <p className="mt-4 inline-flex max-w-xl items-start gap-2 rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-destructive">
            <ServerCrash className="mt-0.5 size-3.5 shrink-0" aria-hidden="true" />
            {error}
          </p>
        )}
        <ol className="mt-8 space-y-4">
          <li className="flex gap-4">
            <span className="mt-0.5 inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-border bg-card font-mono text-[10px] text-foreground">
              1
            </span>
            <div className="min-w-0">
              <p className="text-sm font-medium">Start the daemon in a terminal</p>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                Run this from the folder where you installed Mediapump. Keep the terminal open, or use step 3 to start it automatically at
                login.
              </p>
              <div className="mt-2 flex flex-wrap items-center gap-2">
                <code className="rounded-md border border-border/70 bg-card px-3 py-1.5 font-mono text-[11px] text-foreground">
                  {command}
                </code>
                <Button variant="outline" size="sm" onClick={() => void copy(command)}>
                  {copied ? <Check /> : <Copy />} Copy
                </Button>
              </div>
            </div>
          </li>
          <li className="flex gap-4">
            <span className="mt-0.5 inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-border bg-card font-mono text-[10px] text-foreground">
              2
            </span>
            <div>
              <p className="text-sm font-medium">Open the app again in your browser</p>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                Open the app at the origin you installed it from, or try{" "}
                <code className="font-mono text-[11px] text-foreground">http://127.0.0.1:8787</code>. The daemon remembers the last port it
                selected, so check its startup message if it picked a different one.
              </p>
            </div>
          </li>
          <li className="flex gap-4">
            <span className="mt-0.5 inline-flex size-6 shrink-0 items-center justify-center rounded-full border border-border bg-card font-mono text-[10px] text-foreground">
              3
            </span>
            <div className="min-w-0">
              <p className="text-sm font-medium">Keep it running in the background</p>
              <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                Install it as a login service so closing this window, or restarting your computer, doesn't stop your queue.
              </p>
              <div className="mt-2 flex flex-wrap items-center gap-2">
                <code className="rounded-md border border-border/70 bg-card px-3 py-1.5 font-mono text-[11px] text-foreground">
                  {installCommand}
                </code>
                <Button variant="outline" size="sm" onClick={() => void copy(installCommand)}>
                  <Copy /> Copy
                </Button>
              </div>
            </div>
          </li>
        </ol>
        <div className="mt-8 flex flex-wrap items-center gap-3 border-t border-border/70 pt-6">
          <Button variant="brand" onClick={onRetry}>
            <RefreshCw /> Try to reconnect
          </Button>
          <p className="text-xs leading-relaxed text-muted-foreground">
            Mediapump retries automatically every few seconds. This page updates as soon as the daemon is back.
          </p>
        </div>
        <p className="mt-8 text-xs leading-relaxed text-muted-foreground">
          If your browser is blocking local requests, allow local network access for this site and try again. Your API token and cookies
          never leave your machine.
        </p>
      </main>
    </div>
  );
}

function IncompatibleScreen({ actual, onRetry }: { actual: string | undefined; onRetry: () => void }) {
  return (
    <div className="flex min-h-dvh items-center justify-center bg-background px-6">
      <div className="w-full max-w-lg rounded-xl border border-border bg-card p-7">
        <BrandLockup className="mb-7" />
        <p className="mono-label mb-2">Version mismatch</p>
        <h1 className="font-display text-3xl font-semibold tracking-[-0.035em]">The daemon and app don't match.</h1>
        <p className="mt-3 text-sm leading-relaxed text-muted-foreground">
          This app speaks API v{APP_API_VERSION}, but the running daemon ({actual ?? "unknown version"}) speaks a different version. Update
          the daemon and the installed app from the same Mediapump release, then try again.
        </p>
        <div className="mt-6 flex flex-wrap gap-2">
          <Button onClick={onRetry}>
            <RefreshCw /> Retry
          </Button>
          <Button variant="outline" onClick={() => window.location.reload()}>
            <Loader2 /> Reload app
          </Button>
        </div>
      </div>
    </div>
  );
}

export default function App() {
  const { status, health, error, retry } = useDaemon();
  const { resolvedTheme } = useTheme();

  let content: React.ReactNode;
  if (status === "incompatible") {
    content = <IncompatibleScreen actual={health?.version.version} onRetry={retry} />;
  } else if (status === "offline" && !health) {
    content = <OfflineScreen error={error} onRetry={retry} />;
  } else if (status === "connecting" || (!health && status !== "reconnecting")) {
    content = <BootScreen />;
  } else {
    content = (
      <Routes>
        <Route element={<AppShell />}>
          <Route index element={<OverviewPage />} />
          <Route path="downloads" element={<DownloadsPage />} />
          <Route path="playlists" element={<PlaylistsPage />} />
          <Route path="library" element={<LibraryPage />} />
          <Route path="channels" element={<ChannelsPage />} />
          <Route path="converter" element={<ConverterPage />} />
          <Route path="studio/image" element={<StudioImagePage />} />
          <Route path="studio/video" element={<StudioVideoPage />} />
          <Route path="studio/audio" element={<StudioAudioPage />} />
          <Route path="studio/queue" element={<StudioQueuePage />} />
          <Route path="subtitles" element={<SubtitlesPage />} />
          <Route path="history" element={<HistoryPage />} />
          <Route path="engine" element={<EnginePage />} />
          <Route path="settings" element={<SettingsPage />} />
          <Route path="daemon" element={<DaemonPage />} />
          <Route path="storage" element={<StoragePage />} />
          <Route path="*" element={<NotFoundPage />} />
        </Route>
      </Routes>
    );
  }

  return (
    <>
      {content}
      <Toaster
        theme={resolvedTheme}
        position="bottom-right"
        closeButton
        expand={false}
        toastOptions={{
          classNames: {
            toast: "!rounded-lg !border !border-border !bg-popover !font-sans !text-popover-foreground !shadow-float",
            title: "!text-[13px] !font-medium",
            description: "!text-xs !text-muted-foreground",
            actionButton: "!bg-primary !text-primary-foreground",
            cancelButton: "!bg-muted !text-muted-foreground",
            closeButton: "!border-border !bg-card !text-muted-foreground",
          },
        }}
      />
    </>
  );
}
