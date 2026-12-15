#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { repoRoot, run } from "./lib.mjs";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

try {
  console.log("== Web quality gate ==");
  const webDir = path.join(repoRoot, "web");
  const distDir = path.join(repoRoot, "internal/webui/dist");
  assert(fs.existsSync(path.join(webDir, "package.json")), "web/package.json is missing");

  console.log("pnpm install --frozen-lockfile");
  run("pnpm", ["install", "--frozen-lockfile"], { cwd: webDir });
  for (const [label, script] of [
    ["typecheck", "typecheck"],
    ["unit tests", "test"],
    ["lint", "lint"],
    ["format check", "format:check"],
    ["production build", "build"],
  ]) {
    console.log(`pnpm ${script}`);
    run("pnpm", [script], { cwd: webDir });
    console.log(`  ${label} passed`);
  }

  const index = fs.readFileSync(path.join(distDir, "index.html"), "utf8");
  const manifest = JSON.parse(fs.readFileSync(path.join(distDir, "manifest.webmanifest"), "utf8"));
  assert(fs.existsSync(path.join(distDir, "sw.js")), "service worker sw.js was not generated");
  assert(manifest.name === "Mediapump" && manifest.short_name === "Mediapump", "manifest name is incorrect");
  assert(manifest.display === "standalone", "manifest display must be standalone");
  const iconSizes = new Set((manifest.icons ?? []).map((icon) => icon.sizes));
  assert(iconSizes.has("192x192") && iconSizes.has("512x512"), "manifest must include 192 and 512 icons");
  assert((manifest.shortcuts ?? []).length >= 1, "manifest should expose app shortcuts");
  assert(/<script[^>]+src=/.test(index), "index.html should reference an external module script");
  assert(!/<script(?![^>]*\bsrc=)[^>]*>[\s\S]*?<\/script>/i.test(index), "index.html contains an inline script that the daemon CSP would block");

  const cssFiles = fs.readdirSync(path.join(distDir, "assets")).filter((name) => name.endsWith(".css"));
  for (const name of cssFiles) {
    const css = fs.readFileSync(path.join(distDir, "assets", name), "utf8");
    assert(!css.includes("data:font"), `font was inlined into ${name}; the strict font-src policy would block it. Set assetsInlineLimit 0.`);
  }
  const builtAssets = fs.readdirSync(path.join(distDir, "assets"));
  assert(builtAssets.some((name) => name.endsWith(".js")), "no built JavaScript asset found");
  assert(fs.existsSync(path.join(distDir, "icons/icon-512.png")), "icon assets were not copied into dist");

  console.log(`precache candidate assets: ${builtAssets.length} files in dist/assets`);
  console.log("web quality gate passed");
} catch (error) {
  console.error(`web quality gate failed: ${error.message}`);
  process.exitCode = 1;
}
