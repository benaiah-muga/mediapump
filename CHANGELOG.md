# Changelog

All notable changes to Mediapump are documented here. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows semantic versioning for the daemon API and app.

## [Unreleased]

## [0.2.1] - 2026-12-16

This release fixes YouTube downloads that stopped with HTTP 403 partway through and adds a direct command-line downloader.

### Fixed

- **YouTube full-range playback**
  - YouTube video, audio, and format requests now use the public visionOS player client. Large files no longer fall back to prefix-limited media URLs that returned 403 when a later byte range was requested.
  - Format lists now include 144p, VP9, and the client's language-specific audio tracks.
- **Chunked source downloads**
  - Downloads with a known size use 10 MiB byte-range chunks. This prevents googlevideo from throttling a long open-ended transfer, keeps rate limits continuous across chunks, and lets retries resume from the bytes already written.
  - Servers that ignore Range and return the whole file are still supported. Content-Range validation and HTTP 416 handling are preserved.

### Added

- **Command-line downloads**
  - `mediapumpd download` with `-F/--list-formats`, `-f/--format`, audio-only, quality, container, audio format and bitrate, profile, output template, download root, flat output, playlist limit, retry count, cookies, quiet, and library opt-out flags.
  - `mediapumpd URL` shorthand with flags after the URL; use `mediapumpd download` when flags come before it.
  - The command uses the native engine and the app's settings, profiles, cookies, FFmpeg paths, retry policy, and bandwidth windows. Completed files inside the configured download folder are added to the library. It does not require the daemon.
  - Analysis and transfer retries share the app policy. Range-resume failures are classified as retryable network errors.
  - A per-job lock makes simultaneous commands for the same URL and output folder fail cleanly instead of sharing partial files.
  - Library ingestion failures return a nonzero status after the file is downloaded. Terminal output is escaped for remote metadata, and CLI channel entries are no longer recorded as playlist entries.
- **Installed command**
  - `make install` installs `mediapumpd` to `$(BINDIR)` (default `~/.local/bin`), warns when the destination is not on `PATH`, and is exercised by the media gate so `mediapumpd install-service` works from any shell.
  - Documentation uses the real systemd unit name, `mediapump.service`, and tells users with checkout-based v0.2.0 units to reinstall the service.
- **Regression coverage**
  - Tests for the YouTube player client and per-client media headers, bounded range downloads, resume, range mismatches and 416 recovery, range-unavailable classification, CLI argument parsing, lock contention, analysis retries, terminal sanitization, and a fixture end-to-end CLI download, concurrency lock, library ingestion, and installed-command PATH check.

## [0.2.0] - 2026-12-15

This release replaces the external downloader with a native, in-process engine, adds TikTok and Instagram support, and makes first-run startup and local networking more resilient.

### Added

- **Native extraction engine**
  - In-process YouTube metadata, format, playlist, channel, and caption extraction.
  - TikTok video extraction with public desktop and mobile page variants, browser-cookie support, and explicit verification-page guidance.
  - Instagram video post and reel extraction from the public embed context, with clear errors for unsupported images and carousels.
  - Generic direct-media and Open Graph extraction behind `--allow-generic-urls`.
  - Resumable HTTP downloads whose source partials survive automatic retries and pause/cancel, then are removed after terminal failure; filename rendering, sidecar and metadata writing, FFmpeg merging, remuxing, audio extraction, subtitle and cover embedding, and metadata tagging in the daemon.
  - No external downloader binary, Python runtime, or extractor update endpoint.
  - Portrait-aware quality caps using the short side of a format, with closest-above fallback when no source fits the cap.
- **Networking and startup**
  - Default loopback address is now `127.0.0.1:8787`; if it is busy and no explicit address is configured, Mediapump tries the next 12 loopback ports and then an ephemeral port.
  - The selected port is saved in the data directory's `port` file for later runs. Explicit `--addr` and `MEDIAPUMP_ADDR` stay strict unless `--auto-port` is passed.
  - First successful startup opens the app in the default browser when a desktop session is available. The `first-run-opened` marker prevents repeats; `--no-open` disables automatic launch and service units use it.
  - First-run `doctor` and service installation report port selection and native engine readiness. Service units installed without an explicit address read the saved port and can fall back on later starts.
