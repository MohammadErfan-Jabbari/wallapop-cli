package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/fakewallapop"
)

func (h *harness) daemonPauses() []int {
	h.daemon.mu.Lock()
	defer h.daemon.mu.Unlock()
	out := make([]int, len(h.daemon.pauses))
	copy(out, h.daemon.pauses)
	return out
}

func TestChatReadCommandsSkipOfferHydrationAndAvoidBlockPauseByDefault(t *testing.T) {
	t.Run("chat list and chat show", func(t *testing.T) {
		h := newHarness(t)
		h.login()
		conv := offerConversation(h, true, 100)
		h.fake.AddOffer(fakewallapop.Offer{ID: lastOfferID, ItemHash: conv.Item, Amount: 80, Headline: "Oferta pendiente"})
		h.fake.BlockOfferDetails = true

		listRes := h.must("", "chat", "list")
		if strings.Contains(listRes.stderr, "paused") {
			t.Fatalf("chat list paused renewals: %s", listRes.stderr)
		}
		var inbox struct {
			Conversations []struct{ Messages []offerMessage }
		}
		decode(t, listRes.stdout, &inbox)
		if len(inbox.Conversations) != 1 || len(inbox.Conversations[0].Messages) != 1 {
			t.Fatalf("chat list dropped offer message: %+v", inbox)
		}
		lm := inbox.Conversations[0].Messages[0]
		if lm.OfferID != lastOfferID || lm.Text != "Oferta pendiente" || lm.Kind != "delivery" || len(lm.Payload) == 0 || lm.Offer != nil || lm.OfferError != "" {
			t.Fatalf("chat list did not preserve unhydrated offer payload: %+v", lm)
		}

		showRes := h.must("", "chat", "show", conv.Hash, "--no-mark-read")
		if strings.Contains(showRes.stderr, "paused") {
			t.Fatalf("chat show paused renewals: %s", showRes.stderr)
		}
		var shown struct{ Messages []offerMessage }
		decode(t, showRes.stdout, &shown)
		if len(shown.Messages) != 1 {
			t.Fatalf("chat show dropped offer message: %+v", shown)
		}
		sm := shown.Messages[0]
		if sm.OfferID != lastOfferID || sm.Text != "Oferta pendiente" || sm.Kind != "delivery" || len(sm.Payload) == 0 || sm.Offer != nil || sm.OfferError != "" {
			t.Fatalf("chat show did not preserve unhydrated offer payload: %+v", sm)
		}

		pretty := h.must("", "chat", "show", conv.Hash, "--no-mark-read", "--format", "pretty", "--no-color").stdout
		if !strings.Contains(pretty, "Oferta pendiente [offer "+lastOfferID+"]") || strings.Contains(pretty, "details unavailable") {
			t.Fatalf("pretty output should show offer text and id without error label: %s", pretty)
		}

		if got := len(h.fake.RequestsTo("/bff/delivery/offer-details")); got != 0 {
			t.Fatalf("default chat list/show made %d calls to /bff/delivery/offer-details, want 0", got)
		}
		if pauses := h.daemonPauses(); len(pauses) != 0 {
			t.Fatalf("default chat list/show triggered OnBlock and paused renewals: %v", pauses)
		}
	})

	t.Run("chat open", func(t *testing.T) {
		h := newHarness(t)
		h.login()
		conv := offerConversation(h, true, 1)
		const id = "11111111-1111-4111-8111-111111111111"
		h.fake.AddOffer(fakewallapop.Offer{ID: id, ItemHash: conv.Item, Amount: 0.85, Status: "DECLINED", Headline: "Oferta rechazada"})
		h.fake.BlockOfferDetails = true
		if err := json.Unmarshal(fakewallapop.RecordedOfferEvents, &h.fake.SubscribeMessages); err != nil {
			t.Fatal(err)
		}

		r := h.runUntil("3639f29d-e208-46f8-ada4-9e734a1e9f66", "chat", "open", conv.Hash, "--format", "jsonl")
		if r.code != 0 {
			t.Fatalf("chat open failed: %s", r.stderr)
		}
		if strings.Contains(r.stderr, "paused") {
			t.Fatalf("chat open paused renewals: %s", r.stderr)
		}
		var messages []offerMessage
		for _, line := range strings.Split(strings.TrimSpace(r.stdout), "\n") {
			var m offerMessage
			decode(t, line, &m)
			messages = append(messages, m)
		}
		if len(messages) != 2 {
			t.Fatalf("chat open dropped recorded offer messages: %s", r.stdout)
		}
		for _, m := range messages {
			if m.OfferID != id || m.Text == "" || m.Kind != "delivery" || len(m.Payload) == 0 || m.Offer != nil || m.OfferError != "" {
				t.Fatalf("chat open did not preserve unhydrated offer payload: %+v", m)
			}
		}

		prettyRes := h.run("/quit\n", "chat", "open", conv.Hash, "--format", "pretty", "--no-color")
		if prettyRes.code != 0 {
			t.Fatalf("chat open pretty failed: %s", prettyRes.stderr)
		}
		if !strings.Contains(prettyRes.stdout, "[offer "+id+"]") || strings.Contains(prettyRes.stdout, "details unavailable") {
			t.Fatalf("chat open pretty should show offer id without error label: %s", prettyRes.stdout)
		}

		if got := len(h.fake.RequestsTo("/bff/delivery/offer-details")); got != 0 {
			t.Fatalf("default chat open made %d calls to /bff/delivery/offer-details, want 0", got)
		}
		if pauses := h.daemonPauses(); len(pauses) != 0 {
			t.Fatalf("default chat open triggered OnBlock and paused renewals: %v", pauses)
		}
	})
}

