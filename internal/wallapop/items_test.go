package wallapop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestItemOmitsZeroCreatedAtAndPopulatesWhenPresent(t *testing.T) {
	created := time.Date(2026, 9, 10, 12, 30, 0, 0, time.UTC)
	modified := time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC)

	withCreated := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/items/itemhash0001":
			body := map[string]any{
				"id":            "itemhash0001",
				"title":         map[string]string{"original": "Bike"},
				"description":   map[string]string{"original": "Good"},
				"slug":          "bike-12345",
				"price":         map[string]any{"cash": map[string]any{"amount": 50, "currency": "EUR"}},
				"modified_date": modified.UnixMilli(),
			}
			if withCreated {
				body["creation_date"] = created.UnixMilli()
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(body)
		case "/item/bike-12345":
			item := map[string]any{
				"id":           "itemhash0001",
				"title":        map[string]string{"original": "Bike"},
				"slug":         "bike-12345",
				"price":        map[string]any{"cash": map[string]any{"amount": 50, "currency": "EUR"}},
				"modifiedDate": modified.UnixMilli(),
			}
			nd, _ := json.Marshal(map[string]any{"props": map[string]any{"pageProps": map[string]any{"item": item}}})
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><script id="__NEXT_DATA__" type="application/json">%s</script></html>`, nd)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New("test")
	c.APIBase = srv.URL
	c.WebBase = srv.URL

	// Case 1: absent creation_date -> must omit created_at, never emit 0001-01-01T00:00:00Z.
	it, err := c.Item(context.Background(), "itemhash0001")
	if err != nil {
		t.Fatalf("Item failed: %v", err)
	}
	raw, err := json.Marshal(it)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "0001-01-01") || strings.Contains(string(raw), `"created_at"`) {
		t.Fatalf("zero created_at must be omitted: %s", raw)
	}

	// Case 2: creation_date present -> populated and serialized.
	withCreated = true
	it2, err := c.Item(context.Background(), "itemhash0001")
	if err != nil {
		t.Fatalf("Item with creation_date failed: %v", err)
	}
	if !it2.CreatedAt.Equal(created) {
		t.Fatalf("CreatedAt = %v, want %v", it2.CreatedAt, created)
	}
}

func TestSchemeLessItemAndUserURLs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v3/items/itemhash0001":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"itemhash0001","title":{"original":"Bike"},"slug":"bike-12345","price":{"cash":{"amount":50,"currency":"EUR"}}}`))
		case "/item/bike-12345":
			nd := `{"props":{"pageProps":{"item":{"id":"itemhash0001","title":{"original":"Bike"},"slug":"bike-12345","price":{"cash":{"amount":50,"currency":"EUR"}}}}}}`
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><script id="__NEXT_DATA__" type="application/json">%s</script></html>`, nd)
		case "/user/other-seller-68037934":
			nd := `{"props":{"pageProps":{"user":{"id":"p8j35kmwr7z9"}}}}`
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprintf(w, `<html><script id="__NEXT_DATA__" type="application/json">%s</script></html>`, nd)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New("test")
	c.APIBase = srv.URL
	c.WebBase = srv.URL

	for _, ref := range []string{
		"es.wallapop.com/item/bike-12345",
		"www.wallapop.com/item/bike-12345?utm_source=copy",
		"es.wallapop.com/item/bike-12345/",
	} {
		it, err := c.Item(context.Background(), ref)
		if err != nil || it.Hash != "itemhash0001" {
			t.Fatalf("Item(%q) = %+v, err=%v", ref, it, err)
		}
	}

	for _, ref := range []string{
		"es.wallapop.com/user/other-seller-68037934",
		"www.wallapop.com/user/other-seller-68037934/",
		"other-seller-68037934",
	} {
		hash, err := c.ResolveUserHash(context.Background(), ref)
		if err != nil || hash != "p8j35kmwr7z9" {
			t.Fatalf("ResolveUserHash(%q) = %q, err=%v", ref, hash, err)
		}
	}

	_, err := c.ResolveUserHash(context.Background(), "es.wallapop.com/item/bike-12345")
	var we *Error
	if !errors.As(err, &we) || we.Kind != KindUsage {
		t.Fatalf("non-profile scheme-less URL: err = %v, want KindUsage", err)
	}
}
