# Setup

This guide takes you from a fresh machine to a running daemon, an installed app, and background automation. All commands are run from the repository root unless noted.

## 1. Install prerequisites

### Go (daemon)

Mediapump v0.1 targets **Go 1.26+** (`go.mod` declares `go 1.26.0`). Install Go from [go.dev/dl](https://go.dev/dl/) or use a version manager. Verify:

```bash
go version
```

The Go toolchain can download the required language version automatically when `GOTOOLCHAIN=auto` is enabled, but a recent Go installation is recommended.

### Node.js and pnpm (PWA)

Use **Node 24+** and **pnpm 11.9+**.

```bash
node --version
corepack enable
pnpm --version
```

`web/pnpm-lock.yaml` and `web/pnpm-workspace.yaml` are committed. `pnpm-workspace.yaml` also records the approved build script for esbuild, so a fresh `pnpm install` should not block on ignored builds.

### yt-dlp (extraction and downloads)

Use a current yt-dlp and make sure the daemon can execute the same binary you test from a shell. A pipx install is the most predictable option:

```bash
pipx install yt-dlp
# or: python3 -m pip install --user --upgrade yt-dlp
yt-dlp --version
```

If your `yt-dlp` is installed outside the daemon's default `PATH`, either:

- Set **Settings → Engine → yt-dlp path** to the executable, or
- Export `MEDIAPUMP_YTDLP_PATH` before starting the daemon:

```bash
export MEDIAPUMP_YTDLP_PATH="$HOME/.local/bin/yt-dlp"
```

> **Snap warning:** A snap-packaged yt-dlp uses a private `/tmp` and may not be able to read Mediapump's data/cookie directory or write into your download folder. The daemon prefers a user-level pip install over a snap on non-Windows systems when it detects one, but the most reliable setup is a pipx/pip install or standalone binary. If yt-dlp reports permissions or temporary-file failures, point the path at that non-snap binary.

Updating matters. YouTube and other sites change extraction behavior over time. `mediapumpd doctor` and the Engine Diagnostics page show the current version. The in-app **Update yt-dlp** action attempts a self-update when the installation supports it; pip/system packages normally need an external update.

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
- Firefox supports installation in versions/platforms where the browser exposes it. The app always shows browser-controlled instructions and does not replace them with a custom prompt.
- Chrome or Chromium is required to run the browser gate locally (Playwright drives the system browser; it does not bundle one with this repo).

## 2. Build

```bash
cd web
pnpm install
pnpm build
cd ..

go build -o bin/mediapumpd ./cmd/mediapumpd
```

Why this order? The Go binary embeds the built PWA from `internal/webui/dist`. Building Go before the web bundle produces a daemon serving whatever was in `dist` at that moment. Always rebuild the PWA before rebuilding the daemon when UI or manifest files change.

A convenience Makefile wraps the steps:

```bash
make build
```

### Verify the toolchain

```bash
./bin/mediapumpd doctor
```

`doctor` checks the data folder, tool discovery, FFmpeg/yt-dlp availability, and the port. It reports problems without starting a long-lived server.

## 3. Run

```bash
./bin/mediapumpd serve --open
```

Defaults:

- Address: `127.0.0.1:8765`
- Data directory: platform default (see below)
- Download directory: platform default (see below)

Open **http://127.0.0.1:8765**. The daemon creates its directories, SQLite database, session/token secrets, and seeded profiles on first run.

Useful flags:

```text
--addr 127.0.0.1:8765          loopback address (non-loopback addresses are rejected)
--data-dir DIR                 private state: database, logs, secrets, cache
--download-dir DIR             first-run default media folder
--web-dir DIR                  serve a local PWA build instead of the embedded one
--allowed-origin URL           allow a development browser origin (repeatable)
--allow-generic-urls           lab flag: allow direct non-YouTube http(s) media URLs
--log-level debug|info|warn|error
--open                         open the default browser after startup
```

`--open` uses the platform's browser opener. In headless or container environments, omit it and open the URL from a forwarded browser.

### Default directories

| | Linux | macOS | Windows |
| --- | --- | --- | --- |
| Data | `~/.local/share/mediapump` (or `$XDG_DATA_HOME/mediapump`) | `~/Library/Application Support/Mediapump` | `%LOCALAPPDATA%\Mediapump` |
| Downloads | `~/Downloads/Mediapump` (or `$XDG_DOWNLOAD_DIR/Mediapump`) | `~/Downloads/Mediapump` | `%USERPROFILE%\Downloads\Mediapump` |

Environment overrides: `MEDIAPUMP_DATA_DIR`, `MEDIAPUMP_DOWNLOAD_DIR`, `MEDIAPUMP_YTDLP_PATH`, `MEDIAPUMP_FFMPEG_PATH`, `MEDIAPUMP_FFPROBE_PATH`. `XDG_DATA_HOME` and `XDG_DOWNLOAD_DIR` are honored on Linux. Command-line flags take precedence for the daemon.

## 4. First-run setup

1. The app opens to the Overview. The daemon is already connected and has created a secret API token. No account or sign-in is required.
2. Paste a YouTube link into the composer. Press **Enter** or **Review**.
3. Review formats, profile, container, codecs, subtitles, destination, and schedule. Add it to the queue.
4. Watch progress in Downloads. The completed file is ingested into the Media Library.
5. Open **Settings** to choose your download folder, concurrency, retry behavior, bandwidth windows, notifications, cookies, and theme.
6. Configure the daemon to start at login (next section).

If you want access to content that requires a signed-in YouTube session, open **Settings → Access**:

- **Browser cookies:** choose the browser and profile where you're signed in.
- **Uploaded cookies.txt:** upload a Netscape-format cookie export.

Only use cookies you're entitled to use. Mediapump does not solve CAPTCHAs or bypass DRM. A failed access challenge produces a diagnosis and a legitimate remedy, not an evasion strategy.

## 5. Install the app

PWA installation is controlled by the browser.

| Browser | How to install |
| --- | --- |
| Chrome / Edge / Chromium | Use the install icon in the address bar (it often looks like a small monitor with a down arrow), or the browser menu → **Install Mediapump** / **Install app** / **Apps → Install this site as an app**. |
| Safari (macOS) | **File → Add to Dock** (or Share → Add to Dock where available). |
| Firefox | Use the app/install action exposed by your Firefox version and platform. This repo does not pretend a generic custom prompt can install where the browser does not offer it. |

The app's own **Install app** button is an instructional dialog, not a fake install prompt. It explains the browser's native route and notes that the installed app is only the control surface.

After installation:

- The app opens in a standalone window and appears in your OS launcher.
- The service worker precaches the shell. A new version triggers an in-app **Reload** prompt.
- **The daemon must still be running.** If it stops, open the app and use the recovery screen to start/reconnect the daemon.
- There is no system tray icon in v0.1.

## 6. Keep the daemon running at login

```bash
./bin/mediapumpd install-service
```

The command installs an appropriate per-user mechanism:

- **Linux:** a systemd user unit. Check it with `systemctl --user status mediapumpd` and logs with `journalctl --user -u mediapumpd`.
- **macOS:** a LaunchAgent in the user's `LaunchAgents` directory.
- **Windows:** a sign-in Task Scheduler task for the current user.

Pass `--addr` or `--data-dir` if you used non-defaults:

```bash
./bin/mediapumpd install-service --addr 127.0.0.1:8765 --data-dir "$HOME/.local/share/mediapump"
```

The installed unit points at the absolute binary path from when you ran the installer. Moving the binary or changing paths requires reinstallation:

```bash
./bin/mediapumpd uninstall-service
./bin/mediapumpd install-service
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
./bin/mediapumpd serve --allowed-origin http://localhost:5173 --allowed-origin http://127.0.0.1:5173
```

In another terminal:

```bash
cd web
pnpm dev
```

Vite serves on `http://localhost:5173` and proxies `/api` to `http://127.0.0.1:8765`. The daemon allows those origins only because you passed `--allowed-origin`.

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
```

Full gate definitions and commands are in [GATES.md](../GATES.md) and [DEVELOPMENT.md](DEVELOPMENT.md). The browser and media pipeline gates generate their own local media fixtures; they don't need a YouTube account.

## 8. Upgrading

```bash
git pull

cd web
pnpm install
pnpm build
cd ..

go build -o bin/mediapumpd ./cmd/mediapumpd
```

If you installed the login service, restart it (or log out/in). Your data directory, download folder, library, playlists, and settings stay where they are. Back up the data directory before major upgrades if the library matters to you.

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

- Start the daemon: `./bin/mediapumpd serve` (or use the installed login service).
- Open **http://127.0.0.1:8765**; if you used another `--addr`, use that address.
- Check that a proxy/VPN isn't intercepting loopback traffic.
- Check the daemon logs in the data directory (`logs/`) and run `./bin/mediapumpd doctor`.
- Browsers in some configurations block local network requests for the page; allow local network access for this site, then retry.

### Port already in use

Run `./bin/mediapumpd doctor` or choose another loopback port:

```bash
./bin/mediapumpd serve --addr 127.0.0.1:8766 --open
```

The app and API must use the same origin. If you change the port and install the app from the new origin, install it again from that origin.

### yt-dlp errors with permissions, SSL to local HTTP fixtures, or temp-path problems

- Snap yt-dlp is a common cause of permission/private-tmp failures. Install yt-dlp with pipx/pip and set `MEDIAPUMP_YTDLP_PATH`.
- For local lab fixtures, the daemon must be started with `--allow-generic-urls`. Generic links preserve `http://` when the fixture server is HTTP; normal development/production intake should use YouTube.
- Update yt-dlp if many videos fail with the same extraction or access message.

### "Couldn't read the chosen browser cookies"

- Close the browser and retry; some browsers lock their cookie database.
- Check that the browser/profile name is correct.
- Prefer the profile where you're actually signed in.
- If browser reading is impractical, export a cookies.txt file and upload it in Settings → Access.

### "YouTube asked for a sign-in check"

Import legitimate cookies from a signed-in browser, wait a few minutes, and retry. Mediapump intentionally does not solve CAPTCHAs or evade checks. Lower concurrency and avoid aggressive retry loops if rate limits are involved.

### FFmpeg missing / processing failures

- Confirm `ffmpeg` and `ffprobe` are on `PATH` or configured in Settings → Engine.
- Open Engine Diagnostics and re-run the check.
- Try MKV or Original container; some codec combinations cannot be muxed into MP4 without re-encoding.
- Use the Converter with a re-encode mode for incompatible containers.

### The browser isn't offering an install prompt

That's the browser's decision. Use the address-bar or menu install action. Mediapump deliberately doesn't use `beforeinstallprompt` or a fake prompt. On iOS/iPadOS, Safari's share sheet **Add to Home Screen** is the browser-native option; on macOS Safari, use **File → Add to Dock**. Requirements and availability vary by browser version.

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

The data directory contains `logs/` (rotating JSON logs). `GET /api/v1/daemon` shows the data directory, database path, and log directory. `./bin/mediapumpd doctor` prints useful environment diagnostics.

### Resetting things

- **Settings → Import & export → Reset all settings** resets preferences while keeping the current download folder, custom profiles, videos, library, playlists, channel records, and history. It also resets access mode to none but does not delete an uploaded cookie file.
- Uploaded cookies can be removed in Settings → Access.
- Clearing download history removes queue records, not files.
- Deleting a library file from the Library UI asks for confirmation before removing media from disk.
- Removing the login service: `./bin/mediapumpd uninstall-service`. Remove the data/download directories manually only if you intend to lose everything.

## Next steps

- Read [ARCHITECTURE.md](ARCHITECTURE.md) for the data flow and design.
- Use [API.md](API.md) for scripts and integrations.
- Run the release gates in [GATES.md](../GATES.md).
- Review [REMOTE.md](REMOTE.md) before considering any network exposure.
