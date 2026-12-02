package cli_test

import (
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/Microck/wallapop-cli/internal/fakewallapop"
)

const extOfferID = "6e11b01a-22cd-4aaa-8888-123456789abc"

// extOffer seeds a pending offer the logged-in user may answer: they sell the
// item and the other account is the buyer.
func extOffer(h *harness, amount float64) *fakewallapop.Offer {
	h.fake.AddItem(fakewallapop.Item{Hash: "offeritem001", Title: "Offer bike", Price: 100, Seller: fakewallapop.UserHash})
	return h.fake.AddOffer(fakewallapop.Offer{ID: extOfferID, ItemHash: "offeritem001", Amount: amount})
}

type offerActionOut struct {
	Offer    string   `json:"offer"`
	Action   string   `json:"action"`
	Status   string   `json:"status"`
	Amount   *float64 `json:"amount"`
	Currency string   `json:"currency"`
}

func noDetailsRead(t *testing.T, h *harness) {
	t.Helper()
	if n := len(h.fake.RequestsTo("/bff/delivery/offer-details")); n != 0 {
		t.Fatalf("anti-bot offer-details endpoint was called %d times", n)
	}
}

func TestOfferAcceptPatchesStatus(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	var got offerActionOut
	decode(t, h.must("", "offer", "accept", extOfferID).stdout, &got)
	if got.Offer != extOfferID || got.Action != "accept" || got.Status != "ACCEPTED" || got.Amount != nil {
		t.Fatalf("accept output = %+v", got)
	}
	if o.Status != "ACCEPTED" {
		t.Fatalf("offer state = %s", o.Status)
	}
	patches := h.fake.OfferPatches()
	if len(patches) != 1 || patches[0].Path != "/api/v3/delivery/offers/"+extOfferID+"/status" || patches[0].Body != `{"status":"ACCEPTED"}` {
		t.Fatalf("patches = %+v", patches)
	}
	noDetailsRead(t, h)
}

func TestOfferAcceptClosedOfferIsCleanConflict(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	o.Status = "DECLINED"
	r := h.run("", "offer", "accept", extOfferID)
	if r.code != 2 || !strings.Contains(r.stderr, extOfferID) || !strings.Contains(r.stderr, "no longer pending") || strings.Contains(r.stderr, "HTTP 409") {
		t.Fatalf("closed offer: exit %d\n%s", r.code, r.stderr)
	}
	if o.Status != "DECLINED" {
		t.Fatalf("closed offer changed to %s", o.Status)
	}
}

func TestOfferAcceptUnknownOfferNotFound(t *testing.T) {
	h := newHarness(t)
	h.login()
	r := h.run("", "offer", "accept", extOfferID)
	if r.code != 4 || !strings.Contains(r.stderr, extOfferID) {
		t.Fatalf("unknown offer: exit %d\n%s", r.code, r.stderr)
	}
}

func TestOfferActionsNeedSessionAndValidID(t *testing.T) {
	h := newHarness(t)
	if r := h.run("", "offer", "accept", extOfferID); r.code != 3 {
		t.Fatalf("no session exit = %d\n%s", r.code, r.stderr)
	}
	h.login()
	for _, id := range []string{"../status", "a/b", "short", "id with space", strings.Repeat("a", 65)} {
		if r := h.run("", "offer", "accept", id); r.code != 2 {
			t.Fatalf("id %q exit = %d", id, r.code)
		}
		if r := h.run("", "offer", "counter", id, "5"); r.code != 2 {
			t.Fatalf("counter id %q exit = %d", id, r.code)
		}
	}
	if n := len(h.fake.OfferPatches()); n != 0 {
		t.Fatalf("invalid ids reached the server: %d patches", n)
	}
}

