#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { pngSize, repoRoot } from "./lib.mjs";

function assert(condition, message) {
  if (!condition) throw new Error(message);
}

function read(relative) {
  return fs.readFileSync(path.join(repoRoot, relative), "utf8");
}

function exists(relative) {
  return fs.existsSync(path.join(repoRoot, relative));
}

function assertContains(relative, needles) {
  const text = read(relative);
  for (const needle of needles) {
    assert(text.includes(needle), `${relative} must mention ${JSON.stringify(needle)}`);
  }
}

function assertFile(relative, minBytes = 1) {
  assert(exists(relative), `missing required file: ${relative}`);
  const stat = fs.statSync(path.join(repoRoot, relative));
  assert(stat.isFile() && stat.size >= minBytes, `${relative} is empty or too small`);
}

function markdownLinks(text) {
  const links = [];
  const markdown = /!?\[[^\]]*\]\(([^)]+)\)/g;
  for (const match of text.matchAll(markdown)) links.push(match[1].trim());
  const html = /<img\b[^>]*\bsrc=["']([^"']+)["']/gi;
  for (const match of text.matchAll(html)) links.push(match[1].trim());
  return links;
}

function checkMarkdownLinks(files) {
  const missing = [];
  for (const file of files) {
    const absolute = path.join(repoRoot, file);
    const text = fs.readFileSync(absolute, "utf8");
    for (const raw of markdownLinks(text)) {
      let target = raw.replace(/^<|>$/g, "");
      if (!target || target.startsWith("#")) continue;
      if (/^(https?:|mailto:|data:|tel:)/i.test(target)) continue;
      target = target.split("#")[0];
      if (!target) continue;
      try { target = decodeURIComponent(target); } catch { /* use as-is */ }
      const resolved = path.resolve(path.dirname(absolute), target);
      if (!fs.existsSync(resolved)) missing.push(`${file} -> ${raw}`);
    }
  }
  assert(missing.length === 0, `relative documentation links point at missing files:\n${missing.join("\n")}`);
}

