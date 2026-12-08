package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tawanorg/claude-sync/internal/config"
)

// staleLockAge is how long a lock may go untouched before it is considered
// left over by a crashed run. A live run touches its lock every lockHeartbeat.
const staleLockAge = 10 * time.Minute

const lockHeartbeat = time.Minute

// errSyncRunning means another run holds the lock.
var errSyncRunning = errors.New("another claude-sync run holds the lock")

// acquireLock takes ~/.claude-sync/<name>.lock across processes. The returned
// release removes it.
func acquireLock(name string) (func(), error) {
	path := filepath.Join(config.ConfigDirPath(), name+".lock")
	for attempt := 0; attempt < 2; attempt++ {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			fmt.Fprintf(f, "%d\n", os.Getpid())
			f.Close()
			stop := make(chan struct{})
			go func() {
				t := time.NewTicker(lockHeartbeat)
				defer t.Stop()
				for {
					select {
					case <-stop:
						return
					case now := <-t.C:
						_ = os.Chtimes(path, now, now)
					}
				}
			}()
			return func() { close(stop); os.Remove(path) }, nil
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

// acquireSyncLock makes push and pull exclusive across processes, so that
// hooks fired by parallel Claude Code sessions never run at the same time.
func acquireSyncLock() (func(), error) { return acquireLock("sync") }

// lockSync takes the sync lock for a push or pull. skip is true when another
// run holds it in quiet mode (hooks): that run already syncs.
func lockSync() (release func(), skip bool, err error) {
	release, err = acquireSyncLock()
	if errors.Is(err, errSyncRunning) && quiet {
		opSkipped = true
		return nil, true, nil
	}
	return release, false, err
}

// lockHeld reports whether a live run holds ~/.claude-sync/<name>.lock.
func lockHeld(name string) bool {
	info, err := os.Stat(filepath.Join(config.ConfigDirPath(), name+".lock"))
	return err == nil && time.Since(info.ModTime()) < staleLockAge
}
