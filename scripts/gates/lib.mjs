import { spawnSync, spawn, execFileSync } from "node:child_process";
import fs from "node:fs";
import fsp from "node:fs/promises";
import http from "node:http";
import net from "node:net";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const repoRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

export const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

export function isExecutable(file) {
  try {
    const info = fs.statSync(file);
    if (!info.isFile()) return false;
    fs.accessSync(file, fs.constants.X_OK);
    return true;
  } catch {
    return false;
  }
}

function which(command) {
  const helper = process.platform === "win32" ? "where" : "which";
  const result = spawnSync(helper, [command], { encoding: "utf8" });
  if (result.status !== 0) return null;
  return result.stdout.split(/\r?\n/).map((line) => line.trim()).find(Boolean) ?? null;
}

export function findTool(name, envName, preferred = []) {
  const candidates = [];
  if (envName && process.env[envName]) candidates.push(process.env[envName]);
  candidates.push(...preferred);
  const found = which(name);
  if (found) candidates.push(found);
  for (const candidate of candidates) {
    if (candidate && isExecutable(candidate)) return candidate;
  }
  throw new Error(`Required tool "${name}" was not found. Install it and make sure it is on PATH (or set ${envName ?? name}).`);
}

export function run(command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: repoRoot, stdio: "inherit", ...options });
  if (result.error) throw result.error;
  if (result.status !== 0) throw new Error(`${command} ${args.join(" ")} exited with status ${result.status}`);
}

export function runQuiet(command, args, options = {}) {
  const result = spawnSync(command, args, { cwd: repoRoot, encoding: "utf8", ...options });
  if (result.error) throw result.error;
  if (result.status !== 0) {
    throw new Error(`${command} ${args.join(" ")} failed:\n${result.stdout}\n${result.stderr}`);
  }
  return result.stdout.trim();
}

export async function makeTemp(prefix) {
  return fsp.mkdtemp(path.join(os.tmpdir(), prefix));
}

export function getFreePort() {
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

export async function generateFixture({ ffmpeg, dir, filename = "fixture.mp4", seconds = 4 }) {
  await fsp.mkdir(dir, { recursive: true });
  const out = path.join(dir, filename);
  run(
    ffmpeg,
    [
      "-nostdin", "-hide_banner", "-loglevel", "error", "-y",
      "-f", "lavfi", "-i", "testsrc2=size=640x360:rate=25",
      "-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000",
      "-t", String(seconds), "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
      "-c:a", "aac", "-b:a", "128k", "-movflags", "+faststart", out,
    ],
  );
  await fsp.writeFile(
    path.join(dir, `${path.basename(filename, path.extname(filename))}.srt`),
    "1\n00:00:00,000 --> 00:00:02,000\nMediapump pipeline fixture\n",
  );
  return out;
}

export async function startFixtureServer(publicDir, filenames = ["fixture.mp4", "fixture.srt"]) {
  const files = new Map();
  for (const name of filenames) {
    const file = path.join(publicDir, name);
    if (!fs.existsSync(file)) continue;
    const data = await fsp.readFile(file);
    const contentType = name.endsWith(".mp4") ? "video/mp4" : name.endsWith(".srt") ? "text/plain; charset=utf-8" : "application/octet-stream";
    files.set(`/${name}`, { data, contentType });
  }
  const server = http.createServer((req, res) => {
    const pathname = new URL(req.url ?? "/", "http://127.0.0.1").pathname;
    const entry = files.get(pathname);
    if (!entry) {
      res.writeHead(404, { "Content-Type": "text/plain" });
      res.end("not found");
      return;
    }
    const total = entry.data.length;
    const range = req.headers.range;
    if (range) {
      const match = /^bytes=(\d*)-(\d*)$/.exec(range);
      if (match) {
        let start = match[1] ? Number(match[1]) : 0;
        let end = match[2] ? Number(match[2]) : total - 1;
        start = Math.max(0, start);
        end = Math.min(total - 1, end);
        if (start <= end && start < total) {
          const chunk = entry.data.subarray(start, end + 1);
          res.writeHead(206, {
            "Content-Type": entry.contentType,
            "Content-Length": String(chunk.length),
            "Content-Range": `bytes ${start}-${end}/${total}`,
            "Accept-Ranges": "bytes",
            "Cache-Control": "no-store",
          });
          res.end(req.method === "HEAD" ? undefined : chunk);
          return;
        }
        res.writeHead(416, { "Content-Range": `bytes */${total}` });
        res.end();
        return;
      }
    }
    res.writeHead(200, {
      "Content-Type": entry.contentType,
      "Content-Length": String(total),
      "Accept-Ranges": "bytes",
      "Cache-Control": "no-store",
    });
    res.end(req.method === "HEAD" ? undefined : entry.data);
  });
  await new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = server.address();
  const port = typeof address === "object" && address ? address.port : 0;
  return {
    url: `http://127.0.0.1:${port}`,
    port,
    close: () => new Promise((resolve) => server.close(() => resolve())),
  };
}

export function appendLogs(target, chunk) {
  target.text = (target.text + chunk.toString()).slice(-40000);
}

export async function stopChild(child) {
  if (!child || child.exitCode !== null) return;
  const pid = child.pid;
  try {
    if (process.platform === "win32") child.kill("SIGTERM");
    else process.kill(-pid, "SIGTERM");
  } catch {
    // already gone
  }
  await Promise.race([
    new Promise((resolve) => child.once("exit", resolve)),
    sleep(6000),
  ]);
  if (child.exitCode === null) {
    try {
      if (process.platform === "win32") child.kill("SIGKILL");
      else process.kill(-pid, "SIGKILL");
    } catch {
      // ignore
    }
    await Promise.race([
      new Promise((resolve) => child.once("exit", resolve)),
      sleep(1500),
    ]);
  }
}

export async function waitForHealth(baseUrl, child, logs, timeoutMs = 20000) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    if (child && child.exitCode !== null) {
      throw new Error(`The daemon exited before becoming healthy.\n${logs.text}`);
    }
    try {
      const response = await fetch(`${baseUrl}/api/v1/health`, { signal: AbortSignal.timeout(1000) });
      if (response.ok) return await response.json();
    } catch {
      // not ready yet
    }
    await sleep(150);
  }
  throw new Error(`The daemon did not become healthy at ${baseUrl}.\n${logs.text}`);
}

