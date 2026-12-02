package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/filelock"
)

func TestWatchCheckSkipsCommitAndExitsNonZeroOnSinkFailure(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh")
	}
	h := newHarness(t)
	h.login()

	flagFile := filepath.Join(h.home, "fail.flag")
	if err := os.WriteFile(flagFile, []byte("1"), 0o600); err != nil {
		t.Fatal(err)
	}
	spoolFile := filepath.Join(h.home, "spool.jsonl")
	script := filepath.Join(h.home, "spool.sh")
	body := "#!/bin/sh\nif [ -f " + flagFile + " ]; then\n  echo 'disk full' >&2\n  exit 1\nfi\ncat >> " + spoolFile + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	h.must("", "config", "set", "sinks.spool.type", "exec")
	cmdJSON, _ := json.Marshal([]string{script})
	h.must("", "config", "set", "sinks.spool.command", string(cmdJSON))

	h.fake.AddItem(bike("hash11111111", 10))
	h.must("", "watch", "add", "search", "bici", "--name", "bici", "--notify", "spool")

	h.fake.AddItem(bike("hash22222222", 20))
	r := h.run("", "watch", "check", "--all")
	if r.code == 0 {
		t.Fatalf("expected non-zero exit on sink failure, got 0\nstdout: %s\nstderr: %s", r.stdout, r.stderr)
	}
	if !strings.Contains(r.stderr, "wallapop: sink spool:") || !strings.Contains(r.stderr, "disk full") {
		t.Fatalf("expected sink failure on stderr: %q", r.stderr)
	}
	var firstEvents []struct {
		EventID string `json:"event_id"`
		Type    string `json:"type"`
	}
	decode(t, r.stdout, &firstEvents)
	if len(firstEvents) != 1 || firstEvents[0].EventID == "" {
		t.Fatalf("expected 1 event with event_id on stdout: %s", r.stdout)
	}

	// Fix the sink; the uncommitted event must re-emit with the same event_id and commit.
	if err := os.Remove(flagFile); err != nil {
		t.Fatal(err)
	}
	r2 := h.must("", "watch", "check", "--all")
	var retryEvents []struct {
		EventID string `json:"event_id"`
		Type    string `json:"type"`
	}
	decode(t, r2.stdout, &retryEvents)
	if len(retryEvents) != 1 || retryEvents[0].EventID != firstEvents[0].EventID {
		t.Fatalf("expected same event re-emitted after sink recovery: first=%+v retry=%+v", firstEvents, retryEvents)
	}
	rawSpool, err := os.ReadFile(spoolFile)
	if err != nil || !strings.Contains(string(rawSpool), "hash22222222") {
		t.Fatalf("spool did not receive recovered event: err=%v body=%q", err, string(rawSpool))
	}

	// Next check must be empty because the recovered run committed.
	r3 := h.must("", "watch", "check", "--all")
	if strings.TrimSpace(r3.stdout) != "[]" {
		t.Fatalf("expected empty check after commit, got: %s", r3.stdout)
	}
}

func TestWatchCheckMissingSinkInConfigFailsWithoutCommit(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.must("", "config", "set", "sinks.gone.type", "webhook")
	h.must("", "config", "set", "sinks.gone.url", h.fake.URL+"/hook")

	h.fake.AddItem(bike("hash33333333", 10))
	h.must("", "watch", "add", "search", "bici", "--name", "bici", "--notify", "gone")

	// Remove the sink from config.toml after watch add.
	cfgPath := filepath.Join(h.home, "config", "wallapop-cli", "config.toml")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	idx := strings.Index(string(raw), "[sinks")
	if idx < 0 {
		t.Fatalf("expected [sinks] section in config:\n%s", raw)
	}
	if err := os.WriteFile(cfgPath, raw[:idx], 0o644); err != nil {
		t.Fatal(err)
	}

	h.fake.AddItem(bike("hash44444444", 20))
	r := h.run("", "watch", "check", "--all")
	if r.code == 0 {
		t.Fatalf("missing sink must exit non-zero\nstderr: %s", r.stderr)
	}
	if !strings.Contains(r.stderr, "wallapop: sink gone:") || !strings.Contains(r.stderr, "not in config") {
		t.Fatalf("expected clear missing-sink message, got: %q", r.stderr)
	}

	// Restore sink: event must still be uncommitted and get delivered now.
	h.must("", "config", "set", "sinks.gone.type", "webhook")
	h.must("", "config", "set", "sinks.gone.url", h.fake.URL+"/hook")
	r2 := h.must("", "watch", "check", "--all")
	if !strings.Contains(r2.stdout, "hash44444444") || len(h.fake.Hooks) != 1 {
		t.Fatalf("expected restored sink to deliver uncommitted event: stdout=%s hooks=%d", r2.stdout, len(h.fake.Hooks))
	}
}

