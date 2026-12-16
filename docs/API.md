# HTTP API

Base URL: `http://127.0.0.1:8787/api/v1` (or the loopback port printed at startup and saved in the data directory)

The API is versioned in the path. The daemon reports the API version in `/api/v1/health` and rejects incompatible browser clients rather than guessing.

- All request and response bodies are JSON unless noted.
- Request bodies are size-limited and decoded strictly; unknown fields are rejected for typed endpoints.
- The server is loopback-only. A non-loopback `Host` header is rejected with `403 invalid_host`.
- Requests with a cross-site `Origin` or `Sec-Fetch-Site: cross-site` / `same-site` are rejected with `403 invalid_origin`.
- Browser cookie mutations require `X-Mediapump-CSRF: 1`. The token is a fixed local marker for cross-site request forgery protection, not an authentication credential.
- All API endpoints except `/health` and `/auth/session` require authentication. The web shell at `/` and deep links are served without API auth so the PWA can load and show its offline screen.

## Authentication

### Browser session

```bash
curl -c cookies.txt \
  -H 'X-Mediapump-CSRF: 1' \
  -X POST http://127.0.0.1:8787/api/v1/auth/session
```

The daemon sets a signed `mp_session` cookie with `HttpOnly`, `SameSite=Strict`, `Path=/`, and `Secure` when the request arrives over TLS. The cookie lifetime is 30 days. The daemon owns the signing key in `secrets.json`; it is regenerated only if the private secrets file is recreated.

The browser PWA establishes this session automatically before loading data.

### API bearer token

CLI/script clients can avoid cookies:

```bash
TOKEN="$(./bin/mediapumpd token --data-dir "$HOME/.local/share/mediapump")"
curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8787/api/v1/settings
```

- The token is 64 hex characters, stored with owner-only permissions in the data directory.
- Bearer requests are authenticated by the token and do not need the CSRF header.
- `mediapumpd token` prints the secret. Treat it like a password and do not put it in shared shell history or CI logs.
- An invalid token gets `401 unauthorized`. A valid token takes precedence over a cookie.

### Guard behavior

| Protection | Applies to | Failure |
| --- | --- | --- |
| Loopback bind | Daemon startup | Startup error before the listener starts |
| Host validation | Every route | `403 invalid_host` |
| Origin / Sec-Fetch-Site | Every route with an `Origin` or cross-site fetch metadata | `403 invalid_origin` |
| Session signature/expiry | API group | `401 unauthorized` |
| CSRF marker | Cookie-authenticated non-GET API requests | `403 csrf_failed` |
| Token comparison | Bearer auth | `401 unauthorized` |
| JSON size limits | API handlers | `400` with `invalid_json` or endpoint-specific error |

Do not expose the loopback port through a reverse proxy, tunnel, or port-forward. Remote mode is not enabled in v0.2; see [REMOTE.md](REMOTE.md).

## Error format

Errors use one shape:

```json
{
  "error": {
    "code": "validation_error",
    "message": "concurrent downloads must be between 1 and 16",
    "recommendation": "Optional human guidance",
    "detail": "Optional raw engine or diagnostic detail",
    "retryable": true
  }
}
```

- `code` is stable for UI branching.
- `message` is safe to show to a user.
- `recommendation` is optional next-step guidance.
- `detail` is optional technical detail (for example, a bounded native-engine or FFmpeg excerpt).
- `retryable` is present for failure classifications and download failures.

Common codes: `unauthorized`, `csrf_failed`, `invalid_host`, `invalid_origin`, `validation_error`, `invalid_json`, `not_found`, `conflict`, `invalid_state`, `builtin_profile`, `already_saved`, `invalid_cookie_file`, `cancelled`, `network`, `bot_check`, `drm`, `format_unavailable`, `sidecar_unavailable`, `storage_full`, `engine_missing`, `processing_failed`, and `internal_error`.

## Discovery and health

| Method | Path | Auth | Purpose |
| --- | --- | --- | --- |
| `GET` | `/health` | No | Public liveness, app name, version, API version, uptime. |
| `POST` | `/auth/session` | No; CSRF marker required | Create/renew the browser session cookie. |
| `GET` | `/daemon` | Yes | Version, PID, uptime, directories, token file path, queue stats, access status, security flags, service hint. Never returns secrets. |
| `GET` | `/diagnostics` | Yes | Sanitized diagnostics summary for support. |
| `GET` | `/engine/status` | Yes | Native engine, FFmpeg, and FFprobe details, provider, access status, and requirements. |
| `POST` | `/engine/check` | Yes | Re-run engine, FFmpeg, and FFprobe diagnostics. |
| `GET` | `/events` | Yes | Server-Sent Events stream. |