- **Install experience**
  - A persistent Install Mediapump invitation appears while the app runs in a browser tab and opens browser-specific installation instructions.
  - The invitation stays visible in browser tabs, is hidden only in standalone mode, and keeps the topbar Install app action available.
  - No dependency on volatile browser install-event APIs.
- **Media handling**
  - Image-proxy allowlists for supported YouTube, TikTok, and Instagram thumbnail hosts.
  - Platform labels for TikTok and Instagram in folder organization and media records.
- **Quality and repository process**
  - Fixture tests for YouTube merge and audio selection, TikTok page variants, Instagram embeds, generic media, port fallback, and the first-run browser opener.
  - New `port-resilience` and `platform-extractors` release gates.
  - `AGENTS.md` with Modern Web Guidance, no-em-dash, no-external-extractor, and independent-review requirements.
  - Changelog, version, and UI updates for v0.2.

### Changed

- Settings, diagnostics, docs, and UI now describe FFmpeg and FFprobe as the only external media tools.
- Smart Quality and the composer UI use short-side resolution for portrait formats.
- Download cards, library organization, and nested subtitle handling now use the detected platform.

### Removed

- External downloader invocation, its path setting, its environment override, its update endpoint, and its UI actions.
- The old engine path setting and updater from settings and diagnostics.

### Known limitations

- No remote/headless network mode. The daemon is loopback-only by design in this release.
- Image-only posts and image or mixed carousels are not supported.
- Public Instagram reels might not expose a video stream without a signed-in browser session; Mediapump reports that case and asks for legitimate cookies.
- TikTok can present a verification page instead of public video data; Mediapump reports that case and asks for legitimate cookies. It does not solve verification challenges.
- Platform HTML and API shapes change over time. Extraction fixes ship with Mediapump releases.
- YouTube channel previews use the RSS feed plus the first uploads page; full channel-history pagination is not implemented.
- No system tray icon.
- Playlist/channel existing items are recorded but not automatically downloaded on first configuration; automation applies to newly discovered uploads/items.
- DRM-protected, CAPTCHA-gated, paywalled, or otherwise protected content is intentionally unsupported.
- The PWA does not implement push notifications. Browser notifications require the app to be open; desktop notifications are best effort from the daemon.
- Browser media support depends on the browser's codec/container support; unsupported files fall back to opening in the system player or converting.

## [0.1.0] - 2026-12-15

The first complete local-first release: a persistent Go daemon, an installable PWA, durable job and conversion queues, a SQLite-backed media library, automation, diagnostics, and a real extraction/FFmpeg pipeline.

### Added

- **Daemon (`mediapumpd`)**
  - Loopback-only HTTP server with embedded PWA.
  - Single-instance data-directory lock, rotating structured logs, graceful shutdown, and startup recovery of interrupted jobs and conversions.
  - Signed browser sessions, persistent bearer tokens, local request marker for cookie mutations, Host/DNS-rebinding guards, Origin and Sec-Fetch-Site guards, CSP, and restrictive security headers.
  - CLI commands: serve, version, token, doctor, install-service, uninstall-service.
  - Login-service installation for systemd (Linux), LaunchAgent (macOS), and Task Scheduler (Windows).
- **Queue**
  - Durable SQLite jobs with request snapshots, queue order, priority, scheduling, progress, retries, error classifications, and attempts.
  - Concurrency limits, pause/resume at queue and job level, cancel, retry, reorder, prioritize, and scheduled starts.
  - Exponential retry backoff with jitter, process-group cancellation, automatic library ingest, notifications, and SSE progress.
  - Download start window and bandwidth/rate windows.
