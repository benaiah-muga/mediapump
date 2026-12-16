# Mediapump

**Bring it down. Keep it yours.**

A local-first YouTube, TikTok, and Instagram downloader, library, and Rust-powered media studio with a persistent Go daemon, shared processing queue, and installable Progressive Web App.

[![CI](https://github.com/benaiah-muga/mediapump/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/benaiah-muga/mediapump/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-D6A756.svg)](LICENSE)
[![Go 1.26+](https://img.shields.io/badge/Go-1.26%2B-0A0C0F.svg?logo=go&logoColor=white)](https://go.dev)
[![Installable PWA](https://img.shields.io/badge/PWA-installable-D6A756.svg)](docs/SETUP.md#5-install-the-app)

<p align="center">
  <img src="docs/screenshots/overview.png" alt="Mediapump overview with a URL composer, live throughput gauge, queue summary, and recently added media" width="100%">
</p>

Mediapump is not a browser tab that holds your queue hostage. It is a durable local service plus a polished control surface:

- Paste one or many links, inspect formats, subtitles, and destinations, then queue them.
- The daemon extracts, downloads, merges, retries, organizes, tags, and records everything in SQLite.
- Close the browser and the queue keeps running. Restart the machine and unfinished work resumes.
- Bring the finished media back into the app: play it, search it, favorite it, tag it, put it in collections, attach subtitles, edit images, or build video and audio projects.
- Automate YouTube playlists and channels. Follow creators, filter by duration, ignore Shorts, embed or save subtitles, and only download the new stuff.
- Everything stays on your machine. No Mediapump account, no telemetry, no cloud library, no bundled analytics.

> Screenshots use generated local fixtures. Mediapump works with public media and browser sessions you legitimately control. It does not solve CAPTCHAs or bypass DRM, paywalls, authentication, or age gates. If a platform requires human verification, Mediapump asks for legitimate browser cookies instead of solving the check.

## Contents

- [Highlights](#highlights)
- [See it](#see-it)
- [How it works](#how-it-works)
- [Quick start](#quick-start)
- [Command-line downloads](#command-line-downloads)
- [Use the installed app](#use-the-installed-app)
- [Keep the daemon running](#keep-the-daemon-running)
- [Configuration and data](#configuration-and-data)
- [Known limits](#known-limits)
- [Testing and release gates](#testing-and-release-gates)
- [Security and responsible use](#security-and-responsible-use)
- [Documentation](#documentation)
- [Contributing](#contributing)
- [License](#license)

## Highlights

### Intake that respects your decisions

The URL composer accepts YouTube videos, Shorts, playlists, and channels; TikTok videos; Instagram video posts and reels; and opt-in direct media or Open Graph pages. Every link goes through a review step before it reaches the queue. You can choose an exact source format, set a quality cap, switch to audio-only, pick a container and codec preferences, embed or save subtitles, set naming and destination, and optionally schedule the download.

- Multi-link review with independent analysis, retry, and a clear failure explanation per link.
- Format labels built from real source metadata: resolution, container, video codec, audio codec, and size. Portrait formats use their short side for quality labels and caps.
- Smart Quality: a per-profile rule such as "highest quality under 500 MB and 1080p, preferring H.264 in MP4". The daemon re-evaluates the rule at download time, so queued work always uses the real available streams.
- Quality caps are best-effort preferences. If no source is at or below a selected cap, the review warns and the daemon uses the closest available source above it.
- Subtitle language selection plus embed/save controls.
- Scheduled start times and job priorities.
- Image-only posts and image or mixed carousels are unsupported and fail with an explicit message.

### A native engine with no external downloader

- Extraction, format selection, media downloads, filename rendering, subtitles, thumbnails, and metadata sidecars are implemented in-process in Go.
- FFmpeg and FFprobe remain the external codec and container executables. The local Rust `mediapump-processor` sidecar handles image processing, media analysis, waveforms, and project renders. Neither is an external downloader.
- No external downloader binary, Python runtime, or update endpoint is required. Diagnostic failures distinguish platform verification, cookies, rate limits, unavailable formats, and FFmpeg problems.
- Instagram and TikTok thumbnails are fetched through an allowlist in the daemon image proxy, so the PWA still makes no third-party requests.
- The same engine is available from `mediapumpd download`, including format inspection, for scripted use.
- The native engine uses the MIT-licensed `github.com/kkdai/youtube/v2` Go library for YouTube metadata and the MIT-licensed `github.com/steipete/sweetcookie` library for legitimate local browser-cookie reads. Mediapump owns URL routing, format selection, downloading, filenames, and post-processing.

### A queue built for interruptions

- Persistent jobs, attempts, progress, errors, and queue order live in SQLite.
- Concurrency limits, pause/resume, per-job pause/cancel/retry/prioritize, queue reordering, and scheduled starts.
- Exponential backoff with jitter for transient network and rate-limit failures.
- Plain-language failure classes: sign-in check, cookies, rate limit, unavailable format, DRM, processing, storage full, engine missing, each with a legitimate next step.
- Server-Sent Events push live progress, stats, and library changes to every open client. The UI also polls health and recovers its connection automatically.
- Unfinished work is recovered after a daemon restart; completed records can be cleared without touching files.

### A media library, not just a download folder

- SQLite-backed library records with ffprobe metadata: duration, dimensions, frame rate, codecs, container, size, and fingerprint.
- Thumbnails, watch progress, favorites, tags, categories, collections, duplicates, and missing-file detection.
- Built-in player with playback-speed control, subtitle-track selection, and resume position. Native Range streaming means no full-file download is required.
- Images are first-class library items with thumbnails, dimensions, a detail viewer, media-type filters, and links back to their source and editor project.
- Derived files remember their source and project, so edits stay understandable and non-destructive.
- Reconcile the library with disk after external moves, renames, or manual copies.
- Import existing media from managed folders and scan for `.vtt` / `.srt` sidecars.
- Playback fallback for unsupported browser codecs with one-click conversion or opening in the system player.

### Tools that stay in the loop

- **Studio queue:** One persistent worker for conversions, image edits, frame extraction, and project exports. Pause, resume, cancel, retry, delete, and reorder with priority. Jobs survive closing the window and restarting the daemon.
- **Universal Converter:** Video, audio, image, and frame jobs with format, container, codec, bitrate, resolution, trim, speed, filters, text watermark, subtitle, audio replacement, and output-folder controls. Uploads from this computer land in the library.
- **Image Studio:** Live canvas preview with crop, resize, rotate, flip, color, blur, sharpen, border, padding, rounded corners, text, and image watermarks. Batch presets, contact sheets, GIF frame extraction, project versions, and JSON import/export are included.
- **Video Editor:** Multitrack timeline with video clips, separate audio tracks, text and image overlays, subtitle tracks, trimming, splitting, fades, color, and codec controls. Rust composes the final render.
- **Audio Editor:** Multitrack timeline with waveform preview, drag and trim, splitting, speed, pitch, fades, reverse, silence removal, noise reduction, mixing, normalization, and export.
- **Per-download output folders:** Each review can choose an absolute folder, skip organization rules, and keep a destination subfolder. The same folder selection is available on Studio jobs.
- **Playlists:** Save a YouTube playlist, review its items, configure automatic checks and automatic new-item downloads, inspect sync history, and manually trigger a sync.
- **Channels:** Monitor YouTube uploads, ignore Shorts, filter by duration, apply channel-specific subtitle behavior, queue detected uploads manually, and track check history.
- **Subtitles:** List discovered subtitle sidecars, download them directly, or remove them from disk and the library record.
- **Download history:** Durable record of completed, failed, and cancelled jobs with search and status filters.
- **Storage and files:** Disk usage, library usage by format/category, a guarded file browser, safe rename/move/copy/delete, open/reveal actions, and library reconciliation.
- **Diagnostics:** Native engine, FFmpeg, and FFprobe availability and versions, recent failure patterns, access status, and daemon health.

### Profiles, automation, and thoughtful defaults

- Six built-in profiles: Best quality, Mobile, Audio only, Archive, Small size, Subtitles. They can be edited and duplicated.
- Custom profiles control quality, container, codecs, audio bitrate, subtitle handling, post-processing, naming templates, destination subfolders, and Smart Quality rules.
- Global organization rules compose folders from platform, channel, category, playlist, date, and format. Naming templates always receive a stable video ID suffix.
- Bandwidth caps and time-window rate limits, plus a download window that controls when new jobs may start.
- Per-event notification choices for desktop and browser delivery.
- Settings import/export, sanitized so cookies, tokens, and secrets never leave the machine.
- Configurable keyboard shortcuts for the command palette, URL composer, and queue hold/resume, plus fast `G` + letter page chords.

### Local-first by architecture

- The Go daemon (`mediapumpd`) is the source of truth. The PWA is a control surface served from the same loopback origin as the API.
- The service worker caches the app shell for offline launch; it never caches API responses or media.
- The engine downloads over HTTP with bounded contexts and resumable partial files. Partial streams survive automatic retries and pause/cancel and are removed after a terminal failure or successful download. FFmpeg, FFprobe, and the Rust processor run with bounded contexts and process-tree cancellation (process groups on Unix, Job Objects on Windows). Paths and format IDs are validated.
- The Rust processor receives a structured JSON request over standard input and returns progress events. It is invoked directly, never through a shell, and writes through a hidden per-job staging folder before the daemon moves final files and ingests them.
- Cookie access is legitimate session reuse only. There is no CAPTCHA solving, DRM circumvention, or authentication bypass logic anywhere in the project.
- The daemon binds to loopback, validates the Host header, rejects cross-site API requests, signs HttpOnly/SameSite=Strict browser sessions, and uses a persistent private bearer token for scripted access.

### Startup that finds a way in

- Mediapump prefers `http://127.0.0.1:8787`, or the port saved from the last successful run. If the port is occupied and no explicit address was configured, it tries the next 12 loopback ports and then an ephemeral loopback port, then saves the effective port for later runs.
- An explicit `--addr` or `MEDIAPUMP_ADDR` stays strict unless `--auto-port` is also passed.
- The first successful startup with no browser-open marker opens the app in the default browser when a desktop session is available. `--no-open` disables that behavior, and the installed service units always use it.
- While Mediapump runs in a browser tab, a persistent Install Mediapump invitation opens browser-provided installation instructions. It stays visible in browser tabs and is hidden only when the app runs in standalone mode; the topbar Install app action remains available.

## See it

| Library | Player |
| --- | --- |
| ![Library grid with search, filters, and favorite controls](docs/screenshots/library.png) | ![Library detail dialog with a browser player, metadata, tags, and collection controls](docs/screenshots/library-detail.png) |

| Studio Converter | Settings |
| --- | --- |
| ![Universal Converter form and processing queue](docs/screenshots/converter.png) | ![Settings page with theme and browser integration](docs/screenshots/settings.png) |

| Image Studio | Video Editor |
| --- | --- |
| ![Image Studio with live canvas preview and editing controls](docs/screenshots/image-studio.png) | ![Video Editor timeline with video and audio tracks](docs/screenshots/video-editor.png) |

| Audio Editor | Processing Queue |
| --- | --- |
| ![Audio Editor timeline with waveform and playback controls](docs/screenshots/audio-editor.png) | ![Shared processing queue with job controls](docs/screenshots/processing-queue.png) |

<p align="center">
  <img src="docs/screenshots/mobile-overview.png" alt="Mediapump on a phone-sized viewport" width="320">
</p>

The interface uses a dark-first graphite and brass palette, Bricolage Grotesque for display type, Instrument Sans for body copy, and JetBrains Mono for data. The pump gauge in the overview is the signature instrument for live throughput. All fonts and icons are self-hosted; the app makes no font, analytics, or image requests to third parties in the browser. Platform thumbnails are fetched through the daemon's allowlisted image proxy and cached locally.

## How it works

```mermaid
flowchart LR
    User[Browser / installed PWA] -->|REST + SSE over loopback| API[Go HTTP API]
    API --> Queue[Queue manager]
    API --> Library[Library service]
    API --> Monitor[Playlist & channel monitor]
    API --> Studio[Shared studio queue]
    API --> Files[Guarded file service]
    API --> Notify[Notifications]
    Queue --> Provider[Native engine]
    Queue --> Library
    Studio --> Processor[Rust mediapump-processor]
    Studio --> FFmpeg[FFmpeg / FFprobe]
    Library --> SQLite[(SQLite)]
    Queue --> SQLite
    Monitor --> SQLite
    Studio --> SQLite
    Provider --> Disk[(Download folder)]
    Studio --> Disk
    Files --> Disk
    SQLite --> API
    API -->|SSE events| User
```

The browser and API share one origin. The service worker serves the app shell when the daemon is unreachable, so the window can explain how to restart the daemon instead of showing a browser error. Browser downloads, file access, and scheduling always require the daemon. The command-line downloader runs the same native engine directly and does not need a running daemon.

Read [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) for the component map, data flow, queue lifecycle, Smart Quality ordering, security boundaries, and persistence model.

## Quick start

### Prerequisites

| Tool | Version | Notes |
| --- | --- | --- |
| Go | 1.26+ | Builds the daemon. The module currently targets Go 1.26. |
| Rust | 1.91.0 | Builds `mediapump-processor`. The repository pins the toolchain in `rust-toolchain.toml`. |
| Node.js | 24+ | Builds the PWA. `pnpm` 11.x is expected. |
| pnpm | 11.9+ | `corepack enable pnpm` is one way to get it. |
| FFmpeg + FFprobe | 4.x+ | Merging, audio extraction, subtitles, thumbnails, and conversions. Set `MEDIAPUMP_FFMPEG_PATH` / `MEDIAPUMP_FFPROBE_PATH` if they are outside `PATH`. |
| Chromium-based browser or Safari/Firefox | Current | The PWA install experience is browser-controlled. |

### Build and run from source

```bash
git clone https://github.com/benaiah-muga/mediapump.git
cd mediapump

# 1. Install PWA dependencies once
make install-web

# 2. Build the PWA, the Rust processor, and the daemon
make build

# 3. Install mediapumpd and mediapump-processor for your user (defaults to ~/.local/bin)
make install

# 4. Start it, and open the app in your browser
mediapumpd serve --open
```

`make install` places `mediapumpd` and `mediapump-processor` in `~/.local/bin` by default. Use `make install BINDIR=/usr/local/bin` or another directory on your `PATH` if you prefer. The target warns when the destination is not currently on `PATH`; add it to your shell profile and open a new shell. The checkout-local binaries remain available as `./bin/mediapumpd` and `./bin/mediapump-processor`. The pair is installed together so the daemon finds its processor beside itself and `install-service` points at a stable path instead of a repository checkout.

The daemon creates its private data directory and a download folder on first run, seeds built-in profiles, and serves the app at **http://127.0.0.1:8787** or at the port saved by the previous run. With no explicit address, it falls back to the next free loopback port when that port is occupied and records the effective port in the data directory.

The Makefile wraps the common steps:

```bash
make install-web  # first time: install PWA dependencies
make processor    # build the Rust mediapump-processor engine
make build        # build PWA, Rust processor, then daemon
make install      # build and install daemon + processor to ~/.local/bin
make run          # build and run, opening the app
make test         # go test ./..., web tests, and Rust tests
make gates        # run every release gate in scripts/gates
```

`make build` deliberately builds the PWA and Rust processor before the daemon. The daemon embeds `internal/webui/dist` with `go:embed`; building Go first can embed an older shell. `mediapump-processor` is resolved from `MEDIAPUMP_PROCESSOR_PATH`, the Engine setting, beside `mediapumpd`, or from `PATH`.

### First run

1. The first successful start opens the app automatically when a desktop session is available, unless `--no-open` is passed. If no browser opens, visit the URL printed in the terminal.
2. Paste a YouTube, TikTok, or Instagram link into the overview composer and press **Enter** or **Review**.
3. Choose a profile, tune formats, subtitles, and destination, then add the job to the queue.
4. Watch progress in Downloads. Finished media appears in the Media Library.
5. Use the Install Mediapump invitation or the topbar Install app button for browser-specific installation instructions.

The daemon's API token lives in the private data directory and can be printed with `mediapumpd token`. Treat it like a password. Browser clients use a signed HttpOnly session cookie; scripts can use the bearer token.

### Useful commands

```bash
mediapumpd serve --open                            # run the daemon and open the app
mediapumpd serve --no-open                         # run the daemon for tests or services
mediapumpd download URL                            # download with the native engine
mediapumpd doctor                                  # inspect folders, tools, and port
mediapumpd version                                 # build identity and API version
mediapumpd token                                   # print the API bearer token
mediapumpd install-service                         # autostart at login
mediapumpd uninstall-service                       # remove autostart
```

The full prerequisite, platform, service, command-line, development, and troubleshooting guide is in [docs/SETUP.md](docs/SETUP.md).

## Command-line downloads

After `make install`, the same native engine can download without the browser:

```bash
mediapumpd download https://www.youtube.com/watch?v=aq-dKT1Qijk
mediapumpd download -F https://youtu.be/aq-dKT1Qijk
mediapumpd download --profile audio-only --audio-format mp3 URL
mediapumpd download -P ~/Downloads --flat URL
```

`mediapumpd URL` is shorthand for `mediapumpd download URL`. Flags can follow the URL, for example `mediapumpd URL -F`. To place flags before the URL, use the download command, for example `mediapumpd download -F URL`. The command uses the same profiles, cookie settings, FFmpeg paths, retry policy, and default download folder as the app, but it does not require the daemon to be running. Completed files inside the configured download folder are added to the Media Library unless `--no-library` is used.

- `-F` or `--list-formats` shows every source ID, resolution, codec, language, protocol, and size.
- `-f` or `--format ID` selects an exact source format. Audio-only IDs switch to audio mode automatically.
- `--quality`, `--container`, `--audio-only`, `--audio-format`, and `--audio-bitrate` override the selected profile.
- `--cookies FILE` and `--cookies-from-browser BROWSER[:PROFILE]` apply credentials for one command. Normal Settings -> Access cookies still apply when these flags are omitted.
- Playlist and channel URLs expand automatically. `--limit N` caps the number of entries.
- `-P` or `--download-dir` changes the output root for this run. `--flat` writes directly to that root; otherwise the configured organization and profile folders are used. Files outside the configured download folder are not added to the Media Library.
- The CLI retries retryable analysis, media transfer, and range errors with the app's retry count and backoff. Ctrl+C keeps partial data and cancels the active request; rerun the same command to resume. Terminal failures clean up hidden partial files.
- Only one command can download the same URL into the same output folder at once. A competing command exits with a clear message instead of sharing partial files.
- If library ingestion fails, the command exits nonzero after the file has been downloaded. Use `--no-library` to skip ingestion intentionally.
- `-o` or `--output-template` sets the filename template. It must end in `.%(ext)s`.
- `--quiet` suppresses progress and informational output. `--no-library` leaves the finished file out of the library.

## Use the installed app

Mediapump is an installable PWA, and installation is intentionally browser-native.

- While the app is open in a browser tab, an Install Mediapump invitation appears above page content. It opens step-by-step instructions for Chrome, Edge, Safari, and other browsers. Your browser's own install controls perform the installation.
- Mediapump does not call the volatile `beforeinstallprompt` event or `navigator.install`. Modern Web Guidance marks those install-event APIs as unstandardized or volatile, so the app does not depend on them. The browser decides, and the app explains where its controls are.
- Open Mediapump in Chrome, Edge, or another Chromium-based browser and use the install icon in the address bar or the browser menu's **Install app** action. In Safari, use **File → Add to Dock**. In Firefox, use the app/site installation options exposed by your version and platform.
- Once installed, the app opens in a standalone window, appears in your OS application launcher, and receives updates through the service worker with an explicit **Reload** prompt.
- The installed app is **not** the download engine. The daemon must be running. If it isn't, the shell opens to a helpful offline screen explaining how to start it.
- The installed origin is the daemon origin used at install time. Mediapump saves its last selected port so ordinary restarts keep the same origin. If a port change is unavoidable, open the new origin and install again.
- Mediapump does not have a system tray icon in v0.2. "Closing the app" closes the window; closing the daemon (or logging out when it isn't registered as a login service) stops background work.

More detail: [docs/SETUP.md](docs/SETUP.md#5-install-the-app).

## Keep the daemon running

The daemon is designed to outlive the browser window. Register it as a login service so playlists, channel checks, schedules, and queued jobs continue after a restart.

```bash
mediapumpd install-service
```

- **Linux:** systemd user unit. It starts with your user session. You can inspect it with `systemctl --user status mediapump`.
- **macOS:** LaunchAgent in your user's `LaunchAgents` directory.
- **Windows:** a per-user sign-in task created through Task Scheduler.

The installer selects a free loopback port, records it, and registers the daemon with `--no-open`, so login does not launch a browser tab. When installed without an explicit address, the service reads the saved port and moves to the next free loopback port if another application takes it. An explicit service address receives `--auto-port` only when you requested it. It records the binary path and data directory and writes the selected port to the data directory. If you move the binary or data directory, or if the existing unit points at a checkout (including v0.1 and v0.2.0 units), run `uninstall-service` and then `install-service` again. `mediapumpd doctor` reports what the daemon can see, including tool paths, data-directory permissions, and whether the selected port is available.

## Configuration and data

Mediapump stores its private state outside the repo:

| Platform | Default data directory | Default download directory |
| --- | --- | --- |
| Linux | `~/.local/share/mediapump` (`XDG_DATA_HOME` wins) | `~/Downloads/Mediapump` (`XDG_DOWNLOAD_DIR` wins) |
| macOS | `~/Library/Application Support/Mediapump` | `~/Downloads/Mediapump` |
| Windows | `%LOCALAPPDATA%\Mediapump` | `%USERPROFILE%\Downloads\Mediapump` |

Override with `--data-dir` / `--download-dir`, or `MEDIAPUMP_DATA_DIR` / `MEDIAPUMP_DOWNLOAD_DIR`. The data directory holds `mediapump.db` (SQLite), logs, thumbnails, the image cache, `secrets.json`, the selected `port`, the `first-run-opened` marker, and an uploaded cookie file if present.

Settings include:

- Download directory, organization folders, filename template, concurrency, retry policy, default profile, and subtitle/artwork/metadata defaults.
- Bandwidth cap, rate windows, and a start-only download window.
- Per-event notification settings for desktop and browser delivery.
- Access mode (`none`, browser cookies, or an uploaded cookies.txt), browser and profile name.
- FFmpeg and FFprobe paths, plus the optional Rust processor path.
- Processing concurrency, conversion defaults, and keyboard shortcuts.

**Exporting** settings produces sanitized JSON: settings and profiles only, never cookies, tokens, session material, or history. **Importing** validates the file server-side, strips access credentials, keeps built-ins, and de-duplicates custom profile names. **Reset all settings** restores defaults but keeps the current download folder, custom profiles, files, library, playlists, channel history, and download history.

## Testing and release gates

The project uses seven explicit release gates. Their definitions and current evidence are in [GATES.md](GATES.md).

```bash
node scripts/gates/go-quality.mjs         # go vet, tests, build
node scripts/gates/web-quality.mjs        # typecheck, unit tests, lint, production build
node scripts/gates/media-pipeline.mjs     # native download, CLI, FFmpeg conversion, and studio job APIs on local fixtures
node scripts/gates/browser-e2e.mjs        # production PWA, download and studio flows, install invitation, API guards, axe scan
node scripts/gates/port-resilience.mjs    # fallback ports, saved port, first-run opener, strict explicit address
node scripts/gates/platform-extractors.mjs # fixture extractor and selection tests for YouTube, TikTok, Instagram, and generic media
node scripts/gates/repo-hygiene.mjs       # docs, AGENTS.md, PWA assets, metadata, em dash policy
```

The required gates use local fixtures and do not require live platform network access. The media, browser, and platform gates:

1. Build a real local MP4 fixture with FFmpeg, or mock the platform page and signed media URLs on a loopback server.
2. Serve it from a loopback fixture server.
3. Run the daemon with `--allow-generic-urls` for the media pipeline flow.
4. Queue, download, ingest, and convert through the same API the UI uses.
5. Verify output files with ffprobe.
6. Exercise the Rust engine through studio capabilities, waveform, image batch, contact sheet, frame extraction, and versioned project APIs.
7. Download the fixture through the command-line downloader, confirm library ingestion, verify concurrent same-command locking, and install the command to a temporary PATH.
8. For the browser gate, launch Chrome through Playwright, verify installability metadata and the service worker, complete a download with a custom output folder, run the converter, Image Studio, Video Editor, Audio Editor, queue, and settings, confirm the install invitation, and run axe over each new view.

Go tests cover URL recognition and normalization, format selection and Smart Quality, portrait resolution caps, bounded range downloads, resume, range mismatches and 416 recovery, YouTube client and media-header selection, CLI argument parsing, templates, locking, analysis retries, and terminal sanitization, safe path organization, access-failure classification, cookie validation, settings/profile validation, CSRF/auth/host/origin guards, cookie upload/sanitization, config import, safe file operations, queue API behavior, image-proxy host rules, per-download output roots, image library ingest, studio validation, shared-job state, priority ordering, and versioned project persistence. Rust tests cover image filters, image format and dimension math, color parsing, FFmpeg stream parsing, codec selection, audio and video filter chains, project totals, and audio mixing. Frontend tests cover byte/time formatting, link extraction, and the client Smart Quality mirror.

CI configuration is in [.github/workflows/ci.yml](.github/workflows/ci.yml). It runs the gates on Linux with Chrome, Node.js, Go, Rust, and FFmpeg, including a Rust test pass, and runs the process-tree test on a Windows runner. The release workflow builds the Rust processor natively for each supported platform and packages it with the matching daemon. See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for the local development loop and how to add tests.

## Known limits

- Image-only Instagram posts and image or mixed carousels are intentionally unsupported and fail with an explanation. TikTok photo carousels are also rejected.
- Some Instagram reels do not expose a video stream in the public embed without a signed-in browser session. TikTok can present a verification page. In both cases Mediapump reports the limitation and asks for legitimate browser cookies rather than solving a challenge.
- YouTube channel previews combine the RSS feed with the first uploads page. Full channel-history pagination is not implemented yet; playlist previews do follow continuation pages.
- Download and post-processing behavior depends on FFmpeg and FFprobe being installed. Conversion/remux support is bounded by what those tools can handle.
- Image processing and project renders need `mediapump-processor` installed beside `mediapumpd` or configured in Settings. The binary is built by `make processor` and shipped in release archives.
- The video and audio previews play the active clip and separate tracks. Final overlays, subtitles, fades, silence removal, pitch, and loudness normalization are applied by the Rust export. WASM live previews were evaluated and intentionally not added for v0.2.2; Canvas and native browser media are the preview paths.
- Image metadata preservation is best effort for JPEG, PNG, WebP, and TIFF; other formats strip metadata.
- Remote access is intentionally not supported in v0.2.

## Security and responsible use

- **Local by default.** The daemon refuses non-loopback bind addresses. It validates the `Host` header against DNS rebinding, rejects cross-origin API requests and `Sec-Fetch-Site: cross-site`/`same-site` API calls, signs browser sessions with HttpOnly/SameSite=Strict cookies, requires a local request marker for cookie-authenticated mutations, and keeps bearer tokens in an owner-only file.
- **No challenge solving.** Mediapump does not solve CAPTCHAs or bypass DRM, paywalls, authentication, or age gates. Cookies are used only for access you legitimately have in a signed-in browser. Public pages can be requested with standard browser headers in desktop or mobile form. If a platform requires human verification, Mediapump asks for legitimate cookies; unsupported cases fail clearly.
- **No shell interpolation and redacted diagnostics.** FFmpeg and FFprobe receive argument arrays. Format IDs, paths, filenames, subdirectory destinations, and organization tokens are validated. Signed URL queries and userinfo are removed from errors before they reach jobs, the API, or event streams. Cookies and secrets are not served to the browser.
- **Guarded file browser.** Operations are confined to managed folders after symlink and traversal checks. Native open is restricted to media, subtitle, and image extensions; reveal is a separate explicit action.
- **CSP and service worker scope.** The daemon serves a strict CSP. The app shell is precached; API, media, thumbnail, and image-proxy responses are not cached by the service worker. The image proxy only fetches allowlisted image hosts for supported platforms.
- **Remote mode is not enabled.** `127.0.0.1` is the supported deployment. Do not port-forward the daemon. [docs/REMOTE.md](docs/REMOTE.md) describes what a future TLS remote mode would require.

Please report security issues privately. See [SECURITY.md](SECURITY.md). You are responsible for complying with the terms of any service you use and with the rights of content owners.

## Documentation

- [SETUP.md](docs/SETUP.md) - prerequisites, per-platform setup, running as a service, PWA installation, and troubleshooting.
- [ARCHITECTURE.md](docs/ARCHITECTURE.md) - components, data flow, persistence, queue/Smart Quality behavior, access handling, and security boundaries.
- [API.md](docs/API.md) - authenticated REST API, CSRF model, SSE events, error format, and examples.
- [DEVELOPMENT.md](docs/DEVELOPMENT.md) - local dev loop, project layout, testing, gates, and contribution recipes.
- [REMOTE.md](docs/REMOTE.md) - why remote access is off and what it would take to do safely.
- [SECURITY.md](SECURITY.md) - reporting and the security model.
- [CHANGELOG.md](CHANGELOG.md) - release notes.
- [CONTRIBUTING.md](CONTRIBUTING.md), [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) - how to work on the project.
- [AGENTS.md](AGENTS.md) - repository rules for coding and review agents.
- [GATES.md](GATES.md) - release gate definitions and evidence.

## Contributing

Issues and pull requests are welcome. Start with [CONTRIBUTING.md](CONTRIBUTING.md), run the gates that touch your change, and keep the security and responsible-use constraints intact. Frontend work must follow the repository's Modern Web Guidance requirement, and an independent review agent must inspect the release diff before push. Contributions that replace a native browser capability with a custom imitation need a strong reason.

The project follows the [Contributor Covenant](CODE_OF_CONDUCT.md), version 2.1.

## License

MIT. See [LICENSE](LICENSE).

Mediapump is an independent project. YouTube, TikTok, Instagram, FFmpeg, and other names are the property of their respective projects. Mediapump is not affiliated with or endorsed by YouTube, Google, TikTok, ByteDance, Instagram, or Meta.

Third-party engine libraries are distributed under their own licenses: `github.com/kkdai/youtube/v2` and `github.com/steipete/sweetcookie` are MIT-licensed.
