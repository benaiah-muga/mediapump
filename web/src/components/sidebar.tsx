import { NavLink } from "react-router-dom";
import { BrandLockup } from "@/components/brand";
import { NAV_GROUPS } from "@/components/navigation";
import type { DaemonStatus } from "@/providers/daemon";
import { cn } from "@/lib/utils";

interface SidebarNavProps {
  onNavigate?: () => void;
  activeCount?: number;
}

export function SidebarNav({ onNavigate, activeCount = 0 }: SidebarNavProps) {
  return (
    <nav aria-label="Primary" className="flex flex-1 flex-col gap-6 overflow-y-auto px-3 py-4">
      {NAV_GROUPS.map((group) => (
        <div key={group.label}>
          <p className="mono-label px-2.5 pb-2 text-[9.5px]">{group.label}</p>
          <ul className="space-y-0.5">
            {group.items.map((item) => {
              const Icon = item.icon;
              return (
                <li key={item.to}>
                  <NavLink
                    to={item.to}
                    end={item.end}
                    onClick={onNavigate}
                    className={({ isActive }) =>
                      cn(
                        "group relative flex min-h-9 items-center gap-2.5 rounded-md px-2.5 py-2 text-[13px] font-medium tracking-[-0.005em] text-muted-foreground transition-colors hover:bg-accent/70 hover:text-foreground",
                        isActive &&
                          "bg-accent text-foreground shadow-line before:absolute before:inset-y-1.5 before:left-0 before:w-[2px] before:rounded-full before:bg-brand",
                      )
                    }
                  >
                    <Icon className="size-4 shrink-0" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate">{item.label}</span>
                    {item.to === "/downloads" && activeCount > 0 && (
                      <span className="min-w-5 rounded-sm border border-brand/25 bg-brand/10 px-1.5 py-0.5 text-center font-mono text-[9px] leading-none text-brand">
                        {activeCount > 99 ? "99+" : activeCount}
                      </span>
                    )}
                  </NavLink>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
}

interface SidebarProps {
  status: DaemonStatus;
  version?: string;
  activeCount?: number;
}

export function Sidebar({ status, version, activeCount }: SidebarProps) {
  const online = status === "online";
  return (
    <aside className="fixed inset-y-0 left-0 z-40 hidden w-[236px] border-r border-border/70 bg-card/50 lg:flex lg:flex-col">
      <div className="flex h-14 items-center border-b border-border/60 px-4">
        <BrandLockup />
      </div>
      <SidebarNav activeCount={activeCount} />
      <div className="border-t border-border/70 p-3">
        <div className="flex items-center justify-between gap-2 rounded-md border border-border/70 bg-background/40 px-2.5 py-2">
          <div className="flex min-w-0 items-center gap-2">
            <span
              className={cn("size-1.5 shrink-0 rounded-full", online ? "bg-success" : "animate-pulse-soft bg-warning")}
              aria-hidden="true"
            />
            <div className="min-w-0">
              <p className="truncate text-[11px] font-medium text-foreground">
                {online ? "Daemon online" : status === "reconnecting" ? "Reconnecting" : "Daemon offline"}
              </p>
              <p className="font-mono text-[9px] uppercase tracking-[0.14em] text-muted-foreground">v{version ?? "0.2.0"} · local only</p>
            </div>
          </div>
        </div>
      </div>
    </aside>
  );
}