try {
  console.log("== Repository hygiene gate ==");
  const required = [
    "README.md", "LICENSE", "CHANGELOG.md", "CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "SECURITY.md", "GATES.md",
    "Makefile", ".gitignore", ".editorconfig", ".gitattributes", ".nvmrc", "go.mod", "go.sum",
    "web/package.json", "web/pnpm-lock.yaml", "web/pnpm-workspace.yaml", "web/tsconfig.json", "web/vite.config.ts",
    "web/public/logo.svg", "web/public/icons/icon-192.png", "web/public/icons/icon-512.png",
    "web/public/icons/icon-maskable-512.png", "web/public/icons/apple-touch-icon.png",
    "docs/ARCHITECTURE.md", "docs/API.md", "docs/SETUP.md", "docs/DEVELOPMENT.md", "docs/REMOTE.md",
    "docs/screenshots/overview.png", "docs/screenshots/library.png", "docs/screenshots/library-detail.png",
    "docs/screenshots/converter.png", "docs/screenshots/settings.png", "docs/screenshots/mobile-overview.png",
    ".github/CODEOWNERS", ".github/labels.yml", ".github/dependabot.yml", ".github/PULL_REQUEST_TEMPLATE.md",
    ".github/ISSUE_TEMPLATE/bug.yml", ".github/ISSUE_TEMPLATE/feature.yml", ".github/ISSUE_TEMPLATE/config.yml",
    ".github/workflows/ci.yml", ".github/workflows/release.yml",
    "scripts/gates/go-quality.mjs", "scripts/gates/web-quality.mjs", "scripts/gates/media-pipeline.mjs",
    "scripts/gates/browser-e2e.mjs", "scripts/gates/repo-hygiene.mjs", "scripts/gates/lib.mjs",
    "internal/webui/dist/index.html", "internal/webui/dist/manifest.webmanifest", "internal/webui/dist/sw.js",
  ];
  for (const file of required) assertFile(file);
  for (const screenshot of ["overview", "library", "library-detail", "converter", "settings", "mobile-overview"]) {
    assertFile(`docs/screenshots/${screenshot}.png`, 20_000);
  }
  console.log(`required files present: ${required.length}`);

  assertContains("README.md", [
    "## Highlights", "## Quick start", "## Testing and release gates", "## Security", "## License",
    "docs/ARCHITECTURE.md", "docs/API.md", "docs/SETUP.md", "docs/DEVELOPMENT.md",
    "Modern Web Guidance", "browser-native", "scripts/gates/", "Go 1.26", "MIT",
  ]);
  assertContains("CONTRIBUTING.md", ["Contributor Covenant", "scripts/gates", "docs/DEVELOPMENT.md", "security"]);
  assertContains("SECURITY.md", ["Report a vulnerability", "Supported version", "Security model", "Known limitations"]);
  assertContains("CODE_OF_CONDUCT.md", ["Contributor Covenant", "version 2.1", "Enforcement"]);
  assertContains("LICENSE", ["MIT License", "Permission is hereby granted"]);
  assertContains("CHANGELOG.md", ["## [0.1.0]", "Known limitations"]);
  assertContains("docs/ARCHITECTURE.md", ["Package map", "Queue", "Smart Quality", "Security boundaries", "PWA"]);
  assertContains("docs/API.md", ["Authentication", "/api/v1", "CSRF", "Server-Sent Events", "/library", "/conversions"]);
  assertContains("docs/SETUP.md", ["Install prerequisites", "install-service", "Install the app", "Troubleshooting", "yt-dlp"]);
  assertContains("docs/REMOTE.md", ["not supported", "TLS", "What a future remote mode needs"]);
  assertContains("docs/DEVELOPMENT.md", ["Release gates", "local fixtures", "Adding an API endpoint", "Migrations"]);
  for (const doc of ["README.md", "CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "SECURITY.md", "GATES.md"]) {
    assert(!/INSERT CONTACT METHOD|\[TODO\]|TBD\b/.test(read(doc)), `${doc} still contains a placeholder`);
  }
  console.log("documentation content checks passed");

  const markdownFiles = ["README.md", "CONTRIBUTING.md", "CODE_OF_CONDUCT.md", "SECURITY.md", "CHANGELOG.md", "GATES.md", "docs/ARCHITECTURE.md", "docs/API.md", "docs/SETUP.md", "docs/DEVELOPMENT.md", "docs/REMOTE.md"];
  checkMarkdownLinks(markdownFiles);
  console.log("relative documentation links resolve");

  const labelsText = read(".github/labels.yml");
  const labelCount = (labelsText.match(/^- name:/gm) ?? []).length;
  assert(labelCount >= 20, `expected a substantial label taxonomy, found ${labelCount}`);
  for (const label of ["area/frontend", "area/daemon", "area/extraction", "area/library", "area/queue", "area/security", "kind/bug", "kind/feature", "priority/p1", "status/triage", "good first issue", "help wanted"]) {
    assert(labelsText.includes(`- name: "${label}"`), `missing label ${label}`);
  }
  for (const template of [".github/ISSUE_TEMPLATE/bug.yml", ".github/ISSUE_TEMPLATE/feature.yml"]) {
    const text = read(template);
    assert(text.includes("labels:"), `${template} has no labels`);
  }
  assert(read(".github/dependabot.yml").includes("gomod") && read(".github/dependabot.yml").includes("npm"), "Dependabot should cover Go and npm");
  console.log(`label taxonomy: ${labelCount} labels`);

  const gatesText = read("GATES.md");
  const gateScripts = [
    ["G1", "scripts/gates/go-quality.mjs", "go quality gate passed"],
    ["G2", "scripts/gates/web-quality.mjs", "web quality gate passed"],
    ["G3", "scripts/gates/media-pipeline.mjs", "media pipeline gate passed"],
    ["G4", "scripts/gates/browser-e2e.mjs", "browser e2e gate passed"],
    ["G5", "scripts/gates/repo-hygiene.mjs", "repo hygiene gate passed"],
  ];
  for (const [id, script, phrase] of gateScripts) {
    assert(gatesText.includes(`${id}:`), `GATES.md is missing ${id}`);
    assert(gatesText.includes(script), `GATES.md does not reference ${script}`);
    assert(read(script).includes(phrase), `${script} does not print its expected success phrase`);
  }
  assert(read(".github/workflows/ci.yml").includes("scripts/gates/"), "CI workflow should invoke the release gates");
  assert(/tags:\s*[\s\S]*- "v\*"/.test(read(".github/workflows/release.yml")), "release workflow should trigger on v* tags");
  console.log("release gate metadata consistent");

  const manifest = JSON.parse(read("internal/webui/dist/manifest.webmanifest"));
  assert(manifest.name === "Mediapump" && manifest.display === "standalone", "built manifest is not a standalone Mediapump PWA");
  assert((manifest.icons ?? []).some((icon) => icon.sizes === "192x192"), "built manifest lacks 192 icon");
  assert((manifest.icons ?? []).some((icon) => icon.sizes === "512x512" && icon.purpose === "any"), "built manifest lacks 512 icon");
  assert((manifest.icons ?? []).some((icon) => icon.purpose === "maskable"), "built manifest lacks a maskable icon");

  const expectedIcons = [
    ["web/public/icons/icon-192.png", 192, 192],
    ["web/public/icons/icon-512.png", 512, 512],
    ["web/public/icons/icon-maskable-512.png", 512, 512],
  ];
  for (const [file, width, height] of expectedIcons) {
    const size = pngSize(path.join(repoRoot, file));
    assert(size.width === width && size.height === height, `${file} is ${size.width}x${size.height}, want ${width}x${height}`);
  }
  const touch = pngSize(path.join(repoRoot, "web/public/icons/apple-touch-icon.png"));
  assert(touch.width === touch.height && touch.width >= 120, "apple-touch-icon should be square and at least 120px");
  assert(fs.existsSync(path.join(repoRoot, "internal/webui/dist/icons/icon-192.png")), "built dist is missing icons");
  console.log("PWA manifest and icon sizes validated");

  const packageJson = JSON.parse(read("web/package.json"));
  for (const script of ["dev", "build", "typecheck", "test", "lint", "format", "format:check"]) {
    assert(packageJson.scripts[script], `web/package.json is missing the "${script}" script`);
  }
  assert(read("web/pnpm-workspace.yaml").includes("allowBuilds:"), "pnpm-workspace must record approved build scripts");
  assert(read(".gitignore").includes("web/node_modules/") && read(".gitignore").includes(".tmp/") && read(".gitignore").includes("secrets.json"), ".gitignore must exclude local tooling and secrets");
  console.log("repository hygiene gate passed");
} catch (error) {
  console.error(`repository hygiene gate failed: ${error.message}`);
  process.exitCode = 1;
}
