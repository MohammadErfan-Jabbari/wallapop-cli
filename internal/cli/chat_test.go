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

func TestChatShowLimitMarksReadBeforeTruncatingAndRejectsNegative(t *testing.T) {
	h := newHarness(t)
	h.login()
	it := h.fake.AddItem(bike("hashlimit001", 50))
	h.fake.AddConversation(fakewallapop.Conversation{
		Hash:   "convlimit001",
		Item:   it.Hash,
		Unread: 1,
		Messages: []fakewallapop.Message{
			{ID: "m1", FromSelf: false, Text: "peer unread", At: time.Now().Add(-2 * time.Minute), TimeToken: "17000000000000101"},
			{ID: "m2", FromSelf: true, Text: "my reply", At: time.Now().Add(-time.Minute), TimeToken: "17000000000000102"},
		},
	})

	if r := h.run("", "chat", "show", "convlimit001", "--limit", "-1"); r.code != 2 {
		t.Fatalf("--limit -1 should exit 2 (not panic), got exit %d stderr=%q", r.code, r.stderr)
	}

	// --limit 1 slices off m1 (peer unread) for display, but MarkRead must still mark m1 read.
	r1 := h.must("", "chat", "show", "convlimit001", "--limit", "1")
	var shown1 struct{ Messages []struct{ Text string } }
	decode(t, r1.stdout, &shown1)
	if len(shown1.Messages) != 1 || shown1.Messages[0].Text != "my reply" {
		t.Fatalf("--limit 1 stdout = %+v", shown1.Messages)
	}
	if len(h.fake.Actions) != 1 {
		t.Fatalf("--limit 1 skipped MarkRead: actions=%v", h.fake.Actions)
	}

	// --limit 0 returns 0 messages for display, yet still marks unread peer message read unless --no-mark-read.
	h.fake.Actions = nil
	r0 := h.must("", "chat", "show", "convlimit001", "--limit", "0")
	var shown0 struct{ Messages []struct{ Text string } }
	decode(t, r0.stdout, &shown0)
	if len(shown0.Messages) != 0 {
		t.Fatalf("--limit 0 stdout = %+v", shown0.Messages)
	}
	if len(h.fake.Actions) != 1 {
		t.Fatalf("--limit 0 skipped MarkRead: actions=%v", h.fake.Actions)
	}
}

func TestChatShowOlderMessagesGuardsCyclingCursor(t *testing.T) {
	h := newHarness(t)
	h.login()
	it := h.fake.AddItem(bike("hashcycle001", 50))
	h.fake.AddConversation(fakewallapop.Conversation{
		Hash:            "convcycle001",
		Item:            it.Hash,
		MessagePageSize: 1,
		Messages: []fakewallapop.Message{
			{ID: "m1", FromSelf: false, Text: "older", At: time.Now().Add(-2 * time.Minute), TimeToken: "17000000000000201"},
			{ID: "m2", FromSelf: false, Text: "newer", At: time.Now().Add(-time.Minute), TimeToken: "17000000000000202"},
		},
	})
	h.fake.OlderMessagesStickyFrom = "1"
	r := h.must("", "chat", "show", "convcycle001", "--limit", "10", "--no-mark-read")
	if got := len(h.fake.RequestsUnder("/api/v3/instant-messaging/archive/conversation/")); got != 1 {
		t.Fatalf("sticky cursor looped %d times, want 1\nstdout: %s", got, r.stdout)
	}
}

func TestResolveConversationRejectsEmptyScansCrossPageCollisionsAndArchived(t *testing.T) {
	h := newHarness(t)
	h.login()
	it1 := h.fake.AddItem(bike("hashres00001", 10))
	it2 := h.fake.AddItem(bike("hashres00002", 20))
	it3 := h.fake.AddItem(bike("hashres00003", 30))
	it4 := h.fake.AddItem(bike("hashres00004", 40))
	it5 := h.fake.AddItem(bike("hashres00005", 50))
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "sharedconv01", Item: it1.Hash})
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "sharedconv02", Item: it2.Hash})
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "otherconv003", Item: it4.Hash})
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "zdeepconv004", Item: it5.Hash})
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "archconv0003", Item: it3.Hash, Archived: true})
	h.fake.InboxPageSize = 1

	// Empty and whitespace ref must fail with exit 2 and publish nothing.
	for _, ref := range []string{"", "   "} {
		r := h.run("", "chat", "send", ref, "hola")
		if r.code != 2 {
			t.Fatalf("chat send %q should exit 2, got %d stderr=%q", ref, r.code, r.stderr)
		}
	}
	if len(h.fake.Published) != 0 {
		t.Fatalf("empty ref published %d messages", len(h.fake.Published))
	}

	// Prefix matching page 1 and page 2 must fail as ambiguous (exit 2), not short-circuit on page 1.
	rAmb := h.run("", "chat", "show", "sharedconv", "--no-mark-read")
	if rAmb.code != 2 || !strings.Contains(rAmb.stderr, "sharedconv01") || !strings.Contains(rAmb.stderr, "sharedconv02") {
		t.Fatalf("cross-page prefix collision should exit 2 naming both hashes: exit=%d stderr=%q", rAmb.code, rAmb.stderr)
	}

	// Conversation past page 3 (page 4 with InboxPageSize=1) is still resolved.
	rDeep := h.must("", "chat", "show", "zdeepconv", "--no-mark-read")
	if !strings.Contains(rDeep.stdout, "zdeepconv004") {
		t.Fatalf("page-4 conversation not resolved: %s", rDeep.stdout)
	}

	// Archived conversation is resolvable by item hash and prefix (e.g. chat start reuses it, chat show reads it).
	rArch := h.must("", "chat", "show", "archconv", "--no-mark-read")
	if !strings.Contains(rArch.stdout, "archconv0003") {
		t.Fatalf("archived conversation not resolved by prefix: %s", rArch.stdout)
	}
	h.must("", "chat", "start", it3.Hash, "still available?")
	if h.fake.CreateCalls != 0 {
		t.Fatalf("chat start created a duplicate conversation instead of reusing archived chat: creates=%d", h.fake.CreateCalls)
	}
}

