package sink

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/config"
	"github.com/Microck/wallapop-cli/internal/store"
)

func TestExecSinkAppendsTrailingNewline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "spool.jsonl")
	script := filepath.Join(dir, "append.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat >> "+out+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.SinkConfig{Type: "exec", Command: []string{script}}
	ev1 := store.Event{Type: "item.new", Watch: "bici", Profile: "wallopy", At: time.Now().UTC(), Item: json.RawMessage(`{"hash":"aaaaaaaaaaaa"}`)}
	ev2 := store.Event{Type: "item.new", Watch: "bici", Profile: "wallopy", At: time.Now().UTC(), Item: json.RawMessage(`{"hash":"bbbbbbbbbbbb"}`)}

	if err := Deliver(context.Background(), "spool", cfg, ev1); err != nil {
		t.Fatalf("first deliver: %v", err)
	}
	if err := Deliver(context.Background(), "spool", cfg, ev2); err != nil {
		t.Fatalf("second deliver: %v", err)
	}

	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), "\n") {
		t.Fatalf("spool does not end with newline: %q", string(raw))
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("want 2 JSONL lines, got %d: %q", len(lines), string(raw))
	}
	for i, line := range lines {
		var got store.Event
		if err := json.Unmarshal([]byte(line), &got); err != nil {
			t.Fatalf("line %d is invalid JSON: %v (%q)", i, err, line)
		}
	}
}

func TestExecSinkEnforcesTimeoutWithGrandchildHoldingStderr(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh process groups")
	}
	origTimeout, origWait := execTimeout, execWaitDelay
	execTimeout = 150 * time.Millisecond
	execWaitDelay = 150 * time.Millisecond
	t.Cleanup(func() {
		execTimeout = origTimeout
		execWaitDelay = origWait
	})

	dir := t.TempDir()
	script := filepath.Join(dir, "hang.sh")
	// Spawns a grandchild that inherits stderr and sleeps well beyond execTimeout.
	if err := os.WriteFile(script, []byte("#!/bin/sh\nsleep 30 &\nwait\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := config.SinkConfig{Type: "exec", Command: []string{script}}
	ev := store.Event{Type: "item.new", Watch: "bici", Profile: "wallopy", At: time.Now().UTC()}

	start := time.Now()
	err := Deliver(context.Background(), "hang", cfg, ev)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("expected timeout error from hanging exec sink")
	}
	if elapsed > 3*time.Second {
		t.Fatalf("exec sink timeout bypassed by grandchild: took %s", elapsed)
	}
}

func TestExecSinkEmptyCommandReturnsError(t *testing.T) {
	cfg := config.SinkConfig{Type: "exec", Command: nil}
	ev := store.Event{Type: "item.new", Watch: "bici", Profile: "wallopy", At: time.Now().UTC()}
	if err := Deliver(context.Background(), "empty", cfg, ev); err == nil {
		t.Fatal("expected error for empty exec command")
	}
}
