package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"
	"github.com/tawanorg/claude-sync/internal/config"
	"github.com/tawanorg/claude-sync/internal/sync"
	"github.com/tawanorg/claude-sync/internal/util"
)

const defaultBackupKeep = 7

func backupCmd() *cobra.Command {
	var keep int
	var daily, background bool

	cmd := &cobra.Command{
		Use:   "backup",
		Short: "Back up everything synced, conversations included",
		Long: `Upload an encrypted snapshot of every synced file to _backups/<device>/
in the bucket, then keep only the newest snapshots of this device.

With automatic sync on, a session start runs it in the background once a day.

Examples:
  claude-sync backup                         # back up now
  claude-sync backup --keep 14               # keep two weeks
  claude-sync backup list                    # list this device's snapshots
  claude-sync backup restore <id> --to DIR   # extract a snapshot into DIR`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if background {
				return startBackup(keep, daily)
			}
			return runBackup(keep, daily)
		},
	}
	cmd.Flags().IntVar(&keep, "keep", defaultBackupKeep, "Snapshots to keep for this device")
	cmd.Flags().BoolVar(&daily, "daily", false, "Only back up if the last backup is a day old")
	cmd.Flags().BoolVar(&background, "background", false, "Run detached, logging to ~/.claude-sync/backup.log")
	cmd.AddCommand(backupListCmd(), backupRestoreCmd())
	return cmd
}

func runBackup(keep int, daily bool) error {
	release, err := acquireLock("backup")
	if errors.Is(err, errSyncRunning) {
		if quiet || daily {
			return nil
		}
		return errors.New("a backup is already running")
	}
	if err != nil {
		return err
	}
	defer release()
	if daily && !backupDue(loadOp("backup")) {
		return nil
	}

	info, err := doBackup(keep)
	detail := ""
	if info != nil {
		detail = fmt.Sprintf("%s in %d parts", util.FormatSize(info.Size), info.Parts)
	}
	recordOp("backup", detail, err)
	if err != nil {
		return err
	}
	if !quiet {
		printSuccess(fmt.Sprintf("Backup %s uploaded (%s)", info.ID, detail))
	}
	return nil
}

func doBackup(keep int) (*sync.BackupInfo, error) {
	cfg, err := config.Load()
	if err != nil {
		return nil, err
	}
	syncer, err := sync.NewSyncer(cfg, true)
	if err != nil {
		return nil, err
	}
	return syncer.Backup(context.Background(), keep)
}

// startBackgroundBackup starts the daily backup detached from the hook.
func startBackgroundBackup() error { return startBackup(defaultBackupKeep, true) }

func startBackup(keep int, daily bool) error {
	args := []string{"backup", "--quiet", "--keep", strconv.Itoa(keep)}
	if daily {
		args = append(args, "--daily")
	}
	if err := startDetached("backup", args...); err != nil {
		return err
	}
	if !quiet {
		printSuccess("Backup started in the background, log: " + filepath.Join(config.ConfigDirPath(), "backup.log"))
	}
	return nil
}

// startDetached runs claude-sync with args in a process that outlives this
// one, logging to ~/.claude-sync/<name>.log.
func startDetached(name string, args ...string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(filepath.Join(config.ConfigDirPath(), name+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	c := exec.Command(exe, args...)
	c.Stdout, c.Stderr = logFile, logFile
	detach(c)
	if err := c.Start(); err != nil {
		return err
	}
	return c.Process.Release()
}

func backupListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List this device's snapshots, newest first",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			syncer, err := sync.NewSyncer(cfg, true)
			if err != nil {
				return err
			}
			backups, err := syncer.ListBackups(context.Background())
			if err != nil {
				return err
			}
			if len(backups) == 0 {
				fmt.Printf("No backup for %s yet\n", sync.BackupDevice())
				return nil
			}
			for _, b := range backups {
				fmt.Printf("%s  %s  %s\n", b.ID, b.Time.Format("2006-01-02 15:04"), util.FormatSize(b.Size))
			}
			return nil
		},
	}
}

func backupRestoreCmd() *cobra.Command {
	var to string
	cmd := &cobra.Command{
		Use:   "restore <id>",
		Short: "Extract a snapshot into an empty folder",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if to == "" {
				return errors.New("--to is required")
			}
			if entries, err := os.ReadDir(to); err == nil && len(entries) > 0 {
				return fmt.Errorf("%s is not empty", to)
			}
			cfg, err := config.Load()
			if err != nil {
				return err
			}
			syncer, err := sync.NewSyncer(cfg, true)
			if err != nil {
				return err
			}
			n, err := syncer.RestoreBackup(context.Background(), args[0], to)
			if err != nil {
				return err
			}
			printSuccess(fmt.Sprintf("Restored %d files into %s", n, to))
			return nil
		},
	}
	cmd.Flags().StringVar(&to, "to", "", "Folder to extract into (must be empty)")
	return cmd
}
