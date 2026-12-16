#!/usr/bin/env node
import fs from "node:fs";
import http from "node:http";
import os from "node:os";
import path from "node:path";
import { spawn, spawnSync } from "node:child_process";
import {
  apiClient, findTool, generateFixture, makeTemp, readToken, repoRoot, run, startDaemon, startFixtureServer, waitFor,
} from "./lib.mjs";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

function runAsync(command, args, { env, timeoutMs = 120000 } = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { env, stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    let timedOut = false;
    const timer = setTimeout(() => {
      timedOut = true;
      child.kill("SIGKILL");
    }, timeoutMs);
    child.stdout.on("data", (chunk) => {
      stdout += chunk.toString();
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk.toString();
    });
    child.once("error", (error) => {
      clearTimeout(timer);
      reject(error);
    });
    child.once("close", (status) => {
      clearTimeout(timer);
      if (timedOut) {
        reject(new Error(`${command} timed out after ${timeoutMs}ms`));
        return;
      }
      resolve({ status, stdout, stderr });
    });
  });
}

function probe(ffprobe, file) {
  const result = spawnSync(ffprobe, ["-v", "error", "-print_format", "json", "-show_format", "-show_streams", file], { encoding: "utf8" });
  if (result.status !== 0) throw new Error(`ffprobe failed for ${file}: ${result.stderr}`);
  return JSON.parse(result.stdout);
}

function startSlowFixtureServer(file) {
  const data = fs.readFileSync(file);
  const server = http.createServer((req, res) => {
    if (req.url !== "/slow.mp4") {
      res.writeHead(404);
      res.end();
      return;
    }
    const headers = { "Content-Type": "video/mp4", "Content-Length": String(data.length) };
    res.writeHead(200, headers);
    if (req.method === "HEAD") {
      res.end();
      return;
    }
    let offset = 0;
    const timer = setInterval(() => {
      if (offset >= data.length) {
        clearInterval(timer);
        res.end();
        return;
      }
      const next = Math.min(offset + 16384, data.length);
      res.write(data.subarray(offset, next));
      offset = next;
    }, 100);
    res.on("close", () => clearInterval(timer));
  });
  return new Promise((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", () => {
      const address = server.address();
      resolve({ url: `http://127.0.0.1:${address.port}`, close: () => new Promise((done) => server.close(done)) });
    });
  });
}

let tempDir;
let fixtureServer;
let daemon;

