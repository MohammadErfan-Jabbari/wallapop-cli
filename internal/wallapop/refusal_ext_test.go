package wallapop

import (
	"strings"
	"testing"
)

// A secret that straddles the 300-character cut must not leak its prefix (#19).
func TestSnippetRedactsBeforeTruncating(t *testing.T) {
	c := New("test")
	secret := "eyJhbGciOiJkaXIiLCJlbmMiOiJBMjU2R0NNIn0..secret-session-cookie-value-0123456789"
	c.Redact(secret)
	got := c.snippet([]byte(strings.Repeat("x", 290) + secret))
	if strings.Contains(got, secret[:10]) {
		t.Fatalf("snippet leaks the secret's prefix: %q", got)
	}
}

// Wallapop's own message is capped like the body, so stderr stays one readable line.
func TestRefusalMessageIsCapped(t *testing.T) {
	c := New("test")
	err := c.statusError("POST /x", 403, []byte(`{"code":7,"message":"`+strings.Repeat("m", 3000)+`"}`))
	if n := len(err.Error()); n > 400 {
		t.Fatalf("message is %d characters", n)
	}
}
