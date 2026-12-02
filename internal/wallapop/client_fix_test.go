package wallapop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

func TestClientRedactConcurrency(t *testing.T) {
	c := New("test")
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(2)
		go func(id int) {
			defer wg.Done()
			for j := range 50 {
				c.Redact(fmt.Sprintf("secret-%d-%d+a/b=", id, j))
			}
		}(i)
		go func() {
			defer wg.Done()
			for range 50 {
				_ = c.redact("https://ps.pndsn.com/v2/subscribe?auth=secret-0-0%2Ba%2Fb%3D")
			}
		}()
	}
	wg.Wait()
}

func TestClientRedactsURLEscapedPubNubToken(t *testing.T) {
	const token = "abc+def/ghi="
	escaped := url.QueryEscape(token)
	var dbg bytes.Buffer
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := New("test")
	c.Debug = &dbg
	c.Redact(token)

	q := url.Values{"auth": {token}}
	if _, err := c.do(context.Background(), request{method: http.MethodGet, base: srv.URL, path: "/v2/subscribe", query: q, pubnub: true}, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if strings.Contains(dbg.String(), token) || strings.Contains(dbg.String(), escaped) {
		t.Fatalf("debug log leaked token: %s", dbg.String())
	}

	// Also verify network error messages redact the URL-escaped token.
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closedURL := closed.URL
	closed.Close()
	_, err := c.do(context.Background(), request{method: http.MethodGet, base: closedURL, path: "/v2/subscribe", query: q, pubnub: true}, nil)
	if err == nil {
		t.Fatal("expected network error against closed server")
	}
	if strings.Contains(err.Error(), token) || strings.Contains(err.Error(), escaped) {
		t.Fatalf("network error leaked token: %v", err)
	}
}

func TestSessionMintRedirectToLoginReturnsKindAuth(t *testing.T) {
	loginHit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/session":
			http.Redirect(w, r, "/login", http.StatusFound)
		case "/login":
			loginHit = true
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<html><body>Sign in</body></html>"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New("test")
	c.WebBase = srv.URL
	s := NewSession(c, "expired-cookie", "dev-1")
	_, err := s.AccessToken(context.Background())
	if err == nil {
		t.Fatal("expected auth error on redirect to /login")
	}
	var we *Error
	if !errors.As(err, &we) || we.Kind != KindAuth {
		t.Fatalf("got err %v (kind=%v), want KindAuth", err, func() any {
			if we != nil {
				return we.Kind
			}
			return nil
		}())
	}
	if loginHit {
		t.Fatal("client followed redirect to /login on /api/auth/session")
	}
}
