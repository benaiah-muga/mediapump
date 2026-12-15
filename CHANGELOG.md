# Changelog

All notable changes to Mediapump are documented here. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows semantic versioning for the daemon API and app.

## [Unreleased]

## [0.1.0] — 2026-12-15

The first complete local-first release: a persistent Go daemon, an installable PWA, durable job and conversion queues, a SQLite-backed media library, automation, diagnostics, and a real yt-dlp/FFmpeg pipeline.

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
  - yt-dlp provider with analysis, download, progress parsing, diagnostics, and update checks.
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
- YouTube extraction depends on a current yt-dlp. Update yt-dlp when extraction behavior changes.
- No system tray icon.
- Playlist/channel existing items are recorded but not automatically downloaded on first configuration; automation applies to newly discovered uploads/items.
- DRM-protected, CAPTCHA-gated, paywalled, or otherwise protected content is intentionally unsupported.
- The PWA does not implement push notifications. Browser notifications require the app to be open; desktop notifications are best effort from the daemon.
- Browser media support depends on the browser's codec/container support; unsupported files fall back to opening in the system player or converting.

[Unreleased]: https://github.com/benaiah/mediapump/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/benaiah/mediapump/releases/tag/v0.1.0
