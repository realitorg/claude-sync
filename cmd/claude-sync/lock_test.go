package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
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

func TestWaitSyncLockSingleWaiter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude-sync"), 0700); err != nil {
		t.Fatal(err)
	}
	releaseQueue, err := acquireLock("push-queue")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseQueue()
	if _, skip, _ := waitSyncLock(); !skip {
		t.Fatal("second waiter should skip")
	}
	releaseQueue()

	release, skip, err := waitSyncLock()
	if err != nil || skip {
		t.Fatalf("free lock: skip=%v err=%v", skip, err)
	}
	release()
}

func TestAcquireSyncLockDeadPID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("HOME"), ".claude-sync")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	dead := cmd.Process.Pid
	path := filepath.Join(dir, "sync.lock")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d\n", dead)), 0600); err != nil {
		t.Fatal(err)
	}

	release, err := acquireSyncLock()
	if err != nil {
		t.Fatalf("lock of dead pid %d not taken over: %v", dead, err)
	}
	release()
}

func TestAcquireSyncLockLivePIDHeld(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(os.Getenv("HOME"), ".claude-sync")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Skip("sleep unavailable")
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	path := filepath.Join(dir, "sync.lock")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d\n", cmd.Process.Pid)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := acquireSyncLock(); !errors.Is(err, errSyncRunning) {
		t.Fatalf("live holder: got %v, want errSyncRunning", err)
	}
}

func TestLockSyncWaitsWhenNotQuiet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude-sync"), 0700); err != nil {
		t.Fatal(err)
	}
	oldQuiet, oldPoll := quiet, lockPoll
	quiet, lockPoll = false, 10*time.Millisecond
	defer func() { quiet, lockPoll = oldQuiet, oldPoll }()

	held, err := acquireSyncLock()
	if err != nil {
		t.Fatal(err)
	}
	go func() { time.Sleep(50 * time.Millisecond); held() }()
	release, skip, err := lockSync()
	if err != nil || skip {
		t.Fatalf("manual run should wait then lock: skip=%v err=%v", skip, err)
	}
	release()
}
