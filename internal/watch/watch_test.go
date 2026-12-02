package watch

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/fakewallapop"
	"github.com/Microck/wallapop-cli/internal/store"
	"github.com/Microck/wallapop-cli/internal/wallapop"
)

func TestCheckEmitsStableEventIDAndSortedSellerRemovals(t *testing.T) {
	fake := fakewallapop.New()
	t.Cleanup(fake.Close)

	c := wallapop.New("test")
	c.APIBase = fake.URL
	c.WebBase = fake.URL
	c.PubNubBase = fake.URL

	st, err := store.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	a := fake.AddItem(fakewallapop.Item{Hash: "hashaaaaaaaa", Title: "A", Price: 10, Seller: fakewallapop.OtherHash})
	b := fake.AddItem(fakewallapop.Item{Hash: "hashbbbbbbbb", Title: "B", Price: 20, Seller: fakewallapop.OtherHash})
	keep := fake.AddItem(fakewallapop.Item{Hash: "hashcccccccc", Title: "C", Price: 30, Seller: fakewallapop.OtherHash})
	_ = keep

	rawTarget, _ := json.Marshal(SellerTarget{Hash: fakewallapop.OtherHash, Name: "Seller"})
	w, err := st.AddWatch(context.Background(), store.Watch{
		Name:     "seller",
		Profile:  "wallopy",
		Kind:     store.KindSeller,
		Target:   rawTarget,
		Interval: time.Minute,
		Pages:    1,
	})
	if err != nil {
		t.Fatal(err)
	}
	base, err := Check(context.Background(), c, st, w, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.CommitCheck(context.Background(), w.ID, base.Upserts, base.Removed, base.Events); err != nil {
		t.Fatal(err)
	}
	w.Baselined = true

	b.Removed = true
	a.Removed = true

	r1, err := Check(context.Background(), c, st, w, false)
	if err != nil {
		t.Fatal(err)
	}
	// Re-run without committing: EventIDs must stay identical and order deterministic.
	r2, err := Check(context.Background(), c, st, w, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(r1.Events) != 2 || len(r2.Events) != 2 {
		t.Fatalf("want 2 removal events, got %d / %d", len(r1.Events), len(r2.Events))
	}
	if r1.Removed[0] != "hashaaaaaaaa" || r1.Removed[1] != "hashbbbbbbbb" {
		t.Fatalf("removed order not sorted: %v", r1.Removed)
	}
	for i := range r1.Events {
		if r1.Events[i].EventID == "" {
			t.Fatalf("event %d missing EventID", i)
		}
		if r1.Events[i].EventID != r2.Events[i].EventID {
			t.Fatalf("event %d EventID drifted across retry: %q vs %q", i, r1.Events[i].EventID, r2.Events[i].EventID)
		}
	}
}