### `/health` example

```json
{
  "name": "Mediapump",
  "status": "online",
  "uptimeSeconds": 42,
  "version": {
    "name": "Mediapump",
    "version": "0.2.2",
    "commit": "dev",
    "buildDate": "unknown",
    "apiVersion": 1,
    "goVersion": "go1.26.0",
    "platform": "linux/amd64"
  }
}
```

### Server-Sent Events

`GET /api/v1/events` keeps an authenticated streaming connection open. The server sends:

- `event: hello` with `{ "now": "...", "version": "..." }`.
- Named events with an incrementing numeric `id` and JSON data.
- A comment ping every 20 seconds and a `retry: 2000` hint.

Event names currently published by the daemon:

`job.created`, `job.updated`, `job.removed`, `jobs.cleared`, `queue.stats`, `queue.changed`, `library.changed`, `files.changed`, `collections.updated`, `settings.updated`, `profiles.updated`, `playlist.updated`, `channel.updated`, `sync.finished`, `conversion.created`, `conversion.updated`, `engine.status`, `access.updated`, `notification.created`, `notifications.changed`.

Clients should treat payloads as invalidation hints. For example, `job.updated` includes a job snapshot, but the reliable source is a fresh `GET /jobs/{id}`; the PWA re-requests or updates its query cache accordingly.

## Settings and access

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/settings` | Returns `{ "settings": Settings, "access": AccessStatus }`. |
| `PUT` | `/settings` | Validates, normalizes, and saves the complete settings document. Returns the saved envelope. |
| `POST` | `/settings/reset` | Reset settings to defaults while preserving the current download directory, custom profiles, library, playlist/channel records, and history. |
| `GET` | `/access` | Current cookie/access status (no cookie contents). |
| `POST` | `/access/cookies` | Upload a Netscape cookies file. Accepts `multipart/form-data` with field `file` or a raw body. The daemon validates, stores it privately, and switches access mode to `file`. |
| `DELETE` | `/access/cookies` | Delete the stored cookie file. If mode was `file`, mode becomes `none`. |
| `GET` | `/config/export` | Sanitized export of settings and profiles. Access settings are cleared; secrets, cookies, history, and library data are not included. |
| `POST` | `/config/import` | Import a `mediapump.config/v1` export. Validates settings/profiles, forces access mode to `none`, skips built-ins, and de-duplicates profile names. Returns settings, access status, import counts, and warnings. |

Cookie files are never returned to the browser. `/settings` and `/access` expose only presence, size, mode, browser/profile selection, and a safe message.

The `engine.processorPath` field optionally overrides the discovered Rust processor. The `converter.concurrency` field limits parallel studio jobs (1–16). The studio capabilities endpoint is the authoritative way to check which codecs and formats the installed engine can use.

Validation rules are enforced server-side and surfaced as `400 validation_error`. Examples: concurrency 1–16, retries 0–10, retry delay 1–300 seconds, organization tokens from the allowlist, at least one folder token, filename template ending in `.%(ext)s` without path separators, valid rate windows/days/clock values, valid browser/cookie mode, valid profile IDs, valid FFmpeg, FFprobe, and Rust processor paths, processing concurrency 1–16, relative converter output directory, and valid shortcut syntax.

`PUT /settings` returns the normalized stored settings, not necessarily the exact input. Preserve the response as your new draft.

## Profiles

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/profiles` | List built-in and custom profiles: `{ "items": [...] }`. |
| `POST` | `/profiles` | Create a custom profile. Body: name, description, config. |
| `PUT` | `/profiles/{id}` | Update name, description, and config. Built-ins may be edited. |
| `DELETE` | `/profiles/{id}` | Delete a custom profile. Built-ins return `409 builtin_profile`. If the profile is the default, the server selects a replacement. |
| `POST` | `/profiles/{id}/duplicate` | Duplicate a profile with an automatic unique name (or an optional `name`). |

