import { execFileSync } from "node:child_process";
import { rmSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const pack = process.argv.includes("--pack");
const version = JSON.parse(execFileSync("npm", ["pkg", "get", "version"], { cwd: root, encoding: "utf8", shell: process.platform === "win32" }));
const platforms = {
  "darwin-arm64": ["darwin", "arm64"],
  "darwin-x64": ["darwin", "amd64"],
  "linux-arm64": ["linux", "arm64"],
  "linux-x64": ["linux", "amd64"],
  "win32-arm64": ["windows", "arm64"],
  "win32-x64": ["windows", "amd64"],
};
const run = (cmd, args, env) => execFileSync(cmd, args, { cwd: root, env: { ...process.env, ...env }, stdio: "inherit", shell: process.platform === "win32" });

try {
  for (const [platform, [goos, goarch]] of Object.entries(platforms)) {
    const binary = join(root, "bin", platform, goos === "windows" ? "claude-sync.exe" : "claude-sync");
    run("go", ["build", "-ldflags", `-s -w -X main.version=${version}`, "-o", binary, "./cmd/claude-sync"], { GOOS: goos, GOARCH: goarch, CGO_ENABLED: "0" });
  }
  run("npm", [pack ? "pack" : "publish"]);
} finally {
  for (const platform of Object.keys(platforms)) rmSync(join(root, "bin", platform), { recursive: true, force: true });
}
