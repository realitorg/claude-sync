#!/usr/bin/env node

const { spawn } = require("child_process");
const fs = require("fs");
const path = require("path");

const platform = `${process.platform}-${process.arch}`;
const binary = path.join(__dirname, platform, process.platform === "win32" ? "claude-sync.exe" : "claude-sync");

if (!fs.existsSync(binary)) {
  console.error(`claude-sync: no binary for ${platform}`);
  process.exit(1);
}

const child = spawn(binary, process.argv.slice(2), { stdio: "inherit" });
child.on("error", (err) => {
  console.error(`claude-sync: ${err.message}`);
  process.exit(1);
});
child.on("close", (code) => process.exit(code ?? 1));
