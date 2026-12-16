import * as React from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import {
  ArrowDown,
  ArrowUp,
  Bell,
  Download,
  Loader2,
  Monitor,
  Moon,
  Plus,
  RefreshCcw,
  RotateCcw,
  Save,
  Sun,
  Trash2,
  Upload,
  X,
} from "lucide-react";
import { toast } from "sonner";
import { ApiError, api } from "@/api";
import { PageHeader } from "@/components/page-header";
import { ProfileManager } from "@/components/profile-manager";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useProfiles, useSettings } from "@/hooks/use-api";
import { formatBytes } from "@/lib/format";
import { cn, keyboardEventToBinding, shortcutLabel } from "@/lib/utils";
import { hasStoredTheme, useTheme } from "@/providers/theme";
import { NAV_ITEMS } from "@/components/navigation";
import type { RateWindow, Settings, SettingsEnvelope, ShortcutBinding, ThemeName } from "@/types";

const TABS = [
  { value: "general", label: "General" },
  { value: "downloads", label: "Downloads" },
  { value: "profiles", label: "Profiles" },
  { value: "bandwidth", label: "Bandwidth & schedule" },
  { value: "notifications", label: "Notifications" },
  { value: "access", label: "Access" },
  { value: "engine", label: "Engine" },
  { value: "shortcuts", label: "Shortcuts" },
  { value: "config", label: "Import & export" },
] as const;

type SettingsTab = (typeof TABS)[number]["value"];
const THEME_OPTIONS: { value: ThemeName; label: string; hint: string; icon: React.ComponentType<{ className?: string }> }[] = [
  { value: "dark", label: "Dark", hint: "Graphite and brass, made for late sessions.", icon: Moon },
  { value: "light", label: "Light", hint: "Bone paper with warm ink.", icon: Sun },
  { value: "system", label: "Follow system", hint: "Match your operating system's appearance.", icon: Monitor },
];
const ORG_TOKENS = [
  { value: "platform", label: "Platform" },
  { value: "channel", label: "Channel" },
  { value: "playlist", label: "Playlist" },
  { value: "category", label: "Category" },
  { value: "date", label: "Date" },
  { value: "format", label: "Format" },
];
const DEFAULT_SHORTCUTS: ShortcutBinding[] = [
  { id: "commandPalette", label: "Open command palette", keys: "mod+k" },
  { id: "focusUrl", label: "Focus URL composer", keys: "mod+shift+u" },
  { id: "pauseQueue", label: "Pause or resume the queue", keys: "mod+shift+p" },
];
const BROWSERS = [
  { value: "chrome", label: "Google Chrome" },
  { value: "chromium", label: "Chromium" },
  { value: "firefox", label: "Firefox" },
  { value: "edge", label: "Microsoft Edge" },
  { value: "brave", label: "Brave" },
  { value: "opera", label: "Opera" },
  { value: "vivaldi", label: "Vivaldi" },
  { value: "safari", label: "Safari" },
  { value: "whale", label: "Whale" },
];
const NOTIFICATION_EVENTS: { key: keyof Settings["notifications"]; label: string; hint: string }[] = [
  { key: "downloadComplete", label: "Downloads complete", hint: "A file is in your library and ready to play." },
  { key: "downloadFailed", label: "Downloads fail", hint: "A job needs your attention with a diagnosis." },
  { key: "newUploads", label: "New channel uploads", hint: "A monitored channel detected new videos." },
  { key: "playlistSync", label: "Playlist sync results", hint: "A saved playlist found new items." },
  { key: "accessIssues", label: "Access problems", hint: "Cookies are missing or extraction asks for a sign-in check." },
  { key: "engineErrors", label: "Engine problems", hint: "FFmpeg or FFprobe is missing or failing." },
  { key: "conversionComplete", label: "Conversions complete", hint: "A converted file is ready in your library." },
  { key: "conversionFailed", label: "Conversions fail", hint: "FFmpeg couldn't finish a conversion." },
];
const WEEKDAYS = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
const DAYS_ALL = [0, 1, 2, 3, 4, 5, 6];

function cloneSettings(settings: Settings): Settings {
  return JSON.parse(JSON.stringify(settings)) as Settings;
}

