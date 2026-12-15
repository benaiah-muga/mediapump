#!/usr/bin/env node
import fs from "node:fs";
import net from "node:net";
import path from "node:path";
import { spawn, spawnSync } from "node:child_process";
import { appendLogs, makeTemp, repoRoot, run, sleep, stopChild, waitFor } from "./lib.mjs";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

async function occupyPort(port) {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once("error", reject);
    server.listen(port, "127.0.0.1", () => resolve(server));
  });
}

async function freePort() {
  return new Promise((resolve, reject) => {
    const server = net.createServer();
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      const port = typeof address === "object" && address ? address.port : 0;
      server.close((error) => (error ? reject(error) : resolve(port)));
    });
  });
}

let tempDir;
let daemon;
let busy;
try {
  console.log("== Port resilience gate ==");
  const binary = path.join(repoRoot, "bin/mediapumpd");
  run("go", ["build", "-o", binary, "./cmd/mediapumpd"]);
  tempDir = await makeTemp("mediapump-port-gate-");
  const dataDir = path.join(tempDir, "data");
  const downloadDir = path.join(tempDir, "downloads");
  fs.mkdirSync(dataDir, { recursive: true });
  const savedPort = await freePort();
  busy = await occupyPort(savedPort);
  fs.writeFileSync(path.join(dataDir, "port"), `${savedPort}\n`);

  const stubDir = path.join(tempDir, "bin");
  fs.mkdirSync(stubDir, { recursive: true });
  const logFile = path.join(tempDir, "opened-url.txt");
  const opener = process.platform === "darwin" ? "open" : "xdg-open";
  if (process.platform !== "win32") {
    const stub = path.join(stubDir, opener);
    fs.writeFileSync(stub, `#!/bin/sh\nprintf '%s\\n' "$@" >> "${logFile}"\n`, { mode: 0o755 });
  }

  const env = { ...process.env };
  delete env.MEDIAPUMP_ADDR;
  env.MEDIAPUMP_TEST_OPEN_LOG = logFile;
  if (process.platform !== "win32") {
    env.PATH = `${stubDir}${path.delimiter}${env.PATH}`;
    if (process.platform === "linux") env.DISPLAY = env.DISPLAY || ":99";
  }
  const logs = { text: "" };
  const args = [
    "serve", "--data-dir", dataDir, "--download-dir", downloadDir, "--log-level", "info",
    ...(process.platform === "win32" ? ["--no-open"] : []),
  ];
  daemon = spawn(binary, args, {
    env,
    stdio: ["ignore", "pipe", "pipe"],
    detached: process.platform !== "win32",
  });
  daemon.stdout?.on("data", (chunk) => appendLogs(logs, chunk));
  daemon.stderr?.on("data", (chunk) => appendLogs(logs, chunk));

  let actualPort = 0;
  await waitFor(
    async () => {
      if (daemon.exitCode !== null) throw new Error(`daemon exited before opening:\n${logs.text}`);
      const value = fs.readFileSync(path.join(dataDir, "port"), "utf8").trim();
      const parsed = Number(value);
      if (Number.isInteger(parsed) && parsed > 0 && parsed !== savedPort) {
        actualPort = parsed;
        const response = await fetch(`http://127.0.0.1:${parsed}/api/v1/health`, { signal: AbortSignal.timeout(1000) }).catch(() => null);
        return response?.ok ? parsed : null;
      }
      return null;
    },
    { timeoutMs: 30000, intervalMs: 200, description: "the daemon to fall back to a free port" },
  );
  assert(actualPort > 0 && actualPort !== savedPort, "the daemon did not select a different port");
  console.log(`port fallback: ${savedPort} was busy, daemon uses ${actualPort}`);

  if (process.platform !== "win32") {
    await waitFor(
      async () => {
        if (!fs.existsSync(logFile)) return false;
        const opened = fs.readFileSync(logFile, "utf8");
        return opened.includes(`http://127.0.0.1:${actualPort}`);
      },
      { timeoutMs: 10000, intervalMs: 150, description: "the first-run browser opener" },
    );
    assert(fs.existsSync(path.join(dataDir, "first-run-opened")), "first-run browser marker was not written");
    console.log("first-run browser launch: app URL passed to the desktop opener");
  } else {
    console.log("first-run browser launch: skipped on Windows in this automated gate");
  }

  if (process.platform !== "win32") {
    await stopChild(daemon);
    daemon = null;
    await sleep(500);
    const openedBefore = fs.readFileSync(logFile, "utf8").trim().split(/\r?\n/).filter(Boolean).length;
    const secondLogs = { text: "" };
    daemon = spawn(binary, args, {
      env,
      stdio: ["ignore", "pipe", "pipe"],
      detached: process.platform !== "win32",
    });
    daemon.stdout?.on("data", (chunk) => appendLogs(secondLogs, chunk));
    daemon.stderr?.on("data", (chunk) => appendLogs(secondLogs, chunk));
    await waitFor(
      async () => {
        if (daemon.exitCode !== null) throw new Error(`second daemon exited:\n${secondLogs.text}`);
        const portValue = fs.readFileSync(path.join(dataDir, "port"), "utf8").trim();
        if (Number(portValue) !== actualPort) return null;
        const response = await fetch(`http://127.0.0.1:${actualPort}/api/v1/health`, { signal: AbortSignal.timeout(1000) }).catch(() => null);
        return response?.ok ? true : null;
      },
      { timeoutMs: 20000, intervalMs: 200, description: "the second start to reuse the saved port" },
    );
    await sleep(700);
    const openedAfter = fs.readFileSync(logFile, "utf8").trim().split(/\r?\n/).filter(Boolean).length;
    assert(openedAfter === openedBefore, "the first-run marker did not prevent another browser launch");
    assert(fs.existsSync(path.join(dataDir, "first-run-opened")), "first-run marker should still exist after restart");
    console.log("first-run marker: restart reused the saved port and did not relaunch the browser");
  } else {
    console.log("first-run restart check: skipped on Windows");
  }

  if (process.platform === "linux") {
    const serviceData = path.join(tempDir, "service-data");
    const serviceConfig = path.join(tempDir, "service-config");
    fs.mkdirSync(serviceData, { recursive: true });
    const servicePort = await freePort();
    fs.writeFileSync(path.join(serviceData, "port"), `${servicePort}\n`);
    fs.writeFileSync(path.join(stubDir, "systemctl"), "#!/bin/sh\nexit 0\n", { mode: 0o755 });
    const installed = spawnSync(binary, ["install-service", "--data-dir", serviceData], {
      env: { ...env, XDG_CONFIG_HOME: serviceConfig, MEDIAPUMP_ADDR: "" },
      encoding: "utf8",
      timeout: 15000,
    });
    assert(installed.status === 0, `install-service failed: ${installed.stdout || installed.stderr}`);
    const unit = fs.readFileSync(path.join(serviceConfig, "systemd", "user", "mediapump.service"), "utf8");
    assert(!unit.includes("--addr"), "automatic service unit should not pin a loopback address");
    assert(unit.includes("--no-open"), "service unit should disable browser launch at login");
    assert(!unit.includes("--auto-port"), "automatic service unit should not need an explicit fallback flag");
    assert(fs.existsSync(path.join(serviceData, "port")), "install-service should record the selected port");
    console.log("install-service: automatic unit uses the saved port and passes --no-open");
  } else {
    console.log("install-service generation: skipped outside Linux");
  }

  // Explicit addresses must never silently move to another port.
  const strictData = path.join(tempDir, "strict-data");
  fs.mkdirSync(strictData, { recursive: true });
  const strictDownload = path.join(tempDir, "strict-downloads");
  const strict = spawnSync(
    binary,
    ["serve", "--addr", `127.0.0.1:${savedPort}`, "--data-dir", strictData, "--download-dir", strictDownload, "--no-open"],
    {
      env: { ...process.env, MEDIAPUMP_ADDR: "" },
      encoding: "utf8",
      timeout: 8000,
    },
  );
  assert(strict.status !== 0, "an explicit busy --addr must fail");
  assert(`${strict.stdout}\n${strict.stderr}`.toLowerCase().includes("in use"), "the strict-port failure should explain the conflict");
  console.log("explicit address: strict failure on a busy port");
  console.log("port resilience gate passed");
} catch (error) {
  console.error(`port resilience gate failed: ${error.message}`);
  process.exitCode = 1;
} finally {
  if (daemon) await stopChild(daemon);
  if (busy) await new Promise((resolve) => busy.close(resolve));
  if (tempDir) fs.rmSync(tempDir, { recursive: true, force: true });
}
