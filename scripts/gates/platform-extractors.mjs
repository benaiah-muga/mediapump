#!/usr/bin/env node
import path from "node:path";
import { findTool, run } from "./lib.mjs";

console.log("== Platform extractor gate ==");
const ffmpeg = findTool("ffmpeg", "MEDIAPUMP_FFMPEG_PATH");
const ffprobe = findTool("ffprobe", "MEDIAPUMP_FFPROBE_PATH");
const env = {
  ...process.env,
  PATH: `${path.dirname(ffmpeg)}${path.delimiter}${process.env.PATH ?? ""}`,
};
console.log("running native extractor and fixture pipeline tests");
run("go", ["test", "-count=1", "./internal/engine", "./internal/selector", "./internal/urlinfo"], { env });
console.log("fixtures: YouTube merge, TikTok page variants, Instagram embed, generic media");
console.log("platform extractor gate passed");
