# Security policy

Mediapump runs as a local service that can download files, manage local media, and launch native handlers. We take reports seriously and ask that you avoid public disclosure until a fix or mitigation is available.

## Reporting a vulnerability

- Use **GitHub's private vulnerability reporting** for this repository if it is available (Security → Report a vulnerability). This creates a private advisory visible only to maintainers.
- If private reporting is not available, open a minimal public issue that does **not** include exploit details, tokens, cookies, personal paths, or private media, and ask for a private channel. A maintainer will follow up.
- Include: affected version/commit, operating system, browser, a clear reproduction, impact, and whether you tested against a disposable data directory.
- Do not send real credentials, session cookies, API tokens, or private library files. Use synthetic fixtures.
- We do not run a paid bug bounty. We will credit reporters who want credit once a fix is coordinated.

Supported version for security fixes: the latest `0.2.x` line.

## Security model (v0.2)

Mediapump is intentionally local-only. The daemon and browser app share one loopback origin; the daemon is the policy enforcement point.

### Network and browser protections

- The daemon rejects non-loopback listen addresses at startup.
- The Host header must be loopback, invalidating DNS-rebinding attacks.
- Requests with a cross-site `Origin`, or `Sec-Fetch-Site: cross-site`/`same-site`, are rejected for API paths.
- Browser sessions are signed HttpOnly cookies with SameSite=Strict and a 30-day lifetime. The signing key and bearer token are persisted in an owner-only `secrets.json`.
- Cookie-authenticated mutations must include the local request marker `X-Mediapump-CSRF: 1`. This is a CSRF defense, not authentication.
- Script/CLI clients can use a persistent bearer token. Treat it as a password.
- The server sends CSP, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Cross-Origin-Resource-Policy`, and restrictive `Permissions-Policy` headers.
- CSP allows inline styles only to the extent the UI components need them; scripts and workers are self-hosted. Fonts are self-hosted.
- The service worker precaches only the app shell. It does not cache API, stream, thumbnail, subtitle, or image-proxy responses.
- The image proxy accepts only allowlisted image hosts for YouTube, TikTok, and Instagram. The browser does not fetch thumbnails directly from third-party origins.

### Network-adjacent data

- The daemon exposes `/api/v1` over HTTP on loopback. Do not bind, proxy, tunnel, or expose that port to untrusted networks. Remote mode is not supported in v0.2; [docs/REMOTE.md](docs/REMOTE.md) describes the work required.
- A reverse proxy that silently forwards to loopback would remove the local-only boundary. Host/Origin/CSRF protections are not a substitute for a deliberate remote authentication and TLS design.
- Local filesystem access is not an OS sandbox. Other processes and users with access to the same OS account can read the data directory, token, cookies, logs, database, and media.

### Files and media

- File operations are restricted to roots Mediapump manages (the download directory plus recorded library roots). Traversal and symlink escapes are rejected.
- Native open is limited to known media, subtitle, and image extensions, and reveal is an explicit separate mode. Native actions can be disabled in settings.
- Filename templates, folder organization tokens, destinations, format IDs, language tags, URLs, and filenames are validated. FFmpeg and FFprobe are run with argument arrays rather than through a shell. Extraction and downloading happen in-process in the daemon.
- Downloaded media is untrusted input to the browser media stack. The UI treats titles, descriptions, tags, and metadata as text, not executable content.
- The library streaming endpoint serves local files with Range support. Do not use the file browser or API remote surface of a different deployment to serve arbitrary files.
- The converter accepts only media files in the library and revalidates paths at queue time.

### Access, cookies, and extraction

- Cookies are legitimate session material for content the user is authorized to access. Mediapump supports browser-cookie import and uploaded Netscape cookies.txt.
- Cookie files are validated, size-limited, stored atomically with owner-only permissions in the private data directory, and excluded from config exports. Cookie contents are never sent back to the browser; API responses expose status metadata only.
- The project contains no CAPTCHA solving, DRM circumvention, paywall or age-gate bypass, authentication bypass, or authenticated-client impersonation. Standard browser request headers are used to load public media pages; the TikTok extractor can request the public desktop or mobile page variant. If a platform requires human verification, Mediapump asks for legitimate browser cookies. Do not report the absence of evasion capability as a bug; such contributions are out of scope.
- Failure classifiers may include bounded raw engine output in job diagnostics. This output can contain video IDs, URLs, and technical details; avoid sharing screenshots or logs that include private paths or account information.

### Supply chain and runtime

- Go modules and npm dependencies are pinned with lockfiles. Dependency updates are handled through Dependabot and focused PRs.
- FFmpeg and FFprobe are external executables resolved from configuration/PATH. A compromised external binary or malicious release is outside Mediapump's trust boundary; install tools from trusted sources. The native engine and its Go library dependencies (including the MIT-licensed YouTube metadata client and browser-cookie reader) are compiled into the daemon.
- CI runs the tests and release gates. Build artifacts and installed binary provenance are not currently signed; verify releases through the GitHub release and checksum/commit history.

## Known limitations

- No remote/multi-user mode in v0.2.
- No encryption at rest in the application database. Rely on OS account and disk protections.
- Locally installed browser extensions or malicious same-account programs can read or manipulate local data.
- Browser PWA behavior (install, notifications, media codec support, service worker updates) depends on the browser and is not a security boundary.
- The desktop notification path and native open/reveal actions are best-effort; failure is handled visibly but not as a security control.

## Security-related development requirements

- New mutating endpoints must be registered under the authenticated API group.
- Do not weaken Host/Origin/CSRF/session checks for local convenience. Add an explicit, tested, documented mode instead.
- Use `readJSON` (strict, size-limited) for request bodies and bound raw external output.
- Add tests for any change to path resolution, process invocation, cookies, sessions, export/import, or URL handling.
- Update this document and [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) when the threat model or boundaries change.
