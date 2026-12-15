#!/usr/bin/env node
import fs from "node:fs";
import http from "node:http";
import path from "node:path";
import { createRequire } from "node:module";
import { execFileSync } from "node:child_process";
import {
  apiClient, findTool, generateFixture, makeTemp, readToken, repoRoot, run, startDaemon, startFixtureServer, waitFor,
} from "./lib.mjs";

const requireFromWeb = createRequire(path.join(repoRoot, "web/package.json"));
const { chromium } = requireFromWeb("playwright-core");
const AxeBuilder = requireFromWeb("@axe-core/playwright");

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

function chromeCandidates() {
  const env = process.env.CHROME_PATH;
  const candidates = [env, "/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser"];
  if (process.platform === "darwin") {
    candidates.push("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome");
    candidates.push("/Applications/Chromium.app/Contents/MacOS/Chromium");
  }
  if (process.platform === "win32") {
    for (const root of [process.env.PROGRAMFILES, process.env["PROGRAMFILES(X86)"], process.env.LOCALAPPDATA]) {
      if (!root) continue;
      candidates.push(path.join(root, "Google", "Chrome", "Application", "chrome.exe"));
      candidates.push(path.join(root, "Chromium", "Application", "chrome.exe"));
    }
  }
  try {
    candidates.push(chromium.executablePath());
  } catch {
    // Playwright may not have a bundled browser; the system candidates are enough.
  }
  const found = candidates.find((candidate) => candidate && fs.existsSync(candidate));
  if (!found) throw new Error("No Chrome/Chromium executable found. Set CHROME_PATH to a browser executable, or install Chrome.");
  return found;
}

function hostHeaderStatus(baseUrl, host) {
  return new Promise((resolve, reject) => {
    const url = new URL(baseUrl);
    const request = http.request(
      {
        hostname: "127.0.0.1",
        port: url.port,
        path: "/api/v1/health",
        method: "GET",
        headers: { Host: host },
      },
      (response) => {
        response.resume();
        response.on("end", () => resolve(response.statusCode ?? 0));
      },
    );
    request.on("error", reject);
    request.end();
  });
}

let tempDir;
let fixtureServer;
let daemon;
let browserContext;

