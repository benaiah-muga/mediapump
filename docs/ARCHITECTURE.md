# Architecture

Mediapump is two cooperating programs that ship together:

1. **`mediapumpd`** — a Go daemon that owns durable state, the download queue, media processing, library metadata, the file browser, scheduling, and the HTTP API.
2. **The PWA** — a React application built with Vite and served by the daemon from the same loopback origin. It is a control surface, not the engine.

This split is deliberate. A browser tab can be closed, crash, or run on a device that goes to sleep. A download that survives those events needs a process that does not. Keeping the engine in a local service also lets every part of the product share one SQLite database and one set of filesystem rules.

## Process and deployment model

- One daemon process per data directory, enforced by a file lock (`flock`).
- The daemon binds to loopback (default `127.0.0.1:8765`). Non-loopback bind addresses are rejected.
- The HTTP server and the embedded PWA share one origin. There is no CORS allowlist open to the internet and no separate frontend server in production.
- Long-lived goroutines: queue scheduler and workers, conversion workers, monitor scheduler, health loop, SSE subscribers.
- The browser authenticates with a signed HttpOnly cookie; scripts may use a bearer token from the private data directory.
- A login service can be installed per platform (`mediapumpd install-service`).

```mermaid
flowchart TB
    subgraph Browser["Browser / installed PWA"]
        UI[React shell]
        SW[Service worker\napp-shell cache only]
        UI --> SW
    end

    subgraph Daemon["mediapumpd"]
        HTTP[chi HTTP API + SSE]
        Auth[Session, CSRF, Host & Origin guards]
        Queue[queue.Manager]
        Catalog[catalog.Service]
        Engine[engine.Provider\nYtDlp]
        Selector[selector]
        Organizer[organizer]
        Access[access.Manager]
        Library[library.Service]
        Media[media ffprobe + thumbnails]
        Files[files.Service]
        Convert[convert.Service]
        Monitor[monitor.Service]
        Notify[notify.Service]
        Image[imageproxy.Cache]
        Store[(SQLite via store)]
        Bus[in-process event bus]
    end

    Disk[(download folder)]
    Cache[(tests/cache + thumbnails)]

    UI -->|REST /api/v1| HTTP
    HTTP --> Auth --> Queue
    HTTP --> Library
    HTTP --> Files
    HTTP --> Convert
    HTTP --> Monitor
    HTTP --> Catalog
    HTTP --> Image
    HTTP --> Access
    HTTP --> Store
    Queue --> Engine
    Queue --> Selector
    Queue --> Organizer
    Queue --> Library
    Queue --> Notify
    Catalog --> Engine
    Catalog --> Selector
    Library --> Media
    Library --> Store
    Files --> Store
    Files --> Disk
    Convert --> Disk
    Convert --> Library
    Monitor --> Catalog
    Monitor --> Queue
    Monitor --> Notify
    Image --> Cache
    Engine --> Disk
    Queue --> Store
    HTTP <--> Bus
    Bus -->|SSE| UI
```

## Package map

