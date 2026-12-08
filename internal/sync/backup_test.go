package sync

import (
	"archive/tar"
	"bytes"
	"context"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBackupRestoreRoundTrip(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	oldPart := backupPartSize
	backupPartSize = 64 << 10
	t.Cleanup(func() { backupPartSize = oldPart })

	big := make([]byte, 1<<20)
	rand.New(rand.NewSource(1)).Read(big)
	writeFile(t, env.claudeDir, "CLAUDE.md", "# rules")
	writeFile(t, env.claudeDir, "projects/-p/s.jsonl", string(big))

	info, err := env.syncer.Backup(ctx, 7)
	if err != nil {
		t.Fatalf("Backup: %v", err)
	}
	if info.Parts < 2 {
		t.Fatalf("parts = %d, want several", info.Parts)
	}

	list, err := env.syncer.ListBackups(ctx)
	if err != nil || len(list) != 1 || list[0].ID != info.ID || list[0].Parts != info.Parts {
		t.Fatalf("ListBackups = %+v, %v", list, err)
	}

	dir := t.TempDir()
	n, err := env.syncer.RestoreBackup(ctx, info.ID, dir)
	if err != nil {
		t.Fatalf("RestoreBackup: %v", err)
	}
	if n != 2 {
		t.Fatalf("restored %d files, want 2", n)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "projects", "-p", "s.jsonl"))
	if !bytes.Equal(got, big) {
		t.Fatal("restored session differs")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); string(got) != "# rules" {
		t.Fatalf("CLAUDE.md = %q", got)
	}

	if _, err := env.syncer.RestoreBackup(ctx, "19990101-000000", t.TempDir()); err == nil {
		t.Fatal("restoring a missing backup should fail")
	}
}

func TestPullIgnoresBackups(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	writeFile(t, env.claudeDir, "CLAUDE.md", "# rules")
	if _, err := env.syncer.Backup(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err := env.syncer.Pull(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(env.claudeDir, "_backups")); !os.IsNotExist(err) {
		t.Fatal("pull downloaded the backups")
	}
}

func TestBackupKeepsNewest(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	writeFile(t, env.claudeDir, "CLAUDE.md", "# rules")
	t.Cleanup(func() { backupNow = time.Now })

	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	for day := 0; day < 4; day++ {
		backupNow = func() time.Time { return start.AddDate(0, 0, day) }
		if _, err := env.syncer.Backup(ctx, 2); err != nil {
			t.Fatal(err)
		}
	}
	list, err := env.syncer.ListBackups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 || list[0].ID != "20261204-090000" || list[1].ID != "20261203-090000" {
		t.Fatalf("kept %+v", list)
	}
}

func TestExtractArchiveRejectsTraversal(t *testing.T) {
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "../evil", Mode: 0600, Size: 1, Typeflag: tar.TypeReg})
	_, _ = tw.Write([]byte("x"))
	_ = tw.Close()

	parent := t.TempDir()
	dir := filepath.Join(parent, "restore")
	_, err := extractArchive(tar.NewReader(&buf), dir)
	if err == nil || !strings.Contains(err.Error(), "unsafe path") {
		t.Fatalf("err = %v, want unsafe path", err)
	}
	if _, err := os.Stat(filepath.Join(parent, "evil")); !os.IsNotExist(err) {
		t.Fatal("wrote outside the restore folder")
	}
}

func TestBackupDevice(t *testing.T) {
	d := BackupDevice()
	if d == "" || strings.ContainsAny(d, "/\\ ") {
		t.Fatalf("BackupDevice() = %q", d)
	}
}
