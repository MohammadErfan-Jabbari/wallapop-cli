package galleton

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/filelock"
)

func TestOpenRecoversWhenHostLockReleasesDuringTeardown(t *testing.T) {
	for _, key := range []string{"WALLAPOP_GALLETON_DIR", "WALLAPOP_GALLETON_URL", "WALLAPOP_GALLETON_TOKEN_FILE"} {
		t.Setenv(key, "")
	}
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := privateDir(dir); err != nil {
		t.Fatal(err)
	}
	// Operator-modified adapter makes launchHost fail fast and deterministically
	// without needing a bundled binary once Open notices host.lock is free.
	if err := os.WriteFile(filepath.Join(dir, "adapters.json"), []byte(`{"providers":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	host, err := filelock.Acquire(context.Background(), filepath.Join(dir, "host.lock"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		filelock.Release(host)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c, err := Open(ctx, dir, "")
	if c != nil {
		c.Close()
		t.Fatal("expected adapter failure, got live client")
	}
	if err == nil || errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "managed session adapter changed") {
		t.Fatalf("expected Open to relaunch after host.lock freed, got: %v", err)
	}
}

func TestStopReturnsErrorOnRunningVersionMismatch(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sessions")
	if err := privateDir(dir); err != nil {
		t.Fatal(err)
	}
	if err := privateDir(filepath.Join(dir, "leases")); err != nil {
		t.Fatal(err)
	}
	stale, err := json.Marshal(endpoint{URL: "http://127.0.0.1:1", Version: "previous-engine"})
	if err != nil {
		t.Fatal(err)
	}
	if err := atomicFile(filepath.Join(dir, "endpoint.json"), stale, 0o600); err != nil {
		t.Fatal(err)
	}
	host, err := filelock.Acquire(context.Background(), filepath.Join(dir, "host.lock"))
	if err != nil {
		t.Fatal(err)
	}
	if err := Stop(context.Background(), dir); !errors.Is(err, errHostVersionMismatch) {
		filelock.Release(host)
		t.Fatalf("Stop with live version-mismatched host = %v, want errHostVersionMismatch", err)
	}
	filelock.Release(host)
	if err := Stop(context.Background(), dir); err != nil {
		t.Fatalf("Stop with stale endpoint and free host.lock = %v, want nil", err)
	}
}

func TestBundledOpenRecoversDuringTeardown(t *testing.T) {
	dir := bundledRuntime(t)
	if err := privateDir(dir); err != nil {
		t.Fatal(err)
	}
	host, err := filelock.Acquire(context.Background(), filepath.Join(dir, "host.lock"))
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		filelock.Release(host)
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := Open(ctx, dir, "")
	if err != nil {
		t.Fatalf("Open during teardown failed: %v", err)
	}
	defer c.Close()
	if err := c.Ping(ctx); err != nil {
		t.Fatalf("Ping after teardown recovery failed: %v", err)
	}
}

func TestRealDaemonKeepsSessionReadyOnTransient5xx(t *testing.T) {
	requireRealEngine(t)
	var mode atomic.Int32 // 0 = HTML 502, 1 = JSON 503, 2 = 200 OK
	provider := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case 0:
			w.WriteHeader(http.StatusBadGateway)
			_, _ = w.Write([]byte("<html>502 Bad Gateway</html>"))
		case 1:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":"temporarily unavailable"}`))
		default:
			http.SetCookie(w, &http.Cookie{Name: "__Secure-next-auth.session-token", Value: "rotated-after-5xx", Path: "/", Secure: true, HttpOnly: true, MaxAge: 3600})
			_ = json.NewEncoder(w).Encode(map[string]string{"token": "access-after-5xx"})
		}
	}))
	defer provider.Close()

	// Load the real bundled adapter.json and point only origins/refresh_url at the TLS test server.
	var doc struct {
		Providers []map[string]any `json:"providers"`
	}
	if err := json.Unmarshal(adapter, &doc); err != nil || len(doc.Providers) != 1 {
		t.Fatalf("unmarshal bundled adapter: %v", err)
	}
	doc.Providers[0]["origins"] = []string{provider.URL}
	doc.Providers[0]["refresh_url"] = provider.URL + "/api/auth/session"
	doc.Providers[0]["min_interval_ms"] = 1
	cfg, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	dir, binary := engineDir(t, provider)
	configPath := filepath.Join(dir, "test-adapters.json")
	if err := os.WriteFile(configPath, cfg, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, stop := startEngine(t, binary, dir, configPath, cleanEnv())
	defer stop()

	for _, tc := range []struct {
		id string
		m  int32
	}{{"acct-html", 0}, {"acct-json", 1}} {
		if _, err := c.Connect(ctx, tc.id, Credentials{
			Provider:     "wallapop",
			CookieOrigin: provider.URL,
			CookieHeader: "__Secure-next-auth.session-token=initial-cookie",
		}); err != nil {
			t.Fatal(err)
		}
		mode.Store(tc.m)
		_, err = c.Refresh(ctx, tc.id)
		var gerr *Error
		if !errors.As(err, &gerr) || gerr.Code != "upstream_blocked" {
			t.Fatalf("%s refresh = %v (code=%v), want upstream_blocked (not renewal_uncertain)", tc.id, err, func() string {
				if gerr != nil {
					return gerr.Code
				}
				return ""
			}())
		}
		meta, err := c.Status(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if meta.Status != "retry_wait" {
			t.Fatalf("%s status = %q, want retry_wait (not uncertain)", tc.id, meta.Status)
		}
	}
	if _, err := c.Connect(ctx, "acct-ok", Credentials{
		Provider:     "wallapop",
		CookieOrigin: provider.URL,
		CookieHeader: "__Secure-next-auth.session-token=initial-cookie",
	}); err != nil {
		t.Fatal(err)
	}
	mode.Store(2)
	meta, err := c.Refresh(ctx, "acct-ok")
	if err != nil {
		t.Fatalf("refresh after transient 5xx failed: %v", err)
	}
	if meta.Status != "ready" {
		t.Fatalf("status after 200 refresh = %q, want ready", meta.Status)
	}
}
