import { Link, useLocation } from "react-router-dom";
import { Bell, Download, Menu, Moon, Search, Sun } from "lucide-react";
import { Button } from "@/components/ui/button";
import { BrandLockup } from "@/components/brand";
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip";
import { labelForPath } from "@/components/navigation";
import { useDaemon } from "@/providers/daemon";
import { useTheme } from "@/providers/theme";
import { useJobs, useNotifications } from "@/hooks/use-api";
import { formatSpeed } from "@/lib/format";
import { shortcutLabel } from "@/lib/utils";
import { cn } from "@/lib/utils";

interface TopbarProps {
  onOpenMenu: () => void;
  onOpenPalette: () => void;
  onOpenInstall: () => void;
  onOpenNotifications: () => void;
  commandShortcut: string;
}

export function Topbar({ onOpenMenu, onOpenPalette, onOpenInstall, onOpenNotifications, commandShortcut }: TopbarProps) {
  const { status } = useDaemon();
  const { resolvedTheme, setTheme } = useTheme();
  const { data: jobs } = useJobs();
  const { data: notifications } = useNotifications();
  const location = useLocation();
  const online = status === "online";
  const stats = jobs?.stats;
  const unread = notifications?.unreadCount ?? 0;
  const pageLabel = labelForPath(location.pathname);

  return (
    <header className="sticky top-0 z-30 flex h-14 items-center gap-2 border-b border-border/60 bg-background/80 px-3 backdrop-blur-xl sm:gap-3 sm:px-5">
      <Button variant="ghost" size="icon" className="lg:hidden" onClick={onOpenMenu} aria-label="Open navigation">
        <Menu />
      </Button>
      <div className="flex items-center lg:hidden">
        <BrandLockup compact />
      </div>
      <div className="hidden min-w-0 items-center gap-2 lg:flex">
        <span className="mono-label">Workspace</span>
        <span className="text-muted-foreground/50">/</span>
        <span className="truncate text-xs font-medium text-foreground/90">{pageLabel}</span>
      </div>

      <div className="ml-auto flex items-center gap-1 sm:gap-1.5">
        <Tooltip>
          <TooltipTrigger asChild>
            <Link
              to="/daemon"
              aria-label={online ? "Daemon online" : "Daemon reconnecting"}
              className="mr-1 inline-flex h-8 items-center gap-2 rounded-md px-2 font-mono text-[10px] uppercase tracking-[0.1em] text-muted-foreground transition-colors hover:bg-accent hover:text-foreground"
            >
              <span className={cn("size-1.5 rounded-full", online ? "bg-success" : "animate-pulse-soft bg-warning")} aria-hidden="true" />
              <span className="hidden xl:inline">{online ? "Daemon online" : "Reconnecting"}</span>
              {online && stats && stats.aggregateSpeed > 0 && (
                <span className="hidden text-brand 2xl:inline">· {formatSpeed(stats.aggregateSpeed)}</span>
              )}
            </Link>
          </TooltipTrigger>
          <TooltipContent>
            {online ? "The local daemon is connected. Click for status." : "Trying to reconnect to the local daemon."}
          </TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              onClick={onOpenPalette}
              aria-label={`Open command palette (${shortcutLabel(commandShortcut)})`}
              className="hidden text-muted-foreground sm:inline-flex md:hidden"
            >
              <Search />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Command palette · {shortcutLabel(commandShortcut)}</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="outline"
              size="sm"
              onClick={onOpenPalette}
              className="hidden h-8 gap-1.5 border-border/70 bg-card/50 px-2.5 text-muted-foreground hover:text-foreground md:inline-flex"
            >
              <Search className="size-3.5" />
              <span className="text-xs">Search or jump to…</span>
              <kbd className="ml-3 rounded border border-border/80 bg-background px-1.5 py-0.5 font-mono text-[9px] tracking-wide text-muted-foreground">
                {shortcutLabel(commandShortcut)}
              </kbd>
            </Button>
          </TooltipTrigger>
          <TooltipContent>Jump anywhere · {shortcutLabel(commandShortcut)}</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              onClick={onOpenNotifications}
              aria-label={unread > 0 ? `Notifications, ${unread} unread` : "Notifications"}
              className="relative text-muted-foreground"
            >
              <Bell />
              {unread > 0 && (
                <span className="absolute right-1 top-1 flex min-h-3.5 min-w-3.5 items-center justify-center rounded-full bg-brand px-1 font-mono text-[8px] font-semibold leading-none text-brand-foreground">
                  {unread > 99 ? "99+" : unread}
                </span>
              )}
            </Button>
          </TooltipTrigger>
          <TooltipContent>{unread > 0 ? `${unread} unread notification${unread === 1 ? "" : "s"}` : "Notifications"}</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
              aria-label={`Switch to ${resolvedTheme === "dark" ? "light" : "dark"} theme`}
              className="text-muted-foreground"
            >
              {resolvedTheme === "dark" ? <Sun /> : <Moon />}
            </Button>
          </TooltipTrigger>
          <TooltipContent>Switch to {resolvedTheme === "dark" ? "light" : "dark"} theme</TooltipContent>
        </Tooltip>

        <Tooltip>
          <TooltipTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              onClick={onOpenInstall}
              aria-label="Install Mediapump app"
              className="text-muted-foreground sm:hidden"
            >
              <Download />
            </Button>
          </TooltipTrigger>
          <TooltipContent>Install app</TooltipContent>
        </Tooltip>
        <Button variant="outline" size="sm" onClick={onOpenInstall} className="hidden h-8 gap-1.5 sm:inline-flex">
          <Download className="size-3.5" />
          Install app
        </Button>
      </div>
    </header>
  );
}
