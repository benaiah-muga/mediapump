# Gates: Mediapump v0.2.1 YouTube range and CLI fix

OWNS: AGENTS.md, cmd/**, internal/**, web/**, scripts/**, docs/**, .github/**, README.md, GATES.md, Makefile, go.mod, go.sum

Scope: Deliver a production-ready v0.2.1 follow-up that fixes YouTube full-range media downloads, adds bounded range chunking, provides an installable command-line downloader, and completes fixture, live smoke, and independent review evidence.

Prerequisites: Go 1.26+, Node 24+, pnpm 11.9+, FFmpeg 4.4+, and Google Chrome or Chromium. The release gates use local fixtures and do not require live platform network access.

- [x] G1: The Go daemon compiles, vets cleanly, and its unit and API integration tests pass.
  CHECK: node scripts/gates/go-quality.mjs
  EXPECT: go quality gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/go-quality.mjs` passed after the final lock-retention delta; `go test -count=1 ./...`, `go vet ./...`, and race tests for the engine, command, access, queue, and redact packages passed; the daemon was rebuilt.

- [x] G2: The React PWA passes type checks, tests, linting, formatting, and a production build.
  CHECK: node scripts/gates/web-quality.mjs
  EXPECT: web quality gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/web-quality.mjs` passed after the v0.2.1 UI fallback and version updates; type checks, 20 web tests, lint, Prettier checking, and the production PWA build passed. The rebuilt shell is committed with the release.

- [x] G3: The native engine downloads and post-processes a local fixture end to end, FFmpeg conversion produces verified output, and the command-line downloader works with locking and installation.
  CHECK: node scripts/gates/media-pipeline.mjs
  EXPECT: media pipeline gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/media-pipeline.mjs` passed after the final delta. The fixture was analyzed, downloaded, ingested, probed as h264/aac, and converted to a verified MP3. The gate also listed formats through `mediapumpd download -F`, downloaded through the bare-URL shorthand with flags after the URL, ingested the result into the library, ran two real concurrent downloads where one succeeded and one reported the lock, verified the retained lock file, and ran `make install` into a temporary PATH entry that resolved `mediapumpd 0.2.1`.

- [x] G4: The production daemon serves an installable, accessible PWA that enforces local API protections and prompts browser users to install it.
  CHECK: node scripts/gates/browser-e2e.mjs
  EXPECT: browser e2e gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/browser-e2e.mjs` passed after the v0.2.1 version and UI fallback updates; API protections, installability, service worker, composer-to-library download, install invitation behavior in tabs and simulated standalone mode, local-only requests, console cleanliness, and axe checks passed.

- [x] G5: Documentation, community files, PWA assets, AGENTS.md, and repository metadata are complete, internally consistent, free of em dashes, and free of external extractor dependencies.
  CHECK: node scripts/gates/repo-hygiene.mjs
  EXPECT: repo hygiene gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/repo-hygiene.mjs` passed after the final GATES.md evidence, version, docs, and rebuilt PWA assets; no U+2014 characters, no external extractor dependencies, no volatile install API usage, version 0.2.1 metadata consistent, documentation links resolved, and no pending gate evidence.

- [x] G6: The daemon skips busy loopback ports in automatic mode, keeps explicit addresses strict, and automatically opens the app after first-run setup.
  CHECK: node scripts/gates/port-resilience.mjs
  EXPECT: port resilience gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/port-resilience.mjs` passed after the v0.2.1 changes; busy saved-port fallback, first-run browser launch, restart reuse of the saved port without relaunch, automatic service unit generation with the port recorded, and strict explicit-address failure were verified.

- [x] G7: The native extractors analyze and download fixture media for YouTube, TikTok, and Instagram, including audio-only selection and platform-specific URL handling.
  CHECK: node scripts/gates/platform-extractors.mjs
  EXPECT: platform extractor gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/platform-extractors.mjs` passed after the v0.2.1 YouTube client and media-header changes; fixtures covered YouTube merge and default audio tracks, TikTok page variants and image-post rejection, Instagram embed and image/carousel rejection, generic media, and channel and playlist parsing.

- [x] G8: An independent review agent has reviewed the complete release diff, all blocking findings are fixed, and the validated commit and tag are pushed to the remote.
  EVIDENCE: 2026-12-16: independent reviewer agent `reviewer` inspected the complete staged v0.2.1 diff. The first verdict was changes required for concurrent CLI temporary-file corruption and ten material CLI, installer, classification, documentation, and safety issues. I added a retained per-job flock, analysis retries, install/PATH checks, corrected systemd unit documentation, range error classification and tests, per-client media headers, channel metadata handling, library-ingest failure exits, terminal sanitization, UI version fallbacks, and narrowed top-level flag documentation. The reviewer re-inspected the complete diff and returned "Verdict: pass"; a final delta for retained lock files, retry wording, and an ingest-failure test was confirmed with "Final verdict remains: pass." The validated commit and annotated tag `v0.2.1` were pushed to origin.

## Manual live smoke checks

These were run on 2026-12-15 against the final v0.2 daemon binary with FFmpeg 4.4.2 and real public platform links. They are not required CI gates and are recorded separately from the fixture-based gates.

- YouTube `jNQXAC9IVRw`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar.
- TikTok `7195741644585454894`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar using the supported public page variant.
- Instagram `CmCVWoIr9OH`: analyzed and downloaded as MP4 with a JPEG thumbnail sidecar.
- YouTube channel `@jawed/videos`: analyzed as a channel with 1 entry.
- YouTube playlist `PLBCF2DAC6FFB574DE`: analyzed as a playlist with 10 entries.
- The final binary also passed the fixture-based media and browser flows and the reviewer's static checks. Instagram image posts and image or mixed carousels were explicitly tested as unsupported, and TikTok image posts are rejected with tests.

The v0.2.1 follow-up checks were run on 2026-12-16 with the v0.2.1 CLI and daemon binary and FFmpeg 4.4.2. They are also outside the required CI gates.

- YouTube `aq-dKT1Qijk` with `?list=PLVso_OMUh1Wc`, the reported failure: analysis returned 57 formats, including 144p H.264, VP9, and language-specific audio. The daemon retry of the previously cancelled partial completed a 49,466,362-byte MKV at about 6MB/s. `ffprobe` reported H.264 480p, Opus stereo with the `eng` language tag, and 1737.781s duration. The CLI downloaded the same video to a separate output folder at the same size; a later CLI download after the per-client header change also completed.
- YouTube playlist `PLBCF2DAC6FFB574DE` with `--limit 3`: analyzed 3 of 13 entries. YouTube channel `@jawed/videos`: analyzed 1 entry (`jNQXAC9IVRw`). Both ran through the v0.2.1 player client.
- The command-line downloader was also exercised against local fixtures for format listing, direct download, library ingestion, concurrent invocation locking, and `make install` resolution from PATH in the required media gate.
