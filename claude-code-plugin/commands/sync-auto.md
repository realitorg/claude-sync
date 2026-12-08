---
name: sync-auto
description: Turn automatic claude-sync pull and push on or off
---

# Sync Auto

Automatic sync adds two hooks to `~/.claude/settings.json`: `claude-sync pull -q` on session start and `claude-sync push -q` after each response. Parallel sessions never sync at the same time: a run that finds another one in progress skips. The push runs in the background; session start shows one line with the sync and backup state, and starts the daily backup when due.

Run the command matching the argument (`enable`, `disable` or `status`, default `status`):
```bash
claude-sync auto enable
claude-sync auto disable
claude-sync auto status
```

Before enabling on a new device, run a manual `claude-sync pull` first: a push also deletes remotely what is missing locally.

Report the resulting state. The hooks apply from the next session.
