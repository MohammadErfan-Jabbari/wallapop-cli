package output

import (
	"net/url"
	"strings"
	"testing"

	"github.com/Microck/wallapop-cli/internal/wallapop"
)

func TestIssueURLPointsToFork(t *testing.T) {
	got := IssueURL("v0.6.0-wallopy.1", "wallapop item show", &wallapop.Error{
		Kind:     wallapop.KindAPIChanged,
		Endpoint: "GET /api/v3/items/abc123456789",
		Status:   500,
		Body:     "unexpected payload",
	})
	const wantPrefix = "https://github.com/MohammadErfan-Jabbari/wallapop-cli/issues/new?"
	if !strings.HasPrefix(got, wantPrefix) {
		t.Fatalf("IssueURL = %q, want prefix %q", got, wantPrefix)
	}
	if strings.Contains(strings.ToLower(got), "microck") {
		t.Fatalf("IssueURL still references upstream: %q", got)
	}
	u, err := url.Parse(got)
	if err != nil {
		t.Fatalf("parse IssueURL: %v", err)
	}
	q := u.Query()
	for k, want := range map[string]string{
		"template":     "api-change.yml",
		"version":      "v0.6.0-wallopy.1",
		"command":      "wallapop item show",
		"endpoint":     "GET /api/v3/items/abc123456789",
		"status":       "500",
		"body_excerpt": "unexpected payload",
	} {
		if q.Get(k) != want {
			t.Errorf("query %s = %q, want %q", k, q.Get(k), want)
		}
	}
}
