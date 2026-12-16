import * as React from "react";
import { useQueryClient, type QueryKey } from "@tanstack/react-query";
import { api, eventsUrl } from "@/api";
import type { Conversion, Health, Job, JobsResponse, Notification as AppNotification, SettingsEnvelope } from "@/types";

export type DaemonStatus = "connecting" | "online" | "reconnecting" | "offline" | "incompatible";

interface DaemonContextValue {
  status: DaemonStatus;
  health: Health | null;
  error: string | null;
  retry: () => void;
}

const DaemonContext = React.createContext<DaemonContextValue | null>(null);

const EVENT_TYPES = [
  "job.created",
  "job.updated",
  "job.removed",
  "queue.stats",
  "queue.changed",
  "library.changed",
  "files.changed",
  "playlist.updated",
  "channel.updated",
  "conversion.created",
  "conversion.updated",
  "notification.created",
  "notifications.changed",
  "engine.status",
  "sync.finished",
  "settings.updated",
  "profiles.updated",
  "collections.updated",
  "access.updated",
  "jobs.cleared",
  "resync",
];

const ACTIVE_JOB_STATUSES = new Set(["queued", "analyzing", "downloading", "processing", "paused"]);

export function DaemonProvider({ children }: { children: React.ReactNode }) {
  const queryClient = useQueryClient();
  const [status, setStatus] = React.useState<DaemonStatus>("connecting");
  const [health, setHealth] = React.useState<Health | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [retryTick, setRetryTick] = React.useState(0);
  const hadConnectionRef = React.useRef(false);
  const retry = React.useCallback(() => setRetryTick((value) => value + 1), []);

  React.useEffect(() => {
    let disposed = false;
    let source: EventSource | null = null;
    let reconnectTimer: number | null = null;
    let healthTimer: number | null = null;
    let attempt = 0;
    const invalidationTimers = new Map<string, number>();

    const setDaemonStatus = (next: DaemonStatus) => {
      if (!disposed) setStatus(next);
    };

    const scheduleInvalidation = (key: QueryKey) => {
      if (disposed) return;
      const id = JSON.stringify(key);
      if (invalidationTimers.has(id)) return;
      const timer = window.setTimeout(() => {
        invalidationTimers.delete(id);
        if (!disposed) void queryClient.invalidateQueries({ queryKey: key });
      }, 180);
      invalidationTimers.set(id, timer);
    };

    const closeStream = () => {
      if (source) {
        source.onopen = null;
        source.onerror = null;
        source.close();
        source = null;
      }
    };

    const stopHealthPoll = () => {
      if (healthTimer !== null) {
        window.clearInterval(healthTimer);
        healthTimer = null;
      }
    };

    const applyJob = (job: Job) => {
      if (!job?.id) return;
      queryClient.setQueryData<Job>(["job", job.id], job);
      queryClient.setQueryData<JobsResponse>(["jobs"], (previous) => {
        if (!previous) return previous;
        const index = previous.items.findIndex((item) => item.id === job.id);
        if (index === -1) {
          if (!ACTIVE_JOB_STATUSES.has(job.status)) return previous;
          return { ...previous, items: [job, ...previous.items] };
        }
        const items = previous.items.slice();
        items[index] = job;
        return { ...previous, items };
      });
      scheduleInvalidation(["history"]);
    };

    const applyStats = (stats: JobsResponse["stats"]) => {
      if (!stats) return;
      queryClient.setQueryData<JobsResponse>(["jobs"], (previous) => (previous ? { ...previous, stats } : previous));
    };

    const applyConversion = (conversion: Conversion, created: boolean) => {
      if (!conversion?.id) return;
      queryClient.setQueryData<{ items: Conversion[]; formats: Record<string, unknown> }>(["conversions"], (previous) => {
        if (!previous) return previous;
        const index = previous.items.findIndex((item) => item.id === conversion.id);
        if (index === -1) {
          if (!created) return previous;
          return { ...previous, items: [conversion, ...previous.items] };
        }
        const items = previous.items.slice();
        items[index] = conversion;
        return { ...previous, items };
      });
    };

    const maybeBrowserNotify = (notification: AppNotification) => {
      try {
        if (typeof window.Notification !== "function" || window.Notification.permission !== "granted") return;
        const enabled = queryClient.getQueryData<SettingsEnvelope>(["settings"])?.settings.notifications.browser;
        if (!enabled) return;
        const browserNotification = new window.Notification(notification.title, {
          body: notification.body,
          icon: "/icons/icon-192.png",
          tag: `mediapump-${notification.id}`,
        });
        browserNotification.onclick = () => {
          window.focus();
          if (notification.link) window.location.assign(notification.link);
          browserNotification.close();
        };
      } catch {
        // Browser notifications are an optional enhancement; there is no window.Notification in some webviews.
      }
    };

    const handleEvent = (type: string, data: any) => {
      switch (type) {
        case "job.created":
        case "job.updated":
          applyJob(data);
          break;
        case "job.removed":
          if (data?.id) {
            queryClient.setQueryData<JobsResponse>(["jobs"], (previous) =>
              previous ? { ...previous, items: previous.items.filter((item) => item.id !== data.id) } : previous,
            );
            queryClient.removeQueries({ queryKey: ["job", data.id] });
            scheduleInvalidation(["history"]);
          }
          break;
        case "queue.stats":
          applyStats(data);
          break;
        case "queue.changed":
          scheduleInvalidation(["conversions"]);
          break;
        case "jobs.cleared":
          scheduleInvalidation(["jobs"]);
          scheduleInvalidation(["history"]);
          break;
        case "library.changed":
          scheduleInvalidation(["library"]);
          scheduleInvalidation(["collections"]);
          scheduleInvalidation(["storage"]);
          scheduleInvalidation(["subtitles"]);
          break;
        case "files.changed":
          scheduleInvalidation(["files"]);
          scheduleInvalidation(["storage"]);
          break;
        case "playlist.updated":
          scheduleInvalidation(["playlists"]);
          if (data?.id) scheduleInvalidation(["playlist", data.id]);
          break;
        case "channel.updated":
          scheduleInvalidation(["channels"]);
          if (data?.id) scheduleInvalidation(["channel", data.id]);
          break;
        case "conversion.created":
          applyConversion(data, true);
          break;
        case "conversion.updated":
          applyConversion(data, false);
          scheduleInvalidation(["library"]);
          break;
        case "notification.created":
          scheduleInvalidation(["notifications"]);
          if (data) maybeBrowserNotify(data);
          break;
        case "notifications.changed":
          scheduleInvalidation(["notifications"]);
          break;
        case "engine.status":
          scheduleInvalidation(["engine"]);
          scheduleInvalidation(["daemon"]);
          break;
        case "sync.finished":
          scheduleInvalidation(["playlists"]);
          scheduleInvalidation(["channels"]);
          break;
        case "settings.updated":
        case "access.updated":
          scheduleInvalidation(["settings"]);
          break;
        case "profiles.updated":
          scheduleInvalidation(["profiles"]);
          break;
        case "collections.updated":
          scheduleInvalidation(["collections"]);
          scheduleInvalidation(["library"]);
          break;
        case "resync":
          void queryClient.invalidateQueries();
          break;
        default:
          break;
      }
    };

    function scheduleReconnect(delay?: number) {
      if (disposed || reconnectTimer !== null) return;
      const wait = delay ?? Math.min(2000 * Math.pow(2, Math.min(attempt, 3)), 10000);
      attempt += 1;
      reconnectTimer = window.setTimeout(() => {
        reconnectTimer = null;
        void connect();
      }, wait);
    }

    function beginReconnect() {
      if (disposed) return;
      closeStream();
      stopHealthPoll();
      setDaemonStatus(hadConnectionRef.current ? "reconnecting" : "offline");
      scheduleReconnect(1500);
    }

    function openStream() {
      closeStream();
      const events = new EventSource(eventsUrl, { withCredentials: true });
      source = events;
      events.onopen = () => {
        if (!disposed) {
          setError(null);
          setDaemonStatus("online");
        }
      };
      events.onerror = () => {
        if (!disposed) beginReconnect();
      };
      for (const type of EVENT_TYPES) {
        events.addEventListener(type, (event) => {
          if (disposed) return;
          try {
            handleEvent(type, JSON.parse((event as MessageEvent).data));
          } catch {
            // Malformed events are ignored; the next reconnect fetches fresh state.
          }
        });
      }
      events.addEventListener("hello", () => {
        if (!disposed) setDaemonStatus("online");
      });
    }

    function startHealthPoll() {
      stopHealthPoll();
      healthTimer = window.setInterval(async () => {
        try {
          const next = await api.health();
          if (disposed) return;
          if (next.version.apiVersion !== 1) {
            setHealth(next);
            setDaemonStatus("incompatible");
            closeStream();
            stopHealthPoll();
            return;
          }
          setHealth(next);
        } catch {
          if (!disposed) beginReconnect();
        }
      }, 30000);
    }

    async function connect() {
      if (disposed) return;
      if (reconnectTimer !== null) {
        window.clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }
      try {
        await api.auth.session();
        const nextHealth = await api.health();
        if (disposed) return;
        if (nextHealth.version.apiVersion !== 1) {
          setHealth(nextHealth);
          setDaemonStatus("incompatible");
          return;
        }
        hadConnectionRef.current = true;
        attempt = 0;
        setHealth(nextHealth);
        setError(null);
        setDaemonStatus("online");
        void queryClient.invalidateQueries();
        openStream();
        startHealthPoll();
      } catch (caught) {
        if (disposed) return;
        setError(caught instanceof Error ? caught.message : "The daemon didn't respond.");
        setDaemonStatus(hadConnectionRef.current ? "reconnecting" : "offline");
        scheduleReconnect();
      }
    }

    const onUnauthorized = () => {
      if (disposed) return;
      beginReconnect();
    };
    const onApiError = (event: Event) => {
      const detail = (event as CustomEvent<{ status?: number }>).detail;
      if (detail?.status === 0) beginReconnect();
    };
    window.addEventListener("mediapump:unauthorized", onUnauthorized);
    window.addEventListener("mediapump:api-error", onApiError);

    void connect();

    return () => {
      disposed = true;
      window.removeEventListener("mediapump:unauthorized", onUnauthorized);
      window.removeEventListener("mediapump:api-error", onApiError);
      if (reconnectTimer !== null) window.clearTimeout(reconnectTimer);
      stopHealthPoll();
      closeStream();
      for (const timer of invalidationTimers.values()) window.clearTimeout(timer);
      invalidationTimers.clear();
    };
  }, [queryClient, retryTick]);

  const value = React.useMemo<DaemonContextValue>(() => ({ status, health, error, retry }), [status, health, error, retry]);
  return <DaemonContext.Provider value={value}>{children}</DaemonContext.Provider>;
}

export function useDaemon() {
  const context = React.useContext(DaemonContext);
  if (!context) throw new Error("useDaemon must be used inside DaemonProvider");
  return context;
}
