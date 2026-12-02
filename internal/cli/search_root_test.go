package cli_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Microck/wallapop-cli/internal/fakewallapop"
)

func TestSearchLimitDropsStaleNextPageAndRejectsBadPages(t *testing.T) {
	h := newHarness(t)
	for i := 0; i < 45; i++ {
		h.fake.AddItem(bike(fmt.Sprintf("itemhash%04d", i), float64(10+i)))
	}

	// Truncated by --limit 5 -> next_page must be cleared so --next cannot skip items 5..40.
	var trunc struct {
		Items    []struct{ Hash string } `json:"items"`
		NextPage string                  `json:"next_page"`
	}
	decode(t, h.must("", "search", "bici", "--lat", "40.4", "--lng", "-3.7", "--limit", "5").stdout, &trunc)
	if len(trunc.Items) != 5 {
		t.Fatalf("len(items) = %d, want 5", len(trunc.Items))
	}
	if trunc.NextPage != "" {
		t.Fatalf("truncated --limit kept stale next_page = %q", trunc.NextPage)
	}

	// Exact page boundary --limit 40 -> not truncated, next_page preserved.
	var exact struct {
		Items    []struct{ Hash string } `json:"items"`
		NextPage string                  `json:"next_page"`
	}
	decode(t, h.must("", "search", "bici", "--lat", "40.4", "--lng", "-3.7", "--limit", "40").stdout, &exact)
	if len(exact.Items) != 40 || exact.NextPage != "page2" {
		t.Fatalf("exact page limit: len=%d next_page=%q", len(exact.Items), exact.NextPage)
	}

	before := len(h.fake.RequestsTo("/api/v3/search"))
	for _, args := range [][]string{
		{"search", "bici", "--lat", "40.4", "--lng", "-3.7", "--pages", "0"},
		{"search", "bici", "--lat", "40.4", "--lng", "-3.7", "--pages", "-2"},
		{"search", "bici", "--lat", "40.4", "--lng", "-3.7", "--limit", "-1"},
	} {
		if r := h.run("", args...); r.code != 2 {
			t.Fatalf("%v: exit %d, want 2\n%s", args, r.code, r.stderr)
		}
	}
	if got := len(h.fake.RequestsTo("/api/v3/search")); got != before {
		t.Fatalf("invalid --pages/--limit made %d network requests", got-before)
	}
}

func TestSearchRejectsUnpairedLatOrLngAndAcceptsZeroPair(t *testing.T) {
	h := newHarness(t)
	h.fake.AddItem(bike("itemhash0001", 10))

	for _, args := range [][]string{
		{"search", "bici", "--lat", "40.4"},
		{"search", "bici", "--lng", "-3.7"},
	} {
		r := h.run("", args...)
		if r.code != 2 || !strings.Contains(r.stderr, "--lat and --lng") {
			t.Fatalf("%v: exit %d\n%s", args, r.code, r.stderr)
		}
	}
	if n := len(h.fake.RequestsTo("/api/v3/search")); n != 0 {
		t.Fatalf("unpaired coords made %d search requests", n)
	}

	h.must("", "search", "bici", "--lat", "0", "--lng", "0")
	reqs := h.fake.RequestsTo("/api/v3/search")
	if len(reqs) != 1 || reqs[0].Query.Get("latitude") != "0" || reqs[0].Query.Get("longitude") != "0" {
		t.Fatalf("explicit (0,0) query = %+v", reqs)
	}
}

func TestSearchRejectsPartialCommaFilterValue(t *testing.T) {
	h := newHarness(t)
	h.fake.AddItem(bike("itemhash0001", 10))

	if r := h.run("", "search", "--category", "100", "--filter", "brand=Toyota,NONEXISTENT", "--lat", "40.4", "--lng", "-3.7"); r.code != 2 {
		t.Fatalf("partial invalid comma filter: exit %d\n%s", r.code, r.stderr)
	}
	h.must("", "search", "--category", "100", "--filter", "brand=Toyota,Seat", "--lat", "40.4", "--lng", "-3.7")
}