func TestWatchCheckIsolatesSinkFailureAcrossWatches(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.must("", "config", "set", "sinks.good.type", "webhook")
	h.must("", "config", "set", "sinks.good.url", h.fake.URL+"/hook")
	h.must("", "config", "set", "sinks.dead.type", "webhook")
	h.must("", "config", "set", "sinks.dead.url", h.fake.URL+"/nowhere")

	h.fake.AddItem(bike("hash55555555", 10))
	h.must("", "watch", "add", "search", "bici", "--name", "a_bad", "--notify", "dead")
	h.must("", "watch", "add", "search", "bici", "--name", "b_good", "--notify", "good")

	h.fake.AddItem(bike("hash66666666", 20))
	r := h.run("", "watch", "check", "--all")
	if r.code == 0 {
		t.Fatalf("expected non-zero exit when one watch sink fails")
	}
	if len(h.fake.Hooks) != 1 {
		t.Fatalf("healthy watch must still deliver, got %d hooks", len(h.fake.Hooks))
	}
	// Healthy watch committed: checking it alone returns [].
	if rGood := h.must("", "watch", "check", "b_good"); strings.TrimSpace(rGood.stdout) != "[]" {
		t.Fatalf("healthy watch should have committed: %s", rGood.stdout)
	}
	// Failing watch did not commit: fixing sink allows it to emit on next check.
	h.must("", "config", "set", "sinks.dead.url", h.fake.URL+"/hook")
	if rBad := h.must("", "watch", "check", "a_bad"); !strings.Contains(rBad.stdout, "hash66666666") {
		t.Fatalf("failed watch should re-emit after sink fix: %s", rBad.stdout)
	}
}

func TestWatchCheckConcurrentLockPreventsDuplicateEmission(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh")
	}
	h := newHarness(t)
	h.login()

	started := filepath.Join(h.home, "started")
	spool := filepath.Join(h.home, "spool.jsonl")
	script := filepath.Join(h.home, "slow.sh")
	body := "#!/bin/sh\ntouch " + started + "\nsleep 0.4\ncat >> " + spool + "\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	h.must("", "config", "set", "sinks.slow.type", "exec")
	cmdJSON, _ := json.Marshal([]string{script})
	h.must("", "config", "set", "sinks.slow.command", string(cmdJSON))

	h.fake.AddItem(bike("hash77777777", 10))
	h.must("", "watch", "add", "search", "bici", "--name", "bici", "--notify", "slow")
	h.fake.AddItem(bike("hash88888888", 20))

	var wg sync.WaitGroup
	var r1 result
	wg.Add(1)
	go func() {
		defer wg.Done()
		r1 = h.run("", "watch", "check", "--all")
	}()

	// Wait until the first check is inside the slow sink holding the watch lock.
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatal("first check never reached slow sink")
	}

	r2 := h.run("", "watch", "check", "--all")
	wg.Wait()

	if r1.code != 0 {
		t.Fatalf("first check failed: exit %d stderr=%q", r1.code, r1.stderr)
	}
	if r2.code == 0 || !strings.Contains(r2.stderr, "already running") {
		t.Fatalf("second concurrent check should fail fast on lock: exit %d stderr=%q", r2.code, r2.stderr)
	}
	raw, err := os.ReadFile(spool)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected exactly 1 spool line, got %d:\n%s", len(lines), string(raw))
	}
}

func TestWatchAddEmitInitialHonorsLockAndSkipsCommitOnSinkFailure(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.must("", "config", "set", "sinks.dead.type", "webhook")
	h.must("", "config", "set", "sinks.dead.url", h.fake.URL+"/nowhere")
	h.fake.AddItem(bike("hash99999999", 15))

	// Hold the watch lock externally: watch add --emit-initial must fail fast.
	lockPath := filepath.Join(h.home, "data", "wallapop-cli", "state.db.lock")
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		t.Fatal(err)
	}
	lock, ok, err := filelock.Try(lockPath)
	if err != nil || !ok {
		t.Fatalf("could not hold test lock: ok=%v err=%v", ok, err)
	}
	rLocked := h.run("", "watch", "add", "search", "bici", "--name", "locked", "--emit-initial", "--notify", "dead")
	_ = filelock.Release(lock)
	if rLocked.code == 0 || !strings.Contains(rLocked.stderr, "already running") {
		t.Fatalf("watch add --emit-initial ignored lock: exit %d stderr=%q", rLocked.code, rLocked.stderr)
	}

	// Now unlocked, but sink fails: must exit non-zero and leave watch uncommitted (not baselined).
	rFail := h.run("", "watch", "add", "search", "bici", "--name", "seed", "--emit-initial", "--notify", "dead")
	if rFail.code == 0 || !strings.Contains(rFail.stderr, "wallapop: sink dead:") {
		t.Fatalf("watch add --emit-initial should fail on sink error: exit %d stderr=%q", rFail.code, rFail.stderr)
	}
	if evs := h.must("", "watch", "events", "seed"); strings.TrimSpace(evs.stdout) != "[]" {
		t.Fatalf("failed emit-initial should not commit events: %s", evs.stdout)
	}
}

func TestWatchCheckAllWithNoWatchesWarnsOnStderr(t *testing.T) {
	h := newHarness(t)
	r := h.must("", "watch", "check", "--all")
	if strings.TrimSpace(r.stdout) != "[]" {
		t.Fatalf("expected [] stdout, got: %s", r.stdout)
	}
	if !strings.Contains(r.stderr, "no watches") {
		t.Fatalf("expected warning on stderr when --all selects zero watches, got: %q", r.stderr)
	}
}
