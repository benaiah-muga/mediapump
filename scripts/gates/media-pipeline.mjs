#!/usr/bin/env node
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { spawnSync } from "node:child_process";
import {
  apiClient, findTool, generateFixture, makeTemp, readToken, repoRoot, run, startDaemon, startFixtureServer, waitFor,
} from "./lib.mjs";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

function probe(ffprobe, file) {
  const result = spawnSync(ffprobe, ["-v", "error", "-print_format", "json", "-show_format", "-show_streams", file], { encoding: "utf8" });
  if (result.status !== 0) throw new Error(`ffprobe failed for ${file}: ${result.stderr}`);
  return JSON.parse(result.stdout);
}

let tempDir;
let fixtureServer;
let daemon;

try {
  console.log("== Media pipeline gate ==");
  const ffmpeg = findTool("ffmpeg", "MEDIAPUMP_FFMPEG_PATH");
  const ffprobe = findTool("ffprobe", "MEDIAPUMP_FFPROBE_PATH");
  const ytDlp = findTool("yt-dlp", "MEDIAPUMP_YTDLP_PATH", [path.join(os.homedir(), ".local", "bin", "yt-dlp")]);
  console.log(`tools: yt-dlp=${ytDlp} ffmpeg=${ffmpeg} ffprobe=${ffprobe}`);

  const binary = path.join(repoRoot, "bin/mediapumpd");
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
    MEDIAPUMP_YTDLP_PATH: ytDlp,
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
