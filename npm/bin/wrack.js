#!/usr/bin/env node
"use strict";

const { spawnSync } = require("node:child_process");
const fs = require("node:fs");
const path = require("node:path");

const goos = { darwin: "darwin", linux: "linux" }[process.platform];
const goarch = { x64: "amd64", arm64: "arm64" }[process.arch];

if (!goos || !goarch) {
  console.error(
    `wrack: no prebuilt binary for ${process.platform}/${process.arch}. ` +
      "Install with Go instead: go install github.com/SujalXplores/wrack/cmd/wrack@latest",
  );
  process.exit(1);
}

const bin = path.join(__dirname, "..", "vendor", `wrack-${goos}-${goarch}`);

try {
  fs.accessSync(bin, fs.constants.X_OK);
} catch {
  try {
    fs.chmodSync(bin, 0o755);
  } catch {}
}

const result = spawnSync(bin, process.argv.slice(2), { stdio: "inherit" });

if (result.error) {
  console.error(`wrack: can't run ${bin}: ${result.error.message}`);
  process.exit(1);
}
if (result.signal) {
  process.kill(process.pid, result.signal);
}
process.exit(result.status ?? 1);