| Package | Responsibility |
| --- | --- |
| `cmd/mediapumpd` | CLI, flags, loopback validation, single-instance lock, logging setup, signal handling, service installation, wiring and graceful shutdown. |
| `internal/app` | Constructs the services, starts/stops background loops, and exposes the HTTP handler. |
| `internal/httpapi` | chi router, authentication, CSRF, Host/Origin guards, JSON API, SSE, security headers, request size limits, strict JSON decoding, static PWA fallback. |
| `internal/store` | SQLite access (modernc.org/sqlite, pure Go), schema migrations, settings, jobs, profiles, library records, collections, playlists, channels, sync runs, conversions, notifications. |
| `internal/queue` | Job validation and profile/default merging, scheduler loop, concurrency, pause/resume/cancel/retry, reordering, retry backoff with jitter, progress throttling, library ingest, notifications, recovery. |
| `internal/engine` | Provider interface and yt-dlp implementation: analysis (`-J`), download, progress parsing, raw info parsing, diagnostics, update check, tool resolution. |
| `internal/selector` | Format selectors, audio-only behavior, post-processing flags, quality parsing, explicit format-ID validation, and Smart Quality evaluation. |
| `internal/organizer` | Portable safe folder segments, filename template ID injection, destination path resolution, containment checks. |
| `internal/access` | Cookie validation/storage, cookie argument construction, failure classification, safe recommendations, status. |
| `internal/catalog` | Analysis entry point for videos, playlists, and channels; download-state annotations; smart picks. |
| `internal/library` | Ingest downloads and conversions, ffprobe metadata, thumbnails, subtitles, fingerprints, reconciliation, filesystem-to-library sync. |
| `internal/media` | FFprobe parsing, fingerprints, thumbnail extraction, format labels, native metadata fields. |
| `internal/files` | Managed-root discovery, guarded list/search, folder create/rename/move/copy/delete, native open/reveal, symlink confinement, library path sync. |
| `internal/convert` | Persistent FFmpeg conversion queue, modes/targets, progress, cancel/retry, output ingest, cleanup. |
| `internal/monitor` | Saved playlist sync, channel checks, filtering, auto-download, scheduling, history, notifications. |
| `internal/notify` | Persisted in-app notifications, unread counts, setting gates, best-effort native desktop notifications. |
| `internal/imageproxy` | Allowlisted YouTube image fetch with disk cache. |
| `internal/security` | API token/session key storage, signed session values, bearer parsing, loopback-host detection, origin comparison. |
| `internal/config` | Defaults, validation/normalization, paths, built-in profiles, sanitized export. |
| `internal/webui` | Embedded PWA (`go:embed`), SPA fallback, cache policy for generated assets. |
| `internal/svcmgr` | Login service generation: systemd user unit, LaunchAgent, Windows Task Scheduler. |
| `internal/logging` | stderr plus rotating structured JSON logs. |
| `internal/events` | In-process event bus fan-out to SSE clients. |
| `internal/version` | Version/commit/date injection via ldflags. |

## Request lifecycle

### Analysis

1. PWA sends `POST /api/v1/analyze` with a URL and optional profile ID.
2. `catalog.Service` calls `urlinfo.DetectWith` to recognize and normalize the link. YouTube links are canonicalized; non-YouTube links require `--allow-generic-urls`.
3. Cookie arguments are built from the current access settings.
4. yt-dlp runs with a bounded context (120 seconds) and `-J`, with `--flat-playlist` for playlists/channels.
5. Raw JSON is normalized into formats, playlist entries, subtitles, and other metadata.
6. The store annotates download/queue state. The profile's Smart rule, if enabled, evaluates formats and attaches a recommendation.
7. The PWA renders any of three review forms: video, playlist/channel, or a mixed list.

### Queue intake

`queue.Manager.Create`:

1. Re-validates the URL (preventing playlist/channel URLs from being queued directly).
2. Loads settings and the selected (or default) profile.
3. Optionally applies profile values (`applyProfile`). The review UI usually sends an explicit request instead.
4. Fills unset values from the profile and then global defaults.
5. Validates smart rules, scheduling, duplicate policy, container/codec/quality combinations, and input bounds.
6. Creates a `queued` job in SQLite and triggers the scheduler.

The job request is a **snapshot** stored with the job. Editing settings or profiles later does not rewrite already-queued work.

### Scheduling and worker lifecycle

- The scheduler loop wakes on a trigger, every second, or shutdown.
- It checks whether the download window allows new starts, whether the queue is paused, and how many concurrent slots remain.
- It pulls runnable jobs ordered by priority and queue order, respecting scheduled start times and the download window.
- A worker moves the job through `analyzing` → `downloading` → `processing` when those phases occur, with guarded SQL transitions.
- Downloads are cancellable through a context; child process groups are stopped on pause, cancel, or daemon shutdown.
- On success: the output path is checked to be inside the resolved destination, the library ingests the file, the job is marked complete with its file ID, SSE events fire, and a notification may be created.
- On failure: the access classifier assigns a stable code, a human message, and a remedy. Retryable failures with attempts remaining are scheduled with exponential backoff and jitter. Non-retryable failures become `failed`, `cancelled`, or a recovered state as appropriate.
- Attempts, error details, downloaded bytes, progress, and stage are persisted so an interrupted daemon can recover queued work.

