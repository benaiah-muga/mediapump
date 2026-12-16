# Setup

This guide takes you from a fresh machine to a running daemon, an installed app, and background automation. All commands are run from the repository root unless noted.

## 1. Install prerequisites

### Go (daemon)

Mediapump v0.2 targets **Go 1.26+** (`go.mod` declares `go 1.26.0`). Install Go from [go.dev/dl](https://go.dev/dl/) or use a version manager. Verify:

```bash
go version
```

The Go toolchain can download the required language version automatically when `GOTOOLCHAIN=auto` is enabled, but a recent Go installation is recommended.

### Rust (processing engine)

Mediapump v0.2.2 builds the local `mediapump-processor` sidecar with **Rust 1.91.0**. The repository pins this in `rust-toolchain.toml`; run `cargo --version` inside the checkout to confirm rustup selected it.

```bash
cargo --version
```

The sidecar handles image processing, analysis, waveforms, and video and audio project renders. It is not an external downloader. The Go daemon still owns downloads, SQLite, scheduling, retries, library ingest, and the API.

### Node.js and pnpm (PWA)

Use **Node 24+** and **pnpm 11.9+**.

```bash
node --version
corepack enable
pnpm --version
```

`web/pnpm-lock.yaml` and `web/pnpm-workspace.yaml` are committed. `pnpm-workspace.yaml` also records the approved build script for esbuild, so a fresh `pnpm install` should not block on ignored builds.

### Native extraction engine

Mediapump v0.2 has an in-process extraction and download engine. There is no external downloader binary, Python runtime, or update endpoint to install. The engine supports YouTube videos, playlists, channels, and Shorts; TikTok videos; Instagram video posts and reels; and opt-in direct media or Open Graph pages. Image-only posts and carousels are not supported. The separate Rust `mediapump-processor` sidecar performs local image work and project renders; it does not extract platform pages.

For public content, no extra setup is required beyond FFmpeg and FFprobe. For content that requires a signed-in session, use **Settings → Access** to read legitimate cookies from a browser where you are already signed in, or upload a Netscape-format `cookies.txt`. Mediapump does not solve CAPTCHAs or bypass DRM, paywalls, authentication, or age gates.

### FFmpeg and FFprobe

Both binaries must be on `PATH`, or configured in Settings → Engine.

Linux (Debian/Ubuntu):

```bash
sudo apt-get update
sudo apt-get install -y ffmpeg
```

macOS:

```bash
brew install ffmpeg
```

Windows: install a trusted FFmpeg build (for example via winget or a release from the FFmpeg project) and add its `bin` directory to `PATH`; confirm with `ffmpeg -version` and `ffprobe -version`.

### A browser

- Chromium-based browsers (Chrome, Edge, Brave, Chromium) provide the best PWA install experience on desktop.
- Safari supports **File → Add to Dock** on macOS.
- Firefox supports installation in versions/platforms where the browser exposes it. The app shows a persistent install invitation that opens browser-specific instructions; the browser's own install control performs the installation.
- Chrome or Chromium is required to run the browser gate locally (Playwright drives the system browser; it does not bundle one with this repo).

## 2. Build

```bash
make install-web
make build
make install
```

`make build` builds the Rust processor, the PWA, and the daemon. `make install` installs both `mediapumpd` and `mediapump-processor` into `~/.local/bin` and warns when that directory is not currently on `PATH`. Set `BINDIR` to another directory on your `PATH` if you prefer. The rest of this guide uses `mediapumpd`; substitute `./bin/mediapumpd` if you skip the install step.

Why this order? The Go binary embeds the built PWA from `internal/webui/dist`. Building Go before the web bundle produces a daemon serving whatever was in `dist` at that moment. The processor is built before installation so the daemon finds it beside itself. Always rebuild the PWA before rebuilding the daemon when UI or manifest files change.

The individual Makefile targets are:

```bash
make processor    # build mediapump-processor
make web          # build the embedded PWA
make build        # build the PWA, Rust processor, and daemon
```

### Verify the toolchain

```bash
mediapumpd doctor
```

`doctor` checks the data folder, native engine readiness, FFmpeg and FFprobe availability, the Rust processor, and the selected port. It reports problems without starting a long-lived server. If the processor is not found, install it beside `mediapumpd`, set `MEDIAPUMP_PROCESSOR_PATH`, or configure it in Settings → Engine.

## 3. Run

```bash
mediapumpd serve --open
```

Defaults:

- Address: `127.0.0.1:8787`, or the port saved from the last successful run
- Data directory: platform default (see below)
- Download directory: platform default (see below)

Open the URL printed by the daemon. With no explicit address configured, Mediapump uses the saved port when one exists, or `127.0.0.1:8787` otherwise. If that port is busy, it tries the next 12 loopback ports and finally an ephemeral loopback port. It records the effective port in the data directory's `port` file. An explicit `--addr` or `MEDIAPUMP_ADDR` stays strict unless you also pass `--auto-port`.

The daemon creates its directories, SQLite database, session/token secrets, and seeded profiles on first run. The first successful startup with no browser-open marker opens the app in your default browser when a desktop session is available.

Useful flags:

```text
--addr ADDR                    loopback address (non-loopback addresses are rejected)
--auto-port                    with an explicit address, fall back to the next free loopback port
--data-dir DIR                 private state: database, logs, secrets, cache
--download-dir DIR             first-run default media folder
--web-dir DIR                  serve a local PWA build instead of the embedded one
--allowed-origin URL           allow a development browser origin (repeatable)
--allow-generic-urls           allow direct media URLs and Open Graph video pages
--log-level debug|info|warn|error
--open                         open the default browser after startup
--no-open                      never open the browser automatically
```

`--open` uses the platform's browser opener. The first successful startup also opens the browser automatically unless `--no-open` is set. In headless or container environments, pass `--no-open` and open the URL from a forwarded browser.

### Default directories

| | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Data | `~/.local/share/mediapump` (or `$XDG_DATA_HOME/mediapump`) | `~/Library/Application Support/Mediapump` | `%LOCALAPPDATA%\Mediapump` |
| Downloads | `~/Downloads/Mediapump` (or `$XDG_DOWNLOAD_DIR/Mediapump`) | `~/Downloads/Mediapump` | `%USERPROFILE%\Downloads\Mediapump` |

Environment overrides: `MEDIAPUMP_ADDR`, `MEDIAPUMP_DATA_DIR`, `MEDIAPUMP_DOWNLOAD_DIR`, `MEDIAPUMP_FFMPEG_PATH`, `MEDIAPUMP_FFPROBE_PATH`, `MEDIAPUMP_PROCESSOR_PATH`. `XDG_DATA_HOME` and `XDG_DOWNLOAD_DIR` are honored on Linux. Command-line flags take precedence for the daemon. The processor environment variable takes precedence over the Engine setting, which takes precedence over a sibling `mediapump-processor` and then `PATH`.

### Command-line downloads

The installed command can download without opening the browser or starting the daemon:

```bash
mediapumpd download https://www.youtube.com/watch?v=aq-dKT1Qijk
mediapumpd download -F https://youtu.be/aq-dKT1Qijk
mediapumpd download --profile audio-only --audio-format mp3 URL
mediapumpd download -P ~/Downloads --flat URL
```

`mediapumpd URL` is shorthand for `mediapumpd download URL`. Flags can follow the URL. To place flags before the URL, use `mediapumpd download`, for example `mediapumpd download -F URL`. Formats, profiles, cookies, retry behavior, FFmpeg paths, and the download folder come from the same settings and profiles as the app.

- `-F` or `--list-formats` lists source IDs, resolution, codecs, language, protocol, and sizes.
- `-f` or `--format ID` selects an exact format ID. Audio-only IDs automatically switch to audio mode.
- `--quality`, `--container`, `--audio-only`, `--audio-format`, and `--audio-bitrate` override the selected profile.
- `--cookies FILE` and `--cookies-from-browser BROWSER[:PROFILE]` apply credentials for one run. Normal access settings remain active when they are omitted.
- Playlist and channel URLs expand automatically. `--limit N` caps the number of entries.
- `-P` or `--download-dir` changes the output root for this run. `--flat` skips organization folders. Completed files inside the configured download folder are added to the library unless `--no-library` is passed. The desktop review can choose a per-download output folder and the same flat behavior for individual jobs.
- The CLI retries retryable analysis, media transfer, and range errors with the app's retry count and backoff. Ctrl+C keeps partial data and cancels the request; rerunning the same command resumes. Terminal failures remove hidden partial files.
- Only one command can download the same URL into the same output folder at once. A competing command exits with a clear message instead of sharing partial files.
- If library ingestion fails, the command exits nonzero after the file is downloaded. Use `--no-library` to skip ingestion intentionally.
- `-o` or `--output-template` changes the filename template. It must end with `.%(ext)s`. `--quiet` suppresses progress.
- Direct CLI downloads are not queue jobs and do not appear in Download History. They do appear in the library when ingest succeeds.

## 4. First-run setup

1. The app opens to the Overview. The daemon is already connected and has created a secret API token. No account or sign-in is required. If you opened Mediapump in a browser tab, an Install Mediapump invitation is shown above the content.
2. Paste a YouTube, TikTok, or Instagram link into the composer. Press **Enter** or **Review**.
3. Review formats, profile, container, codecs, subtitles, destination, schedule, and the per-download output folder. Add it to the queue.
4. Watch progress in Downloads. The completed file is ingested into the Media Library. Images, converted files, and Studio exports use the same library.
5. Open **Studio** for Universal Converter, Image Studio, Video Editor, Audio Editor, and the shared Processing Queue. Projects can be saved as versioned JSON and exported back into the library.
6. Open **Settings** to choose your download folder, concurrency, retry behavior, bandwidth windows, notifications, cookies, the Rust processor path, and theme.
6. Configure the daemon to start at login (next section).

If you want access to content that requires a signed-in platform session, open **Settings → Access**:

- **Browser cookies:** choose the browser and profile where you're signed in.
- **Uploaded cookies.txt:** upload a Netscape-format cookie export.

Only use cookies you're entitled to use. Mediapump does not solve CAPTCHAs or bypass DRM. A failed access challenge produces a diagnosis and a legitimate remedy, not an evasion strategy.

## 5. Install the app

PWA installation is controlled by the browser.

| Browser | How to install |
| --- | --- |
| Chrome / Edge / Chromium | Use the install icon in the address bar (it often looks like a small monitor with a down arrow), or the browser menu → **Install Mediapump** / **Install app** / **Apps → Install this site as an app**. |
| Safari (macOS) | **File → Add to Dock** (or Share → Add to Dock where available). |
| Firefox | Use the app/install action exposed by your Firefox version and platform. The in-app invitation explains this route; the browser performs installation. |

The app shows an Install Mediapump invitation until it runs in standalone mode. The invitation and the topbar **Install app** button open instructions for the browser's native installation route and note that the installed app is only the control surface. The browser performs the installation.

After installation:

- The app opens in a standalone window and appears in your OS launcher.
- The service worker precaches the shell. A new version triggers an in-app **Reload** prompt.
- **The daemon must still be running.** If it stops, open the app and use the recovery screen to start/reconnect the daemon.
- There is no system tray icon in v0.2.

## 6. Keep the daemon running at login

```bash
mediapumpd install-service
```

The command selects a free loopback port, records it, and installs an appropriate per-user mechanism. The installed unit passes `--no-open`, so login does not launch a browser tab. When installed without an explicit address, the unit reads the saved port and can move to the next free loopback port if a later conflict occurs. An explicit service address passes `--auto-port` only when you requested it.

- **Linux:** a systemd user unit. Check it with `systemctl --user status mediapump` and logs with `journalctl --user -u mediapump`.
- **macOS:** a LaunchAgent in the user's `LaunchAgents` directory.
- **Windows:** a sign-in Task Scheduler task for the current user.

Pass `--addr` or `--data-dir` if you used non-defaults:

```bash
mediapumpd install-service --addr 127.0.0.1:8787 --data-dir "$HOME/.local/share/mediapump"
```

The installed unit points at the absolute binary path from when you ran the installer. Moving the binary or changing paths requires reinstallation:

```bash
mediapumpd uninstall-service
mediapumpd install-service
```

Linux user services start with the user session. For a headless machine that should keep running without an active login, enable lingering for your user according to your distribution's systemd configuration; that is an operating-system setting, not something the app enables automatically.

**What survives what?**

- Closing the PWA window: queued and active work continues in the daemon.
- Restarting the daemon: interrupted jobs/conversions are recovered from SQLite.
- Restarting the computer: nothing runs until you log in (or the login service starts). With the login service installed, checks, schedules, and queue processing restart automatically.
- Logging out while an unregistered daemon is running: it stops; queues resume next start.

## 7. Development loop

Run the daemon on the default API port:

```bash
mediapumpd serve --allowed-origin http://localhost:5173 --allowed-origin http://127.0.0.1:5173
```

In another terminal:

```bash
cd web
pnpm dev
```

Vite serves on `http://localhost:5173` and proxies `/api` to `http://127.0.0.1:8787` by default. Set `VITE_API_PROXY` if the daemon uses another address. The daemon allows those origins only because you passed `--allowed-origin`.

The production flow is different: after `pnpm build`, the daemon serves the embedded app and API from the same loopback origin. The Vite dev server is not a standalone product.

Other useful checks:

```bash
cd web
pnpm typecheck
pnpm test
pnpm lint
pnpm build

cd ..
go vet ./...
go test ./...

cd rust/mediapump-processor
cargo test
```

Full gate definitions and commands are in [GATES.md](../GATES.md) and [DEVELOPMENT.md](DEVELOPMENT.md). The browser, media pipeline, and platform extractor gates generate or mock their own local media fixtures; they do not need live platform access or an account.

## 8. Upgrading

```bash
git pull
make install-web
make install
```

`make install` rebuilds the PWA, the Rust processor, and the daemon, then installs both binaries. Restart the user service after upgrading if it is running (`systemctl --user restart mediapump` on Linux).

If you installed the login service, restart it (or log out/in). If that service was installed from v0.1, v0.2.0, or a checkout, run `mediapumpd install-service` again after upgrading so it uses the installed binary and current port behavior, then restart it. Your data directory, download folder, library, playlists, and settings stay where they are. Back up the data directory before major upgrades if the library matters to you.

The settings export/import feature is the supported way to move configuration between machines. Exports never contain cookies or the API token. If you want to keep cookies, export them separately from the browser and upload them on the target machine; never copy `secrets.json` into a shared location.

## 9. Backups and moving data

Private data (SQLite, logs, cache, secrets, cookies) lives in the data directory. Media files live in the download directory (and possibly library roots).

For a consistent backup:

1. Stop the daemon (or log out of the session).
2. Copy the data directory and the download directory.
3. Protect the backup: `secrets.json`, the cookie file, and your library history are private.

A SQLite file copied while the daemon is running may be inconsistent. Use the stop-copy-start sequence or a SQLite-aware backup tool. The settings export is convenient for configuration but is not a full library backup.

## 10. Troubleshooting

### The app says the daemon isn't answering

- Start the daemon: `mediapumpd serve` (or use the installed login service).
- Open the app at the origin you used to install it, or try **http://127.0.0.1:8787**. The daemon prints its actual address, and the selected port is saved in the data directory.
- Check that a proxy/VPN isn't intercepting loopback traffic.
- Check the daemon logs in the data directory (`logs/`) and run `mediapumpd doctor`.
- Browsers in some configurations block local network requests for the page; allow local network access for this site, then retry.

### Port already in use

Run `mediapumpd doctor`. In automatic mode, Mediapump tries the next loopback ports and prints the address it selected; no manual action is needed. An explicit `--addr` or `MEDIAPUMP_ADDR` is strict unless you also pass `--auto-port`.

To pick a specific loopback port:

```bash
mediapumpd serve --addr 127.0.0.1:8788 --open
```

The app and API must use the same origin. If the effective port changes, open the new origin; the installed app is pinned to the origin used at install time, so reinstall from the new origin if needed.

### The native engine cannot download a public link

- A platform may return a verification page or require a signed-in session. Import legitimate cookies in Settings → Access, or use the browser where you are signed in.
- Image-only posts and image or mixed carousels are unsupported. Review the message in the composer.
- For local lab fixtures, start the daemon with `--allow-generic-urls`. Generic links preserve `http://` when the fixture server is HTTP. Normal intake uses the supported platform links.
- Site behavior changes over time. Install a newer Mediapump release when extraction stops working; there is no separate extractor updater.

### "Couldn't read the chosen browser cookies"

- Close the browser and retry; some browsers lock their cookie database.
- Check that the browser/profile name is correct.
- Prefer the profile where you're actually signed in.
- If browser reading is impractical, export a cookies.txt file and upload it in Settings → Access.

### "The platform asked for a sign-in check"

Import legitimate cookies from a signed-in browser, wait a few minutes, and retry. Mediapump intentionally does not solve CAPTCHAs or bypass authentication. Lower concurrency and avoid aggressive retry loops if rate limits are involved. TikTok may present a verification page; retrying without cookies may not help.

### FFmpeg or Rust processor missing / processing failures

- Confirm `ffmpeg`, `ffprobe`, and `mediapump-processor` are on `PATH`, beside `mediapumpd`, or configured in Settings → Engine. `MEDIAPUMP_PROCESSOR_PATH` is the environment override.
- Open Engine Diagnostics and re-run the check. The Studio capabilities endpoint and `mediapumpd doctor` also report the processor. A missing processor fails Studio jobs with an engine message; downloads that do not need post-processing can still run, but conversions require it.
- Try MKV or Original container; some codec combinations cannot be muxed into MP4 without re-encoding.
- Use the Converter with a re-encode mode for incompatible containers.

### The browser isn't offering an install prompt

That is the browser's decision. Use the address-bar or menu install action. Mediapump shows an Install Mediapump invitation in a browser tab, but deliberately does not call the volatile install-event APIs or pretend that a page can install itself. On iOS/iPadOS, Safari's share sheet **Add to Home Screen** is the browser-native option; on macOS Safari, use **File → Add to Dock**. Requirements and availability vary by browser version.

### Notifications don't appear

- Browser notifications require permission for this origin and only appear while the app is open.
- Desktop notifications are sent by the daemon and are best effort; some desktop environments need a notification daemon (`notify-send`/D-Bus).
- Check the event toggles in Settings → Notifications. A specific event may be disabled even when desktop/browser delivery is on.

### A library file is missing

The Library shows missing records so you can fix them:

- Put the file back at its expected path, then run Reconcile.
- If the file moved inside a managed folder, Reconcile can reattach it.
- If it's gone permanently, remove the record; delete-file actions affect disk and require confirmation.

### I can't find the logs

The data directory contains `logs/` (rotating JSON logs). `GET /api/v1/daemon` shows the data directory, database path, and log directory. `mediapumpd doctor` prints useful environment diagnostics.

### Resetting things

- **Settings → Import & export → Reset all settings** resets preferences while keeping the current download folder, custom profiles, videos, library, playlists, channel records, and history. It also resets access mode to none but does not delete an uploaded cookie file.
- Uploaded cookies can be removed in Settings → Access.
- Clearing download history removes queue records, not files.
- Deleting a library file from the Library UI asks for confirmation before removing media from disk.
- Removing the login service: `mediapumpd uninstall-service`. Remove the data/download directories manually only if you intend to lose everything.

## Next steps

- Read [ARCHITECTURE.md](ARCHITECTURE.md) for the data flow and design.
- Use [API.md](API.md) for scripts and integrations.
- Run the release gates in [GATES.md](../GATES.md).
- Review [REMOTE.md](REMOTE.md) before considering any network exposure.