func TestChatArchiveResolvesItemHashAndRejectsUnknownHash(t *testing.T) {
	h := newHarness(t)
	h.login()
	it := h.fake.AddItem(bike("hasharch0001", 40))
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "convarch0001", Item: it.Hash})

	r := h.must("", "chat", "archive", it.Hash)
	if !strings.Contains(r.stdout, "convarch0001") {
		t.Fatalf("chat archive <itemHash> should report resolved conversation hash: %s", r.stdout)
	}
	listed := h.must("", "chat", "list", "--archived")
	if !strings.Contains(listed.stdout, "convarch0001") {
		t.Fatalf("chat archive <itemHash> did not archive the conversation: %s", listed.stdout)
	}

	// Undo by item hash must also resolve the archived conversation.
	h.must("", "chat", "archive", it.Hash, "--undo")
	active := h.must("", "chat", "list")
	if !strings.Contains(active.stdout, "convarch0001") {
		t.Fatalf("chat archive <itemHash> --undo did not unarchive: %s", active.stdout)
	}

	// Unknown 12-char hash must fail exit 4 instead of printing ok: true.
	if rMissing := h.run("", "chat", "archive", "zzzzzzzzzzzz"); rMissing.code != 4 {
		t.Fatalf("unknown hash should exit 4, got %d stdout=%s stderr=%q", rMissing.code, rMissing.stdout, rMissing.stderr)
	}
}

func TestChatSendAndStartRejectBlankMessages(t *testing.T) {
	h := newHarness(t)
	h.login()
	it := h.fake.AddItem(bike("hashblank001", 40))
	h.fake.AddConversation(fakewallapop.Conversation{Hash: "convblank001", Item: it.Hash})

	for _, text := range []string{"", "   ", "\t\n"} {
		if r := h.run("", "chat", "send", "convblank001", text); r.code != 2 {
			t.Fatalf("chat send %q exit=%d stderr=%q, want 2", text, r.code, r.stderr)
		}
		if r := h.run("", "chat", "start", it.Hash, text); r.code != 2 {
			t.Fatalf("chat start %q exit=%d stderr=%q, want 2", text, r.code, r.stderr)
		}
	}
	if r := h.run("   \n", "chat", "send", "convblank001", "-"); r.code != 2 {
		t.Fatalf("chat send whitespace stdin exit=%d stderr=%q, want 2", r.code, r.stderr)
	}
	if len(h.fake.Published) != 0 {
		t.Fatalf("blank messages published %d times", len(h.fake.Published))
	}
}

func TestChatOpenRejectsEmptyStdinAndUnsupportedFormatsWithoutMarkingRead(t *testing.T) {
	h := newHarness(t)
	h.login()
	it := h.fake.AddItem(bike("hashopen0001", 40))
	h.fake.AddConversation(fakewallapop.Conversation{
		Hash:   "convopen0001",
		Item:   it.Hash,
		Unread: 1,
		Messages: []fakewallapop.Message{
			{ID: "m1", FromSelf: false, Text: "hola", At: time.Now().Add(-time.Minute), TimeToken: "17000000000000301"},
		},
	})

	// Empty stdin must exit 2 and NOT mark the conversation read.
	rEOF := h.run("", "chat", "open", "convopen0001")
	if rEOF.code != 2 {
		t.Fatalf("chat open with empty stdin exit=%d stderr=%q, want 2", rEOF.code, rEOF.stderr)
	}
	if len(h.fake.Actions) != 0 {
		t.Fatalf("chat open with empty stdin marked read: actions=%v", h.fake.Actions)
	}

	// Explicit --format json and --format toon must fail with exit 2 and NOT mark read.
	for _, format := range []string{"json", "toon"} {
		rFmt := h.run("/quit\n", "chat", "open", "convopen0001", "--format", format)
		if rFmt.code != 2 {
			t.Fatalf("chat open --format %s exit=%d stdout=%q stderr=%q, want 2", format, rFmt.code, rFmt.stdout, rFmt.stderr)
		}
	}
	if len(h.fake.Actions) != 0 {
		t.Fatalf("chat open with rejected format marked read: actions=%v", h.fake.Actions)
	}

	// --no-mark-read must prevent open-time MarkRead even on a valid session.
	rNoMark := h.must("/quit\n", "chat", "open", "convopen0001", "--format", "pretty", "--no-color", "--no-mark-read")
	if !strings.Contains(rNoMark.stdout, "hola") || len(h.fake.Actions) != 0 {
		t.Fatalf("chat open --no-mark-read: actions=%v stdout=%s", h.fake.Actions, rNoMark.stdout)
	}
}
