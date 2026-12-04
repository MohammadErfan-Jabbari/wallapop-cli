package cli_test

import (
	"encoding/base64"
	"fmt"
	"github.com/Microck/wallapop-cli/internal/fakewallapop"
	"strings"
	"testing"
	"time"
)

// testJWT builds an unsigned JWT whose exp claim is the given time. Wallapop's
// access token is a JWT with a five-minute lifetime; Galleton v0.1.1 stores no
// expiry for it and hands it over until a renewal replaces it (issue #21).
func testJWT(exp time.Time) string {
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc([]byte(fmt.Sprintf(`{"exp":%d}`, exp.Unix()))) + "." + enc([]byte("sig"))
}

func (d *fakeGalleton) setExpired(expired, stuck bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.expired, d.stuckExpired = expired, stuck
}

func (d *fakeGalleton) refreshCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.refreshes
}

func TestExpiredTokenIsRenewedBeforeTheCall(t *testing.T) {
	h := newHarness(t)
	h.login()
	before := h.daemon.refreshCount()
	h.daemon.setExpired(true, false)
	r := h.must("", "me", "show")
	if !strings.Contains(r.stdout, "Test User") {
		t.Fatalf("me show did not return the profile: %s", r.stdout)
	}
	if got := h.daemon.refreshCount() - before; got != 1 {
		t.Fatalf("forced refreshes = %d, want 1", got)
	}
}

func TestTokenWithoutReadableExpiryIsNeverForceRefreshed(t *testing.T) {
	h := newHarness(t)
	h.login()
	before := h.daemon.refreshCount()
	h.must("", "me", "show")
	if got := h.daemon.refreshCount() - before; got != 0 {
		t.Fatalf("refreshes = %d, want 0 for a token whose expiry cannot be read", got)
	}
}

func TestStillExpiredAfterRenewalNamesRefreshNotLogin(t *testing.T) {
	h := newHarness(t)
	h.login()
	reached := len(h.fake.RequestsTo("/api/v3/users/me")) // login itself calls me
	h.daemon.setExpired(true, true)
	r := h.run("", "me", "show")
	if r.code != 3 {
		t.Fatalf("exit = %d, want 3 (auth)\nstdout: %s\nstderr: %s", r.code, r.stdout, r.stderr)
	}
	// The first line is the error itself. The "try:" line under it is the
	// output layer's generic hint for every auth error, a separate matter.
	msg, _, _ := strings.Cut(r.stderr, "\n")
	if !strings.Contains(msg, "auth refresh") || strings.Contains(msg, "auth login") {
		t.Fatalf("error must name `wallapop auth refresh` and not tell the user to log in: %s", msg)
	}
	if n := len(h.fake.RequestsTo("/api/v3/users/me")) - reached; n != 0 {
		t.Fatalf("an expired token reached Wallapop %d time(s)", n)
	}
}

func TestAuthStatusCheckReportsFalseWhenTheAPIAnswers401(t *testing.T) {
	h := newHarness(t)
	h.login()
	// Galleton hands over a token, but Wallapop does not accept it.
	h.daemon.mu.Lock()
	h.daemon.bearer = "revoked-token"
	h.daemon.mu.Unlock()
	r := h.must("", "auth", "status", "--check")
	if !strings.Contains(r.stdout, `"session_valid": false`) {
		t.Fatalf("session_valid must be false when the API answers 401: %s", r.stdout)
	}
}

// A check that cannot reach a verdict says so with its own error and exit code;
// only Wallapop rejecting the session makes session_valid false (#21).
func TestAuthStatusCheckFailsLoudlyWhenTheCallCannotDecide(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.fake.FailPath = map[string]fakewallapop.Failure{"/api/v3/users/me": {Status: 429}}
	r := h.run("", "auth", "status", "--check")
	if r.code != 5 || strings.Contains(r.stdout, `"session_valid": false`) {
		t.Fatalf("a rate limit is not a dead login: exit %d\nstdout %s\nstderr %s", r.code, r.stdout, r.stderr)
	}
}
