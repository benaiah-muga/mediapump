import * as React from "react";
import { useSearchParams } from "react-router-dom";
import { useQueryClient } from "@tanstack/react-query";
import { Bell, CheckCircle2, Download, Loader2, Plus, RadioTower, RefreshCcw, Settings2, Trash2, TriangleAlert } from "lucide-react";
import { toast } from "sonner";
import { ApiError, api, proxyImage } from "@/api";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/empty-state";
import { Thumbnail } from "@/components/thumbnail";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { useChannel, useChannels, useJobs, useProfiles, useSettings } from "@/hooks/use-api";
import { formatDate, formatDuration, timeAgo, timeUntil } from "@/lib/format";
import { extractUrls } from "@/lib/urls";
import type { Channel, ChannelVideo, SyncRun } from "@/types";

const SUBTITLE_MODES = [
  { value: "profile", label: "Use the profile's subtitle settings" },
  { value: "embed", label: "Embed subtitles in the video" },
  { value: "write", label: "Save subtitle files beside the video" },
  { value: "none", label: "Don't download subtitles" },
];

function intervalLabel(minutes: number): string {
  if (!minutes) return "Not scheduled";
  if (minutes < 60) return `Every ${minutes} min`;
  if (minutes % 1440 === 0) return `Every ${minutes / 1440} day${minutes / 1440 === 1 ? "" : "s"}`;
  if (minutes % 60 === 0) return `Every ${minutes / 60} hour${minutes / 60 === 1 ? "" : "hours"}`.replace("1 hours", "1 hour");
  return `Every ${minutes} min`;
}

function durationLimitLabel(minSeconds: number, maxSeconds: number): string {
  if (!minSeconds && !maxSeconds) return "Any duration";
  const min = minSeconds ? `${Math.round(minSeconds / 60)}m` : "0m";
  const max = maxSeconds ? `${Math.round(maxSeconds / 60)}m` : "∞";
  return `${min}–${max}`;
}

function SyncHistory({ runs }: { runs: SyncRun[] | undefined }) {
  if (!runs || runs.length === 0) return <p className="text-xs text-muted-foreground">No check history yet.</p>;
  return (
    <ul className="divide-y divide-border/60 overflow-hidden rounded-md border border-border/70">
      {runs.slice(0, 6).map((run) => (
        <li key={run.id} className="px-3 py-2.5 text-xs">
          <p className="flex flex-wrap items-center gap-1.5">
            <Badge variant={run.status === "success" ? "success" : "destructive"}>{run.status === "success" ? "Checked" : "Failed"}</Badge>
            <span className="font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
              {formatDate(run.startedAt)} · {run.trigger === "auto" ? "Automatic" : "Manual"}
            </span>
          </p>
          <p className="mt-1 text-muted-foreground">
            {run.newItems} new upload{run.newItems === 1 ? "" : "s"} · {run.queued} queued{run.error ? ` · ${run.error}` : ""}
            {run.details ? ` · ${run.details}` : ""}
          </p>
        </li>
      ))}
    </ul>
  );
}

