import { execFileSync } from "node:child_process";
import { rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const version = JSON.parse(execFileSync("npm", ["pkg", "get", "version"], { cwd: root, encoding: "utf8" }));
const platforms = {
  "darwin-arm64": ["darwin", "arm64"],
  "darwin-x64": ["darwin", "amd64"],
  "linux-arm64": ["linux", "arm64"],
  "linux-x64": ["linux", "amd64"],
  "win32-arm64": ["windows", "arm64"],
  "win32-x64": ["windows", "amd64"],
};
const run = (cmd, args, cwd, env) => execFileSync(cmd, args, { cwd, env: { ...process.env, ...env }, stdio: "inherit", shell: process.platform === "win32" });

for (const [platform, [goos, goarch]] of Object.entries(platforms)) {
  const dir = join(root, "npm", platform);
  const binary = join(dir, goos === "windows" ? "claude-sync.exe" : "claude-sync");
  run("go", ["build", "-ldflags", `-s -w -X main.version=${version}`, "-o", binary, "./cmd/claude-sync"], root, { GOOS: goos, GOARCH: goarch, CGO_ENABLED: "0" });
  try {
    run("npm", ["publish"], dir);
  } finally {
    rmSync(binary, { force: true });
  }
}
run("npm", ["publish"], root);