A profile config includes: `audioOnly`, `videoOnly`, `quality`, `container`, `videoCodec`, `audioFormat`, `audioBitrate`, `audioCodec`, `subtitles`, `autoSubtitles`, `embedSubtitles`, `writeSubtitles`, `embedThumbnail`, `embedMetadata`, `writeThumbnail`, `writeInfoJson`, `filenameTemplate`, `destination`, `category`, `organization` (null inherits global rules), and an optional `smart` object:

```json
{
  "enabled": true,
  "maxFilesizeMB": 500,
  "maxHeight": 1080,
  "preferredCodec": "h264",
  "preferredContainer": "mp4"
}
```

An enabled Smart rule needs at least one of `maxFilesizeMB` and `maxHeight`. Empty/null organization on a profile inherits the global folder rules; an explicit empty array is invalid.

## Jobs and queue

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/jobs` | List jobs and queue stats. Query: `status` (comma-separated or `terminal`), `q`, `limit` (default 200, max 500), `offset`, `order` (`queue` or `updated`). |
| `POST` | `/jobs` | Create one job. |
| `POST` | `/jobs/bulk` | Create up to 500 jobs. Returns per-index errors and created jobs. |
| `GET` | `/jobs/{id}` | Get one job. |
| `POST` | `/jobs/{id}/pause` | Pause an active/queued job. |
| `POST` | `/jobs/{id}/resume` | Resume a paused job. |
| `POST` | `/jobs/{id}/cancel` | Cancel a job. |
| `POST` | `/jobs/{id}/retry` | Retry a failed/cancelled job. |
| `POST` | `/jobs/{id}/prioritize` | Move a job to the front of its priority tier. |
| `POST` | `/jobs/{id}/schedule` | Set a scheduled start time and optional priority. |
| `DELETE` | `/jobs/{id}` | Remove a terminal job record. |
| `POST` | `/jobs/reorder` | Reorder queued jobs. Body: `{ "ids": [...] }`. |
| `POST` | `/jobs/clear` | Clear terminal records. Body: `{ "status": "completed" | "failed" | "cancelled" | "" }`. Never deletes files. |
| `POST` | `/queue/pause` | Hold the queue (active jobs continue; no new starts). |
| `POST` | `/queue/resume` | Resume scheduling. |

`GET /jobs` returns:

```json
{
  "items": [ /* Job */ ],
  "stats": {
    "queued": 0,
    "analyzing": 0,
    "downloading": 0,
    "processing": 0,
    "paused": 0,
    "completed": 3,
    "failed": 0,
    "cancelled": 0,
    "active": 0,
    "aggregateSpeed": 0,
    "concurrency": 2,
    "queuePaused": false
  }
}
```

### Job request

`POST /jobs` takes a job request. A complete request has many optional fields; the server fills missing values from the profile/global defaults. The important fields are:

```json
{
  "url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ",
  "videoId": "dQw4w9WgXcQ",
  "title": "Example",
  "uploader": "Example channel",
  "thumbnail": "https://i.ytimg.com/...",
  "duration": 212,
  "profileId": "best-quality",
  "formatId": "137",
  "formatHasVideo": true,
  "formatHasAudio": false,
  "quality": "1080",
  "container": "mp4",
  "videoCodec": "h264",
  "audioFormat": "m4a",
  "audioBitrate": 192,
  "audioCodec": "m4a",
  "subtitles": ["en"],
  "autoSubtitles": false,
  "embedSubtitles": true,
  "writeSubtitles": true,
  "embedThumbnail": false,
  "writeThumbnail": true,
  "embedMetadata": true,
  "writeInfoJson": false,
  "filenameTemplate": "%(title)s [%(id)s].%(ext)s",
  "destination": "",
  "outputRoot": "/home/name/Media",
  "flatOutput": false,
  "organization": ["platform", "channel"],
  "category": "",
  "priority": 0,
  "scheduledAt": "2026-12-16T01:00:00Z",
  "allowDuplicate": true,
  "applyProfile": false
}
```

Notes:

- `applyProfile: true` copies the chosen profile config over the request before resolving defaults. The normal UI review sends explicit choices and uses `applyProfile: false`.
- `outputRoot` is an optional absolute destination folder for this download. `flatOutput` skips organization folder rules while still applying `destination`. The chosen root is stored on the job and on the ingested library file.
- `quality` accepts `best`, `smart`, or a height such as `720`. `smart` requires an enabled Smart rule and the worker re-evaluates against actual formats.
- `container` is `mp4`, `webm`, `mkv`, or `original`; `audioFormat` is `mp3`, `m4a`, `opus`, `wav`, `flac`, or `original`.
- `formatId` must be a safe source-format ID if provided; invalid IDs are rejected rather than interpolated.
- Playlist and channel collection URLs are rejected here. Preview them and queue individual entries.
- A generic/direct URL is accepted only when the daemon runs with `--allow-generic-urls`.

### Progress and terminal fields

Jobs carry `progress`, `speed`, `eta`, `downloadedBytes`, `totalBytes`, `stage`, `attempts`, `maxAttempts`, `startedAt`, `finishedAt`, `outputPath`, `fileId`, `errorCode`, `errorMessage`, `errorDetail`, and `recommendation`. A terminal failure record is durable and appears in Download History. Clearing records does not delete files.

## Analysis

`POST /analyze` with `{ "url": "…", "profileId": "…" }`.

Returns a `MediaInfo`:

- `type`: `video`, `playlist`, or `channel`.
- `platform`: the source label (`YouTube`, `TikTok`, `Instagram`, or the generic host).
- Identity/title/uploader/thumbnail/description/duration/upload date/channel URLs.
- `formats`: source formats with `id`, `ext`, `container`, codecs, dimensions, frame rate, bitrates, size, protocol, note, dynamic range, language, and `hasVideo`/`hasAudio`.
- `subtitles` and `autoCaptions` language lists.
- For video: `downloaded`, `queued`.
- For collections: `entries` with position, duration, upload date, live state, and download/queue state, plus playlist channel metadata and counts.
- Optional `smartPick` with a format ID, label, estimated size, height, conversion note, and explanation.

Supported sources are YouTube videos, playlists, channels, and Shorts; TikTok videos; Instagram video posts and reels; and opt-in direct media or Open Graph pages. Image-only posts and image or mixed carousels return `unsupported_url` with an explanation.

Errors use `422` with a failure code (for example `bot_check`, `drm`, `invalid_url`, `network`, `format_unavailable`). Browsers show the message and recommendation directly.

The `--allow-generic-urls` opt-in flag permits direct media URLs and pages with Open Graph video metadata. The scheme is preserved for generic URLs so loopback and deliberately configured HTTP fixtures work. This is not enabled by default.

## Library and collections

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/library` | List files. Query: `q`, `view` (`favorites`, `recent`, `continue`, `duplicates`), `sort`, `order`, `channel`, `category`, `tag`, `collectionId`, `limit`, `offset`. |
| `GET` | `/library/{id}` | Get one library record. |
| `PATCH` | `/library/{id}` | Update title, description, category, tags, favorite, and `collectionIds`. Watch state uses `/watch`. |
| `DELETE` | `/library/{id}` | Remove a record (`deleteFile` query/flag semantics) with optional file deletion. Destructive UI actions confirm the file deletion path. |
| `POST` | `/library/{id}/watch` | Store playback position and optional watched state. |
| `GET` | `/library/{id}/thumbnail` | Local thumbnail image. |
| `GET` | `/image?url=...` | Allowlisted YouTube, TikTok, or Instagram preview image, cached locally. |
| `GET` | `/library/{id}/stream` | Local media stream with HTTP Range support. Not cached by the service worker. |
| `GET` | `/library/{id}/subtitles/{index}` | Return a sidecar subtitle as `text/vtt`; SRT is converted on the fly. Add `?download=1` for attachment. |
| `DELETE` | `/library/{id}/subtitles/{index}` | Delete the sidecar and update the record. |
| `GET` | `/subtitles` | Files with subtitle tracks plus total file/track counts. |
| `POST` | `/subtitles/scan` | Rescan sidecars. |
| `POST` | `/library/reconcile` | Reconcile library with disk. |
| `GET` | `/collections` | List collections. |
| `POST` | `/collections` | Create a collection. |
| `PUT` | `/collections/{id}` | Rename/edit a collection. |
| `DELETE` | `/collections/{id}` | Delete a collection (files are not deleted). |
| `POST` | `/collections/{id}/files` | Add file IDs. |
| `DELETE` | `/collections/{id}/files` | Remove file IDs. |
| `GET` | `/storage` | Disk totals, free space, managed roots, and library usage by category/format/channel. |

