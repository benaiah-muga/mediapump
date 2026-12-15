import * as React from "react";
import { Command } from "cmdk";
import { useLocation, useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { ClipboardPaste, Download, Keyboard, Link2, Loader2, Moon, Pause, Play, RefreshCcw, Search, Sun } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { Dialog, DialogContent, DialogDescription, DialogTitle } from "@/components/ui/dialog";
import { NAV_GROUPS } from "@/components/navigation";
import { useJobs, useSettings } from "@/hooks/use-api";
import { shortcutLabel } from "@/lib/utils";
import { extractUrls } from "@/lib/urls";
import { useReview } from "@/providers/review";
import { useTheme } from "@/providers/theme";

interface CommandPaletteProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onOpenInstall: () => void;
  onOpenShortcuts: () => void;
}

export function CommandPalette({ open, onOpenChange, onOpenInstall, onOpenShortcuts }: CommandPaletteProps) {
  const navigate = useNavigate();
  const location = useLocation();
  const queryClient = useQueryClient();
  const { data: jobs } = useJobs();
  const { data: settingsData } = useSettings();
  const { openReview } = useReview();
  const { resolvedTheme, setTheme } = useTheme();
  const [busy, setBusy] = React.useState<string | null>(null);
  const shortcuts = settingsData?.settings.shortcuts ?? [];
  const shortcutKeys = (id: string) => shortcuts.find((item) => item.id === id)?.keys ?? "";
  const queuePaused = jobs?.stats.queuePaused ?? false;

  const closeAndGo = (to: string) => {
    onOpenChange(false);
    if (location.pathname !== to) navigate(to);
  };

  const focusUrl = () => {
    onOpenChange(false);
    if (location.pathname !== "/") navigate("/");
    window.setTimeout(() => window.dispatchEvent(new Event("mediapump:focus-url")), 130);
  };

  const quickImport = async () => {
    try {
      const text = await navigator.clipboard.readText();
      const links = extractUrls(text);
      if (links.length === 0) {
        toast.error("No links found in your clipboard", { description: "Copy a YouTube link or playlist first." });
        return;
      }
      onOpenChange(false);
      window.setTimeout(() => openReview(text), 90);
    } catch {
      toast.error("Clipboard access was blocked", { description: "Paste the link into the URL composer instead." });
    }
  };

  const toggleQueue = async () => {
    setBusy("queue");
    try {
      if (queuePaused) await api.jobs.resumeQueue();
      else await api.jobs.pauseQueue();
      toast.success(queuePaused ? "Queue resumed" : "Queue held", {
        description: queuePaused ? "Waiting downloads will continue." : "Active downloads keep running; no new downloads will start.",
      });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      toast.error("Couldn't change the queue", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setBusy(null);
    }
  };

  const reconcile = async () => {
    setBusy("reconcile");
    try {
      const summary = await api.library.reconcile();
      toast.success("Library reconciled", {
        description: `${summary.imported} imported · ${summary.moved} moved · ${summary.missing} missing · ${summary.found} restored`,
      });
      await queryClient.invalidateQueries({ queryKey: ["library"] });
      await queryClient.invalidateQueries({ queryKey: ["storage"] });
    } catch (error) {
      toast.error("Couldn't reconcile the library", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const run = (action: () => void | Promise<void>) => {
    void action();
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="top-[12%] max-w-xl translate-y-0 gap-0 overflow-hidden p-0">
        <DialogTitle className="sr-only">Command palette</DialogTitle>
        <DialogDescription className="sr-only">Search or jump to a page, or run a Mediapump action.</DialogDescription>
        <Command
          key={open ? "open" : "closed"}
          className="flex max-h-[min(74dvh,620px)] flex-col overflow-hidden rounded-xl bg-popover text-popover-foreground"
          loop
        >
          <div className="flex items-center gap-2 border-b border-border/70 px-4">
            <Search className="size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
            <Command.Input
              autoFocus
              placeholder="Search pages and actions…"
              aria-label="Search commands"
              className="h-12 w-full bg-transparent pr-8 text-sm text-foreground outline-none placeholder:text-muted-foreground/60 focus-visible:outline-none"
            />
          </div>
          <Command.List className="max-h-[min(52dvh,440px)] overflow-y-auto p-2">
            <Command.Empty className="px-3 py-10 text-center text-sm text-muted-foreground">
              No pages or actions match that search.
            </Command.Empty>
            {NAV_GROUPS.map((group) => (
              <Command.Group
                key={group.label}
                heading={group.label}
                className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:pb-1.5 [&_[cmdk-group-heading]]:pt-2 [&_[cmdk-group-heading]]:font-mono [&_[cmdk-group-heading]]:text-[9.5px] [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-[0.16em] [&_[cmdk-group-heading]]:text-muted-foreground"
              >
                {group.items.map((item) => {
                  const Icon = item.icon;
                  return (
                    <Command.Item
                      key={item.to}
                      value={`${item.label} ${item.to} navigate page ${item.chord ? `g ${item.chord}` : ""}`}
                      onSelect={() => closeAndGo(item.to)}
                      className="flex cursor-default select-none items-center gap-2.5 rounded-md px-2.5 py-2 text-sm text-foreground/85 outline-none data-[selected=true]:bg-accent data-[selected=true]:text-foreground [&_svg]:size-4 [&_svg]:text-muted-foreground"
                    >
                      <Icon aria-hidden="true" />
                      <span className="flex-1">{item.label}</span>
                      {item.chord && (
                        <span className="flex items-center gap-1">
                          <kbd className="rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] text-muted-foreground">
                            G
                          </kbd>
                          <kbd className="rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] text-muted-foreground">
                            {item.chord.toUpperCase()}
                          </kbd>
                        </span>
                      )}
                    </Command.Item>
                  );
                })}
              </Command.Group>
            ))}
            <Command.Group
              heading="Actions"
              className="[&_[cmdk-group-heading]]:px-2 [&_[cmdk-group-heading]]:pb-1.5 [&_[cmdk-group-heading]]:pt-3 [&_[cmdk-group-heading]]:font-mono [&_[cmdk-group-heading]]:text-[9.5px] [&_[cmdk-group-heading]]:uppercase [&_[cmdk-group-heading]]:tracking-[0.16em] [&_[cmdk-group-heading]]:text-muted-foreground"
            >
              <PaletteItem
                icon={Link2}
                label="Focus URL composer"
                hint={shortcutKeys("focusUrl") ? shortcutLabel(shortcutKeys("focusUrl")) : undefined}
                onSelect={focusUrl}
                value="focus url composer paste link download"
              />
              <PaletteItem
                icon={ClipboardPaste}
                label="Quick import from clipboard"
                hint="paste"
                onSelect={() => run(quickImport)}
                value="quick import clipboard paste links"
              />
              <PaletteItem
                icon={queuePaused ? Play : Pause}
                label={queuePaused ? "Resume queue" : "Pause queue"}
                hint={shortcutKeys("pauseQueue") ? shortcutLabel(shortcutKeys("pauseQueue")) : undefined}
                onSelect={() => run(toggleQueue)}
                value={`${queuePaused ? "resume" : "pause"} queue downloads scheduling`}
                busy={busy === "queue"}
              />
              <PaletteItem
                icon={RefreshCcw}
                label="Reconcile library with files"
                onSelect={() => run(reconcile)}
                value="reconcile library filesystem scan missing files import"
                busy={busy === "reconcile"}
              />
              <PaletteItem
                icon={resolvedTheme === "dark" ? Sun : Moon}
                label={`Switch to ${resolvedTheme === "dark" ? "light" : "dark"} theme`}
                onSelect={() => {
                  setTheme(resolvedTheme === "dark" ? "light" : "dark");
                  onOpenChange(false);
                }}
                value="toggle theme dark light appearance"
              />
              <PaletteItem
                icon={Download}
                label="Install Mediapump app"
                onSelect={() => {
                  onOpenChange(false);
                  window.setTimeout(onOpenInstall, 80);
                }}
                value="install app pwa desktop"
              />
              <PaletteItem
                icon={Keyboard}
                label="Keyboard shortcuts"
                onSelect={() => {
                  onOpenChange(false);
                  window.setTimeout(onOpenShortcuts, 80);
                }}
                value="keyboard shortcuts help keys"
              />
            </Command.Group>
          </Command.List>
          <div className="flex items-center justify-between border-t border-border/70 px-4 py-2.5 font-mono text-[9.5px] uppercase tracking-[0.12em] text-muted-foreground">
            <span>↑↓ navigate · ↵ open</span>
            <span>esc close</span>
          </div>
        </Command>
      </DialogContent>
    </Dialog>
  );
}

function PaletteItem({
  icon: Icon,
  label,
  hint,
  onSelect,
  value,
  busy,
}: {
  icon: React.ComponentType<{ className?: string }>;
  label: string;
  hint?: string;
  onSelect: () => void;
  value: string;
  busy?: boolean;
}) {
  return (
    <Command.Item
      value={value}
      onSelect={onSelect}
      className="flex cursor-default select-none items-center gap-2.5 rounded-md px-2.5 py-2 text-sm text-foreground/85 outline-none data-[selected=true]:bg-accent data-[selected=true]:text-foreground [&_svg]:size-4 [&_svg]:text-muted-foreground"
    >
      {busy ? <Loader2 className="animate-spin" aria-hidden="true" /> : <Icon aria-hidden="true" />}
      <span className="flex-1">{label}</span>
      {hint && (
        <kbd className="rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] text-muted-foreground">{hint}</kbd>
      )}
    </Command.Item>
  );
}
