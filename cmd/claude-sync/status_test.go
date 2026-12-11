package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func setupHome(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(filepath.Join(os.Getenv("HOME"), ".claude-sync"), 0700); err != nil {
		t.Fatal(err)
	}
}

func TestRecordAndLoadOp(t *testing.T) {
	setupHome(t)
	if loadOp("push") != nil {
		t.Fatal("status before any run")
	}
	recordOp("push", "", errors.New("boom"))
	st := loadOp("push")
	if st == nil || st.OK || st.Error != "boom" {
		t.Fatalf("loadOp = %+v", st)
	}
}

func TestBackupDue(t *testing.T) {
	cases := []struct {
		st   *opStatus
		want bool
	}{
		{nil, true},
		{&opStatus{At: time.Now().Add(-2 * time.Hour), OK: true}, false},
		{&opStatus{At: time.Now().Add(-25 * time.Hour), OK: true}, true},
		{&opStatus{At: time.Now().Add(-10 * time.Minute)}, false},
		{&opStatus{At: time.Now().Add(-2 * time.Hour)}, true},
	}
	for i, c := range cases {
		if got := backupDue(c.st); got != c.want {
			t.Errorf("case %d: backupDue = %v, want %v", i, got, c.want)
		}
	}
}

func TestSessionStartMessage(t *testing.T) {
	setupHome(t)
	recordOp("backup", "1 MB in 1 parts", nil)
	recordOp("push", "", errors.New("network down"))
	opDetail = "pulled 3 files"
	t.Cleanup(func() { opDetail = "" })

	msg := sessionStartMessage(false, nil)
	for _, want := range []string{"claude-sync: ", "pulled 3 files", "last push failed", "network down", "backup just now"} {
		if !strings.Contains(msg, want) {
			t.Errorf("message %q lacks %q", msg, want)
		}
	}
	if msg := sessionStartMessage(false, errors.New("offline")); !strings.Contains(msg, "pull failed: offline") {
		t.Errorf("message %q lacks the pull failure", msg)
	}
}

func TestAgoAndSummary(t *testing.T) {
	if got := ago(time.Now().Add(-3 * time.Hour)); got != "3h ago" {
		t.Errorf("ago = %q", got)
	}
	if got := ago(time.Now().Add(-72 * time.Hour)); got != "3d ago" {
		t.Errorf("ago = %q", got)
	}
	if got := syncSummary(0, "pulled", "up to date"); got != "up to date" {
		t.Errorf("summary = %q", got)
	}
	if got := syncSummary(2, "pulled", "up to date"); got != "pulled 2 files" {
		t.Errorf("summary = %q", got)
	}
}

func TestStopMessage(t *testing.T) {
	if got := stopMessage("push", nil); got != "claude-sync: ↑ push started" {
		t.Errorf("no history: %q", got)
	}
	ok := &opStatus{At: time.Now(), OK: true, Detail: "uploaded 3 files"}
	if got := stopMessage("push", ok); !strings.Contains(got, "last ✓ uploaded 3 files, just now") {
		t.Errorf("success: %q", got)
	}
	failed := &opStatus{At: time.Now(), Error: "network down"}
	if got := stopMessage("push", failed); !strings.Contains(got, "⚠ last push failed just now: network down") {
		t.Errorf("failure: %q", got)
	}
}

func TestUnmappedNote(t *testing.T) {
	got := unmappedNote(map[string]int{"WORKSPACE": 12})
	if got != "12 files under WORKSPACE skipped (claude-sync map add <folder> WORKSPACE)" {
		t.Errorf("note = %q", got)
	}
	if unmappedNote(nil) != "" {
		t.Error("empty map should give no note")
	}
}

func TestEmitSessionStart(t *testing.T) {
	var buf bytes.Buffer
	emitSessionStart(&buf, "claude-sync: ✓ up to date")
	var out struct {
		SystemMessage      string `json:"systemMessage"`
		HookSpecificOutput struct {
			HookEventName     string `json:"hookEventName"`
			AdditionalContext string `json:"additionalContext"`
		} `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.SystemMessage != "claude-sync: ✓ up to date" || out.HookSpecificOutput.HookEventName != "SessionStart" ||
		!strings.Contains(out.HookSpecificOutput.AdditionalContext, "~/.claude/projects/*/*.jsonl") {
		t.Errorf("output = %s", buf.String())
	}
}