func TestCLIEmptyChatArraysAndItemCreatedAtOmitted(t *testing.T) {
	h := newHarness(t)
	h.login()

	// Empty inbox must emit "conversations": [], never null.
	listOut := h.must("", "chat", "list").stdout
	if strings.Contains(listOut, `"conversations": null`) || !strings.Contains(listOut, `"conversations": []`) {
		t.Fatalf("empty chat list emitted null conversations:\n%s", listOut)
	}

	// Empty conversation must emit "messages": [], never null.
	h.fake.AddItem(bike("itemhash0001", 100))
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "convhash0001", Item: "itemhash0001", Other: fakewallapop.OtherHash})
	showOut := h.must("", "chat", "show", "convhash0001", "--no-mark-read").stdout
	if strings.Contains(showOut, `"messages": null`) || !strings.Contains(showOut, `"messages": []`) {
		t.Fatalf("empty chat show emitted null messages:\n%s", showOut)
	}

	// item show when creation_date is absent must omit created_at, not emit 0001-01-01T00:00:00Z.
	itemOut := h.must("", "item", "show", "itemhash0001").stdout
	if strings.Contains(itemOut, "0001-01-01") || strings.Contains(itemOut, `"created_at"`) {
		t.Fatalf("item show emitted zero created_at:\n%s", itemOut)
	}
}

func TestCLISchemeLessURLs(t *testing.T) {
	h := newHarness(t)
	it := bike("itemhash0001", 100)
	it.Slug = "bici-roja-12345"
	h.fake.AddItem(it)

	var gotItem struct{ Hash string }
	decode(t, h.must("", "item", "show", "es.wallapop.com/item/bici-roja-12345").stdout, &gotItem)
	if gotItem.Hash != "itemhash0001" {
		t.Fatalf("scheme-less item URL hash = %q", gotItem.Hash)
	}

	var gotUser struct{ Hash string }
	decode(t, h.must("", "user", "show", "es.wallapop.com/user/other-seller-68037934").stdout, &gotUser)
	if gotUser.Hash != fakewallapop.OtherHash {
		t.Fatalf("scheme-less user URL hash = %q", gotUser.Hash)
	}
}

func TestCLIExitCodesAndErrorFormatPrecedence(t *testing.T) {
	h := newHarness(t)

	// Missing required args must exit 2, not 1.
	for _, args := range [][]string{{"offer", "accept"}, {"item", "show"}, {"user", "show"}} {
		if r := h.run("", args...); r.code != 2 {
			t.Fatalf("%v: exit %d, want 2\n%s", args, r.code, r.stderr)
		}
	}

	// Unknown subcommand on parent command must exit 2, not 0; root unknown command must exit 2, not 1.
	for _, args := range [][]string{{"chat", "unknownsub"}, {"offer", "unknownsub"}, {"unknowncmd"}} {
		if r := h.run("", args...); r.code != 2 {
			t.Fatalf("%v: exit %d, want 2\n%s", args, r.code, r.stderr)
		}
	}

	// Bare parent command without args still prints help and exits 0.
	if r := h.run("", "chat"); r.code != 0 || !strings.Contains(r.stdout, "Usage:") {
		t.Fatalf("bare chat parent: exit %d\nstdout:%s\nstderr:%s", r.code, r.stdout, r.stderr)
	}

	// Failing doctor must exit 1 per docs/cli-spec.md, not 2.
	if r := h.run("", "doctor"); r.code != 1 {
		t.Fatalf("failing doctor: exit %d, want 1\n%s", r.code, r.stderr)
	}

	// Explicit --error-format text must override WALLAPOP_ERROR_FORMAT=json.
	t.Setenv("WALLAPOP_ERROR_FORMAT", "json")
	rText := h.run("", "--error-format", "text", "offer", "accept")
	if rText.code != 2 || strings.HasPrefix(strings.TrimSpace(rText.stderr), "{") || !strings.HasPrefix(rText.stderr, "wallapop:") {
		t.Fatalf("explicit --error-format text overridden by env: exit %d\n%s", rText.code, rText.stderr)
	}
	// Without explicit --error-format, WALLAPOP_ERROR_FORMAT=json still applies.
	rJSON := h.run("", "offer", "accept")
	if rJSON.code != 2 || !strings.HasPrefix(strings.TrimSpace(rJSON.stderr), "{") {
		t.Fatalf("env WALLAPOP_ERROR_FORMAT=json not applied: exit %d\n%s", rJSON.code, rJSON.stderr)
	}
}
