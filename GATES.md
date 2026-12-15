# Gates: Mediapump v0.1 release

OWNS: cmd/**, internal/**, web/**, scripts/**, docs/**, .github/**, README.md, GATES.md, Makefile, go.mod, go.sum

Scope: Deliver Mediapump as a working local-first PWA with a persistent Go daemon, real yt-dlp/FFmpeg pipeline, SQLite persistence, and a polished, accessible interface.

Last full gate run: **2026-12-15 17:49 EAT** on Linux amd64 with Go 1.26.0, Node 24.18.0, pnpm 11.9.0, yt-dlp 2026.10.21, FFmpeg 4.4.2, and Google Chrome. The same gates run in CI via `.github/workflows/ci.yml`.

- [x] G1: The Go daemon compiles, vets cleanly, and its unit and API integration tests pass.
  CHECK: node scripts/gates/go-quality.mjs
  EXPECT: go quality gate passed
  EVIDENCE: `go vet ./...`, `go test -count=1 ./...`, and `go build -o bin/mediapumpd ./cmd/mediapumpd` passed. Tests passed in `internal/access`, `internal/config`, `internal/httpapi`, `internal/organizer`, `internal/selector`, and `internal/urlinfo`; API tests cover sessions, CSRF, Host/Origin guards, settings/profile validation, cookie upload/export sanitation, config import, file containment, and job/queue endpoints. An additional `go test -race ./...` run passed. Final log: `go quality gate passed`.

- [x] G2: The React PWA passes strict type checks and tests and produces a production build.
  CHECK: node scripts/gates/web-quality.mjs
  EXPECT: web quality gate passed
  EVIDENCE: `pnpm install --frozen-lockfile`, `pnpm typecheck`, `pnpm test` (3 files / 18 tests), `pnpm lint` (0 errors), `pnpm format:check`, and `pnpm build` passed. The production build produced the manifest, service worker, icons, and 83 precache entries (70 built asset files). The gate also verifies that no font is inlined into CSS (which would violate the daemon's `font-src 'self'` CSP) and that the production index has no inline script. Final line: `web quality gate passed`.

- [x] G3: The real provider downloads and processes a local FFmpeg fixture through yt-dlp, and FFmpeg conversion produces a verified output.
  CHECK: node scripts/gates/media-pipeline.mjs
  EXPECT: media pipeline gate passed
  EVIDENCE: Generated a 640×360 H.264/AAC MP4 fixture with FFmpeg, served it over loopback, started a fresh daemon with `--allow-generic-urls`, authenticated with the bearer token, analyzed it through `/api/v1/analyze`, queued and completed a real yt-dlp download through the production worker, and ingested it into the library. ffprobe confirmed video:h264 + audio:aac in the source and audio:mp3 in the converted output. The resulting MP3 was re-ingested into the library. Final line: `media pipeline gate passed`.

- [x] G4: The production daemon serves the installable PWA, enforces local API protections, and completes a browser download-to-library flow without console or accessibility violations.
  CHECK: node scripts/gates/browser-e2e.mjs
  EXPECT: browser e2e gate passed
  EVIDENCE: Rebuilt and started the production shell; confirmed manifest fields, active service worker, precached app shell with no `/api/` entries, and zero Chrome installability errors in a persistent profile. API checks returned 401 for unauthenticated settings, 403 for a cross-origin request, 403 for a non-loopback Host, and 403 `csrf_failed` for a cookie mutation without the marker. Chrome through Playwright reviewed and queued a local fixture, the daemon delivered it into the library, and the library page rendered the native `<video>` element pointing at the Range stream endpoint. axe (WCAG 2 A/AA + 2.1 A/AA) reported zero violations on Overview, the Review dialog, and the Library detail dialog. No browser console errors, page errors, or third-party requests were recorded. Final line: `browser e2e gate passed`.

- [x] G5: Documentation, community files, PWA assets, and repository metadata are complete and internally consistent.
  CHECK: node scripts/gates/repo-hygiene.mjs
  EXPECT: repo hygiene gate passed
  EVIDENCE: All 53 required files exist; documentation sections and relative links resolve; 27 labels are defined with issue-form and Dependabot metadata; CI invokes all five gates; release tags are wired to the release workflow; manifest fields and 192/512/maskable/apple-touch icon dimensions are validated. Final line: `repo hygiene gate passed`.

## Reproduce

Prerequisites: Go 1.26+, Node 24+, pnpm 11.9+, yt-dlp, FFmpeg/FFprobe, and Chrome/Chromium. From the repository root:

```bash
cd web && pnpm install --frozen-lockfile && cd ..
node scripts/gates/go-quality.mjs
node scripts/gates/web-quality.mjs
node scripts/gates/media-pipeline.mjs
node scripts/gates/browser-e2e.mjs
node scripts/gates/repo-hygiene.mjs
```

The media and browser gates use temporary data directories and local fixtures. They never read a real user library and do not need YouTube network access. Set `CHROME_PATH` if Chrome is not installed in a standard location.

## Gate ownership

- G1: daemon, API, store, queue, selector, organizer, access, config.
- G2: PWA source, build, tests, manifest, icons, CSP-sensitive asset checks.
- G3: real yt-dlp + FFmpeg download/convert pipeline.
- G4: production shell, service worker, installability, local API guards, browser flow, accessibility, console, network locality.
- G5: docs, community files, labels, workflows, screenshots, and release metadata.

CI re-runs these on every push to `main`, every pull request, and manual dispatch. Evidence above records the final local v0.1 verification run.
