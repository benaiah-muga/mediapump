// Domain types mirror the Go API's JSON contract (internal/model and internal/httpapi).

export type JobStatus = "queued" | "analyzing" | "downloading" | "processing" | "paused" | "completed" | "failed" | "cancelled";
export type ThemeName = "dark" | "light" | "system";
export type Quality = "best" | "smart" | string;

export interface SmartRule {
  enabled: boolean;
  maxFilesizeMB: number;
  maxHeight: number;
  preferredCodec: string;
  preferredContainer: string;
}

export interface JobRequest {
  url: string;
  videoId?: string;
  title?: string;
  uploader?: string;
  thumbnail?: string;
  duration?: number;
  uploadDate?: string;
  playlistId?: string;
  playlistTitle?: string;
  playlistItemId?: string;
  channelVideoId?: string;
  profileId?: string;
  category?: string;
  formatId?: string;
  formatHasVideo: boolean;
  formatHasAudio: boolean;
  formatLabel?: string;
  quality: string;
  container: string;
  videoOnly: boolean;
  audioOnly: boolean;
  audioFormat: string;
  audioBitrate: number;
  videoCodec: string;
  audioCodec: string;
  subtitles: string[];
  autoSubtitles: boolean;
  embedSubtitles: boolean;
  writeSubtitles: boolean;
  embedThumbnail: boolean;
  embedMetadata: boolean;
  writeThumbnail: boolean;
  writeInfoJson: boolean;
  filenameTemplate: string;
  destination: string;
  outputRoot?: string;
  flatOutput?: boolean;
  organization: string[];
  smart?: SmartRule | null;
  priority: number;
  scheduledAt?: string;
  allowDuplicate: boolean;
  applyProfile?: boolean;
}

export type CreateJobInput = Partial<JobRequest> & { url: string };

export interface Job {
  id: string;
  url: string;
  videoId?: string;
  type: string;
  title: string;
  uploader: string;
  thumbnail: string;
  duration: number;
  playlistId?: string;
  playlistTitle?: string;
  playlistItemId?: string;
  profileId?: string;
  request: JobRequest;
  status: JobStatus;
  queueOrder: number;
  priority: number;
  progress: number;
  speed: number;
  eta: number;
  downloadedBytes: number;
  totalBytes: number;
  stage: string;
  errorCode?: string;
  errorMessage?: string;
  errorDetail?: string;
  recommendation?: string;
  attempts: number;
  maxAttempts: number;
  scheduledAt?: string;
  startedAt?: string;
  finishedAt?: string;
  outputPath?: string;
  fileId?: string;
  createdAt: string;
  updatedAt: string;
}

export interface Format {
  id: string;
  ext: string;
  container?: string;
  videoCodec?: string;
  audioCodec?: string;
  width?: number;
  height?: number;
  fps?: number;
  videoBitrate?: number;
  audioBitrate?: number;
  totalBitrate?: number;
  filesize?: number;
  filesizeApprox?: number;
  protocol?: string;
  note?: string;
  dynamicRange?: string;
  language?: string;
  hasVideo: boolean;
  hasAudio: boolean;
}

export interface PlaylistEntry {
  id: string;
  url: string;
  title: string;
  uploader?: string;
  thumbnail?: string;
  duration?: number;
  uploadDate?: string;
  viewCount?: number;
  position: number;
  isLive: boolean;
  downloaded: boolean;
  queued: boolean;
}

export interface SmartPick {
  formatId: string;
  label: string;
  height?: number;
  estimatedSize?: number;
  requiresConversion: boolean;
  explanation?: string;
}

export interface MediaInfo {
  type: "video" | "playlist" | "channel" | string;
  id: string;
  url: string;
  webpageUrl: string;
  platform?: string;
  title: string;
  description?: string;
  uploader: string;
  channelId?: string;
  channelUrl?: string;
  thumbnail?: string;
  duration: number;
  uploadDate?: string;
  viewCount?: number;
  isLive: boolean;
  extractor?: string;
  formats?: Format[];
  subtitles?: string[];
  autoCaptions?: string[];
  entries?: PlaylistEntry[];
  playlistCount: number;
  selectedFormatId?: string;
  smartPick?: SmartPick;
  downloaded: boolean;
  queued: boolean;
}