- **Extraction and formats**
  - External downloader provider with analysis, download, progress parsing, diagnostics, and update checks.
  - URL recognition for YouTube videos, Shorts, playlists, channels, and opt-in direct media URLs.
  - Format selection with codec/container/height preferences, explicit source format IDs, audio-only extraction, merging/remuxing, subtitles, thumbnails, metadata, and info JSON.
  - Smart Quality rules with per-profile limits and codec/container preferences; evaluated in the daemon at download time and previewed in the UI.
  - Safe filename templates with stable video-ID injection, safe folder segments, and organization rules.
- **Access and reliability**
  - Legitimate browser-cookie import and validated Netscape cookies.txt upload.
  - Failure classification with plain-language messages and remedies for sign-in checks, cookies, rate limits, access, DRM, format, network, storage, engine, and processing failures.
  - No CAPTCHA solving, DRM bypassing, or platform-evasion behavior.
- **Library**
  - SQLite media records, FFprobe metadata, thumbnails, fingerprints, subtitle sidecars, favorites, tags, categories, collections, watch state, duplicates, and missing-file tracking.
  - Built-in browser player with Range streaming, playback speed, subtitle selection, resume position, and fallback for unsupported formats.
  - Reconcile, import, sidecar scanning, and path synchronization.
- **Profiles**
  - Six built-in profiles: Best quality, Mobile, Audio only, Archive, Small size, Subtitles.
  - Create, edit, duplicate, and delete custom profiles. Built-ins can be edited and duplicated but not deleted.
- **Automation**
  - Saved playlist sync with schedule, auto-sync, auto-download-new, profile, history, and manual sync.
  - Channel monitoring with upload detection, ignore-Shorts, duration limits, subtitle behavior, destination, profile, notifications, manual queueing, and check history.
- **Converter**
  - Persistent MP4/WebM/MKV/MP3/M4A/WAV/FLAC/Opus conversion queue.
  - Copy/remux, balanced, high-quality, and small-size modes with height caps and audio bitrate control.
  - Progress, retries, cancellation, output ingest, and library links.
- **File and storage management**
  - Storage overview with disk usage and library usage by format/category.
  - Guarded file browser over managed roots with folder creation, rename, copy, move, delete, search, open, reveal, breadcrumbs, and safe path checks.
  - Reconcile library with disk and import copied media.
- **Notifications**
  - Durable in-app notifications, browser notifications while the app is open, best-effort native desktop notifications from the daemon, per-event settings, and unread counts.
- **Settings**
  - Download behavior, organization, naming, concurrency/retries, profiles, bandwidth and schedule windows, notifications, access, engine paths, converter defaults, and shortcut bindings.
  - Import/export of sanitized configuration and full library/automation retention through settings reset.
  - Profile-aware theme (dark/light/system) with immediate preview.
- **PWA**
  - Installable standalone app with manifest, icons, shortcuts, and browser-native install guidance.
  - Offline app shell with a recovery screen when the daemon is unreachable.
  - Prompt-based service-worker updates.
  - Command palette, editable action shortcuts, fixed page chords, mobile navigation, and accessible dialogs/menus/forms.
  - Self-hosted display/body/mono fonts and a graphite-and-brass design system with the pump throughput gauge.
- **Repository**
  - Contributor Covenant 2.1, security policy, contributing guide, issue forms, PR template, labels, Dependabot, CI and release workflows, release gates, architecture/API/setup/development/remote docs, Makefile, and screenshot assets.

### Known limitations

- No remote/headless network mode. The daemon is loopback-only by design in this release.
- YouTube extraction depended on a separate external downloader. v0.2 replaces it with the native engine.
- No system tray icon.
- Playlist/channel existing items are recorded but not automatically downloaded on first configuration; automation applies to newly discovered uploads/items.
- DRM-protected, CAPTCHA-gated, paywalled, or otherwise protected content is intentionally unsupported.
- The PWA does not implement push notifications. Browser notifications require the app to be open; desktop notifications are best effort from the daemon.
- Browser media support depends on the browser's codec/container support; unsupported files fall back to opening in the system player or converting.

[Unreleased]: https://github.com/benaiah-muga/mediapump/compare/v0.2.1...HEAD
[0.2.1]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.2.1
[0.2.0]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.2.0
[0.1.0]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.1.0
