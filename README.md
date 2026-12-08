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

## Daily use

```bash
claude-sync pull     # start of a session (automatic with auto sync)
claude-sync push     # end of a session (automatic with auto sync)
claude-sync status   # pending local changes
claude-sync diff     # local versus remote
claude-sync conflicts
claude-sync rebuild-history   # rebuild ~/.claude/history.jsonl from the session files
```

## Configuration

`~/.claude-sync/config.yaml` holds the storage credentials: keep it out of any repository.

- `exclude`: paths under `~/.claude` that never sync
- `path_map`: folders that live at different places on each device, mapped to a shared name so sessions resume everywhere. The home directory is mapped automatically.

```yaml
path_map:
  "~/workspace": WORKSPACE     # macOS
# "D:/workspace": WORKSPACE    # Windows
```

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
