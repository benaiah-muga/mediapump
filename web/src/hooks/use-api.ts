import * as React from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { api } from "@/api";

export function useDebouncedValue<T>(value: T, delay = 250): T {
  const [debounced, setDebounced] = React.useState(value);
  React.useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(value), delay);
    return () => window.clearTimeout(timer);
  }, [value, delay]);
  return debounced;
}

export function useMediaQuery(query: string) {
  const [matches, setMatches] = React.useState(() => (typeof window === "undefined" ? false : window.matchMedia(query).matches));
  React.useEffect(() => {
    const media = window.matchMedia(query);
    const update = () => setMatches(media.matches);
    update();
    media.addEventListener("change", update);
    return () => media.removeEventListener("change", update);
  }, [query]);
  return matches;
}

export function useSettings() {
  return useQuery({ queryKey: ["settings"], queryFn: api.settings.get, staleTime: 30_000 });
}

export function useProfiles() {
  return useQuery({ queryKey: ["profiles"], queryFn: api.profiles.list, staleTime: 15_000 });
}

export function useJobs() {
  return useQuery({
    queryKey: ["jobs"],
    queryFn: () => api.jobs.list({ limit: 500 }),
    refetchInterval: 30_000,
    refetchIntervalInBackground: false,
  });
}

export function useJob(id: string | undefined) {
  return useQuery({
    queryKey: ["job", id],
    queryFn: () => api.jobs.get(id as string),
    enabled: Boolean(id),
  });
}

export function useHistory(params: { q?: string; status?: string }) {
  return useQuery({
    queryKey: ["history", params],
    queryFn: () => api.jobs.list({ status: params.status ?? "terminal", q: params.q, limit: 300, order: "updated" }),
    placeholderData: keepPreviousData,
  });
}

export function useLibrary(params: Record<string, string | number | boolean | undefined>) {
  return useQuery({
    queryKey: ["library", params],
    queryFn: () => api.library.list(params),
    placeholderData: keepPreviousData,
  });
}

export function useLibraryItem(id: string | undefined) {
  return useQuery({
    queryKey: ["library", "item", id],
    queryFn: () => api.library.get(id as string),
    enabled: Boolean(id),
  });
}

export function useCollections() {
  return useQuery({ queryKey: ["collections"], queryFn: api.collections.list, staleTime: 15_000 });
}

export function useStorage() {
  return useQuery({ queryKey: ["storage"], queryFn: api.storage, staleTime: 15_000 });
}

export function useSubtitles() {
  return useQuery({ queryKey: ["subtitles"], queryFn: api.subtitles.list, staleTime: 15_000 });
}

export function usePlaylists() {
  return useQuery({ queryKey: ["playlists"], queryFn: api.playlists.list, staleTime: 15_000 });
}

export function usePlaylist(id: string | undefined) {
  return useQuery({ queryKey: ["playlist", id], queryFn: () => api.playlists.get(id as string), enabled: Boolean(id) });
}

export function useChannels() {
  return useQuery({ queryKey: ["channels"], queryFn: api.channels.list, staleTime: 15_000 });
}

export function useChannel(id: string | undefined) {
  return useQuery({ queryKey: ["channel", id], queryFn: () => api.channels.get(id as string), enabled: Boolean(id) });
}

export function useConversions() {
  return useQuery({ queryKey: ["conversions"], queryFn: api.studio.jobs.list, refetchInterval: 30_000 });
}

export function useStudioCapabilities() {
  return useQuery({ queryKey: ["studio", "capabilities"], queryFn: api.studio.capabilities, staleTime: 60_000 });
}

export function useStudioProjects(kind?: "video" | "audio" | "image") {
  return useQuery({ queryKey: ["studio", "projects", kind ?? "all"], queryFn: () => api.studio.projects.list(kind), staleTime: 15_000 });
}

export function useStudioProject(id: string | undefined) {
  return useQuery({
    queryKey: ["studio", "project", id],
    queryFn: () => api.studio.projects.get(id as string),
    enabled: Boolean(id),
  });
}

export function useWaveform(fileId: string | undefined, samples = 1200) {
  return useQuery({
    queryKey: ["studio", "waveform", fileId, samples],
    queryFn: () => api.studio.waveform(fileId as string, samples),
    enabled: Boolean(fileId),
    staleTime: 60_000,
  });
}

export function useFileListing(root: string | undefined, path: string, enabled = true) {
  return useQuery({
    queryKey: ["files", "list", root, path],
    queryFn: () => api.files.list(root as string, path),
    enabled: Boolean(root) && enabled,
    placeholderData: keepPreviousData,
  });
}

export function useNotifications() {
  return useQuery({ queryKey: ["notifications"], queryFn: () => api.notifications.list(false), refetchInterval: 60_000 });
}

export function useEngineStatus() {
  return useQuery({ queryKey: ["engine"], queryFn: api.engine.status, staleTime: 60_000, refetchInterval: 120_000 });
}

export function useDaemonInfo() {
  return useQuery({ queryKey: ["daemon"], queryFn: api.daemon, staleTime: 30_000 });
}

export function useFileRoots() {
  return useQuery({ queryKey: ["files", "roots"], queryFn: api.files.roots, staleTime: 30_000 });
}
