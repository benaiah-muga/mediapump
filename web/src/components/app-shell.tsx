import * as React from "react";
import { Outlet, useLocation, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { BrandLockup } from "@/components/brand";
import { InstallInvite } from "@/components/install-invite";
import { Sidebar, SidebarNav } from "@/components/sidebar";
import { Topbar } from "@/components/topbar";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { TooltipProvider } from "@/components/ui/tooltip";
import { CHORD_ROUTES, labelForPath } from "@/components/navigation";
import { useJobs, useSettings } from "@/hooks/use-api";
import { eventMatchesBinding } from "@/lib/utils";
import { useDaemon } from "@/providers/daemon";
import { ReviewProvider, useReview } from "@/providers/review";
import { hasStoredTheme, useTheme } from "@/providers/theme";
import type { JobsResponse } from "@/types";

function targetIsTyping(target: EventTarget | null): boolean {
  return target instanceof HTMLElement && Boolean(target.closest("input, textarea, select, [contenteditable='true']"));
}

function anyDialogOpen(): boolean {
  return document.querySelector('[role="dialog"]') !== null;
}

const CommandPalette = React.lazy(() => import("@/components/command-palette").then((module) => ({ default: module.CommandPalette })));
const NotificationsDialog = React.lazy(() =>
  import("@/components/notifications-dialog").then((module) => ({ default: module.NotificationsDialog })),
);
const InstallDialog = React.lazy(() => import("@/components/install-dialog").then((module) => ({ default: module.InstallDialog })));
const ShortcutsDialog = React.lazy(() => import("@/components/shortcuts-dialog").then((module) => ({ default: module.ShortcutsDialog })));
const ReviewDialog = React.lazy(() => import("@/components/review-dialog").then((module) => ({ default: module.ReviewDialog })));

function ReviewOverlay() {
  const { open } = useReview();
  if (!open) return null;
  return (
    <React.Suspense fallback={null}>
      <ReviewDialog />
    </React.Suspense>
  );
}

export function AppShell() {
  const location = useLocation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const { status, health, retry } = useDaemon();
  const { setTheme } = useTheme();
  const { data: jobs } = useJobs();
  const { data: settingsData } = useSettings();
  const [mobileNavOpen, setMobileNavOpen] = React.useState(false);
  const [paletteOpen, setPaletteOpen] = React.useState(false);
  const [notificationsOpen, setNotificationsOpen] = React.useState(false);
  const [installOpen, setInstallOpen] = React.useState(false);
  const [shortcutsOpen, setShortcutsOpen] = React.useState(false);
  const hasLocalTheme = React.useRef(hasStoredTheme());
  const chordRef = React.useRef<string | null>(null);
  const chordTimer = React.useRef<number | null>(null);

  const shortcuts = settingsData?.settings.shortcuts ?? [];
  const shortcutFor = (id: string, fallback: string) => shortcuts.find((item) => item.id === id)?.keys ?? fallback;
  const commandShortcut = shortcutFor("commandPalette", "mod+k");
  const focusUrlShortcut = shortcutFor("focusUrl", "mod+shift+u");
  const pauseQueueShortcut = shortcutFor("pauseQueue", "mod+shift+p");
  const stats = jobs?.stats;
  const activeCount = (stats?.active ?? 0) + (stats?.queued ?? 0);

  // Apply the persisted server theme on first run in a browser that has no local preference yet.
  React.useEffect(() => {
    if (!hasLocalTheme.current && settingsData) {
      hasLocalTheme.current = true;
      setTheme(settingsData.settings.appearance.theme);
    }
  }, [settingsData, setTheme]);

  React.useEffect(() => {
    document.title = `${labelForPath(location.pathname)} · Mediapump`;
  }, [location.pathname]);

  const focusUrlComposer = React.useCallback(() => {
    if (location.pathname !== "/") navigate("/");
    window.setTimeout(() => window.dispatchEvent(new Event("mediapump:focus-url")), location.pathname === "/" ? 0 : 140);
  }, [location.pathname, navigate]);

  const toggleQueue = React.useCallback(async () => {
    const cached = queryClient.getQueryData<JobsResponse>(["jobs"]);
    const paused = cached?.stats.queuePaused ?? false;
    try {
      if (paused) await api.jobs.resumeQueue();
      else await api.jobs.pauseQueue();
      toast.success(paused ? "Queue resumed" : "Queue held", {
        description: paused ? "Waiting downloads will continue." : "Active downloads keep running; no new downloads will start.",
      });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      toast.error("Couldn't change the queue", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    }
  }, [queryClient]);

  React.useEffect(() => {
    const clearChord = () => {
      chordRef.current = null;
      if (chordTimer.current !== null) {
        window.clearTimeout(chordTimer.current);
        chordTimer.current = null;
      }
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.defaultPrevented || event.repeat) return;
      const typing = targetIsTyping(event.target);
      const dialogOpen = anyDialogOpen();

      if (eventMatchesBinding(event, commandShortcut)) {
        if (!dialogOpen) {
          event.preventDefault();
          setPaletteOpen(true);
        }
        return;
      }
      if (eventMatchesBinding(event, focusUrlShortcut)) {
        if (!dialogOpen) {
          event.preventDefault();
          focusUrlComposer();
        }
        return;
      }
      if (eventMatchesBinding(event, pauseQueueShortcut)) {
        event.preventDefault();
        void toggleQueue();
        return;
      }
      if (typing || event.ctrlKey || event.metaKey || event.altKey) return;
      if (dialogOpen) return;

      if (event.key === "?") {
        event.preventDefault();
        setShortcutsOpen(true);
        return;
      }
      if (event.key === "Escape") {
        clearChord();
        return;
      }
      if (event.key.toLowerCase() === "g") {
        if (chordRef.current === null) {
          chordRef.current = "g";
          if (chordTimer.current !== null) window.clearTimeout(chordTimer.current);
          chordTimer.current = window.setTimeout(clearChord, 1100);
          event.preventDefault();
        }
        return;
      }
      if (chordRef.current === "g") {
        const destination = CHORD_ROUTES[event.key.toLowerCase()];
        clearChord();
        if (destination) {
          event.preventDefault();
          navigate(destination);
        }
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => {
      window.removeEventListener("keydown", onKeyDown);
      if (chordTimer.current !== null) window.clearTimeout(chordTimer.current);
    };
  }, [commandShortcut, focusUrlShortcut, pauseQueueShortcut, focusUrlComposer, navigate, toggleQueue]);

  return (
    <TooltipProvider delayDuration={350}>
      <ReviewProvider>
        <div className="min-h-dvh bg-background text-foreground">
          <a href="#main-content" className="skip-link">
            Skip to content
          </a>
          <Sidebar status={status} version={health?.version.version} activeCount={activeCount} />

          <div className="flex min-h-dvh flex-col lg:pl-[236px]">
            <Topbar
              onOpenMenu={() => setMobileNavOpen(true)}
              onOpenPalette={() => setPaletteOpen(true)}
              onOpenInstall={() => setInstallOpen(true)}
              onOpenNotifications={() => setNotificationsOpen(true)}
              commandShortcut={commandShortcut}
            />

            <main id="main-content" tabIndex={-1} className="flex-1 outline-none">
              <div className="mx-auto w-full max-w-[1440px] px-4 py-6 sm:px-6 lg:px-8 lg:py-8">
                <InstallInvite onInstall={() => setInstallOpen(true)} />
                {status === "reconnecting" && (
                  <div
                    role="status"
                    className="mb-5 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-warning/30 bg-warning/[0.06] px-4 py-3 text-xs"
                  >
                    <div className="flex items-start gap-2.5">
                      <span className="mt-1 size-1.5 shrink-0 animate-pulse-soft rounded-full bg-warning" aria-hidden="true" />
                      <div>
                        <p className="font-medium text-foreground">The daemon is reconnecting</p>
                        <p className="mt-0.5 leading-relaxed text-muted-foreground">
                          Your queue and library are safe. Mediapump is trying to reach the local service again; actions will work once it's
                          back.
                        </p>
                      </div>
                    </div>
                    <Button type="button" variant="outline" size="sm" onClick={retry} className="bg-background/40">
                      <RefreshCw className="size-3.5" /> Reconnect now
                    </Button>
                  </div>
                )}
                <React.Suspense
                  fallback={
                    <div className="space-y-4" role="status" aria-live="polite">
                      <div className="skeleton h-6 w-44 rounded" />
                      <div className="skeleton h-28 rounded-lg" />
                      <div className="skeleton h-72 rounded-lg" />
                      <span className="sr-only">Loading page</span>
                    </div>
                  }
                >
                  <Outlet />
                </React.Suspense>
              </div>
            </main>
          </div>

          <Dialog open={mobileNavOpen} onOpenChange={setMobileNavOpen}>
            <DialogContent className="left-0 top-0 flex h-dvh max-h-dvh w-[282px] max-w-[86vw] translate-x-0 translate-y-0 flex-col gap-0 overflow-hidden rounded-none rounded-r-xl border-y-0 border-l-0 p-0">
              <DialogTitle className="sr-only">Navigation</DialogTitle>
              <DialogDescription className="sr-only">Browse Mediapump sections.</DialogDescription>
              <div className="flex h-14 shrink-0 items-center border-b border-border/60 px-4">
                <BrandLockup />
              </div>
              <SidebarNav activeCount={activeCount} onNavigate={() => setMobileNavOpen(false)} />
              <div className="border-t border-border/70 p-4">
                <p className="font-mono text-[9px] uppercase tracking-[0.14em] text-muted-foreground">
                  {status === "online" ? "Daemon online" : "Reconnecting to daemon"} · v{health?.version.version ?? "0.2.0"}
                </p>
              </div>
            </DialogContent>
          </Dialog>

          {installOpen && (
            <React.Suspense fallback={null}>
              <InstallDialog open={installOpen} onOpenChange={setInstallOpen} />
            </React.Suspense>
          )}
          {notificationsOpen && (
            <React.Suspense fallback={null}>
              <NotificationsDialog open={notificationsOpen} onOpenChange={setNotificationsOpen} />
            </React.Suspense>
          )}
          {shortcutsOpen && (
            <React.Suspense fallback={null}>
              <ShortcutsDialog open={shortcutsOpen} onOpenChange={setShortcutsOpen} />
            </React.Suspense>
          )}
          <ReviewOverlay />
          {paletteOpen && (
            <React.Suspense fallback={null}>
              <CommandPalette
                open={paletteOpen}
                onOpenChange={setPaletteOpen}
                onOpenInstall={() => setInstallOpen(true)}
                onOpenShortcuts={() => setShortcutsOpen(true)}
              />
            </React.Suspense>
          )}
        </div>
      </ReviewProvider>
    </TooltipProvider>
  );
}
