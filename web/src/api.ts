import type {
  AccessStatus,
  ApiErrorShape,
  Channel,
  Collection,
  ConfigExport,
  Conversion,
  CreateBulkResult,
  CreateJobInput,
  DaemonInfo,
  DownloadProfile,
  EngineInfoResponse,
  FileListing,
  FileSearchResult,
  Health,
  Job,
  JobsResponse,
  LibraryFile,
  LibraryResponse,
  MediaInfo,
  NotificationsResponse,
  Playlist,
  QueueStats,
  ReconcileSummary,
  RootInfo,
  SessionInfo,
  Settings,
  SettingsEnvelope,
  StorageOverview,
  StudioCapabilities,
  StudioConversionResponse,
  StudioImportResponse,
  StudioJobInput,
  StudioProject,
  StudioProjectKind,
  StudioProjectVersion,
  SubtitlesResponse,
  SyncRun,
  TargetSpec,
  WaveformResponse,
} from "@/types";

const BASE = "/api/v1";
const CSRF_HEADER = "X-Mediapump-CSRF";

export class ApiError extends Error {
  status: number;
  code: string;
  recommendation?: string;
  detail?: string;
  retryable?: boolean;
  body?: unknown;

  constructor(status: number, error: ApiErrorShape, body?: unknown) {
    super(error.message);
    this.name = "ApiError";
    this.status = status;
    this.code = error.code;
    this.recommendation = error.recommendation;
    this.detail = error.detail;
    this.retryable = error.retryable;
    this.body = body;
  }
}

export interface RequestOptions extends Omit<RequestInit, "body"> {
  json?: unknown;
  form?: FormData;
  body?: BodyInit | null;
  suppressUnauthorizedEvent?: boolean;
  suppressErrorEvent?: boolean;
}

function networkError(): ApiError {
  return new ApiError(0, {
    code: "network_error",
    message: "Can't reach the Mediapump daemon. Check that it is running and try again.",
  });
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const { json, form, body, suppressUnauthorizedEvent, suppressErrorEvent, headers: inputHeaders, ...init } = options;
  const method = (init.method ?? (json !== undefined || form ? "POST" : "GET")).toUpperCase();
  const headers = new Headers(inputHeaders);
  headers.set("Accept", "application/json");
  if (json !== undefined) {
    headers.set("Content-Type", "application/json");
  }
  if (method !== "GET" && method !== "HEAD") {
    headers.set(CSRF_HEADER, "1");
  }
  let requestBody: BodyInit | null | undefined = body;
  if (json !== undefined) requestBody = JSON.stringify(json);
  else if (form) requestBody = form;

  let response: Response;
  try {
    response = await fetch(BASE + path, {
      ...init,
      method,
      headers,
      body: method === "GET" || method === "HEAD" ? undefined : requestBody,
      credentials: "same-origin",
      cache: "no-store",
    });
  } catch (error) {
    if (init.signal?.aborted) throw error;
    throw networkError();
  }

  if (response.status === 204) return undefined as T;
  const contentType = response.headers.get("Content-Type") ?? "";
  const isJson = contentType.includes("application/json");
  let payload: unknown = undefined;
  if (isJson) {
    try {
      payload = await response.json();
    } catch {
      payload = undefined;
    }
  } else {
    try {
      payload = await response.text();
    } catch {
      payload = undefined;
    }
  }
  if (!response.ok) {
    const raw = (payload && typeof payload === "object" && "error" in payload
      ? (payload as { error: ApiErrorShape }).error
      : undefined) ?? {
      code: response.status === 401 ? "unauthorized" : response.status === 403 ? "forbidden" : "request_failed",
      message: response.status === 401 ? "Connect to the Mediapump daemon to continue." : `The daemon returned HTTP ${response.status}.`,
    };
    const error = new ApiError(response.status, raw, payload);
    if (response.status === 401 && !suppressUnauthorizedEvent && typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent("mediapump:unauthorized"));
    }
    if (!suppressErrorEvent && typeof window !== "undefined") {
      window.dispatchEvent(new CustomEvent("mediapump:api-error", { detail: error }));
    }
    throw error;
  }
  return payload as T;
}

/**
 * Import local media with an upload progress indicator. fetch() cannot report
 * upload progress, so this one operation uses XMLHttpRequest.
 */
