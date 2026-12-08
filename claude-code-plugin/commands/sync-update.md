---
name: sync-update
description: Check whether a newer claude-sync is published on npm
---

# Sync Update

Check the installed version against the latest `@realitorg/claude-sync` on npm:
```bash
claude-sync update
```

If a newer version exists, install it with the package manager used to install claude-sync:
```bash
npm i -g @realitorg/claude-sync
# or
pnpm add -g @realitorg/claude-sync
```

Report the current and latest versions. After installing, `claude-sync --version` shows the new version.
