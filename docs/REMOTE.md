# Remote access and headless operation

Mediapump v0.2 is intentionally a **local-only** application. There is no supported remote mode, no "listen on all interfaces" flag, and no public deployment story. This document records why, what would change under a remote design, and the guardrails any future implementation must satisfy.

## Current guarantees

- `mediapumpd serve` rejects any bind address that is not loopback (`127.0.0.1`, `::1`, or `localhost`).
- The Host guard rejects requests whose `Host` header is not loopback, which blocks DNS-rebinding attacks from other websites.
- The origin guard rejects cross-site API requests and cross-site fetch metadata.
- The browser uses a signed HttpOnly/SameSite=Strict cookie and a local CSRF marker. Scripts use a bearer token stored only in the private data directory.
- The file browser, native open/reveal, cookie upload, and image proxy are designed under the assumption that the caller is the local user.
- The PWA shell is served from the same origin and precaches only its own assets.

These are useful protections for a loopback service. They are not a complete remote-access security model. Do not port-forward the port, put it behind a reverse proxy without authentication, or expose it through a tunnel. A reverse proxy that forwards to loopback on behalf of arbitrary internet clients effectively removes the network boundary while leaving the API's remote assumptions unmet.

## Why remote is a different product

Remote access changes the threat model and several product invariants:

- A network attacker could reach a service that can read and write local files, run FFmpeg, and perform in-process extraction and URL fetches.
- A stolen browser cookie or bearer token could control the daemon from anywhere.
- The current CSRF protection relies on a fixed local request marker in addition to SameSite, not on a remote origin model.
- Local-only status files (API token, cookie file) and local native actions may not make sense on a headless host.
- Generic URL support, if enabled remotely, would be a server-side request forgery vector; it must stay opt-in and loopback-only unless the fetcher is redesigned with egress policy controls.
- Desktop notifications and native open/reveal are best-effort local features. On a headless machine they will fail or be unavailable and must not break job state.
- Multi-user access would need authorization roles and per-user libraries; the current state is one local user.

## What a future remote mode needs

If the project adds a supported `--remote` or server deployment, it should include at least:

1. **Explicit opt-in mode** separate from `serve`, with a clear warning and separate configuration. Never silently remove the loopback/host guards from the default mode.
2. **TLS termination in front of the daemon** (reverse proxy or a TLS listener) with HSTS, modern cipher policy, and correct forwarded-header handling. Host/Origin validation must be expressed in terms of a configured external origin, not "accept everything".
3. **Strong human authentication** for the browser surface: passkeys or WebAuthn, or an equivalent session system with rotation, revocation, lockout/rate limiting, and audit trails. The current bearer token is a suitable machine credential, not a multi-user login system.
4. **Scoped, revocable machine tokens** with explicit capabilities (read, queue, library, files, admin) and rotation. Avoid one all-powerful token for all script clients.
5. **CORS policy** that defaults to deny and is configured for known origins, with no wildcard combined with credentials.
6. **CSRF and session hardening** appropriate to the deployed origin (signed tokens, SameSite, Origin checks, secure cookies). The local-only marker should be re-evaluated rather than blindly reused.
7. **Authorization** for file roots, library actions, downloads, conversions, settings, and API tokens. Do not expose a shared filesystem browser to unprivileged accounts without root/allowlist restrictions.
8. **Egress controls** for in-process extraction and any URL fetching: allowlist policy or network egress rules, DNS rebinding/SSRF protections, metadata-endpoint blocking, and no arbitrary `file://`/loopback fetches unless explicitly intended.
9. **Operational controls:** audit logs, metrics, health/readiness endpoints, backups, data-directory permissions, memory/disk quotas, and rate limits.
10. **Headless UX:** disable or clearly label native open/reveal, update notifications, tray/desktop behavior, and install guidance that assumes a local browser. API-only operation should still be first-class.
11. **Recovery and migration:** documented backup/restore and migration from local-only databases; no silent exposure of an existing local library during upgrade.
12. **Security review and tests** for origin, CSRF, auth, token scoping, SSRF, path containment, and proxy header behavior.

The API is already versioned and bearer-token aware, which makes a future remote client feasible without a database redesign. That is not a reason to expose it today.

## Headless daemon today

The daemon itself has no browser/display dependency. It can run on a headless machine and serve loopback API requests. The practical caveats:

- The PWA still needs a browser to render; opening it from another machine is remote access and is not supported.
- Native desktop notifications and open/reveal will be no-ops or failures depending on the host. Pass `--no-open` so first-run browser launch does not attempt to open a local browser.
- Install/login services are per-user mechanisms (systemd user unit, LaunchAgent, Task Scheduler task). A headless Linux host should arrange user-session/linger behavior according to its systemd configuration.
- FFmpeg and FFprobe must be installed and discoverable by the daemon's user. Paths can be configured in Settings → Engine or with `MEDIAPUMP_FFMPEG_PATH` / `MEDIAPUMP_FFPROBE_PATH`. The extraction engine is compiled into the daemon.

For the current supported deployment, use the machine locally and keep the daemon on loopback. For general hygiene, do not put the API token in shell history, CI logs, screenshots, or shared configuration files.