`GET /library` returns `{ items, total, facets: { channels, categories, tags }, limit, offset }`. Library lists accept `limit` up to 500. Missing files remain visible and searchable so they can be repaired or removed.

## Files and storage

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/files/roots` | Managed roots and the configured download directory. |
| `GET` | `/files/list` | List a directory: `root`, `path`. Returns entries and breadcrumbs. |
| `GET` | `/files/search` | Search by `root`, `q`, and optional `ext`. |
| `POST` | `/files/folder` | Create a folder: `{root, path, name}`. |
| `POST` | `/files/rename` | Rename an entry: `{root, path, name}`. |
| `POST` | `/files/move` | Move an entry into a destination folder: `{root, path, destination}`. |
| `POST` | `/files/copy` | Copy an entry into a destination folder; name collisions get a `(copy)` suffix. |
| `POST` | `/files/delete` | Delete selected paths: `{root, paths}`. Always confirmed in the UI. |
| `POST` | `/files/open` | Native action: `{root, path, mode: "open" | "reveal"}`. |

Operations are confined to managed roots. Root paths must be absolute and must be one of the managed roots. Destinations are relative to the root. Traversal, symlink escapes, and unsafe names return `400 validation_error`. Opening through the OS is restricted to known media/subtitle/image extensions and can be disabled in Settings → General. Moving or renaming media attempts to keep library file paths, subtitles, and thumbnails attached; reconciling repairs external changes.

## Playlists and channels

Playlist endpoints:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/playlists` | List saved playlists. |
| `POST` | `/playlists` | Save a playlist by URL (analysis is performed if needed). |
| `GET` | `/playlists/{id}` | Detail with sync runs. |
| `PATCH` | `/playlists/{id}` | Update auto-sync, interval, auto-download-new, and profile. |
| `DELETE` | `/playlists/{id}` | Remove the saved playlist and its local item state; downloaded files stay. |
| `POST` | `/playlists/{id}/sync` | Run a sync now. Optional body controls whether new items are queued. |