Pause and cancel use guarded state transitions. This is why a racing worker cannot overwrite a user's pause or cancellation; stale completions are accepted or rejected based on the durable state.

### State machines (summary)

- **Jobs:** `queued` → `analyzing` → `downloading` → `processing` → `completed`, with branches to `paused`, `failed`, `cancelled`, and retry rescheduling. `paused` can resume to queued/working depending on the durable store logic. Some short jobs can go straight to completed.
- **Conversions:** `queued` → `running` → `completed`, with `failed`, `cancelled`, and retry paths.
- **Channels/playlists:** scheduled checks create sync runs; syncing records new items and optionally queues them based on per-item state.

## Persistence

SQLite is the single source of durable app state. JSON columns hold structured sub-values (for example, subtitle descriptors, job requests, organization tokens).

| Table | Contents |
| --- | --- |
| `settings` | The complete `Settings` document. |
| `profiles` | Built-in and custom download profiles, with the profile config JSON. |
| `jobs` | Requests, state, progress, attempts, errors, timestamps, output paths, optional file IDs. |
| `library_files` | Media records, probe metadata, paths, fingerprint, subtitle JSON, tags, favorites, watch state. |
| `collections`, `collection_files` | User collections and membership. |
| `playlists`, `playlist_items` | Saved playlists and local item state. |
| `channels`, `channel_videos` | Monitored channels and detected uploads. |
| `sync_runs` | Playlist/channel check history shared by both. |
| `conversions` | Conversion requests and their state. |
| `notifications` | Durable in-app notifications and read state. |
| `schema_migrations` | Applied schema versions. |

Migrations are applied inside a transaction. The current schema is version 1.

Media files remain plain files in managed folders; SQLite records point to them. Nothing is copied into a proprietary database. Removing a library record leaves the file unless the user explicitly deletes the file.

## Downloads: engine, selection, and naming

### Provider boundary

`engine.Provider` is intentionally small:

- `Analyze`
- `Download`
- `Diagnostics`
- `Update`

The current implementation shells out to yt-dlp with argument arrays. A future provider could adapt another extractor without changing queue or API semantics. The engine wrapper owns parsing of raw JSON, progress line prefixes, post-move path capture, sidecar discovery, diagnostics, and cancellation.

### Format selection

`selector.Build` converts a resolved job request into:

- A yt-dlp `--format` selector with codec/ext/height filters and fallbacks.
- Post-processing flags for merging, remuxing, audio extraction, bitrate, metadata, thumbnails, and subtitles.

Key rules:

- Explicit format IDs are validated against a restricted character set and inserted only after validation. They cannot inject selector syntax.
- Video+audio uses fallback chains from preferred codec/container down to any best video + best audio and final muxed fallbacks.
- Audio-only selects best audio, applies extraction when requested, and uses bitrate only for lossy encoders.
- The queue records both the resolved request and the output path, and verifies the result stays within the configured destination.

### Smart Quality

Smart rules are evaluated twice:

1. In the catalog/API so the UI can show a recommendation and size estimate.
2. In the worker at download time, when the real available formats are known.

The client mirror is advisory. The worker's evaluation is authoritative. The evaluation considers only video formats, ignores storyboards, pairs the best audio-only source when needed, filters by height and known file size, and prefers the rule's codec/container when choosing among eligible candidates. If nothing fits, it selects the smallest viable fallback and reports `UnderCap=false` rather than silently pretending the constraints were met.

### Naming and destinations

