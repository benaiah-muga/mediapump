# Mediapump

**Bring it down. Keep it yours.**

A local-first YouTube downloader, media manager, and FFmpeg converter with a persistent Go daemon and an installable Progressive Web App.

[![CI](https://github.com/benaiah/mediapump/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/benaiah/mediapump/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-D6A756.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-0A0C0F.svg?logo=go&logoColor=white)](https://go.dev)
[![Installable PWA](https://img.shields.io/badge/PWA-installable-D6A756.svg)](docs/SETUP.md#install-the-app)

<p align="center">
  <img src="docs/screenshots/overview.png" alt="Mediapump overview with a URL composer, live throughput gauge, queue summary, and recently added media" width="100%">
</p>

Mediapump is not a browser tab that holds your queue hostage. It is a durable local service plus a polished control surface:

- Paste one or many links, inspect formats, subtitles, and destinations, then queue them.
- The daemon downloads, merges, retries, organizes, tags, and records everything in SQLite.
- Close the browser and the queue keeps running. Restart the machine and unfinished work resumes.
- Bring the finished media back into the app: play it, search it, favorite it, tag it, put it in collections, attach subtitles, or convert it.
- Automate playlists and channels. Follow creators, filter by duration, ignore Shorts, embed or save subtitles, and only download the new stuff.
- Everything stays on your machine. No Mediapump account, no telemetry, no cloud library, no bundled analytics.

> Screenshots use generated local fixtures. Mediapump supports public YouTube content. It does not bypass DRM, solve CAPTCHAs, or evade platform checks.

## Contents

- [Highlights](#highlights)
- [See it](#see-it)
- [How it works](#how-it-works)
- [Quick start](#quick-start)
- [Use the installed app](#use-the-installed-app)
- [Keep the daemon running](#keep-the-daemon-running)
- [Configuration and data](#configuration-and-data)
- [Testing and release gates](#testing-and-release-gates)
- [Security and responsible use](#security-and-responsible-use)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [License](#license)

## Highlights

### Intake that respects your decisions

The URL composer accepts videos, Shorts, playlists, channels, and several links at once. Every link goes through a review step before it reaches the queue. You can choose an exact source format, set a quality cap, switch to audio-only, pick a container and codec preferences, embed or save subtitles, set naming and destination, and optionally schedule the download.

- Multi-link review with independent analysis, retry, and a clear failure explanation per link.
- Format labels built from real source metadata: resolution, container, video codec, audio codec, and size.
- Smart Quality: a per-profile rule such as "highest quality under 500 MB and 1080p, preferring H.264 in MP4". The daemon re-evaluates the rule at download time, so queued work always uses the real available streams.
- Subtitle language selection plus embed/save controls.
- Scheduled start times and job priorities.

### A queue built for interruptions

- Persistent jobs, attempts, progress, errors, and queue order live in SQLite.
- Concurrency limits, pause/resume, per-job pause/cancel/retry/prioritize, queue reordering, and scheduled starts.
- Exponential backoff with jitter for transient network and rate-limit failures.
- Plain-language failure classes — sign-in check, cookies, rate limit, unavailable format, DRM, processing, storage full, engine missing — each with a legitimate next step.
- Server-Sent Events push live progress, stats, and library changes to every open client. The UI also polls health and recovers its connection automatically.
- Unfinished work is recovered after a daemon restart; completed records can be cleared without touching files.

### A media library, not just a download folder

- SQLite-backed library records with ffprobe metadata: duration, dimensions, frame rate, codecs, container, size, and fingerprint.
- Thumbnails, watch progress, favorites, tags, categories, collections, duplicates, and missing-file detection.
- Built-in player with playback-speed control, subtitle-track selection, and resume position. Native Range streaming means no full-file download is required.
- Reconcile the library with disk after external moves, renames, or manual copies.
- Import existing media from managed folders and scan for `.vtt` / `.srt` sidecars.
- Playback fallback for unsupported browser codecs with one-click conversion or opening in the system player.

### Tools that stay in the loop

- **Converter:** FFmpeg-backed MP4, WebM, MKV, MP3, M4A, WAV, FLAC, and Opus targets. Copy/remux, balanced, high-quality, and small-size modes; audio bitrate and height caps; persistent queue; converted files land back in the library.
- **Playlists:** Save a playlist, review its items, configure automatic checks and automatic new-item downloads, inspect sync history, and manually trigger a sync.
- **Channels:** Monitor uploads, ignore Shorts, filter by duration, apply channel-specific subtitle behavior, queue detected uploads manually, and track check history.
- **Subtitles:** List discovered subtitle sidecars, download them directly, or remove them from disk and the library record.
- **Download history:** Durable record of completed, failed, and cancelled jobs with search and status filters.
- **Storage and files:** Disk usage, library usage by format/category, a guarded file browser, safe rename/move/copy/delete, open/reveal actions, and library reconciliation.
- **Diagnostics:** yt-dlp / FFmpeg / FFprobe availability and versions, update checks, recent failure patterns, access status, and daemon health.

### Profiles, automation, and thoughtful defaults

- Six built-in profiles — Best quality, Mobile, Audio only, Archive, Small size, Subtitles — can be edited and duplicated.
- Custom profiles control quality, container, codecs, audio bitrate, subtitle handling, post-processing, naming templates, destination subfolders, and Smart Quality rules.
- Global organization rules compose folders from platform, channel, category, playlist, date, and format. Naming templates always receive a stable video ID suffix.
- Bandwidth caps and time-window rate limits, plus a download window that controls when new jobs may start.
- Per-event notification choices for desktop and browser delivery.
- Settings import/export, sanitized so cookies, tokens, and secrets never leave the machine.
- Configurable keyboard shortcuts for the command palette, URL composer, and queue hold/resume, plus fast `G` + letter page chords.

### Local-first by architecture

- The Go daemon (`mediapumpd`) is the source of truth. The PWA is a control surface served from the same loopback origin as the API.
- The service worker caches the app shell for offline launch; it never caches API responses or media.
- yt-dlp is invoked with argument arrays (no shell). FFmpeg/FFprobe run with bounded contexts and process-group cancellation. Paths and format IDs are validated.
- Cookie access is legitimate session reuse only. There is no CAPTCHA solving, DRM circumvention, or protection-evasion logic anywhere in the project.
- The daemon binds to loopback, validates the Host header, rejects cross-site API requests, signs HttpOnly/SameSite=Strict browser sessions, and uses a persistent private bearer token for scripted access.

## See it

| Library | Player |
| --- | --- |
| ![Library grid with search, filters, and favorite controls](docs/screenshots/library.png) | ![Library detail dialog with a browser player, metadata, tags, and collection controls](docs/screenshots/library-detail.png) |

| Converter | Settings |
| --- | --- |
| ![Converter form and recent conversions](docs/screenshots/converter.png) | ![Settings page with theme and browser integration](docs/screenshots/settings.png) |

<p align="center">
  <img src="docs/screenshots/mobile-overview.png" alt="Mediapump on a phone-sized viewport" width="320">
</p>

The interface uses a dark-first graphite and brass palette, Bricolage Grotesque for display type, Instrument Sans for body copy, and JetBrains Mono for data. The pump gauge in the overview is the signature instrument for live throughput. All fonts and icons are self-hosted; the app makes no font, analytics, or image requests to third parties in the browser. Thumbnails from YouTube are fetched through the daemon's allowlisted image proxy and cached locally.

## How it works

```mermaid
flowchart LR
    User[Browser / installed PWA] -->|REST + SSE over loopback| API[Go HTTP API]
    API --> Queue[Queue manager]
    API --> Library[Library service]
    API --> Monitor[Playlist & channel monitor]
    API --> Convert[FFmpeg conversion queue]
    API --> Files[Guarded file service]
    API --> Notify[Notifications]
    Queue --> Provider[yt-dlp provider]
    Queue --> Library
    Convert --> FFmpeg[FFmpeg / FFprobe]
    Library --> SQLite[(SQLite)]
    Queue --> SQLite
    Monitor --> SQLite
    Convert --> SQLite
    Provider --> Disk[(Download folder)]
    Convert --> Disk
    Files --> Disk
    SQLite --> API
    API -->|SSE events| User
```

The browser and API share one origin. The service worker serves the app shell when the daemon is unreachable, so the window can explain how to restart the daemon instead of showing a browser error. Actual downloads, file access, and scheduling always require the daemon.

Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the component map, data flow, queue lifecycle, Smart Quality ordering, security boundaries, and persistence model.

## Quick start

### Prerequisites

| Tool | Version | Notes |
| --- | --- | --- |
| Go | 1.26+ | Builds the daemon. The module currently targets Go 1.26. |
| Node.js | 24+ | Builds the PWA. `pnpm` 11.x is expected. |
| pnpm | 11.9+ | `corepack enable pnpm` is one way to get it. |
| yt-dlp | Current release | Extraction and downloads. Prefer a pip/pipx install or the standalone binary. |
| FFmpeg + FFprobe | 4.x+ | Merging, audio extraction, subtitles, thumbnails, and conversions. |
| Chromium-based browser or Safari/Firefox | Current | The PWA install experience is browser-controlled. |

> If your only yt-dlp is a snap package, its private `/tmp` can break files and cookie files under Mediapump's data directory. Use a pip/pipx install instead and optionally set `MEDIAPUMP_YTDLP_PATH` to that executable. See [docs/SETUP.md](docs/SETUP.md#troubleshooting).

### Build and run from source

```bash
git clone https://github.com/benaiah/mediapump.git
cd mediapump

# 1. Build the installable PWA into internal/webui/dist
cd web
pnpm install
pnpm build
cd ..

# 2. Build the daemon with the PWA embedded
go build -o bin/mediapumpd ./cmd/mediapumpd

# 3. Start it and open the app
./bin/mediapumpd serve --open
```

The daemon creates its private data directory and a download folder on first run, seeds built-in profiles, and serves the app at **http://127.0.0.1:8765**.

If yt-dlp lives somewhere special:

```bash
MEDIAPUMP_YTDLP_PATH="$HOME/.local/bin/yt-dlp" ./bin/mediapumpd serve --open
```

The Makefile wraps the common steps:

```bash
make install-web  # first time: install PWA dependencies
make build        # build PWA, then build daemon
make run          # run the daemon on 127.0.0.1:8765
make test         # go test ./... and web unit tests
make gates        # run every release gate in scripts/gates
```

`make build` deliberately builds the PWA before the daemon. The daemon embeds `internal/webui/dist` with `go:embed`; building Go first can embed an older shell.

### First run

1. Open **http://127.0.0.1:8765**.
2. Paste a YouTube link into the overview composer and press **Enter** or **Review**.
3. Choose a profile, tune formats, subtitles, and destination, then add the job to the queue.
4. Watch progress in Downloads. Finished media appears in the Media Library.
5. Open **Install app** for browser-native install instructions.

The daemon's API token lives in the private data directory and can be printed with `mediapumpd token`. Treat it like a password. Browser clients use a signed HttpOnly session cookie; scripts can use the bearer token.

### Useful commands

```bash
./bin/mediapumpd serve --open                      # run the daemon
./bin/mediapumpd doctor                            # inspect folders, tools, and port
./bin/mediapumpd version                           # build identity and API version
./bin/mediapumpd token                             # print the API bearer token
./bin/mediapumpd install-service                   # autostart at login
./bin/mediapumpd uninstall-service                 # remove autostart
```

The full prerequisite, platform, service, development, and troubleshooting guide is in [docs/SETUP.md](docs/SETUP.md).

## Use the installed app

Mediapump is an installable PWA, and installation is intentionally browser-native.

- Open Mediapump in Chrome, Edge, or another Chromium-based browser and use the install icon in the address bar or the browser menu's **Install app** action. In Safari, use **File → Add to Dock**. In Firefox, use the app/site installation options exposed by your version and platform.
- The **Install app** button inside Mediapump explains the steps for your browser. It does not call the legacy `beforeinstallprompt` event, show a custom prompt, or pretend that a web page can install itself. The browser decides.
- Once installed, the app opens in a standalone window, appears in your OS application launcher, and receives updates through the service worker with an explicit **Reload** prompt.
- The installed app is **not** the download engine. The daemon must be running. If it isn't, the shell opens to a helpful offline screen explaining how to start it.
- Mediapump does not have a system tray icon in v0.1. "Closing the app" closes the window; closing the daemon (or logging out when it isn't registered as a login service) stops background work.

More detail: [docs/SETUP.md](docs/SETUP.md#install-the-app).

## Keep the daemon running

The daemon is designed to outlive the browser window. Register it as a login service so playlists, channel checks, schedules, and queued jobs continue after a restart.

```bash
./bin/mediapumpd install-service
```

- **Linux:** systemd user unit. It starts with your user session. You can inspect it with `systemctl --user status mediapumpd`.
- **macOS:** LaunchAgent in your user's `LaunchAgents` directory.
- **Windows:** a per-user sign-in task created through Task Scheduler.

The installer records the binary path, data directory, and loopback address. If you move the binary or data directory, run `uninstall-service` and then `install-service` again. `mediapumpd doctor` reports what the daemon can see, including tool paths and data-directory permissions.

## Configuration and data

Mediapump stores its private state outside the repo:

| Platform | Default data directory | Default download directory |
| --- | --- | --- |
| Linux | `~/.local/share/mediapump` (`XDG_DATA_HOME` wins) | `~/Downloads/Mediapump` (`XDG_DOWNLOAD_DIR` wins) |
| macOS | `~/Library/Application Support/Mediapump` | `~/Downloads/Mediapump` |
| Windows | `%LOCALAPPDATA%\Mediapump` | `%USERPROFILE%\Downloads\Mediapump` |

Override with `--data-dir` / `--download-dir`, or `MEDIAPUMP_DATA_DIR` / `MEDIAPUMP_DOWNLOAD_DIR`. The data directory holds `mediapump.db` (SQLite), logs, thumbnails, the image cache, `secrets.json`, and an uploaded cookie file if present.

Settings include:

- Download directory, organization folders, filename template, concurrency, retry policy, default profile, and subtitle/artwork/metadata defaults.
- Bandwidth cap, rate windows, and a start-only download window.
- Per-event notification settings for desktop and browser delivery.
- Access mode (`none`, browser cookies, or an uploaded cookies.txt), browser and profile name.
- yt-dlp, FFmpeg, and FFprobe paths.
- Converter defaults and keyboard shortcuts.

**Exporting** settings produces sanitized JSON — settings and profiles only, never cookies, tokens, session material, or history. **Importing** validates the file server-side, strips access credentials, keeps built-ins, and de-duplicates custom profile names. **Reset all settings** restores defaults but keeps the current download folder, custom profiles, files, library, playlists, channel history, and download history.

## Testing and release gates

The project uses five explicit release gates. Their definitions and current evidence are in [GATES.md](GATES.md).

```bash
node scripts/gates/go-quality.mjs       # go vet, tests, build
node scripts/gates/web-quality.mjs      # typecheck, unit tests, lint, production build
node scripts/gates/media-pipeline.mjs   # real yt-dlp download + FFmpeg conversion on local fixtures
node scripts/gates/browser-e2e.mjs      # production PWA, browser flow, API guards, axe scan
node scripts/gates/repo-hygiene.mjs     # docs, community files, PWA assets, metadata
```

The gates are designed to be runnable on a developer machine without a YouTube account or internet media source. The media and browser gates:

1. Build a real local MP4 fixture with FFmpeg.
2. Serve it from a loopback fixture server.
3. Run the daemon with `--allow-generic-urls` so the production yt-dlp provider can fetch it.
4. Queue, download, ingest, and convert it through the same API the UI uses.
5. Verify output files with ffprobe.
6. For the browser gate, launch Chrome through Playwright, verify installability metadata and the service worker, complete a download from the composer to the library, and run axe over the main view.

Go tests cover URL recognition and normalization, format selection and Smart Quality, safe path organization, access-failure classification, cookie validation, settings/profile validation, CSRF/auth/host/origin guards, cookie upload/sanitization, config import, safe file operations, and queue API behavior. Frontend tests cover byte/time formatting, link extraction, and the client Smart Quality mirror.

CI configuration is in [.github/workflows/ci.yml](.github/workflows/ci.yml). It runs the gates on Linux with Chrome, FFmpeg, and a pip-installed yt-dlp. See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for the local development loop and how to add tests.

## Security and responsible use

- **Local by default.** The daemon refuses non-loopback bind addresses. It validates the `Host` header against DNS rebinding, rejects cross-origin API requests and `Sec-Fetch-Site: cross-site`/`same-site` API calls, signs browser sessions with HttpOnly/SameSite=Strict cookies, requires a local request marker for cookie-authenticated mutations, and keeps bearer tokens in an owner-only file.
- **No evasion.** Mediapump does not solve CAPTCHAs, bypass DRM or paywalls, or evade platform checks. Cookies are passed to yt-dlp only for access you legitimately have in a signed-in browser. Unsupported cases fail clearly and never silently degrade into bypass behavior.
- **No shell interpolation.** yt-dlp, FFmpeg, and FFprobe receive argument arrays. Format IDs, paths, filenames, subdirectory destinations, and organization tokens are validated. Cookies and secrets are not served to the browser.
- **Guarded file browser.** Operations are confined to managed folders after symlink and traversal checks. Native open is restricted to media, subtitle, and image extensions; reveal is a separate explicit action.
- **CSP and service worker scope.** The daemon serves a strict CSP. The app shell is precached; API, media, thumbnail, and image-proxy responses are not cached by the service worker. The image proxy only fetches allowlisted YouTube image hosts.
- **Remote mode is not enabled.** `127.0.0.1` is the supported deployment. Do not port-forward the daemon. [docs/REMOTE.md](docs/REMOTE.md) describes what a future TLS remote mode would require.

Please report security issues privately — see [SECURITY.md](SECURITY.md). You are responsible for complying with the terms of any service you use and with the rights of content owners.

## Documentation

- [SETUP.md](docs/SETUP.md) — prerequisites, per-platform setup, running as a service, PWA installation, and troubleshooting.
- [ARCHITECTURE.md](docs/ARCHITECTURE.md) — components, data flow, persistence, queue/Smart Quality behavior, access handling, and security boundaries.
- [API.md](docs/API.md) — authenticated REST API, CSRF model, SSE events, error format, and examples.
- [DEVELOPMENT.md](docs/DEVELOPMENT.md) — local dev loop, project layout, testing, gates, and contribution recipes.
- [REMOTE.md](docs/REMOTE.md) — why remote access is off and what it would take to do safely.
- [SECURITY.md](SECURITY.md) — reporting and the security model.
- [CHANGELOG.md](CHANGELOG.md) — release notes.
- [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) — how to work on the project.
- [GATES.md](GATES.md) — release gate definitions and evidence.

## Contributing

Issues and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md), run the gates that touch your change, and keep the security and responsible-use constraints intact. The interface follows browser-native patterns from the Modern Web Guidance recommendations for installation, dialogs, forms, lazy media, accessibility, and responsive layout. Contributions that replace a native browser capability with a custom imitation need a strong reason.

The project follows the [Contributor Covenant](CODE_OF_CONDUCT.md), version 2.1.

## License

MIT — see [LICENSE](LICENSE).

Mediapump is an independent project. YouTube is a trademark of Google LLC. FFmpeg, yt-dlp, and other names are the property of their respective projects. Mediapump is not affiliated with or endorsed by YouTube or Google.