export function uploadStudioFiles(files: File[], onProgress?: (fraction: number) => void): Promise<StudioImportResponse> {
  return new Promise((resolve, reject) => {
    const form = new FormData();
    for (const file of files) form.append("files", file, file.name);
    const xhr = new XMLHttpRequest();
    xhr.open("POST", `${BASE}/studio/import`);
    xhr.withCredentials = true;
    xhr.setRequestHeader("Accept", "application/json");
    xhr.setRequestHeader(CSRF_HEADER, "1");
    xhr.responseType = "text";
    xhr.upload.onprogress = (event) => {
      if (event.lengthComputable && event.total > 0) onProgress?.(event.loaded / event.total);
    };
    xhr.onprogress = () => onProgress?.(1);
    xhr.onerror = () => reject(networkError());
    xhr.onabort = () => reject(new ApiError(0, { code: "upload_aborted", message: "The upload was cancelled." }));
    xhr.onload = () => {
      let payload: unknown;
      try {
        payload = xhr.responseText ? JSON.parse(xhr.responseText) : undefined;
      } catch {
        payload = undefined;
      }
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(payload as StudioImportResponse);
        return;
      }
      const raw = (payload && typeof payload === "object" && "error" in payload
        ? (payload as { error: ApiErrorShape }).error
        : undefined) ?? {
        code: "upload_failed",
        message: xhr.status ? `The daemon returned HTTP ${xhr.status}.` : "The daemon didn't accept the upload.",
      };
      const error = new ApiError(xhr.status, raw, payload);
      if (typeof window !== "undefined") {
        window.dispatchEvent(new CustomEvent("mediapump:api-error", { detail: error }));
      }
      reject(error);
    };
    xhr.send(form);
  });
}

function qs(params: Record<string, string | number | boolean | undefined | null>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === "" || value === false) continue;
    search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : "";
}