func TestChatReadCommandsHydrateOffersWhenOptedIn(t *testing.T) {
	t.Run("chat list shares offer cache across conversations", func(t *testing.T) {
		h := newHarness(t)
		h.login()
		conv1 := offerConversation(h, true, 100)
		h.fake.AddOffer(fakewallapop.Offer{ID: lastOfferID, ItemHash: conv1.Item, Amount: 80, Status: "PENDING", Headline: "Oferta pendiente"})

		h.fake.AddItem(fakewallapop.Item{Hash: "offeritem002", Title: "Offer bike 2", Price: 120, Seller: fakewallapop.UserHash})
		conv2 := h.fake.AddConversation(fakewallapop.Conversation{Hash: "convhash0002", Item: "offeritem002", Other: fakewallapop.OtherHash})
		conv2.Messages = append(conv2.Messages, fakewallapop.Message{
			ID:        "shared-offer-msg",
			At:        time.Now(),
			TimeToken: "17895562791081230",
			Type:      "delivery_generic",
			Payload:   fakewallapop.OfferPayload(lastOfferID, "Oferta pendiente"),
		})

		h.fake.AddItem(fakewallapop.Item{Hash: "offeritem003", Title: "Offer bike 3", Price: 90, Seller: fakewallapop.UserHash})
		conv3 := h.fake.AddConversation(fakewallapop.Conversation{Hash: "convhash0003", Item: "offeritem003", Other: fakewallapop.OtherHash})
		h.fake.AddOffer(fakewallapop.Offer{ID: firstOfferID, ItemHash: conv3.Item, Amount: 70, Status: "DECLINED", Headline: "Oferta rechazada"})

		var inbox struct {
			Conversations []struct {
				Hash     string
				Messages []offerMessage
			}
		}
		decode(t, h.must("", "chat", "list", "--hydrate-offers").stdout, &inbox)
		if len(inbox.Conversations) != 3 {
			t.Fatalf("got %d conversations, want 3", len(inbox.Conversations))
		}
		byConv := map[string]offerMessage{}
		for _, c := range inbox.Conversations {
			if len(c.Messages) != 1 {
				t.Fatalf("conversation %s missing message: %+v", c.Hash, c)
			}
			byConv[c.Hash] = c.Messages[0]
		}
		assertOffer(t, byConv[conv1.Hash], lastOfferID, "PENDING", 80, fakewallapop.OtherHash)
		assertOffer(t, byConv[conv2.Hash], lastOfferID, "PENDING", 80, fakewallapop.OtherHash)
		if byConv[conv3.Hash].Offer == nil || byConv[conv3.Hash].Offer.ID != firstOfferID || byConv[conv3.Hash].Offer.Status != "DECLINED" {
			t.Fatalf("conv3 offer not hydrated: %+v", byConv[conv3.Hash])
		}

		reqs := h.fake.RequestsTo("/bff/delivery/offer-details")
		if len(reqs) != 2 {
			t.Fatalf("chat list --hydrate-offers made %d requests to /bff/delivery/offer-details, want 2 (one per unique offer ID)", len(reqs))
		}
	})

	t.Run("chat open pretty hydrates initial history when opted in", func(t *testing.T) {
		h := newHarness(t)
		h.login()
		conv := offerConversation(h, true, 100)
		h.fake.AddOffer(fakewallapop.Offer{ID: lastOfferID, ItemHash: conv.Item, Amount: 80, Status: "PENDING", Headline: "Oferta pendiente"})

		res := h.run("/quit\n", "chat", "open", conv.Hash, "--format", "pretty", "--no-color", "--hydrate-offers")
		if res.code != 0 {
			t.Fatalf("chat open --hydrate-offers failed: %s", res.stderr)
		}
		if !strings.Contains(res.stdout, "offer 80.00 EUR (pending)") {
			t.Fatalf("chat open --hydrate-offers did not render hydrated offer history: %s", res.stdout)
		}
		if got := len(h.fake.RequestsTo("/bff/delivery/offer-details")); got != 1 {
			t.Fatalf("chat open --hydrate-offers made %d requests to /bff/delivery/offer-details, want 1", got)
		}
	})

	t.Run("opted-in hydration hits offer-details and surfaces block", func(t *testing.T) {
		h := newHarness(t)
		h.login()
		conv := offerConversation(h, true, 100)
		h.fake.AddOffer(fakewallapop.Offer{ID: lastOfferID, ItemHash: conv.Item, Amount: 80})
		h.fake.BlockOfferDetails = true

		var shown struct{ Messages []offerMessage }
		res := h.must("", "chat", "show", conv.Hash, "--no-mark-read", "--hydrate-offers")
		decode(t, res.stdout, &shown)
		if len(shown.Messages) != 1 || shown.Messages[0].Offer != nil || shown.Messages[0].OfferError == "" {
			t.Fatalf("opted-in hydration did not surface offer_error on block: %+v", shown)
		}
		if got := len(h.fake.RequestsTo("/bff/delivery/offer-details")); got == 0 {
			t.Fatal("opted-in hydration did not call /bff/delivery/offer-details")
		}
		if pauses := h.daemonPauses(); len(pauses) == 0 {
			t.Fatal("expected blocked opted-in hydration to trigger OnBlock pause (proving default test is non-vacuous)")
		}
	})
}