func TestOfferActionsRefuseThirdParty(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.fake.AddItem(fakewallapop.Item{Hash: "offeritem001", Title: "Offer bike", Price: 100, Seller: fakewallapop.OtherHash})
	o := h.fake.AddOffer(fakewallapop.Offer{ID: extOfferID, ItemHash: "offeritem001", Amount: 80, Buyer: "someoneelse1"})
	for _, args := range [][]string{{"offer", "accept", extOfferID}, {"offer", "counter", extOfferID, "70"}} {
		r := h.run("", args...)
		if r.code != 2 || !strings.Contains(r.stderr, "not allowed") || strings.Contains(r.stderr, "blocked") {
			t.Fatalf("%v: exit %d\n%s", args, r.code, r.stderr)
		}
	}
	if o.Status != "PENDING" || o.Amount != 80 {
		t.Fatalf("third party changed the offer: %+v", o)
	}
}

func TestOfferCounterPatchesPrice(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	var got offerActionOut
	decode(t, h.must("", "offer", "counter", extOfferID, "72.50").stdout, &got)
	if got.Offer != extOfferID || got.Action != "counter" || got.Status != "PENDING" || got.Amount == nil || *got.Amount != 72.5 || got.Currency != "EUR" {
		t.Fatalf("counter output = %+v", got)
	}
	if o.Amount != 72.5 || o.Status != "PENDING" {
		t.Fatalf("offer state = %+v", o)
	}
	patches := h.fake.OfferPatches()
	if len(patches) != 1 || patches[0].Path != "/api/v3/delivery/offers/"+extOfferID+"/offer-price" || patches[0].Body != `{"offer_price_amount":72.5,"offer_price_currency":"EUR"}` {
		t.Fatalf("patches = %+v", patches)
	}
	noDetailsRead(t, h)
}

func TestOfferCounterRejectsInvalidAmountsBeforeAnyRequest(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	for _, amount := range []string{"0", "0.00", "-1", "abc", "1.234", "NaN", "Inf", "1e3", "", "+5", "5,5", "100000000"} {
		if r := h.run("", "offer", "counter", extOfferID, amount); r.code != 2 {
			t.Fatalf("amount %q exit = %d\n%s", amount, r.code, r.stderr)
		}
	}
	if n := len(h.fake.OfferPatches()); n != 0 || o.Amount != 80 {
		t.Fatalf("invalid amounts reached the server: %d patches, offer %+v", n, o)
	}
}

func TestOfferCounterClosedOfferIsCleanConflict(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	o.Status = "EXPIRED"
	r := h.run("", "offer", "counter", extOfferID, "70")
	if r.code != 2 || !strings.Contains(r.stderr, "no longer pending") || strings.Contains(r.stderr, "HTTP 409") {
		t.Fatalf("closed offer: exit %d\n%s", r.code, r.stderr)
	}
	if o.Amount != 80 {
		t.Fatalf("closed offer repriced to %v", o.Amount)
	}
}

func TestOfferAcceptPrettyAndCloudFrontBlock(t *testing.T) {
	h := newHarness(t)
	h.login()
	extOffer(h, 80)
	out := h.must("", "offer", "accept", extOfferID, "--format", "pretty", "--no-color").stdout
	if !strings.Contains(out, "accepted") || !strings.Contains(out, extOfferID) {
		t.Fatalf("pretty output:\n%s", out)
	}
	h2 := newHarness(t)
	h2.login()
	extOffer(h2, 80)
	h2.fake.BlockAPI = true
	if r := h2.run("", "offer", "counter", extOfferID, "70"); r.code != 5 {
		t.Fatalf("cloudfront block exit = %d\n%s", r.code, r.stderr)
	}
}