export const api = {
  auth: {
    session: () => apiRequest<SessionInfo>("/auth/session", { method: "POST", suppressUnauthorizedEvent: true, suppressErrorEvent: true }),
  },
  health: () => {
    // Health is public; bypass the auth-event bridge so offline probing stays quiet.
    return fetch("/api/v1/health", { credentials: "same-origin", cache: "no-store" }).then(async (response) => {
      if (!response.ok) throw networkError();
      return (await response.json()) as Health;
    });
  },
  daemon: () => apiRequest<DaemonInfo>("/daemon"),
  diagnostics: () => apiRequest<Record<string, unknown>>("/diagnostics"),

  settings: {
    get: () => apiRequest<SettingsEnvelope>("/settings"),
    update: (settings: Settings) => apiRequest<SettingsEnvelope>("/settings", { method: "PUT", json: settings }),
    reset: () => apiRequest<SettingsEnvelope>("/settings/reset", { method: "POST" }),
    access: () => apiRequest<AccessStatus>("/access"),
    uploadCookies: (file: File) => {
      const form = new FormData();
      form.append("file", file);
      return apiRequest<SettingsEnvelope>("/access/cookies", { method: "POST", form });
    },
    deleteCookies: () => apiRequest<SettingsEnvelope>("/access/cookies", { method: "DELETE" }),
  },

  config: {
    export: () => apiRequest<ConfigExport>("/config/export"),
    import: (config: unknown) =>
      apiRequest<SettingsEnvelope & { importedProfiles: number; skippedBuiltins: number; warnings: string[] }>("/config/import", {
        method: "POST",
        json: config,
      }),
  },

  profiles: {
    list: () => apiRequest<{ items: DownloadProfile[] }>("/profiles"),
    create: (input: { name: string; description: string; config: DownloadProfile["config"] }) =>
      apiRequest<DownloadProfile>("/profiles", { method: "POST", json: input }),
    update: (id: string, input: { name: string; description: string; config: DownloadProfile["config"] }) =>
      apiRequest<DownloadProfile>(`/profiles/${id}`, { method: "PUT", json: input }),
    remove: (id: string) => apiRequest<void>(`/profiles/${id}`, { method: "DELETE" }),
    duplicate: (id: string, name?: string) =>
      apiRequest<DownloadProfile>(`/profiles/${id}/duplicate`, { method: "POST", json: name ? { name } : {} }),
  },

  jobs: {
    list: (params: { status?: string; q?: string; limit?: number; offset?: number; order?: string } = {}) =>
      apiRequest<JobsResponse>(`/jobs${qs(params)}`),
    create: (input: CreateJobInput) => apiRequest<Job>("/jobs", { method: "POST", json: input }),
    createBulk: (jobs: CreateJobInput[]) => apiRequest<CreateBulkResult>("/jobs/bulk", { method: "POST", json: { jobs } }),
    get: (id: string) => apiRequest<Job>(`/jobs/${id}`),
    pause: (id: string) => apiRequest<Job>(`/jobs/${id}/pause`, { method: "POST" }),
    resume: (id: string) => apiRequest<Job>(`/jobs/${id}/resume`, { method: "POST" }),
    cancel: (id: string) => apiRequest<Job>(`/jobs/${id}/cancel`, { method: "POST" }),
    retry: (id: string) => apiRequest<Job>(`/jobs/${id}/retry`, { method: "POST" }),
    prioritize: (id: string) => apiRequest<Job>(`/jobs/${id}/prioritize`, { method: "POST" }),
    schedule: (id: string, scheduledAt: string, priority?: number) =>
      apiRequest<Job>(`/jobs/${id}/schedule`, { method: "POST", json: { scheduledAt, priority } }),
    remove: (id: string) => apiRequest<void>(`/jobs/${id}`, { method: "DELETE" }),
    reorder: (ids: string[]) => apiRequest<{ reordered: number }>("/jobs/reorder", { method: "POST", json: { ids } }),
    clear: (status?: string) => apiRequest<{ removed: number }>("/jobs/clear", { method: "POST", json: { status: status ?? "" } }),
    pauseQueue: () => apiRequest<QueueStats>("/queue/pause", { method: "POST" }),
    resumeQueue: () => apiRequest<QueueStats>("/queue/resume", { method: "POST" }),
  },

  analyze: (url: string, profileId?: string) =>
    apiRequest<MediaInfo>("/analyze", { method: "POST", json: { url, profileId }, suppressErrorEvent: true }),

  library: {
    list: (params: Record<string, string | number | boolean | undefined> = {}) => apiRequest<LibraryResponse>(`/library${qs(params)}`),
    get: (id: string) => apiRequest<LibraryFile>(`/library/${id}`),
    update: (
      id: string,
      input: Partial<Pick<LibraryFile, "title" | "description" | "category" | "tags" | "favorite">> & { collectionIds?: string[] },
    ) => apiRequest<LibraryFile>(`/library/${id}`, { method: "PATCH", json: input }),
    remove: (id: string, deleteFile = false) =>
      apiRequest<void>(`/library/${id}${deleteFile ? "?deleteFile=1" : ""}`, { method: "DELETE" }),
    watch: (id: string, position: number, watched?: boolean) =>
      apiRequest<{ position: number; watched: boolean }>(`/library/${id}/watch`, { method: "POST", json: { position, watched } }),
    reconcile: () => apiRequest<ReconcileSummary>("/library/reconcile", { method: "POST" }),
  },

  collections: {
    list: () => apiRequest<{ items: Collection[] }>("/collections"),
    create: (input: { name: string; description: string }) => apiRequest<Collection>("/collections", { method: "POST", json: input }),
    update: (id: string, input: { name: string; description: string }) =>
      apiRequest<Collection>(`/collections/${id}`, { method: "PUT", json: input }),
    remove: (id: string) => apiRequest<void>(`/collections/${id}`, { method: "DELETE" }),
    addFiles: (id: string, fileIds: string[]) =>
      apiRequest<{ added: number }>(`/collections/${id}/files`, { method: "POST", json: { fileIds } }),
    removeFiles: (id: string, fileIds: string[]) =>
      apiRequest<{ removed: number }>(`/collections/${id}/files`, { method: "DELETE", json: { fileIds } }),
  },

  storage: () => apiRequest<StorageOverview>("/storage"),

  files: {
    roots: () => apiRequest<{ roots: RootInfo[]; downloadDir: string }>("/files/roots"),
    list: (root: string, path = "") => apiRequest<FileListing>(`/files/list${qs({ root, path })}`),
    search: (root: string, q: string, ext?: string) => apiRequest<FileSearchResult>(`/files/search${qs({ root, q, ext })}`),
    createFolder: (root: string, path: string, name: string) =>
      apiRequest<{ created: boolean }>("/files/folder", { method: "POST", json: { root, path, name } }),
    rename: (root: string, path: string, name: string) =>
      apiRequest<{ renamed: boolean }>("/files/rename", { method: "POST", json: { root, path, name } }),
    move: (root: string, path: string, destination: string) =>
      apiRequest<{ path: string; entries: number }>("/files/move", { method: "POST", json: { root, path, destination } }),
    copy: (root: string, path: string, destination: string) =>
      apiRequest<{ path: string; entries: number }>("/files/copy", { method: "POST", json: { root, path, destination } }),
    remove: (root: string, paths: string[]) => apiRequest<{ removed: number }>("/files/delete", { method: "POST", json: { root, paths } }),
    open: (root: string, path: string, mode: "open" | "reveal") =>
      apiRequest<{ opened: boolean; mode: string }>("/files/open", { method: "POST", json: { root, path, mode } }),
  },

  playlists: {
    list: () => apiRequest<{ items: Playlist[] }>("/playlists"),
    get: (id: string) => apiRequest<Playlist>(`/playlists/${id}`),
    add: (input: { url: string; autoSync: boolean; syncIntervalMinutes: number; autoDownloadNew: boolean; profileId: string }) =>
      apiRequest<Playlist>("/playlists", { method: "POST", json: input }),
    update: (id: string, input: Partial<{ autoSync: boolean; syncIntervalMinutes: number; autoDownloadNew: boolean; profileId: string }>) =>
      apiRequest<Playlist>(`/playlists/${id}`, { method: "PATCH", json: input }),
    remove: (id: string) => apiRequest<void>(`/playlists/${id}`, { method: "DELETE" }),
    sync: (id: string, downloadNew: boolean) => apiRequest<SyncRun>(`/playlists/${id}/sync`, { method: "POST", json: { downloadNew } }),
  },

  channels: {
    list: () => apiRequest<{ items: Channel[] }>("/channels"),
    get: (id: string) => apiRequest<Channel>(`/channels/${id}`),
    add: (input: {
      url: string;
      autoDownload: boolean;
      checkIntervalMinutes: number;
      profileId: string;
      destination: string;
      ignoreShorts: boolean;
      minDurationSeconds: number;
      maxDurationSeconds: number;
      subtitlesMode: string;
      subtitleLanguages: string;
      notify: boolean;
    }) => apiRequest<Channel>("/channels", { method: "POST", json: input }),
    update: (
      id: string,
      input: Partial<{
        autoDownload: boolean;
        checkIntervalMinutes: number;
        profileId: string;
        destination: string;
        ignoreShorts: boolean;
        minDurationSeconds: number;
        maxDurationSeconds: number;
        subtitlesMode: string;
        subtitleLanguages: string;
        notify: boolean;
      }>,
    ) => apiRequest<Channel>(`/channels/${id}`, { method: "PATCH", json: input }),
    remove: (id: string) => apiRequest<void>(`/channels/${id}`, { method: "DELETE" }),
    check: (id: string) => apiRequest<SyncRun>(`/channels/${id}/check`, { method: "POST" }),
  },

  conversions: {
    list: () => apiRequest<{ items: Conversion[]; formats: Record<string, TargetSpec> }>("/conversions"),
    get: (id: string) => apiRequest<Conversion>(`/conversions/${id}`),
    create: (input: {
      fileId: string;
      targetFormat: string;
      mode: string;
      bitrateKbps: number;
      maxHeight: number;
      outputDirectory: string;
    }) => apiRequest<Conversion>("/conversions", { method: "POST", json: input }),
    cancel: (id: string) => apiRequest<Conversion>(`/conversions/${id}/cancel`, { method: "POST" }),
    retry: (id: string) => apiRequest<Conversion>(`/conversions/${id}/retry`, { method: "POST" }),
    remove: (id: string) => apiRequest<void>(`/conversions/${id}`, { method: "DELETE" }),
  },

  studio: {
    capabilities: () =>
      apiRequest<{ capabilities: StudioCapabilities }>("/studio/capabilities", { suppressErrorEvent: true }).then(
        (response) => response.capabilities,
      ),
    waveform: (fileId: string, samples = 1200) =>
      apiRequest<WaveformResponse>("/studio/waveform", { method: "POST", json: { fileId, samples }, suppressErrorEvent: true }),
    jobs: {
      list: () => apiRequest<StudioConversionResponse>("/studio/jobs"),
      get: (id: string) => apiRequest<Conversion>(`/studio/jobs/${id}`),
      create: (input: StudioJobInput) => apiRequest<Conversion>("/studio/jobs", { method: "POST", json: input }),
      pause: (id: string) => apiRequest<Conversion>(`/studio/jobs/${id}/pause`, { method: "POST" }),
      resume: (id: string) => apiRequest<Conversion>(`/studio/jobs/${id}/resume`, { method: "POST" }),
      cancel: (id: string) => apiRequest<Conversion>(`/studio/jobs/${id}/cancel`, { method: "POST" }),
      retry: (id: string) => apiRequest<Conversion>(`/studio/jobs/${id}/retry`, { method: "POST" }),
      remove: (id: string) => apiRequest<void>(`/studio/jobs/${id}`, { method: "DELETE" }),
      reorder: (ids: string[]) => apiRequest<{ reordered: boolean }>("/studio/jobs/reorder", { method: "POST", json: { ids } }),
    },
    projects: {
      list: (kind?: StudioProjectKind) => apiRequest<{ items: StudioProject[] }>(`/studio/projects${kind ? qs({ kind }) : ""}`),
      get: (id: string) => apiRequest<StudioProject>(`/studio/projects/${id}`),
      create: (input: { kind: StudioProjectKind; name: string; document: Record<string, unknown> }) =>
        apiRequest<StudioProject>("/studio/projects", { method: "POST", json: input }),
      update: (id: string, input: { kind: StudioProjectKind; name: string; document: Record<string, unknown> }) =>
        apiRequest<StudioProject>(`/studio/projects/${id}`, { method: "PUT", json: input }),
      remove: (id: string) => apiRequest<void>(`/studio/projects/${id}`, { method: "DELETE" }),
      versions: (id: string) => apiRequest<{ items: StudioProjectVersion[] }>(`/studio/projects/${id}/versions`),
      version: (id: string, version: number) => apiRequest<StudioProjectVersion>(`/studio/projects/${id}/versions/${version}`),
    },
  },

  notifications: {
    list: (unreadOnly = false) => apiRequest<NotificationsResponse>(`/notifications${qs({ unreadOnly })}`),
    read: (id: string) => apiRequest<{ ok: boolean }>(`/notifications/${id}/read`, { method: "POST" }),
    readAll: () => apiRequest<{ ok: boolean }>("/notifications/read-all", { method: "POST" }),
    remove: (id: string) => apiRequest<void>(`/notifications/${id}`, { method: "DELETE" }),
  },

  engine: {
    status: () => apiRequest<EngineInfoResponse>("/engine/status"),
    check: () => apiRequest<EngineInfoResponse>("/engine/check", { method: "POST" }),
  },

  subtitles: {
    list: () => apiRequest<SubtitlesResponse>("/subtitles"),
    scan: () => apiRequest<{ checked: number; updated: number; tracks: number }>("/subtitles/scan", { method: "POST" }),
    remove: (fileId: string, index: number) => apiRequest<void>(`/library/${fileId}/subtitles/${index}`, { method: "DELETE" }),
  },
};

/** Resolve remote preview images through the local proxy so the PWA makes no third-party requests. */
export function proxyImage(url?: string | null): string {
  if (!url) return "";
  if (url.startsWith("/api/") || url.startsWith("data:") || url.startsWith("blob:")) return url;
  if (!/^https?:\/\//i.test(url)) return url;
  return `/api/v1/image?url=${encodeURIComponent(url)}`;
}

export function libraryThumbnailUrl(fileId: string | undefined, version?: string): string {
  if (!fileId) return "";
  return `/api/v1/library/${fileId}/thumbnail${version ? `?v=${encodeURIComponent(version)}` : ""}`;
}

export function libraryStreamUrl(fileId: string): string {
  return `/api/v1/library/${fileId}/stream`;
}

export function librarySubtitleUrl(fileId: string, index: number, download = false): string {
  return `/api/v1/library/${fileId}/subtitles/${index}${download ? "?download=1" : ""}`;
}

export const eventsUrl = "/api/v1/events";