- Folder tokens are validated against an allowlist: `platform`, `channel`, `playlist`, `category`, `date`, `format`.
- Folder names are sanitized for Windows, macOS, and Linux (reserved device names, illegal separators, trailing dots/spaces, length).
- Filenames always include the stable video ID; templates without it receive a `[%(id)s]` suffix.
- The destination directory is resolved inside the download root. Paths are required to stay within it, including after cleaning.
- Per-profile destinations and channel destinations are validated as portable relative folders. Profiles with no organization inherit the global folder rules.

## Access and reliability

`internal/access` is the "Adaptive Access & Reliability Manager" in code terms:

- Cookie sources are `none`, legitimate browser-cookie import, or an uploaded Netscape `cookies.txt`.
- Uploaded cookies are validated (basic Netscape shape), size-limited, saved atomically with owner-only permissions, and never included in config exports or API payloads (only status and path metadata are exposed).
- Failures are classified into stable codes such as `bot_check`, `rate_limited`, `cookie_error`, `drm`, `engine_missing`, `processing_failed`, `storage_full`, and `network`.
- Each classification carries a message and recommendation. The recommendations are intentionally legitimate: sign in with your own browser, use cookies you're entitled to, lower concurrency, update tools, choose another format, or stop.
- There is no CAPTCHA-solving, DRM-bypass, client-spoofing, or protection-evasion code path.

Screens and jobs surface these classifications instead of raw yt-dlp dumps. Raw details remain available behind a disclosure/details area for debugging.

## Library and files

### Ingest

A finished download or conversion is probed with FFprobe, tagged with source metadata, fingerprinted, and marked with managed root + path. Thumbnail generation uses FFmpeg. Subtitle sidecars are discovered and recorded. Duplicate/date/channel facets are derived from library records.

### Reconcile

Reconcile walks managed roots, compares existing records, imports new media, updates moved path metadata, detects missing files, and reports a summary. The file browser attempts to keep library paths and sidecars in sync during moves/renames; reconcile exists as a repair path for external changes.

### File browser guards

- Only roots derived from the configured download directory and library roots are allowed.
- Relative paths are resolved with `SafeJoin`; cleaned paths must stay within the root.
- Symlink containment is checked for the target and deepest existing parent.
- Names reject path separators, reserved Windows names, control characters, and trailing periods/spaces.
- Native open is limited to known media, subtitle, and image extensions; reveal is a separate explicit mode.
- Destructive actions require an explicit API call and UI confirmation. There is no recursive delete of unrelated paths.

### Playback

`GET /api/v1/library/{id}/stream` serves the local media file with Range support. The player element uses the browser's native controls. Subtitle sidecars are served as VTT-compatible responses and can be selected in the player. Missing files, unsupported codecs, and containers are explained with fallbacks rather than a blank player.

## Conversion

The converter accepts only library files that still exist. It validates the target, mode, bitrate, and height cap, then queues an FFmpeg job. Video modes:

- `copy`: container remux where possible.
- `balanced`, `high`, `small`: re-encode choices with height caps.
- Audio targets: lossy extraction with bitrate or lossless FLAC/WAV.

Progress is parsed from FFmpeg output and pushed through SSE. The output is ingested into the library and linked from the conversion. Pausing/cancellation and retries operate on the same durable conversion record.

## Playlists and channels

- A playlist is saved with a stable URL, metadata snapshot, profile, interval, auto-sync, and auto-download-new settings.
- Sync compares saved items with current metadata, records new items, updates ordering/state, and can queue only newly discovered, not-yet-downloaded items.
- Channel checks discover uploads, apply optional Shorts/duration filters, record all detected videos, and optionally queue eligible new uploads. Existing uploads are recorded without auto-queueing.
- Schedules are checked by the monitor loop while the daemon runs.
- Sync runs persist counts, status, trigger, and error details.
- Manual downloads from a channel view use the same job path and profile machinery.

## The PWA

### Caching and offline shell