func TestOfferCounterCustomCurrency(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.fake.AddItem(fakewallapop.Item{Hash: "offeritem001", Title: "Offer bike", Price: 100, Seller: fakewallapop.UserHash})
	o := h.fake.AddOffer(fakewallapop.Offer{ID: extOfferID, ItemHash: "offeritem001", Amount: 80, Currency: "GBP"})
	var got offerActionOut
	decode(t, h.must("", "offer", "counter", extOfferID, "72.50", "--currency", "gbp").stdout, &got)
	if got.Offer != extOfferID || got.Action != "counter" || got.Status != "PENDING" || got.Amount == nil || *got.Amount != 72.5 || got.Currency != "GBP" {
		t.Fatalf("counter output = %+v", got)
	}
	if o.Amount != 72.5 || o.Currency != "GBP" {
		t.Fatalf("offer state = %+v", o)
	}
	patches := h.fake.OfferPatches()
	if len(patches) != 1 || patches[0].Body != `{"offer_price_amount":72.5,"offer_price_currency":"GBP"}` {
		t.Fatalf("patches = %+v", patches)
	}
	noDetailsRead(t, h)
}

func TestOfferCounterRejectsInvalidCurrencyBeforeAnyRequest(t *testing.T) {
	h := newHarness(t)
	h.login()
	o := extOffer(h, 80)
	for _, curr := range []string{"", " ", "EU", "EURO", "123", "€"} {
		r := h.run("", "offer", "counter", extOfferID, "70", "--currency", curr)
		if r.code != 2 || !strings.Contains(r.stderr, "ISO 4217") || strings.Contains(r.stderr, "unknown flag") {
			t.Fatalf("currency %q: exit %d\n%s", curr, r.code, r.stderr)
		}
	}
	if n := len(h.fake.OfferPatches()); n != 0 || o.Amount != 80 {
		t.Fatalf("invalid currency reached server: %d patches, offer %+v", n, o)
	}
}

func TestOfferAcceptRejectsBuyerSelfAccept(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.fake.AddItem(fakewallapop.Item{Hash: "offeritem001", Title: "Offer bike", Price: 100, Seller: fakewallapop.OtherHash})
	o := h.fake.AddOffer(fakewallapop.Offer{ID: extOfferID, ItemHash: "offeritem001", Amount: 80, Buyer: fakewallapop.UserHash})
	r := h.run("", "offer", "accept", extOfferID)
	if r.code != 2 || !strings.Contains(r.stderr, "buyer cannot accept own offer") || strings.Contains(r.stderr, "only its buyer or seller can") || strings.Contains(r.stderr, "blocked") {
		t.Fatalf("buyer self-accept: exit %d\n%s", r.code, r.stderr)
	}
	if o.Status != "PENDING" {
		t.Fatalf("buyer self-accept changed offer status to %s", o.Status)
	}
	// Once the seller counters, the buyer may accept the seller's counter.
	h.fake.OfferCounteredBySeller = map[string]bool{extOfferID: true}
	var got offerActionOut
	decode(t, h.must("", "offer", "accept", extOfferID).stdout, &got)
	if got.Status != "ACCEPTED" || o.Status != "ACCEPTED" {
		t.Fatalf("buyer accept of seller counter: out=%+v offer=%+v", got, o)
	}
	noDetailsRead(t, h)
}

func TestChatOfferDeclineConflictMatchesOfferExitCode(t *testing.T) {
	h := newHarness(t)
	h.login()
	conv := offerConversation(h, true, 100)
	h.fake.AddOffer(fakewallapop.Offer{ID: extOfferID, ItemHash: conv.Item, Amount: 80})

	target, err := url.Parse(h.fake.URL)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPatch && r.URL.Path == "/api/v3/delivery/offers/"+extOfferID+"/status" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":409,"message":"invalid offer status"}`))
			return
		}
		proxy.ServeHTTP(w, r)
	}))
	defer srv.Close()
	t.Setenv("WALLAPOP_API_BASE_URL", srv.URL)

	r := h.run("", "chat", "offer", "decline", conv.Hash)
	if r.code != 2 || !strings.Contains(r.stderr, "no longer pending") {
		t.Fatalf("decline 409 conflict: exit %d\n%s", r.code, r.stderr)
	}
}
