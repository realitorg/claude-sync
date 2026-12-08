package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tawanorg/claude-sync/internal/config"
)

// staleLockAge is how old a lock may get before it is considered left over by a crashed run.
const staleLockAge = 10 * time.Minute

// errSyncRunning means another push or pull holds the lock.
var errSyncRunning = errors.New("another claude-sync push or pull is running")

// acquireSyncLock makes push and pull exclusive across processes, so that
// hooks fired by parallel Claude Code sessions never run at the same time.
func acquireSyncLock() (func(), error) {
	path := filepath.Join(config.ConfigDirPath(), "sync.lock")
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			return func() { os.Remove(path) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		info, statErr := os.Stat(path)
		if statErr != nil || time.Since(info.ModTime()) < staleLockAge {
			return nil, errSyncRunning
		}
		os.Remove(path)
	}
	return nil, errSyncRunning
}

// lockSync takes the sync lock for a push or pull. skip is true when another
// run holds it in quiet mode (hooks): that run already syncs.
func lockSync() (release func(), skip bool, err error) {
	release, err = acquireSyncLock()
	if errors.Is(err, errSyncRunning) && quiet {
		return nil, true, nil
	}
	return release, false, err
}