- Vite builds to `internal/webui/dist`; the Go daemon embeds it.
- The service worker precaches the app shell, fonts, icons, and styles. It is configured with `navigateFallback: /index.html` and a denylist for `/api/`.
- No API response, media stream, subtitle, thumbnail, or image-proxy response is cached by the service worker.
- When the daemon is unreachable, the cached shell still loads and shows a recovery screen with loopback/reconnect guidance. Queued work and history remain in the daemon's database.
- Update behavior is prompt-based: a new service worker signals the page, and the user chooses **Reload**. The app does not silently swap the UI mid-session.

### Installation

Installation is browser-controlled. The UI explains the browser's own install action and does not use `beforeinstallprompt`, a custom install prompt, or APIs the guidance considers inappropriate for cross-browser install UX. The manifest includes name, icons, standalone display, theme colors, and app shortcuts.

### Security in the browser

- Session cookies are HttpOnly, SameSite=Strict, and Secure when HTTPS is present.
- Cookie-authenticated mutations require `X-Mediapump-CSRF: 1`. Bearer-token (`Authorization`) requests from scripts do not rely on cookies and therefore do not need the marker.
- CSP restricts scripts, styles, images, media, fonts, workers, and frames. The only inline style permission is the minimum Radix/UI inline style usage; fonts are self-hosted assets.
- `Permissions-Policy` disables camera, microphone, geolocation, payment, USB, serial, Bluetooth, local-network, and loopback-network APIs.
- The image proxy only accepts allowlisted YouTube image hosts, preventing SSRF through arbitrary remote image URLs.

## Security boundaries and threat model

**What Mediapump protects against**

- Other websites making authenticated requests through the user's browser: blocked by Host/Origin/Sec-Fetch-Site checks, SameSite cookies, and the CSRF marker.
- DNS rebinding: Host header must be loopback.
- Path traversal from URL-derived or file-browser input: validated and contained.
- Injection through yt-dlp format IDs, filenames, language tags, or URLs: restricted syntax and argument arrays, not shells.
- Accidental secret disclosure through config export: exports are sanitized.
- Cookie leakage to the browser: only status metadata is returned; content is passed to yt-dlp from the private data directory.

**What it does not protect against**

- A malicious process or user with the same OS account can read the data directory, run the daemon's token command, or access downloaded files. Loopback is not an OS sandbox.
- A compromised yt-dlp or FFmpeg binary is trusted as part of the installation. Use trusted releases.
- The daemon is not designed to face the public internet. Remote mode is deliberately disabled and discussed in [REMOTE.md](REMOTE.md).
- Downloaded media is untrusted input for the browser's media stack. The app avoids executing media metadata as script and treats titles/descriptions as text.

## Failure and recovery

- On startup, interrupted jobs and conversions are recovered to a runnable state.
- Jobs that cannot be retried keep their durable failure state and are visible in history.
- If the daemon is down, the PWA shows connectivity state and reconnects with jittered backoff. Cached data remains visible where possible.
- Disk-full, unavailable tools, missing cookie files, invalid settings, and malformed input are mapped to actionable errors.
- The daemon exposes `/api/v1/diagnostics` and `/api/v1/daemon` for support and smoke tests.

## Design decisions and tradeoffs

- **SQLite + files:** simple backup, no proprietary library format, easy to re-index. The tradeoff is that external file moves need reconcile.
- **Single-loopback origin:** removes CORS complexity and makes the security model testable. The tradeoff is that remote access is not available yet.
- **Go daemon + browser UI:** separate lifecycles and durable background processing. The tradeoff is more moving parts than a pure client-side downloader.
- **SSE over polling:** progress feels immediate and is cheap to fan out. The tradeoff is that the client must handle reconnect and health fallbacks, which it does.
- **Provider interface:** yt-dlp is isolated behind a small contract. The tradeoff is that engine-specific diagnostics still need careful classification.
- **Prompt updates, no silent reload:** avoids interrupting work; the tradeoff is that users must accept updates.

For API details, see [API.md](API.md). For the local development loop and tests, see [DEVELOPMENT.md](DEVELOPMENT.md).
