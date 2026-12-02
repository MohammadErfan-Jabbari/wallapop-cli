package store

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestEventKeyDeterministicAcrossRetriesAndStoredReads(t *testing.T) {
	item := json.RawMessage(`{"hash":"hash00000001","title":"Bike","price":90}`)
	change1 := json.RawMessage(`{"from":100,"to":90}`)
	change2 := json.RawMessage(`{"from":90,"to":80}`)

	k1 := EventKey("wallopy", "bikes", "item.price_changed", item, change1)
	k1Again := EventKey("wallopy", "bikes", "item.price_changed", item, change1)
	k2 := EventKey("wallopy", "bikes", "item.price_changed", item, change2)
	if k1 == "" || k1 != k1Again {
		t.Fatalf("event key not deterministic: %q vs %q", k1, k1Again)
	}
	if k1 == k2 {
		t.Fatalf("distinct price changes produced identical event key %q", k1)
	}

	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	w, err := st.AddWatch(context.Background(), Watch{
		Name:     "bikes",
		Profile:  "wallopy",
		Kind:     KindSearch,
		Target:   json.RawMessage(`{}`),
		Interval: time.Minute,
		Pages:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	ev := Event{
		EventID: k1,
		Type:    "item.price_changed",
		Watch:   w.Name,
		Profile: w.Profile,
		At:      time.Now().UTC(),
		Item:    item,
		Change:  change1,
	}
	if err := st.CommitCheck(context.Background(), w.ID, nil, nil, []Event{ev}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Events(context.Background(), "wallopy", "bikes", time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].EventID != k1 {
		t.Fatalf("stored event EventID = %+v, want %q", got, k1)
	}
}
