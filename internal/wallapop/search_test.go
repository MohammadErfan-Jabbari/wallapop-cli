package wallapop

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateExtraRejectsPartialCommaMatches(t *testing.T) {
	filters := []Filter{{
		ID:      "brand",
		Params:  []string{"brand"},
		Options: []FilterOption{{ID: "Toyota"}, {ID: "Seat"}},
	}}

	for _, okVal := range []string{"Toyota", "Seat", "Toyota,Seat"} {
		if err := ValidateExtra(map[string]string{"brand": okVal}, filters); err != nil {
			t.Fatalf("brand=%q unexpectedly failed: %v", okVal, err)
		}
	}

	for _, badVal := range []string{"Toyota,NONEXISTENT", "NONEXISTENT,Toyota", "Toyota,", ",Toyota", ""} {
		err := ValidateExtra(map[string]string{"brand": badVal}, filters)
		var we *Error
		if !errors.As(err, &we) || we.Kind != KindUsage {
			t.Fatalf("brand=%q: err = %v, want KindUsage", badVal, err)
		}
	}
}

func TestSearchEmptyPageUsesNonNullItemsSlice(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"section":{"payload":{"items":[]}}},"meta":{"next_page":""}}`))
	}))
	defer srv.Close()

	c := New("test")
	c.APIBase = srv.URL
	page, err := c.Search(context.Background(), SearchParams{Lat: 40.4, Lng: -3.7})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	raw, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"items":null`) || !strings.Contains(string(raw), `"items":[]`) {
		t.Fatalf("empty SearchPage serialized null items: %s", raw)
	}
}