try {
  console.log("== Media pipeline gate ==");
  const ffmpeg = findTool("ffmpeg", "MEDIAPUMP_FFMPEG_PATH");
  const ffprobe = findTool("ffprobe", "MEDIAPUMP_FFPROBE_PATH");
  console.log(`tools: ffmpeg=${ffmpeg} ffprobe=${ffprobe}`);

  const binary = path.join(repoRoot, "bin/mediapumpd");
  console.log("building the Rust processing engine");
  run("make", ["processor"]);
  console.log("building daemon with embedded PWA");
  run("go", ["build", "-o", binary, "./cmd/mediapumpd"]);

  tempDir = await makeTemp("mediapump-media-gate-");
  const fixtureDir = path.join(tempDir, "fixture");
  const dataDir = path.join(tempDir, "data");
  const downloadDir = path.join(tempDir, "downloads");
  await generateFixture({ ffmpeg, dir: fixtureDir, filename: "fixture.mp4", seconds: 4 });
  fixtureServer = await startFixtureServer(fixtureDir);
  const fixtureUrl = `${fixtureServer.url}/fixture.mp4`;
  console.log(`fixture: ${fixtureUrl}`);

  const toolEnv = {
    MEDIAPUMP_FFMPEG_PATH: ffmpeg,
    MEDIAPUMP_FFPROBE_PATH: ffprobe,
  };
  daemon = await startDaemon({
    binary, dataDir, downloadDir, env: toolEnv, extraArgs: ["--allow-generic-urls"],
  });
  const token = readToken(binary, dataDir, toolEnv);
  const api = apiClient(daemon.baseUrl, token);
  console.log(`daemon: ${daemon.baseUrl}`);

  const analysis = await api.post("/analyze", { url: fixtureUrl });
  assert(analysis.type === "video", `analysis type = ${analysis.type}, want video`);
  console.log(`analysis: type=${analysis.type} title=${analysis.title} formats=${analysis.formats.length}`);

  const created = await api.post("/jobs", {
    url: fixtureUrl, title: "Media gate fixture", uploader: "Mediapump gate",
    applyProfile: true, profileId: "best-quality",
  });
  console.log(`queued job: ${created.id}`);
  const job = await waitFor(async () => {
    const current = await api.get(`/jobs/${created.id}`);
    if (current.status === "completed") return current;
    if (current.status === "failed" || current.status === "cancelled") {
      throw new Error(`download ${current.status}: ${current.errorCode ?? "unknown"} ${current.errorMessage ?? ""} ${current.recommendation ?? ""}`);
    }
    return null;
  }, { timeoutMs: 120000, intervalMs: 500, description: "the download job to complete" });
  assert(job.fileId, "completed job has no library file ID");
  assert(job.outputPath && fs.existsSync(job.outputPath), `download output is missing: ${job.outputPath}`);
  const sourceProbe = probe(ffprobe, job.outputPath);
  assert(sourceProbe.streams.some((stream) => stream.codec_type === "video"), "downloaded file has no video stream");
  assert(sourceProbe.streams.some((stream) => stream.codec_type === "audio"), "downloaded file has no audio stream");
  const libraryFile = await api.get(`/library/${job.fileId}`);
  assert(libraryFile.height > 0 && libraryFile.videoCodec && libraryFile.audioCodec, "library metadata was not probed");
  console.log(`download complete: ${libraryFile.title} (${libraryFile.width}x${libraryFile.height}, ${libraryFile.videoCodec}/${libraryFile.audioCodec})`);
  console.log(`ffprobe source: ${sourceProbe.streams.map((stream) => `${stream.codec_type}:${stream.codec_name}`).join(", ")}`);

  const conversion = await api.post("/conversions", {
    fileId: libraryFile.id, targetFormat: "mp3", mode: "audio", bitrateKbps: 128, outputDirectory: "Converted",
  });
  console.log(`queued conversion: ${conversion.id}`);
  const completed = await waitFor(async () => {
    const current = await api.get(`/conversions/${conversion.id}`);
    if (current.status === "completed") return current;
    if (current.status === "failed" || current.status === "cancelled") {
      throw new Error(`conversion ${current.status}: ${current.error ?? "no detail"}`);
    }
    return null;
  }, { timeoutMs: 120000, intervalMs: 500, description: "the FFmpeg conversion to complete" });
  assert(completed.outputPath && fs.existsSync(completed.outputPath), `converted output is missing: ${completed.outputPath}`);
  assert(completed.outputFileId, "converted file was not ingested into the library");
  const convertedProbe = probe(ffprobe, completed.outputPath);
  const audioStream = convertedProbe.streams.find((stream) => stream.codec_type === "audio");
  assert(audioStream, "converted output has no audio stream");
  assert(audioStream.codec_name === "mp3", `converted audio codec = ${audioStream.codec_name}, want mp3`);
  const convertedFile = await api.get(`/library/${completed.outputFileId}`);
  assert(convertedFile.container === "mp3", `converted library container = ${convertedFile.container}, want mp3`);
  console.log(`conversion complete: ${convertedFile.title} (${audioStream.codec_name}, ${convertedFile.size} bytes)`);
  console.log(`ffprobe conversion: ${convertedProbe.streams.map((stream) => `${stream.codec_type}:${stream.codec_name}`).join(", ")}`);

  const capabilities = await api.get("/studio/capabilities");
  assert(capabilities.capabilities?.videoCodecs?.h264, "studio capabilities did not report H.264");
  const wave = await api.post("/studio/waveform", { fileId: libraryFile.id, samples: 120 });
  assert(Array.isArray(wave.peaks) && wave.peaks.length > 0, "studio waveform returned no peaks");
  console.log(`studio: capabilities and waveform passed (${wave.peaks.length} peaks)`);

  const imageDir = path.join(tempDir, "studio-images");
  fs.mkdirSync(imageDir, { recursive: true });
  const imageA = path.join(imageDir, "first.png");
  const imageB = path.join(imageDir, "second.png");
  run(ffmpeg, ["-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=0x1f6feb:s=640x360", "-frames:v", "1", imageA]);
  run(ffmpeg, ["-nostdin", "-hide_banner", "-loglevel", "error", "-y", "-f", "lavfi", "-i", "color=c=0xb5522a:s=320x320", "-frames:v", "1", imageB]);
  const upload = async (files) => {
    const form = new FormData();
    for (const file of files) form.append("files", new Blob([fs.readFileSync(file)], { type: "image/png" }), path.basename(file));
    const response = await fetch(`${daemon.baseUrl}/api/v1/studio/import`, {
      method: "POST", headers: { Authorization: `Bearer ${token}`, "X-Mediapump-CSRF": "1" }, body: form,
    });
    const data = await response.json();
    if (!response.ok) throw new Error(`studio upload failed: ${JSON.stringify(data)}`);
    return data.items;
  };
  const uploadedImages = await upload([imageA, imageB]);
  assert(uploadedImages.length === 2 && uploadedImages.every((item) => item.kind === "image"), "studio upload did not ingest images");
  const batchJob = await api.post("/studio/jobs", {
    operation: "image_batch", fileIds: uploadedImages.map((item) => item.id),
    config: { outputFormat: "webp", quality: 75, width: 160 },
  });
  const batchDone = await waitFor(async () => {
    const current = await api.get(`/studio/jobs/${batchJob.id}`);
    if (current.status === "completed") return current;
    if (current.status === "failed" || current.status === "cancelled") throw new Error(`image batch ${current.status}: ${current.error ?? "no detail"}`);
    return null;
  }, { timeoutMs: 120000, intervalMs: 500, description: "the image batch to complete" });
  assert((batchDone.outputPaths ?? []).length === 2, `image batch outputs = ${(batchDone.outputPaths ?? []).length}`);
  const collageJob = await api.post("/studio/jobs", {
    operation: "image_collage", fileIds: uploadedImages.map((item) => item.id),
    config: { outputFormat: "png", columns: 2, gap: 8, cellSize: 200 },
  });
  const collage = await waitFor(async () => {
    const current = await api.get(`/studio/jobs/${collageJob.id}`);
    if (current.status === "completed") return current;
    if (current.status === "failed" || current.status === "cancelled") throw new Error(`contact sheet ${current.status}: ${current.error ?? "no detail"}`);
    return null;
  }, { timeoutMs: 120000, intervalMs: 500, description: "the contact sheet to complete" });
  assert(collage.outputPath && fs.existsSync(collage.outputPath), "contact sheet output is missing");
  const framesJob = await api.post("/studio/jobs", {
    operation: "extract_frames", fileIds: [libraryFile.id], config: { outputFormat: "png", fps: 1, maxFrames: 2 },
  });
  const frames = await waitFor(async () => {
    const current = await api.get(`/studio/jobs/${framesJob.id}`);
    if (current.status === "completed") return current;
    if (current.status === "failed" || current.status === "cancelled") throw new Error(`frame extraction ${current.status}: ${current.error ?? "no detail"}`);
    return null;
  }, { timeoutMs: 120000, intervalMs: 500, description: "frame extraction to complete" });
  assert((frames.outputPaths ?? []).length >= 1, "frame extraction produced no frames");
  console.log(`studio: image batch, contact sheet, and frame extraction passed (${uploadedImages.length} images, ${(frames.outputPaths ?? []).length} frames)`);

  const savedProject = await api.post("/studio/projects", {
    kind: "video", name: "Studio gate project",
    document: { version: 1, title: "Studio gate project", width: 640, height: 360, fps: 25, clips: [], audioTracks: [], overlays: [], subtitles: [] },
  });
  await api.request("PUT", `/studio/projects/${savedProject.id}`, {
    kind: "video", name: "Studio gate project v2",
    document: { ...savedProject.document, title: "Studio gate project v2" },
  });
  const projectVersions = await api.get(`/studio/projects/${savedProject.id}/versions`);
  assert(projectVersions.items.length === 2, `project versions = ${projectVersions.items.length}`);
  assert(projectVersions.items[1].document, "project version document is missing");
  console.log(`studio: versioned project JSON passed (${projectVersions.items.length} versions)`);

  const cliData = path.join(tempDir, "cli-data");
  const cliDownloadDir = path.join(tempDir, "cli-downloads");
  const cliEnv = { ...process.env, ...toolEnv };
  const listing = await runAsync(binary, ["download", "-F", fixtureUrl, "--data-dir", cliData, "--download-dir", cliDownloadDir], {
    env: cliEnv, timeoutMs: 60000,
  });
  assert(listing.status === 0, `CLI format listing failed: ${listing.stderr}`);
  assert(/Formats:\s+1\b/.test(listing.stdout), `CLI format listing did not show the fixture format: ${listing.stdout}`);
  console.log("cli: download command listed formats");

  const cli = await runAsync(binary, [
    fixtureUrl, "--data-dir", cliData, "--download-dir", cliDownloadDir,
    "--flat", "--profile", "small-size",
  ], { env: cliEnv, timeoutMs: 120000 });
  assert(cli.status === 0, `CLI download failed: ${cli.stderr}`);
  const outputMatch = /^Downloaded: (.+)$/m.exec(cli.stdout);
  assert(outputMatch, `CLI did not report a downloaded path: ${cli.stdout}`);
  const cliOutput = outputMatch[1].trim();
  assert(fs.existsSync(cliOutput), `CLI output is missing: ${cliOutput}`);
  const cliFiles = fs.readdirSync(cliDownloadDir).filter((name) => name.endsWith(".mp4"));
  assert(cliFiles.length === 1, `CLI download files = ${cliFiles.join(", ")}`);
  const cliProbe = probe(ffprobe, cliOutput);
  assert(cliProbe.streams.some((stream) => stream.codec_type === "video"), "CLI output has no video stream");
  assert(cliProbe.streams.some((stream) => stream.codec_type === "audio"), "CLI output has no audio stream");
  console.log(`cli: downloaded ${path.basename(cliOutput)}`);

  const cliDaemon = await startDaemon({ binary, dataDir: cliData, downloadDir: cliDownloadDir, env: toolEnv });
  try {
    const cliToken = readToken(binary, cliData, toolEnv);
    const cliApi = apiClient(cliDaemon.baseUrl, cliToken);
    const cliLibrary = await cliApi.get("/library?limit=20");
    const cliItem = cliLibrary.items.find((item) => item.path === cliOutput);
    assert(cliItem, "CLI download was not added to the library");
    console.log(`cli: library ingest passed (${cliItem.title})`);
  } finally {
    await cliDaemon.stop();
  }
  const slowServer = await startSlowFixtureServer(path.join(fixtureDir, "fixture.mp4"));
  try {
    const concurrentDir = path.join(tempDir, "cli-concurrent");
    const concurrentArgs = [
      "download", `${slowServer.url}/slow.mp4`, "--data-dir", cliData, "--download-dir", concurrentDir,
      "--flat", "--no-library", "--quiet", "--profile", "small-size",
    ];
    const [first, second] = await Promise.all([
      runAsync(binary, concurrentArgs, { env: cliEnv, timeoutMs: 120000 }),
      runAsync(binary, concurrentArgs, { env: cliEnv, timeoutMs: 120000 }),
    ]);
    const statuses = [first.status, second.status].sort((a, b) => a - b);
    assert(statuses[0] === 0 && statuses[1] === 1, `concurrent CLI statuses = ${statuses.join(", ")}`);
    const busy = [first, second].find((item) => item.status !== 0);
    assert(/already running/.test(busy.stderr), `busy CLI did not explain the lock: ${busy.stderr}`);
    const concurrentFiles = fs.readdirSync(concurrentDir).filter((name) => name.endsWith(".mp4"));
    assert(concurrentFiles.length === 1, `concurrent CLI files = ${concurrentFiles.join(", ")}`);
    assert(fs.readdirSync(concurrentDir).some((name) => name.endsWith(".lock")), "CLI lock file was not retained");
    const concurrentProbe = probe(ffprobe, path.join(concurrentDir, concurrentFiles[0]));
    assert(concurrentProbe.streams.some((stream) => stream.codec_type === "video"), "concurrent CLI output has no video stream");
    console.log("cli: concurrent same-command lock passed");
  } finally {
    await slowServer.close();
  }

  const installDir = path.join(tempDir, "installed-bin");
  run("make", ["install", `BINDIR=${installDir}`]);
  const installedBinary = path.join(installDir, "mediapumpd");
  assert(fs.existsSync(installedBinary), "make install did not create mediapumpd");
  assert(fs.existsSync(path.join(installDir, "mediapump-processor")), "make install did not create mediapump-processor");
  const releaseVersion = JSON.parse(fs.readFileSync(path.join(repoRoot, "web/package.json"), "utf8")).version;
  const installedVersion = spawnSync("mediapumpd", ["version"], {
    env: { ...cliEnv, PATH: `${installDir}${path.delimiter}${process.env.PATH ?? ""}` },
    encoding: "utf8", timeout: 60000,
  });
  assert(installedVersion.status === 0, `installed mediapumpd failed: ${installedVersion.stderr}`);
  assert(installedVersion.stdout.includes(`mediapumpd ${releaseVersion}`), `installed version = ${installedVersion.stdout}`);
  console.log(`install: installed mediapumpd ${releaseVersion} and resolved it from PATH`);
  console.log("media pipeline gate passed");
} catch (error) {
  console.error(`media pipeline gate failed: ${error.message}`);
  if (daemon) console.error(`daemon log tail:\n${daemon.logs.text.slice(-8000)}`);
  process.exitCode = 1;
} finally {
  if (daemon) await daemon.stop();
  if (fixtureServer) await fixtureServer.close();
  if (tempDir) fs.rmSync(tempDir, { recursive: true, force: true });
}
