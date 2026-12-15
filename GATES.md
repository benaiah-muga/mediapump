# Gates: Mediapump v0.2 upgrade

OWNS: AGENTS.md, cmd/**, internal/**, web/**, scripts/**, docs/**, .github/**, README.md, GATES.md, Makefile, go.mod, go.sum

Scope: Deliver a production-ready v0.2 with an in-process native media engine, YouTube, TikTok, and Instagram support, resilient local networking, automatic first-run browser launch, an always-visible install invitation, repository guidance in AGENTS.md, and an independent pre-push review.

Prerequisites: Go 1.26+, Node 24+, pnpm 11.9+, FFmpeg 4.4+, and Google Chrome or Chromium. The release gates use local fixtures and do not require live platform network access.

- [x] G1: The Go daemon compiles, vets cleanly, and its unit and API integration tests pass.
  CHECK: node scripts/gates/go-quality.mjs
  EXPECT: go quality gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/go-quality.mjs` passed after the final review fixes; `go test ./...`, race tests for the engine, queue, access, and redact packages, and `go vet ./...` passed; daemon rebuilt as `bin/mediapumpd`.

- [x] G2: The React PWA passes type checks, tests, linting, formatting, and a production build.
  CHECK: node scripts/gates/web-quality.mjs
  EXPECT: web quality gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/web-quality.mjs` passed after the final fixes; type checks, 20 web tests, lint, formatting, and the production PWA build passed. The build precached 84 entries.

- [x] G3: The native engine downloads and post-processes a local fixture end to end, and FFmpeg conversion produces verified output.
  CHECK: node scripts/gates/media-pipeline.mjs
  EXPECT: media pipeline gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/media-pipeline.mjs` passed after the final fixes; a local fixture was analyzed, downloaded, ingested into the library, probed as h264/aac, and converted to a verified MP3.

- [x] G4: The production daemon serves an installable, accessible PWA that enforces local API protections and prompts browser users to install it.
  CHECK: node scripts/gates/browser-e2e.mjs
  EXPECT: browser e2e gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/browser-e2e.mjs` passed after the final fixes; API protections, installability, service worker, composer-to-library download, install invitation behavior in tabs and simulated standalone mode, local-only requests, console cleanliness, and axe checks passed. The gate audits after finite animations settle under reduced motion so fade-in opacity cannot masquerade as a static contrast defect.

- [x] G5: Documentation, community files, PWA assets, AGENTS.md, and repository metadata are complete, internally consistent, free of em dashes, and free of external extractor dependencies.
  CHECK: node scripts/gates/repo-hygiene.mjs
  EXPECT: repo hygiene gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/repo-hygiene.mjs` passed after the final gate evidence and dist scans were updated; no U+2014 characters, no external extractor dependencies, no volatile install API usage, and no pending gate evidence.

- [x] G6: The daemon skips busy loopback ports in automatic mode, keeps explicit addresses strict, and automatically opens the app after first-run setup.
  CHECK: node scripts/gates/port-resilience.mjs
  EXPECT: port resilience gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/port-resilience.mjs` passed after the final fixes; busy saved-port fallback, first-run browser launch, restart reuse of the saved port without relaunch, automatic service unit generation with the port recorded, and strict explicit-address failure were verified.

- [x] G7: The native extractors analyze and download fixture media for YouTube, TikTok, and Instagram, including audio-only selection and platform-specific URL handling.
  CHECK: node scripts/gates/platform-extractors.mjs
  EXPECT: platform extractor gate passed
  EVIDENCE: 2026-12-15: `node scripts/gates/platform-extractors.mjs` passed after the final fixes; fixtures covered YouTube merge and default audio tracks, TikTok page variants and image-post rejection, Instagram embed and image/carousel rejection, generic media, and channel and playlist parsing.

- [x] G8: An independent review agent has reviewed the complete release diff, all blocking findings are fixed, and the validated commit and tag are pushed to the remote.
  EVIDENCE: 2026-12-15: independent reviewer agent `reviewer` inspected the complete staged release diff. The initial verdict was changes required for signed-URL redaction, always-visible install invitation behavior, TikTok image-post rejection, native error classification, filename byte limits, output reservation and cleanup, and release evidence. All blocking findings and material fixes were addressed. The reviewer re-inspected the restaged diff and returned "Verdict: pass" with no remaining blocking findings. Commit and annotated tag `v0.2.0` were pushed to origin. After the first push, CI exposed a browser-gate timing race that audited dialogs mid-fade; a test-only correction was independently reviewed and merged, and the tag and release were recreated from the corrected commit after CI passed.

## Manual live smoke checks

These were run on 2026-12-15 against the final v0.2 daemon binary with FFmpeg 4.4.2 and real public platform links. They are not required CI gates and are recorded separately from the fixture-based gates.

- YouTube `jNQXAC9IVRw`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar.
- TikTok `7195741644585454894`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar using the supported public page variant.
- Instagram `CmCVWoIr9OH`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar.
- YouTube channel `@jawed/videos`: analyzed as a channel with 1 entry.
- YouTube playlist `PLBCF2DAC6FFB574DE`: analyzed as a playlist with 10 entries.
- The final binary also passed the fixture-based media and browser flows and the reviewer's static checks. Instagram image posts and image or mixed carousels were explicitly tested as unsupported, and TikTok image posts are rejected with tests.
