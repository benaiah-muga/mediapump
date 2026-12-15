import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  ArrowLeftRight,
  BellOff,
  Check,
  CheckCircle2,
  KeyRound,
  ListVideo,
  ShieldAlert,
  Trash2,
  UploadCloud,
  Wrench,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { useNotifications } from "@/hooks/use-api";
import { formatDateTime, timeAgo } from "@/lib/format";
import type { Notification } from "@/types";

interface NotificationsDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
}

function kindMeta(kind: string) {
  switch (kind) {
    case "download_complete":
      return { icon: CheckCircle2, tone: "text-success" };
    case "download_failed":
      return { icon: AlertTriangle, tone: "text-destructive" };
    case "access_issue":
      return { icon: ShieldAlert, tone: "text-warning" };
    case "new_upload":
      return { icon: UploadCloud, tone: "text-brand" };
    case "playlist_sync":
      return { icon: ListVideo, tone: "text-brand" };
    case "engine_error":
      return { icon: Wrench, tone: "text-warning" };
    case "conversion_complete":
      return { icon: ArrowLeftRight, tone: "text-success" };
    case "conversion_failed":
      return { icon: ArrowLeftRight, tone: "text-destructive" };
    default:
      return { icon: KeyRound, tone: "text-muted-foreground" };
  }
}

export function NotificationsDialog({ open, onOpenChange }: NotificationsDialogProps) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const { data, isLoading, isError, refetch } = useNotifications();
  const [busy, setBusy] = useState<string | null>(null);
  const items = data?.items ?? [];
  const unread = data?.unreadCount ?? 0;

  const run = async (key: string, action: () => Promise<unknown>, success?: string) => {
    setBusy(key);
    try {
      await action();
      if (success) toast.success(success);
      await queryClient.invalidateQueries({ queryKey: ["notifications"] });
    } catch (error) {
      toast.error("Couldn't update notifications", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const openNotification = async (notification: Notification) => {
    if (!notification.read) {
      try {
        await api.notifications.read(notification.id);
        await queryClient.invalidateQueries({ queryKey: ["notifications"] });
      } catch {
        // The destination is still useful even if marking read fails.
      }
    }
    if (notification.link) {
      onOpenChange(false);
      navigate(notification.link);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-lg gap-0 p-0">
        <DialogHeader className="border-b border-border/70 p-5 pr-12 sm:p-6 sm:pr-14">
          <div className="flex items-center justify-between gap-3">
            <div>
              <DialogTitle>Notifications</DialogTitle>
              <DialogDescription>
                {unread > 0 ? `${unread} unread · activity from your daemon and downloads` : "Activity from your daemon and downloads"}
              </DialogDescription>
            </div>
            {unread > 0 && (
              <Button
                variant="outline"
                size="sm"
                onClick={() => void run("all", () => api.notifications.readAll(), "All caught up")}
                disabled={busy !== null}
              >
                <Check /> Mark all read
              </Button>
            )}
          </div>
        </DialogHeader>

        <div className="max-h-[min(60dvh,540px)] overflow-y-auto p-2 sm:p-3">
          {isLoading && (
            <div className="space-y-2 p-3" aria-label="Loading notifications">
              {[0, 1, 2].map((index) => (
                <div key={index} className="skeleton h-16 rounded-md" />
              ))}
            </div>
          )}
          {isError && (
            <div className="p-6 text-center">
              <p className="text-sm text-muted-foreground">Notifications couldn't be loaded.</p>
              <Button variant="outline" size="sm" className="mt-3" onClick={() => void refetch()}>
                Try again
              </Button>
            </div>
          )}
          {!isLoading && !isError && items.length === 0 && (
            <div className="flex flex-col items-center px-6 py-12 text-center">
              <span className="mb-3 inline-flex size-10 items-center justify-center rounded-md border border-border/80 bg-muted/40 text-muted-foreground">
                <BellOff className="size-[18px]" />
              </span>
              <p className="text-sm font-medium">Nothing needs your attention</p>
              <p className="mt-1 max-w-xs text-xs leading-relaxed text-muted-foreground">
                Finished downloads, new channel uploads, access issues, and conversion results will show up here.
              </p>
            </div>
          )}
          {!isLoading && !isError && items.length > 0 && (
            <ul className="space-y-1">
              {items.map((notification) => {
                const meta = kindMeta(notification.kind);
                const Icon = meta.icon;
                return (
                  <li
                    key={notification.id}
                    className={`group flex items-start gap-3 rounded-md px-3 py-3 transition-colors hover:bg-accent/50 ${notification.read ? "" : "bg-brand/[0.035]"}`}
                  >
                    <span
                      className={`mt-0.5 inline-flex size-8 shrink-0 items-center justify-center rounded-md border border-border/70 bg-background/60 ${meta.tone}`}
                    >
                      <Icon className="size-4" aria-hidden="true" />
                    </span>
                    <div className="min-w-0 flex-1">
                      <div className="flex items-start gap-2">
                        {!notification.read && <span className="mt-1.5 size-1.5 shrink-0 rounded-full bg-brand" aria-label="Unread" />}
                        <div className="min-w-0">
                          <p className="text-[13px] font-medium leading-snug text-foreground">{notification.title}</p>
                          {notification.body && <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{notification.body}</p>}
                          <p
                            className="mt-1.5 font-mono text-[9.5px] uppercase tracking-[0.1em] text-muted-foreground/80"
                            title={formatDateTime(notification.createdAt)}
                          >
                            {timeAgo(notification.createdAt)}
                          </p>
                        </div>
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-0.5">
                      {notification.link && (
                        <Button variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => void openNotification(notification)}>
                          Open
                        </Button>
                      )}
                      {!notification.read && !notification.link && (
                        <Button
                          variant="ghost"
                          size="iconSm"
                          aria-label="Mark as read"
                          onClick={() => void run(notification.id, () => api.notifications.read(notification.id))}
                          className="text-muted-foreground"
                        >
                          <Check />
                        </Button>
                      )}
                      <Button
                        variant="ghost"
                        size="iconSm"
                        aria-label="Delete notification"
                        onClick={() => void run(`delete-${notification.id}`, () => api.notifications.remove(notification.id))}
                        className="text-muted-foreground hover:text-destructive"
                      >
                        <Trash2 />
                      </Button>
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </div>
        <DialogFooter className="border-t border-border/70 px-5 py-3 sm:px-6">
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Browser notifications need this window open. Desktop notifications are sent by the daemon. Configure both in Settings.
          </p>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
