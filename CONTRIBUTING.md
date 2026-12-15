# Contributing to Mediapump

Thanks for helping make Mediapump better. This guide explains how to set up, test, report, and submit changes while keeping the project local-first, secure, and pleasant to use.

## Ground rules

- Be respectful. The project follows the [Contributor Covenant 2.1](CODE_OF_CONDUCT.md).
- Keep Mediapump local-first. Remote exposure, cloud dependencies, analytics, telemetry, and browser-side third-party calls are not casual changes; they need a design discussion and security review.
- No protection evasion. Contributions that solve CAPTCHAs, bypass DRM, paywalls, authentication, age gates, or impersonate authenticated clients will not be accepted. Standard browser request headers for public pages are fine. Access to signed-in content must use cookies from a session the user legitimately controls. Clear diagnostics and legitimate cookie reuse are welcome.
- Security reports go through [SECURITY.md](SECURITY.md), not public issues.
- Keep the app accessible and browser-native. Do not reintroduce volatile browser install-event APIs, fake OS-install dialogs, inline scripts, or custom replacements for native controls without a compelling reason. The Install Mediapump invitation opens browser-provided instructions and is the approved pattern.

## Ways to contribute

- Reproduce and triage issues with a minimal description, expected/actual behavior, OS/browser versions, and relevant logs (never include cookies, tokens, or private paths you don't want public).
- Improve docs, screenshots, and setup instructions.
- Fix bugs with a focused regression test.
- Add capabilities that fit the architecture. Open a design issue first for large changes.
- Try the app on a platform/browser you use and report what's missing.
- Read [AGENTS.md](AGENTS.md) before starting. It records the repository rules for Modern Web Guidance, the no-em-dash policy, and independent review before push.

## Development setup

Requirements: Go 1.26+, Node 24+, pnpm 11.9+, FFmpeg/FFprobe, and a Chromium-based browser for the browser gate. Extraction is compiled into the daemon, so there is no additional downloader to install.

```bash
cd web
pnpm install
pnpm build
cd ..
go build -o bin/mediapumpd ./cmd/mediapumpd
./bin/mediapumpd serve --open
```

For the hot-reload loop:

```bash
./bin/mediapumpd serve --allowed-origin http://localhost:5173 --allowed-origin http://127.0.0.1:5173
# another terminal
cd web
pnpm dev
```

See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for the project layout, testing strategy, migration/API/UI recipes, and backend/frontend conventions.

## Before opening a pull request

Run the checks relevant to your change. The full release suite is:

```bash
node scripts/gates/go-quality.mjs
node scripts/gates/web-quality.mjs
node scripts/gates/media-pipeline.mjs
node scripts/gates/browser-e2e.mjs
node scripts/gates/port-resilience.mjs
node scripts/gates/platform-extractors.mjs
node scripts/gates/repo-hygiene.mjs
```

Minimum local checks:

```bash
go vet ./...
go test ./...
cd web
pnpm typecheck
pnpm test
pnpm lint
pnpm build
```

If you changed the PWA, rebuild the web app before building the daemon so the embedded shell is current. If you changed a model/table, add a migration and verify a fresh database. If you changed an HTTP endpoint, update [docs/API.md](docs/API.md), the typed client, and the integration tests. If you changed security behavior, add tests in `internal/httpapi` and update [SECURITY.md](SECURITY.md)/[docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

CI runs the gates on Linux with Chrome, FFmpeg, and the native engine. A PR that cannot run the browser gate locally should say so; maintainers can run it.

## Pull request expectations

- Use a clear title and a short description of the problem and the approach.
- Link the issue where possible.
- Include screenshots or a short screen recording for visible UI changes.
- State how you tested it, including commands.
- Keep unrelated refactors out of a focused fix when possible.
- Update docs and the changelog when behavior changes.
- Do not commit generated media, cookies, credentials, `.env` files, or local data directories.
- Before push, request an independent reviewer-agent pass over the complete diff. Fix blocking findings and rerun the affected gates; record the review in `GATES.md`.
- Do not add a dependency for something the standard library or an existing dependency already handles without discussing it first.
- Be responsive to review. We prefer small follow-up fixes to honor the review.

Commit messages generally follow [Conventional Commits](https://www.conventionalcommits.org/en/v1.0.0/) style (`fix(queue): ...`, `feat(library): ...`, `docs: ...`), but clear messages matter more than perfect prefixes.

## Issue labels

The label vocabulary is defined in [.github/labels.yml](.github/labels.yml). Issue forms apply the initial labels; maintainers refine them. Summary:

- `area/*`: frontend, daemon, extraction, library, queue, automation, security, docs.
- `kind/*`: bug, feature, enhancement, docs, security, dependencies.
- `priority/*`: p0 through p3.
- `status/*`: triage, needs-repro, blocked, ready.
- `good first issue`, `help wanted`: newcomer-friendly scopes.

If you're looking for a first contribution, start with `good first issue` or a documentation/clarity improvement.

## Design and copy

- Match the existing graphite-and-brass design system, typography, and spacing. Use the UI primitives and surface patterns in `web/src/components`.
- Use real labels, sensible hints, clear empty states, and errors that say what to do next. Avoid vague "Something went wrong" messages when a specific diagnosis is available.
- Do not use em dashes anywhere. Use a plain hyphen, colon, comma, or parentheses instead.
- Load the `modern-web-guidance` skill, or follow its current browser-native recommendations, before frontend work.
- Preserve keyboard access and visible focus outlines. Test dialogs with Escape and Tab, and test phone-width layouts.
- Copy should be honest: describe what a feature does, what the browser controls, what requires the daemon, and what isn't supported. Don't overstate security or install behavior.
- Prefer native browser behaviors (dialogs, media controls, file pickers, browser install) over custom imitations. This follows the Modern Web Guidance recommendations used throughout the interface.

## Architecture and tests

- New engine capabilities should sit behind `engine.Provider` or be isolated in a focused service package.
- New queue state transitions must be guarded by durable state checks.
- Keep the job request snapshot semantics. Don't make fetched metadata or profile changes mutate queued work.
- Tests should use temporary directories and never touch a real user data directory.
- The media, browser, and platform gates use local fixtures and should not rely on live platform availability.
- Avoid broad golden snapshots of the entire UI; prefer targeted assertions and accessible roles/names.

## Documentation

Small behavior changes can be documented in the README and the relevant guide. Larger changes should update architecture/API docs and [CHANGELOG.md](CHANGELOG.md). Screenshots in `docs/screenshots` should use local fixture data, not personal libraries, and should be re-captured when the UI changes meaningfully.

## Security

Never open a public issue with a working exploit, token, cookie, private path, or personal media. Use GitHub's private vulnerability reporting if available for the repository or open a minimal "security question" without details and ask for a private channel. See [SECURITY.md](SECURITY.md).

## Maintainer notes

- The labels file is designed for label-sync tooling; maintainers can apply it with their preferred action or manually.
- The release workflow builds cross-platform binaries with injected version, commit, and date, then attaches archives and a checksum file to the GitHub release. Tag releases as `vX.Y.Z` and update `CHANGELOG.md`.
- The embedded PWA in `internal/webui/dist` is generated and committed so a Go-only checkout can build. Regenerate it from `web` when UI changes.
