#!/usr/bin/env node
import fs from "node:fs";
import path from "node:path";
import { repoRoot, run } from "./lib.mjs";

try {
  const distIndex = path.join(repoRoot, "internal/webui/dist/index.html");
  if (!fs.existsSync(distIndex)) {
    throw new Error("The embedded PWA is missing. Run `cd web && pnpm install && pnpm build` before the Go quality gate.");
  }
  console.log("== Go quality gate ==");
  console.log("go vet ./...");
  run("go", ["vet", "./..."]);
  console.log("go test -count=1 ./...");
  run("go", ["test", "-count=1", "./..."]);
  console.log("go build -o bin/mediapumpd ./cmd/mediapumpd");
  run("go", ["build", "-o", path.join(repoRoot, "bin/mediapumpd"), "./cmd/mediapumpd"]);
  const stat = fs.statSync(path.join(repoRoot, "bin/mediapumpd"));
  console.log(`daemon binary: ${stat.size} bytes`);
  console.log("go quality gate passed");
} catch (error) {
  console.error(`go quality gate failed: ${error.message}`);
  process.exitCode = 1;
}
