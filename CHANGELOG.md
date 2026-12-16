# Changelog

All notable changes to Mediapump are documented here. The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project follows semantic versioning for the daemon API and app.

## [Unreleased]

## [0.2.2] - 2026-12-16

This release adds a Rust processing engine and turns Mediapump into a local-first media studio with a shared processing queue, image and timeline editors, versioned project files, and per-download output folders.

### Added

- **Rust processing engine**
  - `mediapump-processor`, built from `rust/mediapump-processor`, handles image processing, media analysis, waveform extraction, codec orchestration, and video and audio project renders. The Go daemon still owns downloads, SQLite, scheduling, retries, library ingest, and the API.
  - Image operations include crop, resize, rotate, flip, color grade, blur, sharpen, frames, borders, rounded corners, text overlays, image watermarks, metadata preservation, batch processing, contact sheets, GIF frames, and video frame extraction.
  - FFmpeg and FFprobe remain the codec and container tools. The sidecar is invoked directly with structured JSON and never through a shell.
  - The processor is discovered from `MEDIAPUMP_PROCESSOR_PATH`, the Engine setting, beside the daemon binary, or on `PATH`.
  - `make processor` builds the sidecar; `make build` and `make install` include it. CI builds and tests it, and release artifacts package the matching processor with each daemon.
- **Studio queue**
  - The conversions table now supports generic persistent studio jobs with inputs, configuration snapshots, stage, priority, attempts, project links, and multiple output paths. A shared worker runs conversions, image edits, frame extraction, and project exports with bounded concurrency.
  - Pause, resume, cancel, retry, delete, and priority reordering work on the same durable record. One queue is visible in the converter, each editor, and the dedicated Processing Queue page.
- **Per-download output folders**
  - Every download review can select an absolute destination folder, optionally skip organization folder rules, and keep the existing destination subfolder. The chosen root is stored on the job, used by the worker and organizer, and recorded on the ingested library file.
  - The folder picker browses managed roots and accepts an absolute path for another location. The command-line downloader continues to accept its own download root.
- **Studio tools**
  - **Universal Converter** adds image conversion, image batches, frame extraction, trimming, speed, rotation, flips, grading filters, text watermarks, subtitle embedding, audio replacement, codec choices, and output-folder selection. It keeps the persistent queue and adds uploads from the local machine.
  - **Image Studio** provides a live Canvas preview and non-destructive image edits, including crop, resize, rotate, flip, color, blur, sharpen, frame, text, and watermark controls. Batch presets, contact sheets, GIF extraction, project save/load, version history, and JSON import/export are included.
  - **Video Editor** provides a multitrack timeline for video clips, separate audio tracks, text and image overlays, and subtitle tracks. Clips can be dragged, trimmed, split, muted, faded, color-graded, and exported to common video targets. The preview plays the active video clip and separate audio tracks; Rust composes the final render.
  - **Audio Editor** provides multiple tracks, waveform preview, timeline dragging and trimming, splitting, speed, pitch, fades, reverse, silence removal, noise reduction, mixing, normalization, and audio export.
- **Versioned project files**
  - Video, audio, and image projects are stored as JSON documents with monotonically numbered versions. The API supports list, create, read, update, delete, version history, and individual version retrieval.
  - Editor projects can be downloaded as JSON, imported back into the editor, and restored from earlier versions without overwriting the source media.
- **Library image support**
  - Images are now first-class library items with thumbnails, dimensions, format labels, image playback in the detail view, media-type filtering, and links back to source files and projects.
  - Conversion, image-edit, contact-sheet, frame, video-export, and audio-export outputs are ingested as derived library items with source and project relationships.
- **API and settings**
  - Added `/studio/jobs`, `/studio/projects`, `/studio/import`, `/studio/capabilities`, `/studio/waveform`, and project-version endpoints. The original `/conversions` routes remain compatible.
  - Added the Engine processor path and processing concurrency settings, with auto-detection. Engine diagnostics and capabilities report the Rust engine separately from FFmpeg.

### Changed

- The old converter service was replaced by the shared studio service. The converter, image, audio, video, and queue pages all use the same persistent job API.
- `make build` now builds the PWA, the Rust processor, and the daemon. `make install` installs both binaries so the sidecar is automatically discovered beside `mediapumpd`.
- The release workflow builds native processor binaries for Linux, macOS, and Windows on amd64 and arm64 and packages each with its matching daemon. The downloads contain `mediapumpd` and `mediapump-processor`.
- The video review destination preview now reflects the selected folder and folder-rule setting.

