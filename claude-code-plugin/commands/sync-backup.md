---
name: sync-backup
description: Back up, list or restore claude-sync snapshots
---

# Sync Backup

A snapshot holds every synced file, conversations included, encrypted under `_backups/<device>/` in the bucket. With automatic sync on, one is taken in the background once a day; each device keeps its 7 newest.

Run the command matching the argument (default `list`):
```bash
claude-sync backup                         # back up now
claude-sync backup list                    # snapshots of every device
claude-sync backup restore <id> --to DIR   # extract into an empty folder
```

On a replacement machine, add `--device <name>` (from `backup list`) to restore the old device's snapshot.

Never restore straight into `~/.claude`: extract into an empty folder, then copy back what is needed.
