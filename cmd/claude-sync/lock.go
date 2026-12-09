package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	gosync "sync"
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
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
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
			var once gosync.Once
			return func() { once.Do(func() { close(stop); _ = os.Remove(path) }) }, nil
		}
		if !os.IsExist(err) {
			return nil, err
		}
		if !lockStale(path) {
			return nil, errSyncRunning
		}
		_ = os.Remove(path)
	}
	return nil, errSyncRunning
}

// lockStale reports whether the lock at path was left over by a run that
// ended without releasing it: its pid is gone, or it was not touched for
// staleLockAge (a pid reused by another process, or an unreadable file).
func lockStale(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	if time.Since(info.ModTime()) >= staleLockAge {
		return true
	}
	pid := lockPID(path)
	return pid > 0 && pid != os.Getpid() && !pidAlive(pid)
}

// lockPID reads the pid written in a lock file, or 0.
func lockPID(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return 0
	}
	return pid
}

// acquireSyncLock makes push and pull exclusive across processes, so that
// hooks fired by parallel Claude Code sessions never run at the same time.
func acquireSyncLock() (func(), error) { return acquireLock("sync") }

// waitForLock makes lockSync queue behind a running push instead of skipping
// (the detached push of a Stop hook). One run waits at most: a later one
// exits, since the waiting run scans after the running one ends.
var waitForLock bool

const maxLockWait = 30 * time.Minute

var lockPoll = 3 * time.Second

// lockSync takes the sync lock for a push or pull. skip is true when another
// run holds it in quiet mode (hooks): that run already syncs.
func lockSync() (release func(), skip bool, err error) {
	if waitForLock {
		return waitSyncLock()
	}
	release, err = acquireSyncLock()
	if !errors.Is(err, errSyncRunning) {
		return release, false, err
	}
	if quiet {
		opSkipped = true
		return nil, true, nil
	}
	// Run by hand: queue behind the running sync rather than fail.
	fmt.Fprintln(os.Stderr, "Waiting for another claude-sync run to finish...")
	deadline := time.Now().Add(maxLockWait)
	for {
		time.Sleep(lockPoll)
		release, err = acquireSyncLock()
		if !errors.Is(err, errSyncRunning) || time.Now().After(deadline) {
			return release, false, err
		}
	}
}

// lockHeld reports whether a live run holds ~/.claude-sync/<name>.lock.
func lockHeld(name string) bool {
	path := filepath.Join(config.ConfigDirPath(), name+".lock")
	_, err := os.Stat(path)
	return err == nil && !lockStale(path)
}

func waitSyncLock() (release func(), skip bool, err error) {
	releaseQueue, err := acquireLock("push-queue")
	if errors.Is(err, errSyncRunning) {
		opSkipped = true
		return nil, true, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer releaseQueue()
	deadline := time.Now().Add(maxLockWait)
	for {
		release, err = acquireSyncLock()
		if !errors.Is(err, errSyncRunning) || time.Now().After(deadline) {
			return release, false, err
		}
		time.Sleep(lockPoll)
	}
}