### Fixed

- Studio queue ordering now honors job priority before creation time.
- Queued studio rows are claimed atomically before a worker starts, active IDs are excluded from dispatch, pause and resume coordinate with the old worker, and a duplicate attempt can no longer delete another worker's tracking entry. Running-job pause, resume, and cancel paths have worker-level tests.
- Final studio output names are reserved atomically at completion, so concurrent jobs with the same title cannot overwrite each other. Batch outputs follow input order and each derived library record links to its own source.
- Existing libraries are upgraded in schema v2 with inferred media kinds, and legacy conversion rows are backfilled with their target, mode, resolution, bitrate, input, and output metadata. The original `/conversions` compatibility fields now reflect audio bitrate, video mode, maximum height, and small-mode defaults.
- Flat downloads now keep the explicit destination subfolder and skip only organization rules, matching the preview and documentation.
- Image batch suffixes are validated as plain filename components, outputs must remain inside the hidden staging folder, and batch name allocation is race-free.
- Project and conversion filter colors are validated before entering FFmpeg filtergraphs, so imported JSON cannot inject extra filters or file references through color fields.
- Image project documents retain the full ordered source selection, the project bar saves and reloads batch and collage selections, and image jobs from saved projects keep their project link.
- Windows processing now assigns the Rust processor and its FFmpeg children to a kill-on-close Job Object; cancelling a job stops the whole tree instead of only the direct process.
- The final UI and API version fallbacks now report 0.2.2, and the README screenshots show the v0.2.2 navigation and studio tools.
- Processor settings validate the configured Rust processor path, media imports reject unsupported or unprobeable files, project kinds cannot change on update, deleting a studio job publishes a queue event, and the folder picker uses output-neutral language.
- Release archives preserve execute permissions on `mediapump-processor` and include the MIT and DejaVu license notices; the packaging step extracts Linux and macOS archives to verify both binaries are executable and licensed.
- Remux mode keeps stream copy when the full input and automatic codecs are selected. Audio trimming filters are only added when the track is actually trimmed.
- Filtergraph-referenced subtitles, fonts, and text files are staged to unique safe temp names and FFmpeg runs with that temp directory as its working directory, so apostrophes and other characters in media, subtitle, profile, or `TMPDIR` paths no longer break filters. Bundled fonts use unique temp files and a concurrency test.
- Video project subtitle tracks use split/overlay gating with a setpts shift, so subtitle export works with FFmpeg 4.4 as well as newer builds.
- Non-ASCII color values fail validation instead of panicking the Rust processor. Image project loading preserves the saved source order even when some IDs require an API fetch.
- CI now runs the Windows process-tree test on a Windows runner.
- Processor progress parsing no longer closes the stdout pipe before the engine finishes, preventing a fast job from failing with `read |0: file already closed`.
- Large batches and project renders run with bounded parallelism and explicit cancellation; partial work stays in a hidden per-job staging folder and is removed when a job fails or is cancelled.
- Image fit mode now covers a target box before center-cropping instead of stretching or leaving the target underfilled.

### Known limitations

- WASM is not used for live previews in this release. Browser-native Canvas and Web Audio/HTML media previews are local and zero-install; Rust handles final renders. A WASM build was evaluated as unnecessary for the current image and audio preview paths, and adding a second image pipeline would duplicate the export engine.
- The video timeline preview shows the active video clip and separate audio tracks. Export applies overlays, subtitles, fades, and the final mix.
- Automatic silence removal and noise reduction apply to audio clips; they are approximate in the live preview and exact in the Rust export.
- Image metadata preservation is best effort for JPEG, PNG, WebP, and TIFF; other image formats strip metadata.
- HEIC, HEIF, and SVG files are stored and viewable in the library but are rejected by the Image Studio and video/image conversion sources because the Rust image decoder does not support them. Users can keep them in the library, organize them, or use another local tool for those formats.
- The Rust processor is a local sidecar. Installation must keep it beside the daemon binary or set its path in Settings.
- Studio jobs retry manually. The queue stores `maxAttempts` for diagnostics, but it does not auto-retry failed processing jobs; the Retry action is always explicit.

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

[Unreleased]: https://github.com/benaiah-muga/mediapump/compare/v0.2.2...HEAD
[0.2.2]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.2.2
[0.2.1]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.2.1
[0.2.0]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.2.0
[0.1.0]: https://github.com/benaiah-muga/mediapump/releases/tag/v0.1.0