Channel endpoints:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/channels` | List monitored channels with latest uploads. |
| `POST` | `/channels` | Add by channel URL, with scheduling, filters, profile, destination, subtitle behavior, auto-download, and notifications. |
| `GET` | `/channels/{id}` | Detail with uploads and check history. |
| `PATCH` | `/channels/{id}` | Update the same settings. |
| `DELETE` | `/channels/{id}` | Stop monitoring; queued/downloaded files are unaffected. |
| `POST` | `/channels/{id}/check` | Run a check now. |

Sync actions return run summaries with new item counts, queued counts, details, and errors. A failed check records its error and surfaces it on the channel/playlist without losing existing state. Existing uploads are recorded on first check; only future/new eligible uploads are auto-downloaded.

## Studio jobs and projects

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/studio/jobs` | List shared studio jobs plus supported target specs. |
| `POST` | `/studio/jobs` | Queue a conversion, image operation, frame extraction, or project export. |
| `GET` | `/studio/jobs/{id}` | Get one job with status, progress, stage, and outputs. |
| `POST` | `/studio/jobs/{id}/pause` | Pause a queued or running job. |
| `POST` | `/studio/jobs/{id}/resume` | Resume a paused job. |
| `POST` | `/studio/jobs/{id}/cancel` | Cancel a queued, running, or paused job. |
| `POST` | `/studio/jobs/{id}/retry` | Retry a failed or cancelled job. |
| `POST` | `/studio/jobs/reorder` | Set queue priority from an ordered list of job IDs. |
| `DELETE` | `/studio/jobs/{id}` | Remove a terminal or paused job record. Outputs remain in the library. |
| `GET` | `/studio/capabilities` | Report the Rust engine and available FFmpeg codecs and formats. |
| `POST` | `/studio/waveform` | Decode a library file’s audio and return normalized peak data. |
| `POST` | `/studio/import` | Import local media with `multipart/form-data` field `files`. Unsupported extensions and failed media probes are rejected. |

`POST /studio/waveform` accepts `{ "fileId": "library-file-id", "samples": 1200 }` and returns `{ "peaks": [0.1, ...], "metadata": { "duration": ..., "sampleRate": ..., "channels": ... } }`. `GET /studio/capabilities` returns `{ "capabilities": { "ffmpeg": "...", "videoCodecs": {...}, "audioCodecs": {...}, "imageFormats": [...], "videoFormats": [...], "audioFormats": [...] } }`. Uploads are capped at 4 GB per file and are copied into the configured download folder under `Studio Imports/<date>/` before library ingest.

Create body:

```json
{
  "operation": "image_edit",
  "fileIds": ["library-file-id"],
  "outputRoot": null,
  "outputDirectory": "Studio/Images",
  "priority": 0,
  "maxAttempts": 3,
  "config": {
    "outputFormat": "webp",
    "quality": 82,
    "width": 1280,
    "texts": [
      { "text": "Caption", "x": 0.05, "y": 0.85, "size": 42, "color": "#ffffff", "font": "sans", "align": "left" }
    ]
  }
}
```

Operations:

| Operation | Inputs | Behavior |
| --- | --- | --- |
| `convert` | One or more library files | Video or audio conversion with target format, preset, codecs, bitrate, resolution, trim, speed, filters, text watermark, subtitles, and audio replacement. |
| `image_edit` | One image | Single image edit, frame, text, watermark, metadata, and format conversion. |
| `image_batch` | One or more images | Apply the same image config to every input. |
| `image_collage` | One or more images | Contact sheet using `columns`, `gap`, `cellSize`, and `background`. |
| `image_gif_frames` | One GIF | Extract individual frames. |
| `extract_frames` | One video or animated GIF | Extract still frames at `fps`, optionally capped by `maxFrames`. |
| `video_export` | Saved video project | Render the project with its clips, tracks, overlays, subtitles, and export settings. |
| `audio_export` | Saved audio project | Mix and encode the project’s audio tracks. |

`outputRoot` is an optional absolute folder for this job. `outputDirectory` is relative to that root (or the configured download folder). Project operations require `projectId` and store the current project document in the job config at creation time. Config is a JSON object whose keys map to the Rust engine request; keys outside a given operation's schema are ignored. Jobs are durable, run under the processing concurrency limit, and publish `conversion.created`, `conversion.updated`, `queue.changed`, and `library.changed` events.

The job record includes `operation`, `inputFiles`, `config`, `outputRoot`, `outputPaths`, `projectId`, `stage`, `priority`, and `attempts` fields in addition to the original conversion columns. `targetFormat` and `targetKind` remain for display and for the compatibility endpoints. Studio retries are manual: use `POST /studio/jobs/{id}/retry`. The stored `maxAttempts` value is a diagnostic ceiling for the queue and does not trigger automatic retries.

### Studio projects

Projects are versioned JSON documents for the Video Editor, Audio Editor, and Image Studio. Save creates version 1; each update creates the next immutable version.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/studio/projects` | List projects. Optional `kind` is `video`, `audio`, or `image`. |
| `POST` | `/studio/projects` | Create a project with `kind`, `name`, and `document`. |
| `GET` | `/studio/projects/{id}` | Get the current project document and version. |
| `PUT` | `/studio/projects/{id}` | Save a new version and return the updated project. The project kind is immutable. |
| `DELETE` | `/studio/projects/{id}` | Delete the project and its version history. |
| `GET` | `/studio/projects/{id}/versions` | List immutable versions, newest first. |
| `GET` | `/studio/projects/{id}/versions/{version}` | Fetch one version document. |

A video project document contains `version`, `title`, `width`, `height`, `fps`, `background`, `clips`, `audioTracks`, `overlays`, and `subtitles`. An audio project contains `version`, `title`, `sampleRate`, `channels`, and `audioTracks`. An image project contains `version`, `mode`, `sourceFileId`, `sourceFileIds`, and `config`. The editors download and import the same JSON directly, and the History dialog restores a version into the editor without changing the source files.

### Image library fields

Library records can include `kind` (`video`, `audio`, or `image`), `sourceFileId`, and `projectId`. Existing image files use the same record type, thumbnails, tags, collections, and reconcile path as video and audio. `GET /library` accepts `kind` as a filter.

## Conversions

The original converter API remains available as a compatibility surface over the shared studio queue. New code should use `/studio/jobs`.

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/conversions` | List conversions plus supported target specs. |
| `POST` | `/conversions` | Queue a conversion. |
| `GET` | `/conversions/{id}` | Get conversion status/progress/output. |
| `POST` | `/conversions/{id}/cancel` | Cancel a queued/running conversion. |
| `POST` | `/conversions/{id}/retry` | Retry a failed/cancelled conversion. |
| `DELETE` | `/conversions/{id}` | Remove a terminal conversion record (output file stays in the library). |

Create body:

```json
{
  "fileId": "library-file-id",
  "targetFormat": "mp4",
  "mode": "balanced",
  "bitrateKbps": 192,
  "maxHeight": 1080,
  "outputDirectory": "Converted"
}
```