try {
  console.log("== Browser end-to-end gate ==");
  const ffmpeg = findTool("ffmpeg", "MEDIAPUMP_FFMPEG_PATH");
  const ffprobe = findTool("ffprobe", "MEDIAPUMP_FFPROBE_PATH");
  const chrome = chromeCandidates();
  let chromeVersion = "unknown";
  try {
    chromeVersion = execFileSync(chrome, ["--version"], { encoding: "utf8", timeout: 5000, killSignal: "SIGKILL" }).trim();
  } catch {
    // The launch below reports the useful error if the browser cannot run.
  }
  console.log(`tools: chrome=${chrome} (${chromeVersion})`);

  tempDir = await makeTemp("mediapump-e2e-gate-");
  const webDir = path.join(repoRoot, "web");
  const distIndex = path.join(repoRoot, "internal/webui/dist/index.html");
  if (!fs.existsSync(path.join(webDir, "node_modules"))) {
    console.log("installing web dependencies");
    run("pnpm", ["install", "--frozen-lockfile"], { cwd: webDir });
  }
  console.log("building the production PWA");
  run("pnpm", ["build"], { cwd: webDir });
  assert(fs.existsSync(distIndex), "the production PWA build did not produce internal/webui/dist/index.html");

  const binary = path.join(repoRoot, "bin/mediapumpd");
  console.log("building the daemon with the embedded PWA");
  run("go", ["build", "-o", binary, "./cmd/mediapumpd"]);

  const fixtureDir = path.join(tempDir, "fixture");
  const dataDir = path.join(tempDir, "data");
  const downloadDir = path.join(tempDir, "downloads");
  const profileDir = path.join(tempDir, "chrome-profile");
  await generateFixture({ ffmpeg, dir: fixtureDir, filename: "fixture.mp4", seconds: 5 });
  fixtureServer = await startFixtureServer(fixtureDir);
  const fixtureUrl = `${fixtureServer.url}/fixture.mp4`;

  const toolEnv = { MEDIAPUMP_FFMPEG_PATH: ffmpeg, MEDIAPUMP_FFPROBE_PATH: ffprobe };
  daemon = await startDaemon({
    binary, dataDir, downloadDir, env: toolEnv, extraArgs: ["--allow-generic-urls"],
  });
  const token = readToken(binary, dataDir, toolEnv);
  const api = apiClient(daemon.baseUrl, token);
  console.log(`daemon: ${daemon.baseUrl}`);

  // API protections, exercised outside the browser.
  const unauth = await fetch(`${daemon.baseUrl}/api/v1/settings`);
  const unauthBody = await unauth.json();
  assert(unauth.status === 401 && unauthBody?.error?.code === "unauthorized", "API must reject unauthenticated settings requests");
  const crossOrigin = await fetch(`${daemon.baseUrl}/api/v1/health`, { headers: { Origin: "https://evil.example" } });
  const crossOriginBody = await crossOrigin.json();
  assert(crossOrigin.status === 403 && crossOriginBody?.error?.code === "invalid_origin", "API must reject cross-origin requests");
  assert((await hostHeaderStatus(daemon.baseUrl, "evil.example")) === 403, "API must reject non-loopback Host headers");

  const sessionResponse = await fetch(`${daemon.baseUrl}/api/v1/auth/session`, { method: "POST", headers: { "X-Mediapump-CSRF": "1" } });
  const sessionCookies = typeof sessionResponse.headers.getSetCookie === "function" ? sessionResponse.headers.getSetCookie() : [];
  const sessionCookie = sessionCookies.map((cookie) => cookie.split(";")[0]).find((cookie) => cookie.startsWith("mp_session="));
  assert(sessionResponse.status === 200 && sessionCookie, "browser session endpoint did not issue a cookie");
  const csrfDenied = await fetch(`${daemon.baseUrl}/api/v1/profiles`, { method: "POST", headers: { Cookie: sessionCookie, "Content-Type": "application/json" } });
  const csrfDeniedBody = await csrfDenied.json();
  assert(csrfDenied.status === 403 && csrfDeniedBody?.error?.code === "csrf_failed", "cookie-authenticated mutations must require the CSRF marker");
  console.log("api protections: unauth 401, cross-origin 403, non-loopback Host 403, cookie CSRF 403");

  const launchArgs = process.platform === "linux" ? ["--no-sandbox", "--disable-dev-shm-usage"] : [];
  browserContext = await chromium.launchPersistentContext(profileDir, {
    executablePath: chrome,
    headless: true,
    args: launchArgs,
    viewport: { width: 1440, height: 1000 },
    // Audit steady-state colors instead of transient fade-in opacity.
    reducedMotion: "reduce",
  });
  const page = browserContext.pages()[0] ?? (await browserContext.newPage());
  page.setDefaultTimeout(30000);
  const consoleErrors = [];
  const pageErrors = [];
  const externalRequests = new Set();
  page.on("console", (message) => {
    if (message.type() === "error") consoleErrors.push(message.text());
  });
  page.on("pageerror", (error) => pageErrors.push(error.message));
  page.on("request", (request) => {
    try {
      const url = new URL(request.url());
      if ((url.protocol === "http:" || url.protocol === "https:") && url.origin !== daemon.baseUrl) externalRequests.add(request.url());
    } catch {
      // non-URL request (data:, blob:, etc.)
    }
  });

  await page.goto(`${daemon.baseUrl}/`, { waitUntil: "networkidle" });
  await page.getByRole("heading", { name: "Bring it down." }).waitFor();
  assert((await page.title()).includes("Mediapump"), "page title should identify Mediapump");
  const installInvite = page.getByRole("complementary", { name: "Install Mediapump" });
  await installInvite.waitFor();
  assert(await installInvite.isVisible(), "the persistent install invitation should be visible in a browser tab");
  assert((await installInvite.getByRole("button", { name: /dismiss/i }).count()) === 0, "the install invitation must not offer dismissal");
  await installInvite.getByRole("button", { name: "Install app" }).click();
  const installDialog = page.getByRole("dialog", { name: "Install Mediapump" });
  await installDialog.waitFor();
  assert((await installDialog.getByText(/browser controls the installation prompt/i).count()) > 0, "install dialog should explain browser-controlled installation");
  console.log("browser: production shell loaded with an install invitation");
  await page.keyboard.press("Escape");
  await installDialog.waitFor({ state: "hidden" });

  const serviceWorker = await page.evaluate(async () => {
    if (!("serviceWorker" in navigator)) return { supported: false };
    const registration = await navigator.serviceWorker.ready;
    return { supported: true, active: Boolean(registration.active), scope: registration.scope };
  });
  assert(serviceWorker.supported && serviceWorker.active && serviceWorker.scope.startsWith(daemon.baseUrl), "service worker is not active on the app origin");
  const manifest = await page.evaluate(async () => {
    const link = document.querySelector('link[rel="manifest"]');
    if (!link) return null;
    const response = await fetch(link.getAttribute("href"));
    return response.json();
  });
  assert(manifest && manifest.name === "Mediapump" && manifest.display === "standalone", "manifest is not an installable standalone manifest");
  const manifestSizes = new Set((manifest.icons ?? []).map((icon) => icon.sizes));
  assert(manifestSizes.has("192x192") && manifestSizes.has("512x512"), "manifest is missing required icon sizes");
  const cacheInfo = await page.evaluate(async () => {
    const names = await caches.keys();
    const paths = [];
    for (const name of names) {
      const cache = await caches.open(name);
      for (const request of await cache.keys()) {
        try { paths.push(new URL(request.url).pathname); } catch { /* ignore */ }
      }
    }
    return { names, paths };
  });
  assert(cacheInfo.names.length > 0 && cacheInfo.paths.includes("/index.html"), "service worker did not precache the app shell");
  assert(!cacheInfo.paths.some((entry) => entry.startsWith("/api/")), "service worker must not cache API responses");

  const cdp = await browserContext.newCDPSession(page);
  const installability = await cdp.send("Page.getInstallabilityErrors");
  assert(installability.installabilityErrors.length === 0, `Chrome reports PWA installability errors: ${JSON.stringify(installability.installabilityErrors)}`);
  console.log("pwa: manifest, active service worker, app-shell cache, and Chrome installability checks passed");

  const settleAnimations = async () => {
    // Entry animations lower effective opacity. Audit the settled interface so
    // a 200ms fade is never mistaken for a permanent color-contrast failure.
    let settled = true;
    try {
      await page.waitForFunction(
        () =>
          document.getAnimations().every((animation) => {
            if (animation.playState !== "running") return true;
            const timing = animation.effect?.getComputedTiming?.();
            return timing?.iterations === Infinity;
          }),
        undefined,
        { timeout: 5000 },
      );
    } catch {
      settled = false;
    }
    if (!settled) {
      console.log("accessibility audit: finite animations did not settle within 5s");
    }
  };
  const audit = async (label) => {
    await settleAnimations();
    const result = await new AxeBuilder({ page }).withTags(["wcag2a", "wcag2aa", "wcag21a", "wcag21aa"]).analyze();
    if (result.violations.length > 0) {
      const details = result.violations
        .map((violation) => {
          const nodes = violation.nodes
            .slice(0, 8)
            .map((node) => {
              const summary = (node.failureSummary ?? "").replace(/\s+/g, " ").slice(0, 240);
              return `${node.target.join(" ")}${summary ? `: ${summary}` : ""}`;
            })
            .join(" | ");
          return `${violation.id} (${violation.nodes.length}) ${nodes}`;
        })
        .join("; ");
      throw new Error(`${label} accessibility violations: ${details}`);
    }
    return result;
  };
  await audit("Overview with install invitation");
  await installInvite.getByRole("button", { name: "Install app" }).click();
  await installDialog.waitFor();
  await audit("Install dialog");
  await page.keyboard.press("Escape");
  await installDialog.waitFor({ state: "hidden" });
  assert(await installInvite.isVisible(), "the install invitation must remain visible after closing the install dialog");
  await page.locator("#url-composer").fill(fixtureUrl);
  await page.getByRole("button", { name: "Review", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Review downloads" });
  await dialog.waitFor();
  const downloadButton = dialog.getByRole("button", { name: /Download video/ });
  await waitFor(() => downloadButton.isEnabled(), { timeoutMs: 60000, intervalMs: 250, description: "the review dialog to finish analyzing the fixture" });
  await audit("Review dialog");
  await downloadButton.click();
  await dialog.getByText("Added to the queue").waitFor();
  console.log("browser: fixture reviewed and queued through the composer");
  await page.keyboard.press("Escape");
  await dialog.waitFor({ state: "hidden" });

  const libraryItem = await waitFor(async () => {
    const library = await api.get("/library?limit=20");
    return library.items.find((item) => !item.missing) ?? null;
  }, { timeoutMs: 180000, intervalMs: 700, description: "the browser-queued download to reach the library" });
  console.log(`download-to-library: ${libraryItem.title} (${libraryItem.width}x${libraryItem.height}, ${libraryItem.container})`);

  await page.goto(`${daemon.baseUrl}/library?file=${libraryItem.id}`, { waitUntil: "networkidle" });
  const detail = page.getByRole("dialog");
  await detail.waitFor();
  await detail.getByRole("heading", { name: libraryItem.title, exact: true }).waitFor();
  assert((await detail.locator("video").count()) === 1, "library detail did not render the native video player");
  const source = await detail.locator("video").getAttribute("src");
  assert(source && source.includes(`/api/v1/library/${libraryItem.id}/stream`), "video player is not streaming from the library Range endpoint");
  await audit("Library detail dialog");
  await page.goto(`${daemon.baseUrl}/`, { waitUntil: "networkidle" });
  await page.addInitScript(() => {
    const original = window.matchMedia.bind(window);
    window.matchMedia = (query) => {
      if (query === "(display-mode: standalone)") {
        return {
          matches: true,
          media: query,
          onchange: null,
          addListener() {},
          removeListener() {},
          addEventListener() {},
          removeEventListener() {},
          dispatchEvent() { return false; },
        };
      }
      return original(query);
    };
  });
  await page.reload({ waitUntil: "networkidle" });
  await page.getByRole("heading", { name: "Bring it down." }).waitFor();
  assert((await page.getByRole("complementary", { name: "Install Mediapump" }).count()) === 0, "the install invitation must be hidden in standalone mode");
  assert((await page.getByRole("button", { name: "Install app" }).count()) > 0, "the topbar install action must remain available in standalone mode");
  console.log("browser: install invitation stays visible in browser tabs and hides in standalone mode");
  assert(externalRequests.size === 0, `the PWA made third-party requests: ${[...externalRequests].join(", ")}`);
  assert(consoleErrors.length === 0, `browser console errors: ${consoleErrors.join(" | ")}`);
  assert(pageErrors.length === 0, `browser page errors: ${pageErrors.join(" | ")}`);
  console.log("browser: player, local-only requests, console, and accessibility checks passed");
  console.log("browser e2e gate passed");
} catch (error) {
  console.error(`browser e2e gate failed: ${error.message}`);
  if (daemon) console.error(`daemon log tail:\n${daemon.logs.text.slice(-8000)}`);
  process.exitCode = 1;
} finally {
  if (browserContext) await browserContext.close().catch(() => undefined);
  if (daemon) await daemon.stop();
  if (fixtureServer) await fixtureServer.close();
  if (tempDir) fs.rmSync(tempDir, { recursive: true, force: true });
}