export interface ProfileConfig {
  audioOnly: boolean;
  videoOnly: boolean;
  quality: string;
  container: string;
  videoCodec: string;
  audioFormat: string;
  audioBitrate: number;
  audioCodec: string;
  subtitles: string[];
  autoSubtitles: boolean;
  embedSubtitles: boolean;
  writeSubtitles: boolean;
  embedThumbnail: boolean;
  embedMetadata: boolean;
  writeThumbnail: boolean;
  writeInfoJson: boolean;
  filenameTemplate: string;
  destination: string;
  category: string;
  organization?: string[] | null;
  smart?: SmartRule | null;
}

export interface DownloadProfile {
  id: string;
  name: string;
  description: string;
  builtin: boolean;
  config: ProfileConfig;
  createdAt: string;
  updatedAt: string;
}

export interface SubtitleFile {
  path?: string;
  language: string;
  label: string;
  format: string;
  size?: number;
  source: string;
}

export interface LibraryFile {
  id: string;
  jobId?: string;
  kind?: "video" | "audio" | "image" | string;
  sourceFileId?: string;
  projectId?: string;
  path: string;
  root: string;
  title: string;
  description?: string;
  channel?: string;
  channelId?: string;
  platform: string;
  duration: number;
  width?: number;
  height?: number;
  fps?: number;
  videoCodec?: string;
  audioCodec?: string;
  container?: string;
  formatLabel?: string;
  size: number;
  fingerprint?: string;
  subtitleFiles: SubtitleFile[];
  category?: string;
  tags: string[];
  playlistId?: string;
  playlistTitle?: string;
  sourceUrl?: string;
  videoId?: string;
  uploadDate?: string;
  favorite: boolean;
  missing: boolean;
  watched: boolean;
  watchPosition: number;
  downloadedAt: string;
  createdAt: string;
  updatedAt: string;
  duplicateCount?: number;
  collections?: string[];
}

export interface Collection {
  id: string;
  name: string;
  description: string;
  fileCount: number;
  createdAt: string;
  updatedAt: string;
}

export interface Playlist {
  id: string;
  url: string;
  title: string;
  uploader: string;
  thumbnail: string;
  description?: string;
  itemCount: number;
  autoSync: boolean;
  syncIntervalMinutes: number;
  autoDownloadNew: boolean;
  profileId?: string;
  lastSyncedAt?: string;
  nextSyncAt?: string;
  lastSyncStatus?: string;
  lastSyncError?: string;
  createdAt: string;
  updatedAt: string;
  items?: PlaylistItem[];
  syncRuns?: SyncRun[];
}

export interface PlaylistItem {
  id: string;
  playlistId: string;
  videoId: string;
  url: string;
  title: string;
  uploader?: string;
  thumbnail?: string;
  duration: number;
  uploadDate?: string;
  position: number;
  downloaded: boolean;
  jobId?: string;
  available: boolean;
  createdAt: string;
  updatedAt: string;
}

export interface Channel {
  id: string;
  url: string;
  channelId?: string;
  name: string;
  thumbnail?: string;
  description?: string;
  autoDownload: boolean;
  checkIntervalMinutes: number;
  profileId?: string;
  destination: string;
  ignoreShorts: boolean;
  minDurationSeconds: number;
  maxDurationSeconds: number;
  subtitlesMode: string;
  subtitleLanguages: string;
  notify: boolean;
  lastCheckedAt?: string;
  nextCheckAt?: string;
  lastCheckStatus?: string;
  lastCheckError?: string;
  createdAt: string;
  updatedAt: string;
  videos?: ChannelVideo[];
  syncRuns?: SyncRun[];
}

export interface ChannelVideo {
  id: string;
  channelId: string;
  videoId: string;
  url: string;
  title: string;
  thumbnail?: string;
  duration: number;
  uploadDate?: string;
  position: number;
  downloaded: boolean;
  jobId?: string;
  firstSeenAt: string;
  createdAt: string;
  updatedAt: string;
}

export interface SyncRun {
  id: string;
  targetType: string;
  targetId: string;
  targetTitle?: string;
  trigger: string;
  status: string;
  startedAt: string;
  finishedAt?: string;
  newItems: number;
  queued: number;
  error?: string;
  details?: string;
}

export interface Notification {
  id: string;
  kind: string;
  title: string;
  body: string;
  link?: string;
  read: boolean;
  createdAt: string;
}