- Video targets: `mp4`, `webm`, `mkv`; modes `copy`, `balanced`, `high`, `small` (or empty for balanced). `copy` cannot resize; use a re-encode mode with resolution caps.
- Audio targets: `mp3`, `m4a`, `wav`, `flac`, `opus`; mode is forced to audio.
- `outputDirectory` is relative to the download directory. `bitrateKbps` is 64–320 for lossy formats and ignored for lossless ones. A source must exist in the library and not be missing. Image targets (`jpg`, `jpeg`, `png`, `webp`, `avif`, `bmp`, `tiff`, `ico`) are queued as image edits through the shared studio engine. HEIC, HEIF, and SVG remain library items that can be viewed and organized, but the Image Studio does not accept them as edit sources; the API rejects them with a validation error.
- The response is a conversion record with `status`, `progress`, `speed`, `error`, timestamps, and `outputPath`/`outputFileId` when complete. The same row is visible in `/studio/jobs`, and pause, resume, priority, stage, project, and multi-output fields are available through the studio endpoints.

## Notifications

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/notifications` | List notifications. Query: `unreadOnly`, `limit`. Returns `items` and `unreadCount`. |
| `POST` | `/notifications/read-all` | Mark all read. |
| `POST` | `/notifications/{id}/read` | Mark one read. |
| `DELETE` | `/notifications/{id}` | Delete one. |

Notifications are durable in SQLite. Event-type settings gate creation. Desktop delivery is best effort from the daemon; browser notifications are shown by the app while it is open. Mediapump does not use remote push infrastructure.

## Engine

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/engine/status` | Native engine, FFmpeg, and FFprobe availability, versions, and paths; provider name; access status; requirements. |
| `POST` | `/engine/check` | Re-run diagnostics and return fresh status. |

`provider` is `native`. `diagnostics.engine` reports the in-process extractor as available; `diagnostics.ffmpeg` and `diagnostics.ffprobe` report the external processing tools. `healthy` requires both FFmpeg and FFprobe. Extraction updates ship with Mediapump. There is no separate updater, and `/engine/update` was removed in v0.2.

## Configuration import/export

Export shape:

```json
{
  "format": "mediapump.config/v1",
  "exportedAt": "2026-12-15T12:00:00Z",
  "appVersion": "0.2.2",
  "settings": { "...": "sanitized Settings" },
  "profiles": [ "... built-in and custom DownloadProfile records ..." ]
}
```

Import accepts the same shape. Invalid format/JSON/settings return `400 invalid_config`. Imported profiles with invalid configs are reported as warnings and skipped. Built-in profile records in the file are counted and skipped. Access mode is forced to `none`; cookie files are never part of a config file. Because an import replaces settings, the server revalidates everything and re-checks the default profile.

## Paths, limits, and conventions

- API output paths are absolute local paths (for example job `outputPath`, library `path`). The PWA displays them as local context; do not publish them blindly.
- Binary media endpoints (`stream`, `thumbnail`, subtitle) are not JSON and are not meant to be called with the bearer header from `<video>` elements. They rely on the same-origin session cookie. Script clients can fetch them with a bearer header if needed.
- JSON request limits are endpoint-specific (for example 64 KiB for file rename/delete bodies, 2 MiB for job requests, 6 MiB for config import, 7 MiB for cookie uploads, 4 MiB for settings).
- There is no API for downloading arbitrary remote files as the daemon; conversions and file operations stay within managed media roots.
- API version 1 is intentionally local. A future remote mode would require a separate security review and surface; see [REMOTE.md](REMOTE.md).

## Smoke test

```bash
./bin/mediapumpd serve &
sleep 1
curl -s http://127.0.0.1:8787/api/v1/health

curl -c /tmp/mediapump-cookies.txt \
  -H 'X-Mediapump-CSRF: 1' \
  -X POST http://127.0.0.1:8787/api/v1/auth/session
curl -s -b /tmp/mediapump-cookies.txt http://127.0.0.1:8787/api/v1/settings

TOKEN="$(./bin/mediapumpd token)"
curl -s -H "Authorization: Bearer $TOKEN" 'http://127.0.0.1:8787/api/v1/jobs?limit=5'
```

The repository's gates use the same API for real end-to-end coverage: `node scripts/gates/browser-e2e.mjs` and `node scripts/gates/media-pipeline.mjs`.
