# claude-sync

![claude-sync](assets/banner.svg)

Sync Claude Code sessions, memory and settings across devices, encrypted with [age](https://github.com/FiloSottile/age) before they leave the machine. Storage: Cloudflare R2, AWS S3, Google Cloud Storage, any S3-compatible service, or WebDAV.

One package carrying the binaries for macOS, Linux and Windows (x64 and arm64). Based on [tawanorg/claude-sync](https://github.com/tawanorg/claude-sync).

## Install

```bash
pnpm add -g @realitorg/claude-sync   # or: npm i -g @realitorg/claude-sync
```

`claude-sync update` tells whether a newer version is on npm; update with the same install command.

## First device

```bash
claude-sync init   # storage provider, bucket, credentials, passphrase
claude-sync push
```

The setup of each storage provider is described in the [upstream setup guide](https://github.com/tawanorg/claude-sync#setup-guide).

## Other devices

Either run `claude-sync init` with the same storage credentials and the same passphrase, or copy `~/.claude-sync/config.yaml` and `~/.claude-sync/age-key.txt` from the first device over a private channel. Then:

```bash
claude-sync pull --dry-run   # check what would change
claude-sync pull
```

Pull before the first push: a push also deletes remotely what is missing locally.

## Automatic sync

Off by default. When on, Claude Code pulls on session start and pushes after each response, through two hooks in `~/.claude/settings.json`:

```bash
claude-sync auto enable
claude-sync auto disable
claude-sync auto status
```

Push and pull take a lock, so parallel sessions never sync at the same time. Enable it on a device only after a first manual pull.

Claude Code shows one line at session start, for example `claude-sync: pulled 3 files · backup 5h ago`, with a warning when the last push or backup failed. After each response, the push runs in the background, so large sessions upload without slowing Claude Code; a failed push is reported after the next response.

## Backups

With automatic sync on, a session start also backs up everything synced, conversations included, once a day and in the background. Each device keeps its 7 newest snapshots under `_backups/<device>/` in the bucket, encrypted like the rest; push and pull ignore them.

```bash
claude-sync backup                          # back up now
claude-sync backup --keep 14                # keep two weeks
claude-sync backup list                     # snapshots of every device
claude-sync backup restore <id> --to DIR    # extract one into an empty folder
```

On a replacement machine, restore the old device's snapshot with `--device <name>`, as `backup list` shows it. The device name is set once, from the hostname, in `~/.claude-sync/device`.

Files are streamed, never loaded whole: a single file may be up to 1024 MB compressed (4096 MB uncompressed); a snapshot is cut into objects of 512 MB.

## Platform notes

The hooks of automatic sync run `claude-sync` with the environment Claude Code was started from: the global bin folder of the package manager must be on the `PATH` of that environment, not only of an interactive shell. Check with `claude-sync auto status` from a new terminal, then restart Claude Code.

### macOS

```bash
pnpm setup                            # adds PNPM_HOME (~/Library/pnpm) to ~/.zshrc
pnpm add -g @realitorg/claude-sync
```

`path_map` example: `"~/workspace": WORKSPACE`.

### Linux

```bash
pnpm setup                            # adds PNPM_HOME (~/.local/share/pnpm) to ~/.bashrc or ~/.zshrc
source ~/.bashrc                      # or open a new terminal
pnpm add -g @realitorg/claude-sync
```

- Claude Code started from a desktop launcher or a systemd unit does not read `~/.bashrc`: put `PNPM_HOME` and the `PATH` line in `~/.profile` too.
- Copy `config.yaml` and `age-key.txt` into `~/.claude-sync/` with mode 600: `chmod 600 ~/.claude-sync/*`.
- Shell scripts synced from another device (a status line, for instance) keep their executable bit only if the file existed with it: `chmod +x` them after the first pull.
- `path_map` example: `"~/workspace": WORKSPACE`, or `"/srv/workspace": WORKSPACE` when the folder lives outside the home directory.

### Windows

```powershell
pnpm setup                            # adds PNPM_HOME to the user PATH
pnpm add -g @realitorg/claude-sync
where.exe claude-sync                 # a single entry expected
```

- `pnpm setup` writes the user `PATH`: a line in the PowerShell profile is not enough for the hooks.
- `path_map` takes the drive path with forward slashes: `claude-sync map add D:/workspace WORKSPACE` writes it that way.
- Hooks and shell scripts run through Git Bash: keep `settings.json` commands POSIX (`~/...` paths, no `.exe`, no PowerShell syntax) so the same file works on every device.

## Daily use

```bash
claude-sync pull     # start of a session (automatic with auto sync)
claude-sync push     # end of a session (automatic with auto sync)
claude-sync backup   # snapshot now (daily with auto sync)
claude-sync status   # pending local changes
claude-sync diff     # local versus remote
claude-sync conflicts
claude-sync rebuild-history   # rebuild ~/.claude/history.jsonl from the session files
```

## Configuration

`~/.claude-sync/config.yaml` holds the storage credentials: keep it out of any repository.

- `exclude`: paths under `~/.claude` that never sync
- `path_map`: folders that live at different places on each device, mapped to a shared name so sessions and memory follow you. The home directory is mapped automatically. Manage it with `claude-sync map`:

```bash
claude-sync map                              # mappings here, names used remotely
claude-sync map add ~/workspace WORKSPACE    # macOS
claude-sync map add D:/perso WORKSPACE       # Windows: same name, other folder
claude-sync map remove WORKSPACE
```

`map add` saves the mapping, moves the sessions this device already pushed under the shared name, then pulls. A pull that meets a name not mapped on this device skips those files and says which `map add` to run. Map only folders with the same role: an employer workspace keeps its own name, or none.

## Security

- Files are gzip-compressed, then encrypted with age; the key is derived from the passphrase with Argon2
- The passphrase is never stored, only the derived key in `~/.claude-sync/age-key.txt`
- Config and key files are written user-only (0600)

## Publish a version

1. Set `version` in `package.json`, commit and push
2. `git tag v<version> && git push origin v<version>`

The `publish` workflow builds the six binaries and publishes to npmjs through trusted publishing: no token stored, provenance attached. It can also be started by hand from the Actions tab. To build the package locally without publishing: `node scripts/publish-npm.mjs --pack` (needs Go).

## License

MIT, see [LICENSE](LICENSE).