export async function startDaemon({ binary, dataDir, downloadDir, extraArgs = [], env = {} }) {
  const port = await getFreePort();
  const baseUrl = `http://127.0.0.1:${port}`;
  const args = [
    "serve", "--addr", `127.0.0.1:${port}`, "--data-dir", dataDir, "--download-dir", downloadDir,
    "--log-level", "info", "--no-open", ...extraArgs,
  ];
  const child = spawn(binary, args, {
    env: { ...process.env, ...env },
    stdio: ["ignore", "pipe", "pipe"],
    detached: process.platform !== "win32",
  });
  const logs = { text: "" };
  child.stdout?.on("data", (chunk) => appendLogs(logs, chunk));
  child.stderr?.on("data", (chunk) => appendLogs(logs, chunk));
  try {
    const health = await waitForHealth(baseUrl, child, logs);
    return { child, baseUrl, port, health, logs, stop: () => stopChild(child) };
  } catch (error) {
    await stopChild(child);
    throw error;
  }
}

export function readToken(binary, dataDir, env = {}) {
  return execFileSync(binary, ["token", "--data-dir", dataDir], {
    env: { ...process.env, ...env },
    encoding: "utf8",
  }).trim();
}

export function apiClient(baseUrl, token) {
  const base = `${baseUrl}/api/v1`;
  async function request(method, pathname, body) {
    const headers = { Authorization: `Bearer ${token}`, Accept: "application/json" };
    let payload;
    if (body !== undefined) {
      headers["Content-Type"] = "application/json";
      payload = JSON.stringify(body);
    }
    const response = await fetch(`${base}${pathname}`, { method, headers, body: payload, signal: AbortSignal.timeout(20000) });
    const text = await response.text();
    let data;
    try {
      data = text ? JSON.parse(text) : undefined;
    } catch {
      data = text;
    }
    if (!response.ok) {
      const message = data && typeof data === "object" && data.error ? `${data.error.code}: ${data.error.message}` : text;
      const error = new Error(`${method} ${pathname} -> ${response.status} ${message}`);
      error.status = response.status;
      throw error;
    }
    return data;
  }
  return {
    baseUrl,
    request,
    get: (pathname) => request("GET", pathname),
    post: (pathname, body) => request("POST", pathname, body),
    patch: (pathname, body) => request("PATCH", pathname, body),
    delete: (pathname) => request("DELETE", pathname),
  };
}

export async function waitFor(check, { timeoutMs = 120000, intervalMs = 400, description = "condition" } = {}) {
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const value = await check();
    if (value) return value;
    await sleep(intervalMs);
  }
  throw new Error(`Timed out waiting for ${description}`);
}

export function requireFile(file, label = file) {
  if (!fs.existsSync(file)) throw new Error(`Missing ${label}: ${file}`);
  return file;
}

export function pngSize(file) {
  const buffer = fs.readFileSync(file);
  if (buffer.length < 24 || buffer.toString("ascii", 1, 4) !== "PNG" || buffer.toString("ascii", 12, 16) !== "IHDR") {
    throw new Error(`${file} is not a valid PNG`);
  }
  return { width: buffer.readUInt32BE(16), height: buffer.readUInt32BE(20) };
}
