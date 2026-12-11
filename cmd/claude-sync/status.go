package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/tawanorg/claude-sync/internal/config"
)

// opStatus is the outcome of the last push, pull or backup, kept in
// ~/.claude-sync/status/<op>.json for the session start message.
type opStatus struct {
	At     time.Time `json:"at"`
	OK     bool      `json:"ok"`
	Detail string    `json:"detail,omitempty"`
	Error  string    `json:"error,omitempty"`
}

// Set by the push and pull commands for the tracking wrapper.
var (
	opDetail  string
	opWarning error
	opSkipped bool
)

func statusPath(op string) string {
	return filepath.Join(config.ConfigDirPath(), "status", op+".json")
}

func recordOp(op, detail string, err error) {
	st := opStatus{At: time.Now(), OK: err == nil, Detail: detail}
	if err != nil {
		st.Error = err.Error()
	}
	data, _ := json.Marshal(st)
	path := statusPath(op)
	if os.MkdirAll(filepath.Dir(path), 0700) != nil {
		return
	}
	tmp := path + ".tmp"
	if os.WriteFile(tmp, data, 0600) == nil {
		_ = os.Rename(tmp, path)
	}
}

func loadOp(op string) *opStatus {
	data, err := os.ReadFile(statusPath(op))
	if err != nil {
		return nil
	}
	var st opStatus
	if json.Unmarshal(data, &st) != nil {
		return nil
	}
	return &st
}

// readHookEvent returns the hook event Claude Code passes on stdin, or "" when
// not run from a hook.
func readHookEvent() string {
	fi, err := os.Stdin.Stat()
	if err != nil || fi.Mode()&os.ModeCharDevice != 0 {
		return ""
	}
	ch := make(chan string, 1)
	go func() {
		var in struct {
			HookEventName string `json:"hook_event_name"`
		}
		_ = json.NewDecoder(io.LimitReader(os.Stdin, 1<<20)).Decode(&in)
		ch <- in.HookEventName
	}()
	select {
	case event := <-ch:
		return event
	case <-time.After(500 * time.Millisecond):
		return ""
	}
}

// tracked records the outcome of a push or pull. Run from a Claude Code hook,
// it always exits 0 and reports through a message shown to the user. At
// session start it pulls, then sums up the state. At each stop it starts the
// push detached, so a large upload is never cut by the hook timeout, and
// alerts while the last push failed.
func tracked(op string, cmd *cobra.Command) *cobra.Command {
	run := cmd.RunE
	cmd.RunE = func(c *cobra.Command, args []string) error {
		event := ""
		if quiet {
			event = readHookEvent()
		}
		if event == "Stop" {
			msg := stopMessage(op, loadOp(op))
			if err := startDetached(op, op, "--quiet", "--wait"); err != nil {
				msg = fmt.Sprintf("claude-sync: ⚠ %s not started: %v", op, err)
			}
			emitHookMessage(msg)
			return nil
		}
		opDetail, opWarning, opSkipped = "", nil, false
		err := run(c, args)
		if err == nil {
			err = opWarning
		}
		if !opSkipped && !errors.Is(err, errSyncRunning) && (opDetail != "" || err != nil) {
			recordOp(op, opDetail, err)
		}
		if event == "" {
			return err
		}
		if event == "SessionStart" {
			emitSessionStart(os.Stdout, sessionStartMessage(opSkipped, err))
		} else if err != nil {
			emitHookMessage(fmt.Sprintf("claude-sync: ⚠ %s failed: %v", op, err))
		}
		return nil
	}
	return cmd
}

// maxMessageLen keeps the hook message to one readable line.
const maxMessageLen = 300

func emitHookMessage(msg string) {
	if r := []rune(msg); len(r) > maxMessageLen {
		msg = string(r[:maxMessageLen-1]) + "…"
	}
	if msg != "" {
		_ = json.NewEncoder(os.Stdout).Encode(map[string]string{"systemMessage": msg})
	}
}

// recallContext tells Claude where the sessions of every device and folder
// are, so "remember what we discussed" works from any session.
const recallContext = "claude-sync keeps the sessions of every device and folder in ~/.claude/projects/*/*.jsonl (one JSON message per line). " +
	"To recall an earlier discussion, search there across all folders, newest first, then read the user and assistant messages of the matching file."

// emitSessionStart prints the status line for the user and the recall hint
// for Claude.
func emitSessionStart(w io.Writer, msg string) {
	if r := []rune(msg); len(r) > maxMessageLen {
		msg = string(r[:maxMessageLen-1]) + "…"
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"systemMessage": msg,
		"hookSpecificOutput": map[string]string{
			"hookEventName":     "SessionStart",
			"additionalContext": recallContext,
		},
	})
}

// sessionStartMessage sums up the sync and backup state in one line, starting
// the daily backup when it is due.
func sessionStartMessage(skipped bool, pullErr error) string {
	var parts []string
	switch {
	case pullErr != nil:
		parts = append(parts, "⚠ pull failed: "+short(pullErr.Error()))
	case skipped:
		parts = append(parts, "sync already running")
	case opDetail != "":
		parts = append(parts, "✓ "+opDetail)
	}
	if push := loadOp("push"); push != nil && !push.OK {
		parts = append(parts, fmt.Sprintf("⚠ last push failed %s: %s", ago(push.At), short(push.Error)))
	}

	backup := loadOp("backup")
	switch {
	case lockHeld("backup"):
		parts = append(parts, "backup running")
	case backupDue(backup):
		if err := startBackgroundBackup(); err != nil {
			parts = append(parts, "⚠ backup not started: "+err.Error())
		} else {
			parts = append(parts, "backup started")
		}
	case !backup.OK:
		parts = append(parts, fmt.Sprintf("⚠ last backup failed %s: %s", ago(backup.At), short(backup.Error)))
	default:
		parts = append(parts, "backup "+ago(backup.At))
	}
	return "claude-sync: " + strings.Join(parts, " · ")
}

// stopMessage confirms the push started at each stop, with the outcome of
// the previous one.
func stopMessage(op string, last *opStatus) string {
	msg := "claude-sync: ↑ " + op + " started"
	switch {
	case last == nil:
	case !last.OK:
		msg += fmt.Sprintf(" · ⚠ last %s failed %s: %s", op, ago(last.At), short(last.Error))
	default:
		msg += fmt.Sprintf(" · last ✓ %s, %s", last.Detail, ago(last.At))
	}
	return msg
}

// backupDue is true a day after the last backup, or an hour after a failed one.
func backupDue(last *opStatus) bool {
	if last == nil {
		return true
	}
	if last.OK {
		return time.Since(last.At) >= 24*time.Hour
	}
	return time.Since(last.At) >= time.Hour
}

func ago(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func syncSummary(n int, verb, none string) string {
	switch n {
	case 0:
		return none
	case 1:
		return verb + " 1 file"
	default:
		return fmt.Sprintf("%s %d files", verb, n)
	}
}

// short keeps the end of an error, where the cause is.
func short(err string) string {
	const max = 120
	if r := []rune(err); len(r) > max {
		return "…" + string(r[len(r)-max+1:])
	}
	return err
}
