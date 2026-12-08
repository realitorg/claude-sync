package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAcquireSyncLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude-sync"), 0700); err != nil {
		t.Fatal(err)
	}

	release, err := acquireSyncLock()
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	if _, err := acquireSyncLock(); !errors.Is(err, errSyncRunning) {
		t.Fatalf("second lock: got %v, want errSyncRunning", err)
	}
	release()
	release2, err := acquireSyncLock()
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	release2()
}

func TestAcquireSyncLockStale(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("HOME"), ".claude-sync")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sync.lock")
	if err := os.WriteFile(path, []byte("1\n"), 0600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * staleLockAge)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	release, err := acquireSyncLock()
	if err != nil {
		t.Fatalf("stale lock not taken over: %v", err)
	}
	release()
}