export default function SettingsPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const settingsQuery = useSettings();
  const profilesQuery = useProfiles();
  const { theme, setTheme } = useTheme();
  const envelope = settingsQuery.data;
  const profiles = profilesQuery.data?.items ?? [];
  const [draft, setDraft] = React.useState<Settings | null>(null);
  const [baseline, setBaseline] = React.useState<Settings | null>(null);
  const [saving, setSaving] = React.useState(false);
  const [saveError, setSaveError] = React.useState<string | null>(null);
  const [resetOpen, setResetOpen] = React.useState(false);
  const [busy, setBusy] = React.useState<string | null>(null);
  const initialized = React.useRef(false);

  const tabParam = searchParams.get("tab");
  const activeTab: SettingsTab = TABS.some((tab) => tab.value === tabParam) ? (tabParam as SettingsTab) : "general";
  const setTab = (value: string) => {
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set("tab", value);
        return next;
      },
      { replace: true },
    );
  };

  React.useEffect(() => {
    if (!envelope || initialized.current) return;
    initialized.current = true;
    const initialTheme = hasStoredTheme() ? theme : envelope.settings.appearance.theme;
    const next = cloneSettings(envelope.settings);
    next.appearance.theme = initialTheme;
    setDraft(next);
    setBaseline(cloneSettings(next));
    setTheme(initialTheme);
  }, [envelope, theme, setTheme]);

  React.useEffect(() => {
    if (!initialized.current) return;
    setDraft((previous) => {
      if (!previous || previous.appearance.theme === theme) return previous;
      return { ...previous, appearance: { ...previous.appearance, theme } };
    });
  }, [theme]);

  const dirty = Boolean(draft && baseline && JSON.stringify(draft) !== JSON.stringify(baseline));
  const accessStatus = settingsQuery.data?.access;

  const patchRoot = (patch: Partial<Settings>) => setDraft((previous) => (previous ? { ...previous, ...patch } : previous));
  const patchDownloads = (patch: Partial<Settings["downloads"]>) =>
    setDraft((previous) => (previous ? { ...previous, downloads: { ...previous.downloads, ...patch } } : previous));
  const patchBandwidth = (patch: Partial<Settings["bandwidth"]>) =>
    setDraft((previous) => (previous ? { ...previous, bandwidth: { ...previous.bandwidth, ...patch } } : previous));
  const patchNotifications = (patch: Partial<Settings["notifications"]>) =>
    setDraft((previous) => (previous ? { ...previous, notifications: { ...previous.notifications, ...patch } } : previous));
  const patchAccess = (patch: Partial<Settings["access"]>) =>
    setDraft((previous) => (previous ? { ...previous, access: { ...previous.access, ...patch } } : previous));
  const patchEngine = (patch: Partial<Settings["engine"]>) =>
    setDraft((previous) => (previous ? { ...previous, engine: { ...previous.engine, ...patch } } : previous));

  const applyEnvelope = (saved: SettingsEnvelope) => {
    queryClient.setQueryData(["settings"], saved);
  };

  const mergeAccessEnvelope = (saved: SettingsEnvelope) => {
    queryClient.setQueryData(["settings"], saved);
    setDraft((previous) => (previous ? { ...previous, access: { ...saved.settings.access } } : previous));
    setBaseline((previous) => (previous ? { ...previous, access: { ...saved.settings.access } } : previous));
    void queryClient.invalidateQueries({ queryKey: ["engine"] });
  };

  const save = async () => {
    if (!draft) return;
    setSaving(true);
    setSaveError(null);
    try {
      const saved = await api.settings.update(draft);
      applyEnvelope(saved);
      const next = cloneSettings(saved.settings);
      setDraft(next);
      setBaseline(cloneSettings(next));
      setTheme(next.appearance.theme);
      await queryClient.invalidateQueries({ queryKey: ["engine"] });
      await queryClient.invalidateQueries({ queryKey: ["daemon"] });
      toast.success("Settings saved", { description: "New downloads and background checks use these settings immediately." });
    } catch (error) {
      const message =
        error instanceof ApiError
          ? `${error.message}${error.recommendation ? ` ${error.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setSaveError(message);
      toast.error("Couldn't save settings", { description: message });
    } finally {
      setSaving(false);
    }
  };

  const discard = () => {
    if (!baseline) return;
    setDraft(cloneSettings(baseline));
    setTheme(baseline.appearance.theme);
    setSaveError(null);
  };

  const restoreDefaults = async () => {
    setSaving(true);
    setResetOpen(false);
    try {
      const saved = await api.settings.reset();
      applyEnvelope(saved);
      const next = cloneSettings(saved.settings);
      setDraft(next);
      setBaseline(cloneSettings(next));
      setTheme(next.appearance.theme);
      await queryClient.invalidateQueries({ queryKey: ["engine"] });
      await queryClient.invalidateQueries({ queryKey: ["profiles"] });
      await queryClient.invalidateQueries({ queryKey: ["daemon"] });
      toast.success("Settings reset to defaults", { description: "Your library, downloaded files, and custom profiles were kept." });
    } catch (error) {
      toast.error("Couldn't reset settings", { description: error instanceof ApiError ? error.message : "The daemon didn't respond." });
    } finally {
      setSaving(false);
    }
  };

  if (!draft || !baseline) {
    return (
      <div className="animate-fade-up">
        <PageHeader
          eyebrow="Control room"
          title="Settings"
          description="Tune the daemon's defaults. Changes apply to new work as soon as they're saved."
        />
        {settingsQuery.isError ? (
          <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
            <span className="text-destructive">Settings couldn't be loaded.</span>
            <Button variant="outline" size="sm" onClick={() => void settingsQuery.refetch()}>
              Try again
            </Button>
          </div>
        ) : (
          <div className="space-y-3">
            {[0, 1, 2].map((index) => (
              <div key={index} className="skeleton h-28 rounded-lg" />
            ))}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Control room"
        title="Settings"
        description="Shape how the daemon downloads, processes, notifies, and organizes. Most changes take effect as soon as you save them."
      />

      <Tabs value={activeTab} onValueChange={setTab}>
        <div className="mb-5 overflow-x-auto no-scrollbar">
          <TabsList className="h-auto min-w-max justify-start">
            {TABS.map((tab) => (
              <TabsTrigger key={tab.value} value={tab.value}>
                {tab.label}
              </TabsTrigger>
            ))}
          </TabsList>
        </div>

        <TabsContent value="general" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Appearance" title="Theme">
              <div className="grid gap-3 sm:grid-cols-3">
                {THEME_OPTIONS.map((option) => {
                  const Icon = option.icon;
                  const active = draft.appearance.theme === option.value;
                  return (
                    <button
                      key={option.value}
                      type="button"
                      aria-pressed={active}
                      onClick={() => {
                        patchRoot({ appearance: { theme: option.value } });
                        setTheme(option.value);
                      }}
                      className={cn(
                        "rounded-lg border p-4 text-left transition-colors outline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand",
                        active ? "border-brand/50 bg-brand/[0.06]" : "border-border/70 bg-card/40 hover:border-foreground/20",
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <span
                          className={cn(
                            "inline-flex size-8 items-center justify-center rounded-md border",
                            active ? "border-brand/30 bg-brand/10 text-brand" : "border-border/70 bg-muted/30 text-muted-foreground",
                          )}
                        >
                          <Icon className="size-4" />
                        </span>
                        {active && <span className="font-mono text-[9px] uppercase tracking-wide text-brand">Active</span>}
                      </div>
                      <p className="mt-3 text-sm font-medium">{option.label}</p>
                      <p className="mt-1 text-xs leading-relaxed text-muted-foreground">{option.hint}</p>
                    </button>
                  );
                })}
              </div>
              <p className="mt-3 text-xs leading-relaxed text-muted-foreground">
                Theme changes preview immediately in this window. Save to keep it for future visits and other clients.
              </p>
            </SettingSection>

            <SettingSection label="Behavior" title="Browser integration">
              <div className="space-y-2.5">
                <SettingToggle
                  label="Watch the clipboard for links"
                  hint="When the app regains focus, a copied media link can appear as a suggestion above the composer. It is never pasted or downloaded automatically, and Mediapump only reads the clipboard if your browser has already granted permission. Pasted links always work without this."
                  checked={draft.general.clipboardWatch}
                  onChange={(checked) => patchRoot({ general: { ...draft.general, clipboardWatch: checked } })}
                />
                <SettingToggle
                  label="Allow native file actions"
                  hint="Enables “Open in default app” and “Show in folder” for library media and files, using your operating system's handlers."
                  checked={draft.general.nativeFileActions}
                  onChange={(checked) => patchRoot({ general: { ...draft.general, nativeFileActions: checked } })}
                />
              </div>
            </SettingSection>

            <SettingSection label="About" title="A local-first tool">
              <div className="rounded-lg border border-border/70 bg-card/40 p-4 text-xs leading-relaxed text-muted-foreground">
                <p>
                  Mediapump runs entirely on this machine. The browser app is a control surface; the Go daemon owns the queue, SQLite
                  database, files, and schedules. There is no Mediapump account and no cloud storage.
                </p>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Button asChild variant="outline" size="sm">
                    <Link to="/daemon">Daemon status</Link>
                  </Button>
                  <Button asChild variant="outline" size="sm">
                    <Link to="/engine">Engine diagnostics</Link>
                  </Button>
                  <Button asChild variant="ghost" size="sm">
                    <Link to="/storage">Storage</Link>
                  </Button>
                </div>
              </div>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="downloads" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Location & names" title="Where downloads go">
              <div className="grid gap-4 md:grid-cols-2">
                <div className="space-y-1.5 md:col-span-2">
                  <Label htmlFor="setting-directory">Download directory</Label>
                  <Input
                    id="setting-directory"
                    value={draft.downloads.directory}
                    onChange={(event) => patchDownloads({ directory: event.target.value })}
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Files that already exist stay where they are. New downloads and reconciling use this folder, and it becomes the primary
                    managed folder in Storage.
                  </p>
                </div>
                <div className="space-y-1.5 md:col-span-2">
                  <Label htmlFor="setting-template">Filename template</Label>
                  <Input
                    id="setting-template"
                    value={draft.downloads.filenameTemplate}
                    onChange={(event) => patchDownloads({ filenameTemplate: event.target.value })}
                    className="font-mono text-xs"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Output template. It must end with <code className="font-mono">.%(ext)s</code> and cannot contain path separators. Use
                    the organization folders below for structure.
                  </p>
                </div>
              </div>
              <div className="mt-4 border-t border-border/60 pt-4">
                <OrganizationEditor
                  value={draft.downloads.organization ?? []}
                  onChange={(value) => patchDownloads({ organization: value })}
                />
              </div>
            </SettingSection>

            <SettingSection label="Queue & reliability" title="Pace the pump">
              <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
                <div className="space-y-1.5">
                  <Label htmlFor="setting-concurrency">Simultaneous downloads</Label>
                  <Input
                    id="setting-concurrency"
                    type="number"
                    min={1}
                    max={16}
                    value={draft.downloads.concurrentDownloads}
                    onChange={(event) => patchDownloads({ concurrentDownloads: Number(event.target.value) || 1 })}
                  />
                  <p className="text-[11px] text-muted-foreground">1–16. Lower this if the network or platform rate-limits you.</p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-attempts">Automatic retries</Label>
                  <Input
                    id="setting-attempts"
                    type="number"
                    min={0}
                    max={10}
                    value={draft.downloads.maxAttempts}
                    onChange={(event) => patchDownloads({ maxAttempts: Number(event.target.value) || 0 })}
                  />
                  <p className="text-[11px] text-muted-foreground">0 disables retries. 1–10 retries transient failures.</p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-retry-base">Retry delay base (seconds)</Label>
                  <Input
                    id="setting-retry-base"
                    type="number"
                    min={1}
                    max={300}
                    value={draft.downloads.retryBaseSeconds}
                    onChange={(event) => patchDownloads({ retryBaseSeconds: Number(event.target.value) || 1 })}
                  />
                  <p className="text-[11px] text-muted-foreground">Backoff is exponential with jitter; 1–300.</p>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-default-profile">Default profile</Label>
                  <Select value={draft.downloads.defaultProfileId} onValueChange={(value) => patchDownloads({ defaultProfileId: value })}>
                    <SelectTrigger id="setting-default-profile">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {profiles.map((profile) => (
                        <SelectItem key={profile.id} value={profile.id}>
                          {profile.name}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <p className="text-[11px] text-muted-foreground">
                    Used when a link, playlist, channel, or request doesn't name a profile.
                  </p>
                </div>
              </div>
            </SettingSection>

            <SettingSection label="Output defaults" title="Subtitles, artwork, and metadata">
              <div className="grid gap-2.5 lg:grid-cols-2">
                <SettingToggle
                  label="Download automatic subtitles"
                  hint="Allow auto-generated captions when no human-written track exists."
                  checked={draft.downloads.autoSubtitles}
                  onChange={(checked) => patchDownloads({ autoSubtitles: checked })}
                />
                <SettingToggle
                  label="Embed subtitles"
                  hint="Mux subtitle tracks into supported containers."
                  checked={draft.downloads.embedSubtitles}
                  onChange={(checked) => patchDownloads({ embedSubtitles: checked })}
                />
                <SettingToggle
                  label="Write subtitle files"
                  hint="Save .vtt/.srt sidecars beside the media."
                  checked={draft.downloads.writeSubtitles}
                  onChange={(checked) => patchDownloads({ writeSubtitles: checked })}
                />
                <SettingToggle
                  label="Embed thumbnail"
                  hint="Add cover art to audio and supported video containers when the source provides an image."
                  checked={draft.downloads.embedThumbnail}
                  onChange={(checked) => patchDownloads({ embedThumbnail: checked })}
                />
                <SettingToggle
                  label="Write thumbnail"
                  hint="Save the platform thumbnail beside the media when the source provides one."
                  checked={draft.downloads.writeThumbnail}
                  onChange={(checked) => patchDownloads({ writeThumbnail: checked })}
                />
                <SettingToggle
                  label="Embed metadata"
                  hint="Write title, artist, description, and other metadata into the file."
                  checked={draft.downloads.embedMetadata}
                  onChange={(checked) => patchDownloads({ embedMetadata: checked })}
                />
              </div>
              <div className="mt-4 max-w-sm space-y-1.5">
                <Label htmlFor="setting-subtitle-languages">Default subtitle languages</Label>
                <Input
                  id="setting-subtitle-languages"
                  value={draft.downloads.subtitleLanguages}
                  onChange={(event) => patchDownloads({ subtitleLanguages: event.target.value })}
                  placeholder="en, de"
                  autoCapitalize="none"
                  autoCorrect="off"
                  spellCheck={false}
                />
                <p className="text-[11px] leading-relaxed text-muted-foreground">
                  Comma-separated language codes. Profiles and the review dialog can override these.
                </p>
              </div>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="profiles" className="mt-0">
          <ProfileManager />
        </TabsContent>

        <TabsContent value="bandwidth" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Network" title="Speed limit">
              <div className="grid gap-4 md:grid-cols-2">
                <div className="space-y-1.5">
                  <Label htmlFor="setting-max-rate">Maximum download rate (kbps)</Label>
                  <Input
                    id="setting-max-rate"
                    type="number"
                    min={0}
                    max={10000000}
                    value={draft.bandwidth.maxRateKbps}
                    onChange={(event) => patchBandwidth({ maxRateKbps: Number(event.target.value) || 0 })}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    0 means unlimited outside rate windows. A window can only lower the cap, never raise it.
                  </p>
                </div>
                <div className="rounded-md border border-border/70 bg-muted/15 p-3 text-xs leading-relaxed text-muted-foreground">
                  <p className="font-medium text-foreground/90">How limits apply</p>
                  <p className="mt-1">
                    The engine applies the effective cap while a download runs. A window that matches the current local time lowers the
                    overall cap; outside windows the “Maximum download rate” value applies.
                  </p>
                </div>
              </div>
            </SettingSection>

            <SettingSection label="Bandwidth windows" title="Slow down during certain hours">
              <div className="space-y-3">
                {(draft.bandwidth.rateWindows ?? []).map((window) => (
                  <RateWindowEditor
                    key={window.id}
                    window={window}
                    onChange={(next) =>
                      patchBandwidth({
                        rateWindows: (draft.bandwidth.rateWindows ?? []).map((item) => (item.id === window.id ? next : item)),
                      })
                    }
                    onRemove={() =>
                      patchBandwidth({ rateWindows: (draft.bandwidth.rateWindows ?? []).filter((item) => item.id !== window.id) })
                    }
                  />
                ))}
                {(draft.bandwidth.rateWindows ?? []).length === 0 && (
                  <p className="rounded-md border border-dashed border-border/80 px-4 py-6 text-center text-xs text-muted-foreground">
                    No rate windows yet. Add one to slow downloads during busy hours, working hours, or overnight backups.
                  </p>
                )}
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() =>
                    patchBandwidth({
                      rateWindows: [
                        ...(draft.bandwidth.rateWindows ?? []),
                        {
                          id: `window-${Date.now()}`,
                          label: `Rate window ${(draft.bandwidth.rateWindows ?? []).length + 1}`,
                          days: DAYS_ALL,
                          start: "01:00",
                          end: "07:00",
                          rateKbps: 2048,
                        },
                      ],
                    })
                  }
                  disabled={(draft.bandwidth.rateWindows ?? []).length >= 16}
                >
                  <Plus /> Add rate window
                </Button>
              </div>
            </SettingSection>

            <SettingSection label="Schedule" title="Only start downloads in a window">
              <div className="space-y-4">
                <SettingToggle
                  label="Enable download window"
                  hint="When enabled, new downloads start only on selected days and hours. Active downloads continue when the window ends."
                  checked={draft.bandwidth.downloadWindow.enabled}
                  onChange={(checked) => patchBandwidth({ downloadWindow: { ...draft.bandwidth.downloadWindow, enabled: checked } })}
                />
                {draft.bandwidth.downloadWindow.enabled && (
                  <div className="space-y-4 rounded-md border border-border/70 bg-background/35 p-3">
                    <DayPicker
                      id="download-window-days"
                      label="Days"
                      value={draft.bandwidth.downloadWindow.days}
                      onChange={(days) => patchBandwidth({ downloadWindow: { ...draft.bandwidth.downloadWindow, days } })}
                    />
                    <div className="grid gap-4 sm:grid-cols-2">
                      <div className="space-y-1.5">
                        <Label htmlFor="download-window-start">Starts at</Label>
                        <Input
                          id="download-window-start"
                          type="time"
                          value={draft.bandwidth.downloadWindow.start}
                          onChange={(event) =>
                            patchBandwidth({ downloadWindow: { ...draft.bandwidth.downloadWindow, start: event.target.value } })
                          }
                        />
                      </div>
                      <div className="space-y-1.5">
                        <Label htmlFor="download-window-end">Ends at</Label>
                        <Input
                          id="download-window-end"
                          type="time"
                          value={draft.bandwidth.downloadWindow.end}
                          onChange={(event) =>
                            patchBandwidth({ downloadWindow: { ...draft.bandwidth.downloadWindow, end: event.target.value } })
                          }
                        />
                      </div>
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Times are local to the daemon. An end time earlier than the start time wraps past midnight. Queued jobs wait for the
                      next open window; already-running downloads finish.
                    </p>
                  </div>
                )}
              </div>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="notifications" className="mt-0">
          <NotificationsTab draft={draft} patchNotifications={patchNotifications} />
        </TabsContent>

        <TabsContent value="access" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Platform access" title="A legitimate browser session">
              <div className="space-y-4">
                <div className="max-w-sm space-y-1.5">
                  <Label htmlFor="setting-access-mode">Cookie source</Label>
                  <Select
                    value={draft.access.mode || "none"}
                    onValueChange={(value) =>
                      patchAccess({ mode: value, browser: value === "browser" ? draft.access.browser || "chrome" : draft.access.browser })
                    }
                  >
                    <SelectTrigger id="setting-access-mode">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectItem value="none">None (public videos only)</SelectItem>
                      <SelectItem value="browser">Import cookies from a browser</SelectItem>
                      <SelectItem value="file">Use an uploaded cookies.txt file</SelectItem>
                    </SelectContent>
                  </Select>
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    Mediapump uses these cookies for in-process extraction of content you can already view. It does not solve CAPTCHAs or
                    bypass DRM and other protections.
                  </p>
                </div>
                {draft.access.mode === "browser" && (
                  <div className="grid gap-4 rounded-lg border border-border/70 bg-muted/15 p-3 sm:grid-cols-2">
                    <div className="space-y-1.5">
                      <Label htmlFor="setting-access-browser">Browser</Label>
                      <Select value={draft.access.browser || "chrome"} onValueChange={(value) => patchAccess({ browser: value })}>
                        <SelectTrigger id="setting-access-browser">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {BROWSERS.map((browser) => (
                            <SelectItem key={browser.value} value={browser.value}>
                              {browser.label}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </div>
                    <div className="space-y-1.5">
                      <Label htmlFor="setting-access-profile">Browser profile</Label>
                      <Input
                        id="setting-access-profile"
                        value={draft.access.browserProfile}
                        onChange={(event) => patchAccess({ browserProfile: event.target.value })}
                        placeholder="Default"
                        autoCapitalize="none"
                        autoCorrect="off"
                        spellCheck={false}
                      />
                    </div>
                    <p className="text-[11px] leading-relaxed text-muted-foreground sm:col-span-2">
                      Sign in to the platforms you use in that browser profile, then save. Some browsers lock cookie databases while they're
                      running; if extraction fails, close the browser and try again.
                    </p>
                  </div>
                )}
                {draft.access.mode === "file" && (
                  <div className="space-y-4 rounded-lg border border-border/70 bg-muted/15 p-3">
                    <div className="flex flex-wrap items-center gap-2">
                      <span
                        className={cn(
                          "inline-flex size-8 items-center justify-center rounded-md border",
                          accessStatus?.cookieFilePresent
                            ? "border-success/25 bg-success/[0.06] text-success"
                            : "border-warning/25 bg-warning/[0.06] text-warning",
                        )}
                      >
                        <Bell className="size-4" />
                      </span>
                      <div>
                        <p className="text-xs font-medium">
                          {accessStatus?.cookieFilePresent ? "Cookie file is available" : "No cookie file uploaded yet"}
                        </p>
                        <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                          {accessStatus?.message || "Upload a Netscape-format cookies.txt exported from a browser where you're signed in."}
                        </p>
                      </div>
                    </div>
                    {accessStatus?.cookiePath && (
                      <p className="break-all rounded-md border border-border/70 bg-background/40 p-2 font-mono text-[10px] text-muted-foreground">
                        {accessStatus.cookiePath}
                        {accessStatus.cookieFilePresent ? ` · ${formatBytes(accessStatus.cookieFileSize)}` : ""}
                      </p>
                    )}
                    <CookieUpload onMerged={mergeAccessEnvelope} />
                    <p className="text-[11px] leading-relaxed text-muted-foreground">
                      Only import cookies you're entitled to use. Cookie files are stored in Mediapump's private data directory and are
                      never included in settings exports.
                    </p>
                  </div>
                )}
                {draft.access.mode !== "file" && accessStatus?.cookieFilePresent && (
                  <p className="rounded-md border border-border/70 bg-background/35 px-3 py-2 text-xs text-muted-foreground">
                    A cookies.txt file is still stored on disk. Switch the cookie source to “uploaded cookies.txt” to use it, or remove it
                    below.
                  </p>
                )}
                {draft.access.mode !== "file" && accessStatus?.cookieFilePresent && <CookieUpload onMerged={mergeAccessEnvelope} />}
              </div>
            </SettingSection>

            <SettingSection label="Diagnostics" title="When extraction is challenged">
              <div className="rounded-lg border border-border/70 bg-card/40 p-4 text-xs leading-relaxed text-muted-foreground">
                <p>
                  Mediapump distinguishes sign-in checks, rate limits, network failures, unavailable formats, access restrictions, and DRM.
                  Each failed job carries a plain-language explanation and a remedy. Cookies help with legitimately accessible content; they
                  are not a CAPTCHA or DRM workaround.
                </p>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Button asChild variant="outline" size="sm">
                    <Link to="/engine">Engine diagnostics</Link>
                  </Button>
                  <Button asChild variant="ghost" size="sm">
                    <Link to="/history">Download history</Link>
                  </Button>
                </div>
              </div>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="engine" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Media tools" title="FFmpeg tool paths">
              <div className="space-y-4">
                <div className="space-y-1.5">
                  <Label htmlFor="setting-ffmpeg">FFmpeg path</Label>
                  <Input
                    id="setting-ffmpeg"
                    value={draft.engine.ffmpegPath}
                    onChange={(event) => patchEngine({ ffmpegPath: event.target.value })}
                    placeholder="Auto-detect"
                    className="font-mono text-xs"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-ffprobe">FFprobe path</Label>
                  <Input
                    id="setting-ffprobe"
                    value={draft.engine.ffprobePath}
                    onChange={(event) => patchEngine({ ffprobePath: event.target.value })}
                    placeholder="Auto-detect"
                    className="font-mono text-xs"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-processor">Rust processing engine path</Label>
                  <Input
                    id="setting-processor"
                    value={draft.engine.processorPath}
                    onChange={(event) => patchEngine({ processorPath: event.target.value })}
                    placeholder="Auto-detect beside mediapumpd or on PATH"
                    className="font-mono text-xs"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">
                    The mediapump-processor binary performs image processing, media analysis, project renders, and codec orchestration. The
                    daemon looks beside itself and on PATH when this is empty.
                  </p>
                </div>
                <div className="flex flex-wrap items-center gap-2 border-t border-border/60 pt-3">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => patchEngine({ ffmpegPath: "", ffprobePath: "", processorPath: "" })}
                  >
                    <RefreshCcw /> Use auto-detected paths
                  </Button>
                  <Button asChild variant="ghost" size="sm">
                    <Link to="/engine">Open diagnostics</Link>
                  </Button>
                </div>
              </div>
            </SettingSection>
            <SettingSection label="Native engine" title="Extraction runs inside Mediapump">
              <div className="rounded-lg border border-border/70 bg-card/40 p-4 text-xs leading-relaxed text-muted-foreground">
                Mediapump extracts YouTube, TikTok, Instagram, and direct media in-process. There is no external downloader path or updater
                to maintain. The local Rust mediapump-processor handles image work, analysis, and project renders; FFmpeg handles codecs and
                containers.
              </div>
            </SettingSection>
            <SettingSection label="Processing defaults" title="Studio queue and conversion defaults">
              <div className="grid gap-4 sm:grid-cols-4">
                <div className="space-y-1.5">
                  <Label htmlFor="setting-converter-dir">Output subfolder</Label>
                  <Input
                    id="setting-converter-dir"
                    value={draft.converter.outputDirectory}
                    onChange={(event) => patchRoot({ converter: { ...draft.converter, outputDirectory: event.target.value } })}
                    placeholder="Converted"
                    autoCapitalize="none"
                    autoCorrect="off"
                    spellCheck={false}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-converter-video">Default video target</Label>
                  <Select
                    value={draft.converter.defaultVideoFormat}
                    onValueChange={(value) => patchRoot({ converter: { ...draft.converter, defaultVideoFormat: value } })}
                  >
                    <SelectTrigger id="setting-converter-video">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {["mp4", "webm", "mkv"].map((format) => (
                        <SelectItem key={format} value={format}>
                          {format.toUpperCase()}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-converter-audio">Default audio target</Label>
                  <Select
                    value={draft.converter.defaultAudioFormat}
                    onValueChange={(value) => patchRoot({ converter: { ...draft.converter, defaultAudioFormat: value } })}
                  >
                    <SelectTrigger id="setting-converter-audio">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {["mp3", "m4a", "opus", "wav", "flac"].map((format) => (
                        <SelectItem key={format} value={format}>
                          {format.toUpperCase()}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </div>
                <div className="space-y-1.5">
                  <Label htmlFor="setting-converter-concurrency">Concurrent processing jobs</Label>
                  <Input
                    id="setting-converter-concurrency"
                    type="number"
                    min={1}
                    max={16}
                    value={draft.converter.concurrency || 2}
                    onChange={(event) => patchRoot({ converter: { ...draft.converter, concurrency: Number(event.target.value) || 2 } })}
                  />
                  <p className="text-[11px] leading-relaxed text-muted-foreground">1 to 16. Downloads use their own worker slots.</p>
                </div>
              </div>
              <p className="mt-3 text-xs leading-relaxed text-muted-foreground">
                Output folders are relative to the selected destination. The studio never modifies the original file.
              </p>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="shortcuts" className="mt-0">
          <div className="space-y-8">
            <SettingSection label="Keyboard" title="Action shortcuts">
              <p className="mb-3 max-w-2xl text-xs leading-relaxed text-muted-foreground">
                These shortcuts work anywhere in the app. Use a modifier (Ctrl/⌘ or Alt) so they don't fire while you're typing. Click a
                shortcut, then press the new combination; Escape cancels.
              </p>
              <div className="space-y-2">
                {(draft.shortcuts ?? []).map((shortcut) => (
                  <div
                    key={shortcut.id}
                    className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border/70 bg-card/40 px-3 py-2.5"
                  >
                    <div className="min-w-0">
                      <p className="text-[13px] font-medium">{shortcut.label}</p>
                      <p className="mt-0.5 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                        Stored as {shortcut.keys}
                      </p>
                    </div>
                    <ShortcutRecorder
                      value={shortcut.keys}
                      onChange={(keys) =>
                        patchRoot({
                          shortcuts: (draft.shortcuts ?? []).map((item) => (item.id === shortcut.id ? { ...item, keys } : item)),
                        })
                      }
                      label={shortcut.label}
                    />
                  </div>
                ))}
              </div>
              <div className="mt-3">
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => patchRoot({ shortcuts: DEFAULT_SHORTCUTS.map((item) => ({ ...item })) })}
                >
                  <RotateCcw /> Restore default shortcuts
                </Button>
              </div>
            </SettingSection>

            <SettingSection label="Navigation" title="Page chords">
              <p className="mb-3 text-xs leading-relaxed text-muted-foreground">
                Press <kbd className="rounded border border-border bg-muted/50 px-1.5 py-0.5 font-mono text-[10px]">G</kbd> then a letter
                (when focus isn't in a field) to jump between pages. These navigate instantly and are not customizable.
              </p>
              <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                {NAV_ITEMS.map((item) => {
                  const Icon = item.icon;
                  return (
                    <div key={item.to} className="flex items-center gap-2 rounded-md border border-border/70 bg-card/40 px-3 py-2 text-xs">
                      <Icon className="size-3.5 shrink-0 text-muted-foreground" />
                      <span className="min-w-0 flex-1 truncate">{item.label}</span>
                      <kbd className="rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] text-muted-foreground">
                        G
                      </kbd>
                      <kbd className="rounded border border-border/80 bg-muted/50 px-1.5 py-0.5 font-mono text-[9px] text-muted-foreground">
                        {item.chord?.toUpperCase()}
                      </kbd>
                    </div>
                  );
                })}
              </div>
              <p className="mt-3 text-[11px] leading-relaxed text-muted-foreground">
                Press <kbd className="rounded border border-border bg-muted/50 px-1 py-0.5 font-mono text-[10px]">?</kbd> to open the full
                shortcut reference. Browser and operating-system shortcuts always take precedence.
              </p>
            </SettingSection>
          </div>
        </TabsContent>

        <TabsContent value="config" className="mt-0">
          <ConfigTab
            busy={busy}
            onSetBusy={setBusy}
            onApplyEnvelope={(saved) => {
              applyEnvelope(saved);
              const next = cloneSettings(saved.settings);
              setDraft(next);
              setBaseline(cloneSettings(next));
              setTheme(next.appearance.theme);
              void queryClient.invalidateQueries({ queryKey: ["profiles"] });
            }}
            onOpenReset={() => setResetOpen(true)}
          />
        </TabsContent>
      </Tabs>

      {dirty && (
        <div className="sticky bottom-4 z-30 mt-6 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-brand/30 bg-popover/95 px-4 py-3 shadow-float backdrop-blur">
          <div className="min-w-0">
            <p className="flex items-center gap-2 text-xs font-medium">
              <span className="size-1.5 rounded-full bg-brand" aria-hidden="true" /> Unsaved settings
            </p>
            {saveError ? (
              <p className="mt-1 max-w-2xl text-[11px] leading-relaxed text-destructive">{saveError}</p>
            ) : (
              <p className="mt-0.5 text-[11px] text-muted-foreground">Save to apply changes to new downloads and background checks.</p>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" size="sm" onClick={discard} disabled={saving}>
              Discard
            </Button>
            <Button type="button" size="sm" onClick={() => void save()} disabled={saving}>
              {saving ? <Loader2 className="animate-spin" /> : <Save />}
              {saving ? "Saving…" : "Save changes"}
            </Button>
          </div>
        </div>
      )}

      <Dialog open={resetOpen} onOpenChange={setResetOpen}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle>Reset Mediapump settings?</DialogTitle>
            <DialogDescription>
              All settings return to their shipped defaults, including the theme, queue limits, retry behavior, notifications, access mode,
              engine paths, shortcuts, and behavior switches. Your current download folder, custom profiles, downloaded files, history,
              library data, playlists, and monitored channels are kept.
            </DialogDescription>
          </DialogHeader>
          <div className="rounded-md border border-warning/30 bg-warning/[0.06] p-3 text-xs leading-relaxed text-muted-foreground">
            A cookies.txt file that you uploaded stays in the private data directory, but the cookie source resets to None.
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => setResetOpen(false)} disabled={saving}>
              Cancel
            </Button>
            <Button type="button" variant="destructive" onClick={() => void restoreDefaults()} disabled={saving}>
              {saving ? <Loader2 className="animate-spin" /> : <RotateCcw />} Reset settings
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function SettingSection({ label, title, children }: { label: string; title: string; children: React.ReactNode }) {
  return (
    <section>
      <p className="mono-label mb-1">{label}</p>
      <h2 className="mb-3 font-display text-xl font-semibold tracking-[-0.025em]">{title}</h2>
      <div className="rounded-lg border border-border/70 bg-card/40 p-4 sm:p-5">{children}</div>
    </section>
  );
}

function SettingToggle({
  label,
  hint,
  checked,
  onChange,
  disabled,
}: {
  label: string;
  hint: string;
  checked: boolean;
  onChange: (checked: boolean) => void;
  disabled?: boolean;
}) {
  const id = React.useId();
  return (
    <div className="flex items-start justify-between gap-4 rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
      <div className="min-w-0">
        <Label htmlFor={id} className="text-[13px]">
          {label}
        </Label>
        <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">{hint}</p>
      </div>
      <Switch id={id} checked={checked} onCheckedChange={onChange} disabled={disabled} />
    </div>
  );
}

function OrganizationEditor({ value, onChange }: { value: string[]; onChange: (value: string[]) => void }) {
  const remaining = ORG_TOKENS.filter((token) => !value.includes(token.value));
  return (
    <fieldset>
      <legend className="text-xs font-medium">Folder organization</legend>
      <p className="mt-1 max-w-2xl text-[11px] leading-relaxed text-muted-foreground">
        Subfolders are created in this order inside the download directory. Remove a token to skip it. At least one folder rule is required.
      </p>
      {value.length === 0 ? (
        <p className="mt-3 rounded-md border border-dashed border-destructive/40 px-3 py-3 text-xs text-muted-foreground">
          Choose at least one folder rule below before saving.
        </p>
      ) : (
        <ol className="mt-3 space-y-1.5">
          {value.map((token, index) => (
            <li key={token} className="flex items-center gap-2 rounded-md border border-border/70 bg-background/35 px-2.5 py-2 text-xs">
              <span className="inline-flex size-5 items-center justify-center rounded-full bg-muted/60 font-mono text-[9px] text-muted-foreground">
                {index + 1}
              </span>
              <span className="flex-1 capitalize">{ORG_TOKENS.find((option) => option.value === token)?.label ?? token}</span>
              <Button
                type="button"
                variant="ghost"
                size="iconSm"
                aria-label={`Move ${token} up`}
                disabled={index === 0}
                onClick={() => {
                  const next = [...value];
                  [next[index - 1], next[index]] = [next[index], next[index - 1]];
                  onChange(next);
                }}
              >
                <ArrowUp />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="iconSm"
                aria-label={`Move ${token} down`}
                disabled={index === value.length - 1}
                onClick={() => {
                  const next = [...value];
                  [next[index + 1], next[index]] = [next[index], next[index + 1]];
                  onChange(next);
                }}
              >
                <ArrowDown />
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="iconSm"
                aria-label={`Remove ${token}`}
                disabled={value.length === 1}
                onClick={() => onChange(value.filter((item) => item !== token))}
              >
                <X />
              </Button>
            </li>
          ))}
        </ol>
      )}
      {remaining.length > 0 && (
        <div className="mt-3 flex flex-wrap items-center gap-1.5">
          <span className="mono-label mr-1 text-[9px]">Add folder</span>
          {remaining.map((token) => (
            <Button
              key={token.value}
              type="button"
              variant="outline"
              size="sm"
              className="h-7 gap-1 px-2 text-[11px]"
              onClick={() => onChange([...value, token.value])}
            >
              <Plus className="size-3" /> {token.label}
            </Button>
          ))}
        </div>
      )}
    </fieldset>
  );
}

function DayPicker({
  id,
  label,
  value,
  onChange,
  disabled,
}: {
  id: string;
  label: string;
  value: number[];
  onChange: (value: number[]) => void;
  disabled?: boolean;
}) {
  return (
    <fieldset id={id} disabled={disabled}>
      <legend className="text-xs font-medium">{label}</legend>
      <div className="mt-1.5 flex flex-wrap gap-1.5">
        {WEEKDAYS.map((day, index) => {
          const active = value.includes(index);
          return (
            <button
              key={day}
              type="button"
              aria-pressed={active}
              disabled={disabled}
              onClick={() =>
                onChange(
                  active ? (value.length > 1 ? value.filter((item) => item !== index) : value) : [...value, index].sort((a, b) => a - b),
                )
              }
              className={cn(
                "rounded-md border px-2.5 py-1.5 text-[11px] font-medium outline-offset-2 focus-visible:outline focus-visible:outline-2 focus-visible:outline-brand disabled:opacity-40",
                active ? "border-brand/50 bg-brand/15 text-foreground" : "border-border/80 text-muted-foreground hover:text-foreground",
              )}
            >
              {day}
            </button>
          );
        })}
      </div>
    </fieldset>
  );
}

function RateWindowEditor({
  window,
  onChange,
  onRemove,
}: {
  window: RateWindow;
  onChange: (value: RateWindow) => void;
  onRemove: () => void;
}) {
  const base = `rate-window-${window.id}`;
  const patch = (values: Partial<RateWindow>) => onChange({ ...window, ...values });
  return (
    <div className="rounded-lg border border-border/70 bg-muted/15 p-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="min-w-[180px] flex-1 space-y-1.5">
          <Label htmlFor={`${base}-label`} className="text-[11px]">
            Window label
          </Label>
          <Input id={`${base}-label`} value={window.label} onChange={(event) => patch({ label: event.target.value })} maxLength={60} />
        </div>
        <Button
          type="button"
          variant="ghost"
          size="iconSm"
          aria-label={`Remove ${window.label || "rate window"}`}
          className="text-muted-foreground hover:bg-destructive/10 hover:text-destructive"
          onClick={onRemove}
        >
          <Trash2 />
        </Button>
      </div>
      <div className="mt-3 grid gap-3 sm:grid-cols-3">
        <div className="space-y-1.5">
          <Label htmlFor={`${base}-rate`} className="text-[11px]">
            Cap during window (kbps)
          </Label>
          <Input
            id={`${base}-rate`}
            type="number"
            min={64}
            max={10000000}
            value={window.rateKbps}
            onChange={(event) => patch({ rateKbps: Number(event.target.value) || 64 })}
          />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${base}-start`} className="text-[11px]">
            Starts at
          </Label>
          <Input id={`${base}-start`} type="time" value={window.start} onChange={(event) => patch({ start: event.target.value })} />
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${base}-end`} className="text-[11px]">
            Ends at
          </Label>
          <Input id={`${base}-end`} type="time" value={window.end} onChange={(event) => patch({ end: event.target.value })} />
        </div>
      </div>
      <div className="mt-3">
        <DayPicker id={`${base}-days`} label="Days" value={window.days} onChange={(days) => patch({ days })} />
      </div>
    </div>
  );
}

function NotificationsTab({
  draft,
  patchNotifications,
}: {
  draft: Settings;
  patchNotifications: (patch: Partial<Settings["notifications"]>) => void;
}) {
  const supported = typeof window !== "undefined" && "Notification" in window;
  const [permission, setPermission] = React.useState<NotificationPermission>(() => (supported ? Notification.permission : "denied"));
  const [requesting, setRequesting] = React.useState(false);
  const requestPermission = async () => {
    if (!supported) return;
    setRequesting(true);
    try {
      const next = await Notification.requestPermission();
      setPermission(next);
      if (next === "granted") {
        patchNotifications({ browser: true });
        toast.success("Browser notifications allowed");
      } else {
        toast.info(next === "denied" ? "Browser notifications are blocked" : "Permission wasn't granted");
      }
    } catch {
      toast.error("The browser couldn't request notification permission");
    } finally {
      setRequesting(false);
    }
  };

  return (
    <div className="space-y-8">
      <SettingSection label="Channels" title="How Mediapump reaches you">
        <div className="space-y-2.5">
          <SettingToggle
            label="Desktop notifications"
            hint="Sent by the local daemon through your desktop's notification service. Best effort; works without this app window open when a desktop session is available."
            checked={draft.notifications.desktop}
            onChange={(checked) => patchNotifications({ desktop: checked })}
          />
          <SettingToggle
            label="Browser notifications"
            hint="Shown by the browser while this Mediapump app is open in a tab or installed window. The service worker caches the shell; it does not subscribe to push notifications."
            checked={draft.notifications.browser}
            onChange={(checked) => patchNotifications({ browser: checked })}
          />
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-border/70 bg-muted/15 px-3 py-2.5">
            <div>
              <p className="text-[13px] font-medium">Browser permission</p>
              <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
                {!supported
                  ? "This browser doesn't support the Notification API."
                  : permission === "granted"
                    ? "Granted. Browser notifications can be shown while the app is open."
                    : permission === "denied"
                      ? "Blocked. Re-enable notifications for this site in your browser's site settings, then reload."
                      : "Not requested yet. Your browser will ask for permission the first time."}
              </p>
            </div>
            {supported && permission === "default" && (
              <Button type="button" variant="outline" size="sm" onClick={() => void requestPermission()} disabled={requesting}>
                {requesting ? <Loader2 className="animate-spin" /> : <Bell />} Allow notifications
              </Button>
            )}
          </div>
        </div>
      </SettingSection>

      <SettingSection label="Events" title="What's worth interrupting you for">
        <div className="grid gap-2.5 lg:grid-cols-2">
          {NOTIFICATION_EVENTS.map((event) => (
            <SettingToggle
              key={event.key}
              label={event.label}
              hint={event.hint}
              checked={Boolean(draft.notifications[event.key])}
              onChange={(checked) => patchNotifications({ [event.key]: checked } as Partial<Settings["notifications"]>)}
            />
          ))}
        </div>
        <p className="mt-3 text-[11px] leading-relaxed text-muted-foreground">
          These toggles apply to both desktop and browser delivery. Mediapump never sends notifications to a remote service.
        </p>
      </SettingSection>
    </div>
  );
}

function CookieUpload({ onMerged }: { onMerged: (saved: SettingsEnvelope) => void }) {
  const [file, setFile] = React.useState<File | null>(null);
  const [busy, setBusy] = React.useState<string | null>(null);
  const inputRef = React.useRef<HTMLInputElement>(null);
  const { data: envelope } = useSettings();
  const accessStatus = envelope?.access;

  const upload = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!file) {
      toast.error("Choose a cookies.txt file first.");
      return;
    }
    setBusy("upload");
    try {
      const saved = await api.settings.uploadCookies(file);
      onMerged(saved);
      toast.success("Cookies uploaded", {
        description: "Mediapump will use this file as the cookie source. Save settings if you also changed other options.",
      });
      setFile(null);
      if (inputRef.current) inputRef.current.value = "";
    } catch (error) {
      toast.error("Couldn't upload the cookie file", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const remove = async () => {
    setBusy("delete");
    try {
      const saved = await api.settings.deleteCookies();
      onMerged(saved);
      toast.success("Cookie file removed");
    } catch (error) {
      toast.error("Couldn't remove the cookie file", {
        description: error instanceof ApiError ? error.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  return (
    <form onSubmit={upload} className="space-y-3 rounded-md border border-border/70 bg-background/40 p-3">
      <div className="space-y-1.5">
        <Label htmlFor="cookie-file">Upload cookies.txt</Label>
        <Input
          ref={inputRef}
          id="cookie-file"
          type="file"
          accept=".txt,text/plain"
          onChange={(event) => setFile(event.target.files?.[0] ?? null)}
          className="text-xs"
        />
        <p className="text-[11px] leading-relaxed text-muted-foreground">
          Netscape cookie format, typically exported from a signed-in browser. The file is stored private and never enters config exports.
        </p>
      </div>
      <div className="flex flex-wrap gap-2">
        <Button type="submit" variant="outline" size="sm" disabled={!file || busy !== null}>
          {busy === "upload" ? <Loader2 className="animate-spin" /> : <Upload />} Upload cookies
        </Button>
        {accessStatus?.cookieFilePresent && (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            className="text-destructive hover:bg-destructive/10 hover:text-destructive"
            onClick={() => void remove()}
            disabled={busy !== null}
          >
            {busy === "delete" ? <Loader2 className="animate-spin" /> : <Trash2 />} Remove stored cookies
          </Button>
        )}
      </div>
      {accessStatus?.cookieFilePresent && (
        <p className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
          Current file · {formatBytes(accessStatus.cookieFileSize)}
        </p>
      )}
    </form>
  );
}

function ConfigTab({
  busy,
  onSetBusy,
  onApplyEnvelope,
  onOpenReset,
}: {
  busy: string | null;
  onSetBusy: (value: string | null) => void;
  onApplyEnvelope: (saved: SettingsEnvelope) => void;
  onOpenReset: () => void;
}) {
  const queryClient = useQueryClient();
  const [file, setFile] = React.useState<File | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [warnings, setWarnings] = React.useState<string[]>([]);
  const inputRef = React.useRef<HTMLInputElement>(null);

  const exportConfig = async () => {
    onSetBusy("export");
    try {
      const exported = await api.config.export();
      const blob = new Blob([JSON.stringify(exported, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const link = document.createElement("a");
      link.href = url;
      link.download = `mediapump-config-${new Date().toISOString().slice(0, 10)}.json`;
      document.body.appendChild(link);
      link.click();
      link.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      toast.success("Configuration exported", {
        description: "Settings and custom profiles were saved. Cookies, tokens, and secrets are never included.",
      });
    } catch (caught) {
      toast.error("Couldn't export configuration", {
        description: caught instanceof ApiError ? caught.message : "The daemon didn't respond.",
      });
    } finally {
      onSetBusy(null);
    }
  };

  const importConfig = async (event: React.FormEvent) => {
    event.preventDefault();
    setError(null);
    setWarnings([]);
    if (!file) {
      setError("Choose a JSON configuration file first.");
      return;
    }
    onSetBusy("import");
    try {
      const text = await file.text();
      let parsed: unknown;
      try {
        parsed = JSON.parse(text);
      } catch {
        throw new Error("That file isn't valid JSON.");
      }
      const saved = await api.config.import(parsed);
      onApplyEnvelope(saved);
      await queryClient.invalidateQueries({ queryKey: ["profiles"] });
      await queryClient.invalidateQueries({ queryKey: ["engine"] });
      const warningList = saved.warnings ?? [];
      setWarnings(warningList);
      toast.success("Configuration imported", {
        description: `${saved.importedProfiles} profile${saved.importedProfiles === 1 ? "" : "s"} imported. Settings were applied.`,
      });
      setFile(null);
      if (inputRef.current) inputRef.current.value = "";
    } catch (caught) {
      const message =
        caught instanceof ApiError
          ? `${caught.message}${caught.recommendation ? ` ${caught.recommendation}` : ""}`
          : caught instanceof Error
            ? caught.message
            : "The daemon didn't respond.";
      setError(message);
      toast.error("Couldn't import configuration", { description: message });
    } finally {
      onSetBusy(null);
    }
  };

  return (
    <div className="space-y-8">
      <SettingSection label="Portability" title="Take your setup with you">
        <div className="space-y-4">
          <p className="max-w-2xl text-xs leading-relaxed text-muted-foreground">
            Export a sanitized JSON file containing the settings on this page, the converter defaults, shortcut bindings, and custom
            download profiles. Cookies, API tokens, session keys, history, and library data are never included.
          </p>
          <div className="flex flex-wrap items-center gap-2">
            <Button type="button" variant="outline" onClick={() => void exportConfig()} disabled={busy !== null}>
              {busy === "export" ? <Loader2 className="animate-spin" /> : <Download />} Export configuration
            </Button>
            <Button type="button" variant="ghost" size="sm" onClick={onOpenReset}>
              <RotateCcw /> Reset all settings…
            </Button>
          </div>
        </div>
      </SettingSection>

      <SettingSection label="Restore" title="Import a configuration">
        <form onSubmit={importConfig} className="space-y-4">
          <p className="max-w-2xl text-xs leading-relaxed text-muted-foreground">
            Importing overwrites these settings and replaces custom profiles from the file. Built-in profiles are kept. The daemon validates
            everything before applying it.
          </p>
          <div className="max-w-md space-y-1.5">
            <Label htmlFor="config-import-file">Configuration file</Label>
            <Input
              ref={inputRef}
              id="config-import-file"
              type="file"
              accept=".json,application/json"
              onChange={(event) => {
                setFile(event.target.files?.[0] ?? null);
                setError(null);
                setWarnings([]);
              }}
              className="text-xs"
            />
            <p className="text-[11px] leading-relaxed text-muted-foreground">A Mediapump export, or a JSON file with the same shape.</p>
          </div>
          {error && (
            <p
              role="alert"
              className="max-w-2xl rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground"
            >
              {error}
            </p>
          )}
          {warnings.length > 0 && (
            <div role="status" className="max-w-2xl rounded-md border border-warning/30 bg-warning/[0.06] p-3">
              <p className="text-xs font-medium">Imported with notes</p>
              <ul className="mt-1 list-disc space-y-1 pl-4 text-[11px] leading-relaxed text-muted-foreground">
                {warnings.map((warning) => (
                  <li key={warning}>{warning}</li>
                ))}
              </ul>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-2">
            <Button type="submit" variant="outline" disabled={!file || busy !== null}>
              {busy === "import" ? <Loader2 className="animate-spin" /> : <Upload />} Import configuration
            </Button>
            <Button asChild variant="ghost" size="sm">
              <Link to="/daemon">Daemon status</Link>
            </Button>
          </div>
        </form>
      </SettingSection>

      <SettingSection label="Safety" title="What reset keeps">
        <div className="rounded-lg border border-border/70 bg-background/35 p-4 text-xs leading-relaxed text-muted-foreground">
          <p>
            Resetting settings returns the theme, queue limits, notification choices, access mode, engine paths, shortcuts, and behavior
            switches to defaults. Your current download folder, custom profiles, downloaded files, library, playlists, monitored channels,
            and download history are preserved.
          </p>
          <p className="mt-2">
            Saved changes apply to new work immediately; downloads that are already running keep the settings they started with.
          </p>
        </div>
      </SettingSection>
    </div>
  );
}

function ShortcutRecorder({ value, onChange, label }: { value: string; onChange: (value: string) => void; label: string }) {
  const [capturing, setCapturing] = React.useState(false);
  const id = React.useId();

  React.useEffect(() => {
    if (!capturing) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Tab") {
        setCapturing(false);
        return;
      }
      if (event.key === "Escape") {
        event.preventDefault();
        event.stopImmediatePropagation();
        setCapturing(false);
        return;
      }
      const binding = keyboardEventToBinding(event);
      if (!binding) return; // modifiers are still being pressed
      event.preventDefault();
      event.stopImmediatePropagation();
      const hasSafeModifier = binding.startsWith("mod+") || binding.startsWith("alt+");
      if (!hasSafeModifier) {
        toast.error("Use Ctrl/⌘ or Alt", {
          description: "Plain keys would fire while you type. Try a combination like Ctrl/⌘ + Shift + a letter.",
        });
        return;
      }
      onChange(binding);
      setCapturing(false);
    };
    window.addEventListener("keydown", onKeyDown, true);
    return () => window.removeEventListener("keydown", onKeyDown, true);
  }, [capturing, onChange]);

  return (
    <Button
      id={id}
      type="button"
      variant={capturing ? "brand" : "outline"}
      size="sm"
      aria-pressed={capturing}
      aria-label={`${label}: ${capturing ? "press a new key combination, Escape to cancel" : `current shortcut ${shortcutLabel(value)}`}`}
      onClick={() => setCapturing((current) => !current)}
      onBlur={() => setCapturing(false)}
      className="min-w-[150px] justify-center font-mono text-[11px]"
    >
      {capturing ? "Press keys…" : shortcutLabel(value)}
    </Button>
  );
}
