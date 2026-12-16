# Gates: Mediapump v0.2.2 Rust media studio

OWNS: AGENTS.md, cmd/**, internal/**, rust/**, web/**, scripts/**, docs/**, .github/**, README.md, GATES.md, Makefile, go.mod, go.sum, rust-toolchain.toml

Scope: Deliver a production-ready v0.2.2 release that adds a Rust processing engine, a shared persistent studio queue, image and timeline editors, versioned JSON projects, per-download output folders, and complete fixture, accessibility, and independent review evidence.

Prerequisites: Go 1.26+, Rust 1.91.0, Node 24+, pnpm 11.9+, FFmpeg 4.4+, and Google Chrome or Chromium. The release gates use local fixtures and do not require live platform network access.

- [x] G1: The Go daemon and Rust engine compile, format/vet cleanly, and their unit and API integration tests pass.
  CHECK: node scripts/gates/go-quality.mjs and make rust-test
  EXPECT: go quality gate passed and the Rust test suite passed
  EVIDENCE: 2026-12-16: `node scripts/gates/go-quality.mjs` passed after the final reviewer fixes. `go vet ./...`, `go test -count=1 ./...`, and the daemon build passed. `make rust-test` passed `cargo fmt --check`, `cargo clippy --all-targets -- -D warnings`, and 30 Rust tests. Race checks passed for the studio, store, queue, library, and HTTP packages. The Go suite now includes the v1-to-v2 backfill migration, atomic dispatch and running-worker controls, output reservations, staging containment, flat output destinations, image-batch source mapping, suffix validation, legacy compatibility fields, image project links, processor path validation, project kind immutability, unsupported import rejection, filter staging, remux copy behavior, and FFmpeg 4.4 subtitle rendering. A Windows CI job runs the process-tree test.

- [x] G2: The React PWA passes type checks, tests, linting, formatting, and a production build.
  CHECK: node scripts/gates/web-quality.mjs
  EXPECT: web quality gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/web-quality.mjs` passed after the final reviewer fixes. Type checks, 21 web tests, lint (warnings only for pre-existing/fast-refresh helpers), Prettier checking, and the production PWA build passed with version 0.2.2. The rebuilt shell is committed with the release.

- [x] G3: The native engine downloads and post-processes a local fixture end to end, studio image/frame/project operations run through the Rust processor, FFmpeg conversion produces verified output, and the command-line downloader works with locking and installation.
  CHECK: node scripts/gates/media-pipeline.mjs
  EXPECT: media pipeline gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/media-pipeline.mjs` passed after the final reviewer fixes. The fixture was analyzed, downloaded, ingested, probed as h264/aac, and converted to a verified MP3. The gate also validated Studio capabilities and waveform output, uploaded two images, ran image batch, contact sheet, and frame extraction through the Rust engine, and verified project version history. It listed formats through `mediapumpd download -F`, downloaded through the bare-URL shorthand, confirmed library ingestion, exercised the concurrent same-command lock, and ran `make install` into a temporary PATH entry that contained and resolved both `mediapumpd 0.2.2` and `mediapump-processor`.

- [x] G4: The production daemon serves an installable, accessible PWA that enforces local API protections, uses per-download output folders, and runs the studio tools through the shared queue.
  CHECK: node scripts/gates/browser-e2e.mjs
  EXPECT: browser e2e gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/browser-e2e.mjs` passed in its final pass with screenshot capture. API protections, installability, service worker, composer-to-library download with a custom typed output folder, image-stream MIME type, Universal Converter queue flow, Image Studio upload/preview/queue, Video Editor project export, Audio Editor export, Processing Queue, Settings processor and concurrency fields, install invitation behavior in tabs and simulated standalone mode, local-only requests, console cleanliness, and axe checks on each new surface passed. The optional `MEDIAPUMP_CAPTURE_SCREENSHOTS=1` run refreshed the README gallery with the v0.2.2 navigation, studio pages, and processing queue.

- [x] G5: Documentation, community files, PWA assets, AGENTS.md, Rust and release metadata, and repository links are complete, internally consistent, free of em dashes, and free of external extractor dependencies.
  CHECK: node scripts/gates/repo-hygiene.mjs
  EXPECT: repo hygiene gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/repo-hygiene.mjs` passed after the final GATES.md evidence, version 0.2.2 metadata, Rust layout and docs, refreshed screenshots, rebuilt PWA assets, and release workflow updates. No U+2014 characters, no external extractor dependencies, no volatile install API usage, documentation links resolved, version metadata consistent, and no pending gate evidence.

- [x] G6: The daemon skips busy loopback ports in automatic mode, keeps explicit addresses strict, and automatically opens the app after first-run setup.
  CHECK: node scripts/gates/port-resilience.mjs
  EXPECT: port resilience gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/port-resilience.mjs` passed after the v0.2.2 changes; busy saved-port fallback, first-run browser launch, restart reuse of the saved port without relaunch, automatic service unit generation with the port recorded, and strict explicit-address failure were verified.

- [x] G7: The native extractors analyze and download fixture media for YouTube, TikTok, and Instagram, including audio-only selection and platform-specific URL handling.
  CHECK: node scripts/gates/platform-extractors.mjs
  EXPECT: platform extractor gate passed
  EVIDENCE: 2026-12-16: `node scripts/gates/platform-extractors.mjs` passed after the v0.2.2 engine and version updates; fixtures covered YouTube merge and default audio tracks, TikTok page variants and image-post rejection, Instagram embed and image/carousel rejection, generic media, and channel and playlist parsing.

- [x] G8: An independent review agent has reviewed the complete release diff, all blocking findings are fixed, and the validated commit and tag are pushed to the remote.
  EVIDENCE: 2026-12-16: independent reviewer agent `reviewer` inspected the complete staged v0.2.2 diff. Its first verdict was changes required with ten blocking findings: duplicate studio worker dispatch and pause/resume races, concurrent output overwrites, missing library-kind and legacy conversion backfills, flat output dropping the destination, image suffix traversal and non-atomic batch names, project filtergraph injection, lost image batch selection and project links, Windows child-process cancellation, and stale version fallbacks and screenshots. I fixed each finding and added migration, worker-control, output-reservation, staging, suffix, filter-color, image-project, settings, project-kind, and Windows process-tree tests. The reviewer re-checked the fix delta and confirmed the ten fixes were present, but reported four further release blockers: GitHub artifact upload strips execute bits from the Rust processor; remux mode still re-encoded because full-duration trims and auto codecs bypassed the copy gate; apostrophes in filter-referenced paths broke FFmpeg quoting; and the shared font temp path raced and was predictable. I fixed all four: release packaging restores processor execute bits and smoke-checks extracted archives, remux mode copies with auto codecs and only trims when requested, filter-referenced files are staged to unique safe names while FFmpeg runs in that temp working directory, project subtitle tracks use split/overlay gating that works on FFmpeg 4.4, and bundled fonts use unique guarded temp files. The reviewer then re-checked the fix delta and returned "Verdict: pass. No remaining release-blocking findings." It confirmed the packaging execute-bit and license checks, remux stream copy, safe filter path staging, unique font files, non-ASCII color validation, image project load order, and Windows process-tree CI. The validated commit and annotated tag `v0.2.2` were pushed to origin, and the tag-triggered release workflow packages matching daemon and processor pairs.

## Manual live smoke checks

The v0.2 live checks were run on 2026-12-15 against the final v0.2 daemon binary with FFmpeg 4.4.2 and real public platform links. They are not required CI gates and are recorded separately from the fixture-based gates.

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

The v0.2.2 release changes local processing and the studio UI and does not add new platform extraction paths. No new live platform checks were required; the media and browser gates cover the new Rust engine, shared queue, image library, editors, project versions, and output folders with local fixtures.

Local processor edge-case checks were run with the v0.2.2 Rust binary and FFmpeg 4.4.2. They are not required CI gates:

- A source video and subtitle path containing `it's` was converted through the processor with `TMPDIR` containing an apostrophe. The subtitle was burned correctly after filter-path staging.
- A video project with a text overlay and a subtitle track was exported with the same apostrophe paths and `TMPDIR`. The export produced H.264/AAC and worked on FFmpeg 4.4.2 after the split/overlay subtitle change.
- A full-input remux with `mode: "copy"` and automatic video/audio codecs produced an MKV with the original MPEG-4 video and PCM audio, confirming stream copy rather than re-encode.
