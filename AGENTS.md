# AGENTS.md

These instructions apply to every agent working in this repository.

## Product

Mediapump is a local-first media downloader, library, and FFmpeg converter. The Go daemon (`mediapumpd`) owns the queue, SQLite library, schedules, and in-process extraction. The React PWA is a control surface served from the same loopback origin as the API.

Supported media: YouTube videos, playlists, channels, and Shorts; TikTok videos; Instagram video posts and reels; and opt-in direct media or Open Graph pages. Image-only posts and image or mixed carousels are intentionally unsupported and must fail with a clear message.

## Non-negotiable rules

- Do not add `yt-dlp`, `youtube-dl`, or any other external extractor binary, Python process, or subprocess wrapper. Extraction is in-process Go code. Third-party Go libraries are allowed when their license is compatible and the dependency is justified.
- Do not add features that solve CAPTCHAs or bypass DRM, paywalls, authentication, or age checks. Public pages may be requested with standard browser headers and desktop or mobile page variants; when a platform requires human verification, fail clearly and ask for legitimate browser cookies instead of adding challenge-bypass logic.
- Use the `modern-web-guidance` skill (Modern Web Guidance) before any HTML, CSS, or client-side JavaScript work, including UI changes, dialogs, forms, installation flows, and responsive behavior. Follow its current recommendations and record any explicitly gated API decision.
- Do not use em dashes (U+2014) anywhere: code, comments, docs, UI copy, templates, commit messages, or gate scripts. Use a semicolon, colon, comma, parentheses, or a plain hyphen instead.
- Before any push, an independent reviewer agent must inspect the complete release diff and report blocking findings. Fix every blocking finding, rerun the affected gates, and record the review evidence in `GATES.md`. Do not treat a self-review as independent review.
- Keep the PWA browser-native. Never use the volatile `beforeinstallprompt` event or `navigator.install` without an explicit, documented human decision. The install invitation opens browser-provided instructions; the browser controls installation.

## Ports and startup

- The default loopback address is `127.0.0.1:8787`.
- When no explicit address is configured, Mediapump tries the next 12 loopback ports and then an ephemeral loopback port if the preferred port is occupied. The effective port is saved in the data directory's `port` file so later runs prefer the same origin.
- An explicit `--addr` or `MEDIAPUMP_ADDR` is strict unless `--auto-port` is also supplied.
- The first successful startup opens the app in a browser when a desktop session is available and `--no-open` is not set. The data directory's `first-run-opened` marker prevents repeated auto-launch. The installed service units always pass `--no-open`.
- The app cannot force a browser installation. Show the install invitation until the app runs in standalone mode, and keep the topbar Install app action available.

## Engineering standards

- Preserve loopback-only binding, Host and Origin guards, CSRF handling for cookie-authenticated mutations, CSP, and private secret storage.
- Prefer small focused changes. Read a file before editing it. Use structured APIs and argument arrays; never interpolate into a shell.
- Keep network access behind contexts and bounded timeouts. Never log cookies, tokens, secrets, or full credential material.
- Validate paths, filenames, format IDs, language tags, and URL schemes. Keep file operations inside managed roots.
- Use `gofmt` for Go and Prettier for the web app. Match the existing graphite-and-brass design system rather than introducing new visual vocabulary.
- Add tests alongside fixes. Fixture-based tests are preferred; required release gates must not depend on live platform access.

## Verification

Run the relevant gates before reporting completion:

```bash
node scripts/gates/go-quality.mjs
node scripts/gates/web-quality.mjs
node scripts/gates/media-pipeline.mjs
node scripts/gates/browser-e2e.mjs
node scripts/gates/port-resilience.mjs
node scripts/gates/platform-extractors.mjs
node scripts/gates/repo-hygiene.mjs
```

Update `GATES.md` with the exact command and evidence. For a release, bump `internal/version/version.go` and `web/package.json`, update `CHANGELOG.md`, tag the validated commit, and push to the repository remote.

## Scope notes

- The browser gate and fixture tests must not claim live platform verification. Record manual live smoke checks separately and never add them as required CI gates.
- The native engine uses Go libraries for YouTube metadata and legitimate browser-cookie extraction. Keep those dependencies current, license-compatible, and isolated behind engine code.
- Do not reintroduce the removed engine path settings, update endpoint, or external downloader UI.