export default function ChannelsPage() {
  const queryClient = useQueryClient();
  const [searchParams, setSearchParams] = useSearchParams();
  const { data, isLoading, isError, refetch } = useChannels();
  const [addOpen, setAddOpen] = React.useState(false);
  const [selectedId, setSelectedId] = React.useState<string | null>(() => searchParams.get("channel"));
  const [busyId, setBusyId] = React.useState<string | null>(null);
  const channels = data?.items ?? [];

  React.useEffect(() => {
    const linked = searchParams.get("channel");
    if (linked && linked !== selectedId) setSelectedId(linked);
  }, [searchParams, selectedId]);

  const openDetail = (id: string) => {
    setSelectedId(id);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.set("channel", id);
        return next;
      },
      { replace: true },
    );
  };
  const closeDetail = () => {
    setSelectedId(null);
    setSearchParams(
      (previous) => {
        const next = new URLSearchParams(previous);
        next.delete("channel");
        return next;
      },
      { replace: true },
    );
  };

  const checkNow = async (channel: Channel) => {
    setBusyId(channel.id);
    try {
      const run = await api.channels.check(channel.id);
      toast.success("Channel check finished", {
        description: `${run.newItems} new upload${run.newItems === 1 ? "" : "s"} · ${run.queued} queued`,
      });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (error) {
      toast.error("Channel check failed", {
        description:
          error instanceof ApiError
            ? `${error.message}${error.recommendation ? ` ${error.recommendation}` : ""}`
            : "The daemon didn't respond.",
      });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
    } finally {
      setBusyId(null);
    }
  };

  return (
    <div className="animate-fade-up">
      <PageHeader
        eyebrow="Automation"
        title="Channel monitor"
        description="Follow creators and let the daemon check for new uploads on a schedule. Optionally download new videos automatically with your chosen profile."
        actions={
          <Button onClick={() => setAddOpen(true)}>
            <Plus /> Monitor a channel
          </Button>
        }
      />

      {isError ? (
        <div className="flex items-center justify-between gap-3 rounded-lg border border-destructive/25 bg-destructive/[0.05] px-4 py-3 text-sm">
          <span className="flex items-center gap-2 text-destructive">
            <TriangleAlert className="size-4" /> Monitored channels couldn't be loaded.
          </span>
          <Button variant="outline" size="sm" onClick={() => void refetch()}>
            Try again
          </Button>
        </div>
      ) : isLoading ? (
        <div className="grid gap-3 xl:grid-cols-2">
          {[0, 1].map((index) => (
            <div key={index} className="skeleton h-56 rounded-lg" />
          ))}
        </div>
      ) : channels.length === 0 ? (
        <EmptyState
          icon={RadioTower}
          title="No channels monitored yet"
          description="Add a creator's channel and Mediapump can watch for new uploads, notify you, and queue them for download automatically — for example, every new 1080p upload above 10 minutes."
          action={
            <Button onClick={() => setAddOpen(true)}>
              <Plus /> Monitor your first channel
            </Button>
          }
        />
      ) : (
        <div className="grid gap-3 xl:grid-cols-2">
          {channels.map((channel) => (
            <article key={channel.id} className="flex flex-col rounded-lg border border-border/70 bg-card/50 p-4">
              <div className="flex items-start gap-4">
                <div className="w-16 shrink-0 sm:w-20">
                  <Thumbnail src={proxyImage(channel.thumbnail)} alt="" />
                </div>
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-1.5">
                    {channel.autoDownload ? <Badge variant="brand">Auto download</Badge> : <Badge variant="outline">Monitor only</Badge>}
                    {channel.notify && (
                      <Badge variant="outline">
                        <Bell className="size-3" /> Notify
                      </Badge>
                    )}
                    {channel.lastCheckStatus === "failed" && <Badge variant="destructive">Check failed</Badge>}
                  </div>
                  <h2 className="mt-1.5 line-clamp-1 font-display text-base font-semibold leading-snug tracking-[-0.015em]">
                    {channel.name}
                  </h2>
                  <p className="mt-1 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                    {intervalLabel(channel.checkIntervalMinutes)} ·{" "}
                    {durationLimitLabel(channel.minDurationSeconds, channel.maxDurationSeconds)}
                    {channel.ignoreShorts ? " · no Shorts" : ""}
                  </p>
                  <p className="mt-1.5 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground/80">
                    Checked {timeAgo(channel.lastCheckedAt)} · next {timeUntil(channel.nextCheckAt)}
                  </p>
                </div>
              </div>
              {channel.lastCheckError && (
                <p className="mt-3 rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground">
                  {channel.lastCheckError}
                </p>
              )}
              <div className="mt-3 flex-1">
                {channel.videos && channel.videos.length > 0 ? (
                  <ul className="space-y-1.5">
                    {channel.videos.slice(0, 3).map((video) => (
                      <li key={video.id} className="flex items-center gap-2 text-xs">
                        <span
                          className={`size-1.5 shrink-0 rounded-full ${video.downloaded ? "bg-success" : video.jobId ? "bg-brand" : "bg-muted-foreground/40"}`}
                          aria-hidden="true"
                        />
                        <span className="min-w-0 flex-1 truncate text-muted-foreground">{video.title}</span>
                        <span className="shrink-0 font-mono text-[9px] uppercase tracking-wide text-muted-foreground/70">
                          {formatDuration(video.duration)}
                        </span>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="text-xs text-muted-foreground">No uploads detected yet. Run a check after adding the channel.</p>
                )}
              </div>
              <div className="mt-4 flex flex-wrap items-center justify-between gap-2 border-t border-border/60 pt-3">
                <Button type="button" variant="outline" size="sm" onClick={() => openDetail(channel.id)}>
                  <Settings2 /> Manage
                </Button>
                <Button type="button" variant="ghost" size="sm" onClick={() => void checkNow(channel)} disabled={busyId === channel.id}>
                  {busyId === channel.id ? <Loader2 className="animate-spin" /> : <RefreshCcw />}
                  {busyId === channel.id ? "Checking…" : "Check now"}
                </Button>
              </div>
            </article>
          ))}
        </div>
      )}

      <p className="mt-5 text-xs leading-relaxed text-muted-foreground">
        Channel checks only use public metadata and content available through supported extraction. Existing uploads are recorded without
        being queued; auto-download applies to future uploads. You can still queue any detected upload manually from a channel's detail
        view.
      </p>

      <AddChannelDialog
        open={addOpen}
        onOpenChange={setAddOpen}
        onCreated={(channel) => {
          setAddOpen(false);
          openDetail(channel.id);
        }}
      />
      <ChannelDetailDialog channelId={selectedId} onClose={closeDetail} />
    </div>
  );
}

type ChannelForm = {
  profileId: string;
  checkIntervalMinutes: string;
  destination: string;
  autoDownload: boolean;
  ignoreShorts: boolean;
  minMinutes: string;
  maxMinutes: string;
  subtitlesMode: string;
  subtitleLanguages: string;
  notify: boolean;
};

function emptyForm(defaultProfileId: string): ChannelForm {
  return {
    profileId: defaultProfileId,
    checkIntervalMinutes: "360",
    destination: "",
    autoDownload: false,
    ignoreShorts: true,
    minMinutes: "",
    maxMinutes: "",
    subtitlesMode: "profile",
    subtitleLanguages: "",
    notify: true,
  };
}

function formFromChannel(channel: Channel): ChannelForm {
  return {
    profileId: channel.profileId || "",
    checkIntervalMinutes: String(channel.checkIntervalMinutes || 360),
    destination: channel.destination || "",
    autoDownload: channel.autoDownload,
    ignoreShorts: channel.ignoreShorts,
    minMinutes: channel.minDurationSeconds ? String(Math.round(channel.minDurationSeconds / 60)) : "",
    maxMinutes: channel.maxDurationSeconds ? String(Math.round(channel.maxDurationSeconds / 60)) : "",
    subtitlesMode: channel.subtitlesMode || "profile",
    subtitleLanguages: channel.subtitleLanguages || "",
    notify: channel.notify,
  };
}

function ProfileSelect({
  id,
  value,
  onChange,
  profiles,
}: {
  id: string;
  value: string;
  onChange: (value: string) => void;
  profiles: { id: string; name: string }[];
}) {
  return (
    <Select value={value || "__default__"} onValueChange={(next) => onChange(next === "__default__" ? "" : next)}>
      <SelectTrigger id={id}>
        <SelectValue placeholder="Use the default profile" />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="__default__">Use the default profile</SelectItem>
        {profiles.map((profile) => (
          <SelectItem key={profile.id} value={profile.id}>
            {profile.name}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}

function ChannelFormFields({
  ids,
  form,
  setForm,
  profiles,
}: {
  ids: string;
  form: ChannelForm;
  setForm: React.Dispatch<React.SetStateAction<ChannelForm>>;
  profiles: { id: string; name: string }[];
}) {
  const patch = (values: Partial<ChannelForm>) => setForm((previous) => ({ ...previous, ...values }));
  return (
    <div className="space-y-5">
      <div className="grid gap-4 sm:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor={`${ids}-profile`}>Download profile</Label>
          <ProfileSelect
            id={`${ids}-profile`}
            value={form.profileId}
            onChange={(value) => patch({ profileId: value })}
            profiles={profiles}
          />
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Format, quality, subtitles, and naming for automatic and manual downloads from this channel.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${ids}-interval`}>Check every (minutes)</Label>
          <Input
            id={`${ids}-interval`}
            type="number"
            min={5}
            max={10080}
            value={form.checkIntervalMinutes}
            onChange={(event) => patch({ checkIntervalMinutes: event.target.value })}
          />
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            {intervalLabel(Number(form.checkIntervalMinutes) || 360)} · minimum 5 minutes, maximum 7 days.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${ids}-destination`}>Destination subfolder</Label>
          <Input
            id={`${ids}-destination`}
            value={form.destination}
            onChange={(event) => patch({ destination: event.target.value })}
            placeholder="Download root"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
          />
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Relative to your download directory. Leave empty to use the profile/root destination.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${ids}-subtitle-mode`}>Subtitle handling</Label>
          <Select value={form.subtitlesMode} onValueChange={(value) => patch({ subtitlesMode: value })}>
            <SelectTrigger id={`${ids}-subtitle-mode`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {SUBTITLE_MODES.map((mode) => (
                <SelectItem key={mode.value} value={mode.value}>
                  {mode.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            The channel rule overrides the selected profile's subtitle behavior.
          </p>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor={`${ids}-subtitle-languages`}>Subtitle languages</Label>
          <Input
            id={`${ids}-subtitle-languages`}
            value={form.subtitleLanguages}
            onChange={(event) => patch({ subtitleLanguages: event.target.value })}
            placeholder="Leave empty to use the profile"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
          />
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Comma-separated codes like <code className="font-mono">en, de</code> for embed/save modes.
          </p>
        </div>
        <div className="space-y-2">
          <Label>Duration limits (minutes)</Label>
          <div className="flex items-center gap-2">
            <Input
              aria-label="Minimum duration in minutes"
              type="number"
              min={0}
              step="1"
              value={form.minMinutes}
              onChange={(event) => patch({ minMinutes: event.target.value })}
              placeholder="Min"
              className="font-mono text-xs"
            />
            <span className="text-muted-foreground">–</span>
            <Input
              aria-label="Maximum duration in minutes"
              type="number"
              min={0}
              step="1"
              value={form.maxMinutes}
              onChange={(event) => patch({ maxMinutes: event.target.value })}
              placeholder="Max"
              className="font-mono text-xs"
            />
          </div>
          <p className="text-[11px] leading-relaxed text-muted-foreground">
            Leave both empty for any length. Only filters auto-downloads; manual downloads always work.
          </p>
        </div>
      </div>

      <div className="grid gap-2.5">
        <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
          <div>
            <Label htmlFor={`${ids}-autodownload`} className="text-[13px]">
              Download future uploads automatically
            </Label>
            <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
              Passing the Shorts and duration filters. Existing uploads aren't queued.
            </p>
          </div>
          <Switch id={`${ids}-autodownload`} checked={form.autoDownload} onCheckedChange={(checked) => patch({ autoDownload: checked })} />
        </div>
        <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
          <div>
            <Label htmlFor={`${ids}-short`} className="text-[13px]">
              Ignore Shorts
            </Label>
            <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">Skip Shorts when a check is considering new uploads.</p>
          </div>
          <Switch id={`${ids}-short`} checked={form.ignoreShorts} onCheckedChange={(checked) => patch({ ignoreShorts: checked })} />
        </div>
        <div className="flex items-start justify-between gap-3 rounded-md border border-border/70 bg-background/35 px-3 py-2.5">
          <div>
            <Label htmlFor={`${ids}-notify`} className="text-[13px]">
              Notify me about new uploads
            </Label>
            <p className="mt-0.5 text-[11px] leading-relaxed text-muted-foreground">
              Creates an in-app notification (and a desktop alert if enabled).
            </p>
          </div>
          <Switch id={`${ids}-notify`} checked={form.notify} onCheckedChange={(checked) => patch({ notify: checked })} />
        </div>
      </div>
    </div>
  );
}

function AddChannelDialog({
  open,
  onOpenChange,
  onCreated,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  onCreated: (channel: Channel) => void;
}) {
  const queryClient = useQueryClient();
  const ids = React.useId();
  const { data: settingsData } = useSettings();
  const { data: profilesData } = useProfiles();
  const profiles = profilesData?.items ?? [];
  const [url, setUrl] = React.useState("");
  const [form, setForm] = React.useState<ChannelForm>(() => emptyForm(""));
  const [busy, setBusy] = React.useState(false);
  const [error, setError] = React.useState<string | null>(null);

  React.useEffect(() => {
    if (open) {
      setForm(emptyForm(settingsData?.settings.downloads.defaultProfileId ?? ""));
      setUrl("");
      setError(null);
    }
  }, [open, settingsData?.settings.downloads.defaultProfileId]);

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    const link = extractUrls(url)[0];
    if (!link) {
      setError("Paste a YouTube channel URL, such as https://www.youtube.com/@handle.");
      return;
    }
    const minMinutes = Number(form.minMinutes) || 0;
    const maxMinutes = Number(form.maxMinutes) || 0;
    if (maxMinutes > 0 && minMinutes > maxMinutes) {
      setError("Minimum duration must be less than or equal to the maximum.");
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const channel = await api.channels.add({
        url: link,
        autoDownload: form.autoDownload,
        checkIntervalMinutes: Number(form.checkIntervalMinutes) || 360,
        profileId: form.profileId,
        destination: form.destination.trim(),
        ignoreShorts: form.ignoreShorts,
        minDurationSeconds: Math.round(minMinutes * 60),
        maxDurationSeconds: Math.round(maxMinutes * 60),
        subtitlesMode: form.subtitlesMode,
        subtitleLanguages: form.subtitleLanguages.trim(),
        notify: form.notify,
      });
      toast.success("Channel added", { description: `${channel.name} is now monitored.` });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      onCreated(channel);
    } catch (caught) {
      const message =
        caught instanceof ApiError
          ? `${caught.message}${caught.recommendation ? ` ${caught.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setError(message);
      toast.error("Couldn't add that channel", { description: message });
    } finally {
      setBusy(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-2xl">
        <DialogHeader className="pr-8">
          <DialogTitle>Monitor a channel</DialogTitle>
          <DialogDescription>
            Mediapump checks the channel on a schedule. You can configure exactly what counts as a new upload and whether it should download
            automatically.
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} className="space-y-5">
          <div className="space-y-1.5">
            <Label htmlFor={`${ids}-url`}>Channel URL</Label>
            <Input
              id={`${ids}-url`}
              value={url}
              onChange={(event) => setUrl(event.target.value)}
              placeholder="https://www.youtube.com/@handle"
              autoCapitalize="none"
              autoCorrect="off"
              spellCheck={false}
            />
            <p className="text-[11px] leading-relaxed text-muted-foreground">
              Paste the channel page, a handle such as <code className="font-mono">@handle</code>, or a channel videos URL. Existing uploads
              are recorded without being queued.
            </p>
          </div>
          <ChannelFormFields ids={ids} form={form} setForm={setForm} profiles={profiles} />
          {error && (
            <p
              role="alert"
              className="rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground"
            >
              {error}
            </p>
          )}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)} disabled={busy}>
              Cancel
            </Button>
            <Button type="submit" disabled={busy || !url.trim()}>
              {busy ? <Loader2 className="animate-spin" /> : <RadioTower />}
              {busy ? "Reading channel…" : "Monitor channel"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ChannelDetailDialog({ channelId, onClose }: { channelId: string | null; onClose: () => void }) {
  const query = useChannel(channelId ?? undefined);
  return (
    <Dialog
      open={Boolean(channelId)}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
    >
      <DialogContent className="max-w-3xl">
        {query.isLoading && (
          <>
            <DialogTitle className="sr-only">Loading channel</DialogTitle>
            <DialogDescription className="sr-only">Loading channel details, uploads, and sync history.</DialogDescription>
            <div className="space-y-3">
              <div className="skeleton h-6 w-2/3 rounded" />
              <div className="skeleton h-24 rounded-lg" />
            </div>
          </>
        )}
        {query.isError && (
          <>
            <DialogTitle>Couldn't load that channel</DialogTitle>
            <DialogDescription>It may have been removed. Close this dialog and refresh your channel list.</DialogDescription>
            <Button variant="outline" onClick={onClose}>
              Close
            </Button>
          </>
        )}
        {query.data && <ChannelDetailContent key={query.data.id} channel={query.data} onClose={onClose} />}
      </DialogContent>
    </Dialog>
  );
}

function ChannelDetailContent({ channel, onClose }: { channel: Channel; onClose: () => void }) {
  const queryClient = useQueryClient();
  const ids = React.useId();
  const { data: profilesData } = useProfiles();
  const { data: jobsData } = useJobs();
  const profiles = profilesData?.items ?? [];
  const [form, setForm] = React.useState<ChannelForm>(() => formFromChannel(channel));
  const [busy, setBusy] = React.useState<string | null>(null);
  const [error, setError] = React.useState<string | null>(null);
  const [confirmDelete, setConfirmDelete] = React.useState(false);
  const videos = channel.videos ?? [];
  const jobsById = new Map((jobsData?.items ?? []).map((job) => [job.id, job]));

  const checkNow = async () => {
    setBusy("check");
    setError(null);
    try {
      const run = await api.channels.check(channel.id);
      toast.success("Channel check finished", {
        description: `${run.newItems} new upload${run.newItems === 1 ? "" : "s"} · ${run.queued} queued`,
      });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
    } catch (caught) {
      const message =
        caught instanceof ApiError
          ? `${caught.message}${caught.recommendation ? ` ${caught.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setError(message);
      toast.error("Channel check failed", { description: message });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
    } finally {
      setBusy(null);
    }
  };

  const save = async () => {
    const minMinutes = Number(form.minMinutes) || 0;
    const maxMinutes = Number(form.maxMinutes) || 0;
    if (maxMinutes > 0 && minMinutes > maxMinutes) {
      setError("Minimum duration must be less than or equal to the maximum.");
      return;
    }
    setBusy("save");
    setError(null);
    try {
      await api.channels.update(channel.id, {
        autoDownload: form.autoDownload,
        checkIntervalMinutes: Number(form.checkIntervalMinutes) || 360,
        profileId: form.profileId,
        destination: form.destination.trim(),
        ignoreShorts: form.ignoreShorts,
        minDurationSeconds: Math.round(minMinutes * 60),
        maxDurationSeconds: Math.round(maxMinutes * 60),
        subtitlesMode: form.subtitlesMode,
        subtitleLanguages: form.subtitleLanguages.trim(),
        notify: form.notify,
      });
      toast.success("Channel settings saved");
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
    } catch (caught) {
      const message =
        caught instanceof ApiError
          ? `${caught.message}${caught.recommendation ? ` ${caught.recommendation}` : ""}`
          : "The daemon didn't respond.";
      setError(message);
      toast.error("Couldn't save channel settings", { description: message });
    } finally {
      setBusy(null);
    }
  };

  const queueVideo = async (video: ChannelVideo) => {
    setBusy(`queue-${video.id}`);
    setError(null);
    try {
      await api.jobs.create({
        url: video.url,
        videoId: video.videoId,
        title: video.title,
        uploader: channel.name,
        thumbnail: video.thumbnail,
        duration: video.duration,
        uploadDate: video.uploadDate,
        channelVideoId: video.id,
        profileId: form.profileId,
        applyProfile: true,
        allowDuplicate: true,
      });
      toast.success("Upload added to the queue", { description: video.title });
      await queryClient.invalidateQueries({ queryKey: ["jobs"] });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      await queryClient.invalidateQueries({ queryKey: ["channel", channel.id] });
    } catch (caught) {
      toast.error("Couldn't queue that upload", {
        description: caught instanceof ApiError ? caught.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  const remove = async () => {
    setBusy("delete");
    try {
      await api.channels.remove(channel.id);
      toast.success("Channel removed", { description: "Monitoring stopped. Queued and downloaded videos are unaffected." });
      await queryClient.invalidateQueries({ queryKey: ["channels"] });
      onClose();
    } catch (caught) {
      toast.error("Couldn't remove the channel", {
        description: caught instanceof ApiError ? caught.message : "The daemon didn't respond.",
      });
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-4">
      <DialogHeader className="pr-8">
        <div className="flex flex-wrap items-center gap-1.5">
          {channel.autoDownload ? <Badge variant="brand">Auto download</Badge> : <Badge variant="outline">Monitor only</Badge>}
          {channel.notify && (
            <Badge variant="outline">
              <Bell className="size-3" /> Notify
            </Badge>
          )}
          {channel.lastCheckStatus === "failed" && <Badge variant="destructive">Check failed</Badge>}
        </div>
        <DialogTitle className="mt-2 text-xl leading-tight">{channel.name}</DialogTitle>
        <DialogDescription>
          {intervalLabel(channel.checkIntervalMinutes)} · last checked {timeAgo(channel.lastCheckedAt)} · next{" "}
          {timeUntil(channel.nextCheckAt)}
        </DialogDescription>
      </DialogHeader>

      <div className="flex flex-wrap items-center gap-2">
        <Button type="button" variant="outline" size="sm" onClick={() => void checkNow()} disabled={busy !== null}>
          {busy === "check" ? <Loader2 className="animate-spin" /> : <RefreshCcw />} {busy === "check" ? "Checking…" : "Check now"}
        </Button>
        <a
          href={channel.url}
          target="_blank"
          rel="noreferrer"
          className="text-xs text-muted-foreground underline decoration-border underline-offset-4 hover:text-foreground"
        >
          Open channel on YouTube
        </a>
      </div>
      {error && (
        <p
          role="alert"
          className="rounded-md border border-destructive/20 bg-destructive/[0.05] px-3 py-2 text-xs leading-relaxed text-muted-foreground"
        >
          {error}
        </p>
      )}

      <Tabs defaultValue="uploads">
        <TabsList className="w-full justify-start overflow-x-auto no-scrollbar">
          <TabsTrigger value="uploads">Uploads {videos.length ? `· ${videos.length}` : ""}</TabsTrigger>
          <TabsTrigger value="settings">Settings</TabsTrigger>
          <TabsTrigger value="history">History</TabsTrigger>
        </TabsList>
        <TabsContent value="uploads" className="mt-3 space-y-3">
          {videos.length === 0 ? (
            <p className="rounded-md border border-dashed border-border/80 px-4 py-8 text-center text-sm text-muted-foreground">
              No uploads detected yet. Run Check now once the channel has public videos.
            </p>
          ) : (
            <>
              <p className="text-xs leading-relaxed text-muted-foreground">
                Newly discovered uploads are recorded automatically. Queue one manually if you don't want to wait for the next auto-download
                or if auto-download is off.
              </p>
              <ul className="divide-y divide-border/60 overflow-hidden rounded-md border border-border/70">
                {videos.slice(0, 40).map((video) => {
                  const job = video.jobId ? jobsById.get(video.jobId) : undefined;
                  const queued = Boolean(job && ["queued", "analyzing", "downloading", "processing", "paused"].includes(job.status));
                  const failed = job?.status === "failed" || job?.status === "cancelled";
                  return (
                    <li key={video.id} className="flex items-center gap-3 px-3 py-2.5">
                      <div className="w-16 shrink-0">
                        <Thumbnail src={proxyImage(video.thumbnail)} alt="" />
                      </div>
                      <div className="min-w-0 flex-1">
                        <div className="flex flex-wrap items-center gap-1.5">
                          {video.downloaded && <Badge variant="success">In library</Badge>}
                          {queued && <Badge variant="brand">Queued</Badge>}
                          {failed && <Badge variant="destructive">Download failed</Badge>}
                        </div>
                        <p className="mt-1 line-clamp-1 text-[12.5px] font-medium leading-snug" title={video.title}>
                          {video.title}
                        </p>
                        <p className="mt-0.5 font-mono text-[9.5px] uppercase tracking-wide text-muted-foreground">
                          {formatDuration(video.duration)}
                          {video.uploadDate ? ` · ${formatDate(video.uploadDate)}` : ""}
                        </p>
                      </div>
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        className="shrink-0"
                        disabled={video.downloaded || queued || busy !== null || !video.url}
                        onClick={() => void queueVideo(video)}
                      >
                        {busy === `queue-${video.id}` ? (
                          <Loader2 className="animate-spin" />
                        ) : video.downloaded ? (
                          <CheckCircle2 />
                        ) : (
                          <Download />
                        )}
                        {video.downloaded ? "Saved" : queued ? "Queued" : "Queue"}
                      </Button>
                    </li>
                  );
                })}
              </ul>
            </>
          )}
        </TabsContent>
        <TabsContent value="settings" className="mt-4 space-y-5">
          <ChannelFormFields
            ids={ids}
            form={form}
            setForm={(updater) => {
              setError(null);
              setForm(updater);
            }}
            profiles={profiles}
          />
          <div className="flex flex-wrap items-center gap-2 border-t border-border/60 pt-4">
            <Button type="button" onClick={() => void save()} disabled={busy !== null}>
              {busy === "save" ? <Loader2 className="animate-spin" /> : null} Save settings
            </Button>
            <Button type="button" variant="ghost" size="sm" className="text-muted-foreground" onClick={onClose} disabled={busy !== null}>
              Close
            </Button>
          </div>
          <div className="border-t border-border/60 pt-4">
            {confirmDelete ? (
              <div className="rounded-md border border-destructive/25 bg-destructive/[0.05] p-3">
                <p className="text-sm font-medium">Stop monitoring {channel.name}?</p>
                <p className="mt-1 text-xs leading-relaxed text-muted-foreground">
                  Uploads already downloaded or queued are kept. The channel's local check history is removed.
                </p>
                <div className="mt-3 flex flex-wrap gap-2">
                  <Button type="button" variant="destructive" size="sm" onClick={() => void remove()} disabled={busy !== null}>
                    {busy === "delete" ? <Loader2 className="animate-spin" /> : <Trash2 />} Remove channel
                  </Button>
                  <Button type="button" variant="outline" size="sm" onClick={() => setConfirmDelete(false)} disabled={busy !== null}>
                    Cancel
                  </Button>
                </div>
              </div>
            ) : (
              <Button
                type="button"
                variant="ghost"
                size="sm"
                className="text-destructive hover:bg-destructive/10 hover:text-destructive"
                onClick={() => setConfirmDelete(true)}
              >
                <Trash2 /> Remove channel
              </Button>
            )}
          </div>
        </TabsContent>
        <TabsContent value="history" className="mt-3">
          <SyncHistory runs={channel.syncRuns} />
        </TabsContent>
      </Tabs>
    </div>
  );
}