export interface Conversion {
  id: string;
  sourceFileId: string;
  sourcePath: string;
  sourceTitle: string;
  operation?: string;
  inputFiles?: string[];
  config?: Record<string, unknown>;
  targetFormat: string;
  targetKind: "video" | "audio" | "image" | string;
  bitrateKbps: number;
  maxHeight: number;
  mode: string;
  outputRoot?: string;
  outputDir: string;
  outputPath?: string;
  outputPaths?: string[];
  outputFileId?: string;
  projectId?: string;
  status: "queued" | "running" | "completed" | "failed" | "cancelled" | string;
  stage?: string;
  progress: number;
  speed?: string;
  priority?: number;
  attempts?: number;
  maxAttempts?: number;
  error?: string;
  createdAt: string;
  startedAt?: string;
  finishedAt?: string;
  updatedAt: string;
}

export interface TargetSpec {
  kind: "video" | "audio" | "image";
  ext: string;
  lossless: boolean;
}

export type StudioOperation =
  "convert" | "image_edit" | "image_batch" | "image_collage" | "image_gif_frames" | "extract_frames" | "video_export" | "audio_export";

export type StudioProjectKind = "video" | "audio" | "image";

export interface StudioJobInput {
  operation: StudioOperation;
  fileIds?: string[];
  projectId?: string;
  config?: Record<string, unknown>;
  outputRoot?: string;
  outputDirectory?: string;
  priority?: number;
  title?: string;
  maxAttempts?: number;
}

export interface StudioProject {
  id: string;
  kind: StudioProjectKind;
  name: string;
  version: number;
  document: Record<string, unknown>;
  createdAt: string;
  updatedAt: string;
}

export interface StudioProjectVersion {
  projectId: string;
  version: number;
  document: Record<string, unknown>;
  createdAt: string;
}

export interface StudioCapabilities {
  ffmpeg: string;
  videoCodecs: Record<string, boolean>;
  audioCodecs: Record<string, boolean>;
  imageFormats: string[];
  videoFormats: string[];
  audioFormats: string[];
}

export interface StudioConversionResponse {
  items: Conversion[];
  formats: Record<string, TargetSpec>;
}

export interface WaveformResponse {
  peaks: number[];
  metadata: {
    duration?: number;
    sampleRate?: number;
    channels?: number;
  };
}

export interface StudioImportResponse {
  items: LibraryFile[];
}

export interface RateWindow {
  id: string;
  label: string;
  days: number[];
  start: string;
  end: string;
  rateKbps: number;
}

export interface DownloadWindow {
  enabled: boolean;
  days: number[];
  start: string;
  end: string;
}

export interface ShortcutBinding {
  id: string;
  label: string;
  keys: string;
}

export interface Settings {
  appearance: { theme: ThemeName };
  general: { clipboardWatch: boolean; nativeFileActions: boolean };
  downloads: {
    directory: string;
    organization: string[];
    filenameTemplate: string;
    concurrentDownloads: number;
    maxAttempts: number;
    retryBaseSeconds: number;
    defaultProfileId: string;
    writeThumbnail: boolean;
    embedThumbnail: boolean;
    embedMetadata: boolean;
    writeSubtitles: boolean;
    embedSubtitles: boolean;
    autoSubtitles: boolean;
    subtitleLanguages: string;
  };
  bandwidth: {
    maxRateKbps: number;
    rateWindows: RateWindow[];
    downloadWindow: DownloadWindow;
  };
  notifications: {
    desktop: boolean;
    browser: boolean;
    downloadComplete: boolean;
    downloadFailed: boolean;
    newUploads: boolean;
    playlistSync: boolean;
    engineErrors: boolean;
    accessIssues: boolean;
    conversionComplete: boolean;
    conversionFailed: boolean;
  };
  access: { mode: string; browser: string; browserProfile: string };
  engine: { ffmpegPath: string; ffprobePath: string; processorPath: string };
  converter: { outputDirectory: string; defaultVideoFormat: string; defaultAudioFormat: string; concurrency: number };
  shortcuts: ShortcutBinding[];
}

export interface AccessStatus {
  mode: string;
  browser?: string;
  browserProfile?: string;
  cookieFilePresent: boolean;
  cookieFileSize: number;
  cookiePath?: string;
  message: string;
}

