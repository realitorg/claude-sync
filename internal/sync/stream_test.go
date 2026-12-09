package sync

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLargeFileRoundTrip(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()

	line := strings.Repeat(`{"type":"assistant","text":"hello"}`, 20) + "\n"
	content := strings.Repeat(line, 20000)
	writeFile(t, env.claudeDir, "projects/-p/big.jsonl", content)

	if _, err := env.syncer.Push(ctx); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte(content))
	if got := env.syncer.state.GetFile("projects/-p/big.jsonl"); got == nil || got.Hash != hex.EncodeToString(sum[:]) {
		t.Fatalf("state hash = %+v", got)
	}

	path := filepath.Join(env.claudeDir, "projects", "-p", "big.jsonl")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := env.syncer.downloadFile(ctx, "projects/-p/big.jsonl", "projects/-p/big.jsonl.age", nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != content {
		t.Fatal("downloaded content differs")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0600 {
		t.Fatalf("mode = %v, want 0600", info.Mode().Perm())
	}
	if leftovers, _ := filepath.Glob(filepath.Join(filepath.Dir(path), ".claude-sync-*")); len(leftovers) != 0 {
		t.Fatalf("temporary files left: %v", leftovers)
	}
}

func TestDownloadKeepsExistingMode(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	writeFile(t, env.claudeDir, "skills/x/run.sh", "echo hi\n")
	path := filepath.Join(env.claudeDir, "skills", "x", "run.sh")
	if err := os.Chmod(path, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := env.syncer.Push(ctx); err != nil {
		t.Fatal(err)
	}
	if err := env.syncer.downloadFile(ctx, "skills/x/run.sh", "skills/x/run.sh.age", nil); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0755 {
		t.Fatalf("mode = %v, want 0755", info.Mode().Perm())
	}
}

func TestDecodeLegacyUncompressed(t *testing.T) {
	env := setupTestEnv(t)
	encrypted, err := env.syncer.encryptor.Encrypt([]byte("plain old object"))
	if err != nil {
		t.Fatal(err)
	}
	r, closeFn, err := env.syncer.decodeFrom(bytes.NewReader(encrypted))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = closeFn() }()
	got, _ := io.ReadAll(r)
	if string(got) != "plain old object" {
		t.Fatalf("got %q", got)
	}
}

func TestBlobRoundTripAndMissing(t *testing.T) {
	env := setupTestEnv(t)
	ctx := context.Background()
	if err := env.syncer.putBlob(ctx, "_metadata/x.age", []byte(`{"a":1}`)); err != nil {
		t.Fatal(err)
	}
	data, found, err := env.syncer.getBlob(ctx, "_metadata/x.age")
	if err != nil || !found || string(data) != `{"a":1}` {
		t.Fatalf("getBlob = %q, %v, %v", data, found, err)
	}
	if _, found, _ := env.syncer.getBlob(ctx, "_metadata/none.age"); found {
		t.Fatal("missing blob reported found")
	}
}

func TestCapReaderStops(t *testing.T) {
	r := &capReader{r: strings.NewReader("abcdef"), left: 3}
	if _, err := io.ReadAll(r); err == nil {
		t.Fatal("capReader did not stop")
	}
}

func TestTempFilesNotSynced(t *testing.T) {
	env := setupTestEnv(t)
	writeFile(t, env.claudeDir, "projects/-p/.claude-sync-123", "partial")
	writeFile(t, env.claudeDir, "projects/-p/s.jsonl", "{}\n")
	files, err := GetLocalFiles(env.claudeDir, env.syncer.syncPaths(), env.syncer.isExcluded)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := files["projects/-p/.claude-sync-123"]; ok {
		t.Fatal("temp file listed for sync")
	}
	if _, ok := files["projects/-p/s.jsonl"]; !ok {
		t.Fatal("session not listed")
	}
}