export interface SettingsEnvelope {
  settings: Settings;
  access: AccessStatus;
}

export interface QueueStats {
  queued: number;
  analyzing: number;
  downloading: number;
  processing: number;
  paused: number;
  completed: number;
  failed: number;
  cancelled: number;
  active: number;
  aggregateSpeed: number;
  concurrency: number;
  queuePaused: boolean;
}

export interface JobsResponse {
  items: Job[];
  stats: QueueStats;
}

export interface ApiErrorShape {
  code: string;
  message: string;
  recommendation?: string;
  detail?: string;
  retryable?: boolean;
}

export interface LibraryFacets {
  channels: string[];
  categories: string[];
  tags: string[];
}

export interface LibraryResponse {
  items: LibraryFile[];
  total: number;
  facets: LibraryFacets;
  limit: number;
  offset: number;
}

export interface AccessFailure {
  code: string;
  message: string;
  recommendation?: string;
  detail?: string;
  retryable?: boolean;
}

export interface EngineInfoResponse {
  diagnostics: {
    engine: ToolInfo;
    ffmpeg: ToolInfo;
    ffprobe: ToolInfo;
    checkedAt: string;
    healthy: boolean;
  };
  provider: string;
  access: AccessStatus;
  requirements: string[];
}

export interface ToolInfo {
  name: string;
  path: string;
  version: string;
  available: boolean;
  message?: string;
  error?: string;
}

export interface Health {
  status: string;
  name: string;
  version: { name: string; version: string; commit: string; buildDate: string; apiVersion: number; goVersion: string; platform: string };
  uptimeSeconds: number;
}

export interface DaemonInfo {
  status: string;
  version: Health["version"];
  pid: number;
  uptimeSeconds: number;
  dataDir: string;
  downloadDir: string;
  databasePath: string;
  logDirectory: string;
  apiTokenFile: string;
  queue: QueueStats;
  access: AccessStatus;
  allowGenericUrls: boolean;
  security: Record<string, unknown>;
  service: { os: string; autostartHint: string };
}

export interface ReconcileSummary {
  checked: number;
  imported: number;
  moved: number;
  missing: number;
  found: number;
}

export interface RootInfo {
  path: string;
  name: string;
  freeBytes: number;
  totalBytes: number;
}

export interface FileEntry {
  name: string;
  path: string;
  type: "file" | "folder";
  size: number;
  modifiedAt: string;
  extension?: string;
  isMedia: boolean;
  mediaKind?: string;
  libraryId?: string;
}

export interface FileListing {
  root: string;
  rootName: string;
  path: string;
  parent: string;
  entries: FileEntry[];
  breadcrumbs: { name: string; path: string }[];
}

export interface FileSearchResult {
  root: string;
  query: string;
  entries: FileEntry[];
  truncated: boolean;
}

export interface StorageOverview {
  downloadDir: string;
  freeBytes: number;
  totalBytes: number;
  roots: RootInfo[];
  library: {
    totalBytes: number;
    fileCount: number;
    byCategory: { name: string; bytes: number; count: number }[];
    byFormat: { name: string; bytes: number; count: number }[];
    byChannel: { name: string; bytes: number; count: number }[];
  };
}

export interface NotificationsResponse {
  items: Notification[];
  unreadCount: number;
}

export interface SubtitlesResponse {
  items: LibraryFile[];
  total: number;
  trackCount: number;
}

export interface ConfigExport {
  format: string;
  exportedAt: string;
  appVersion: string;
  settings: Settings;
  profiles: DownloadProfile[];
}

export interface CreateBulkResult {
  jobs: Job[];
  errors: { index: number; url?: string; message: string }[];
}

export interface SessionInfo {
  authenticated: boolean;
  expiresAt?: string;
}

export const QUALITY_OPTIONS = ["best", "2160", "1440", "1080", "720", "480", "360"] as const;
export const VIDEO_CONTAINERS = ["mp4", "webm", "mkv", "original"] as const;
export const AUDIO_FORMATS = ["mp3", "m4a", "wav", "flac", "opus", "original"] as const;
export const VIDEO_CODECS = ["any", "h264", "vp9", "av1"] as const;
export const AUDIO_CODECS = ["any", "m4a", "opus"] as const;
