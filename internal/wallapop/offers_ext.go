package wallapop

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// MaxOfferAmount is the largest price Wallapop's offer endpoints take.
const MaxOfferAmount = 99999999.99

var offerIDRE = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)

// OfferAction is the result of answering an offer by id. Amount and Currency
// are set only when the call set a price; Status is what the offer is now.
type OfferAction struct {
	Offer    string   `json:"offer"`
	Action   string   `json:"action"`
	Status   string   `json:"status"`
	Amount   *float64 `json:"amount,omitempty"`
	Currency string   `json:"currency,omitempty"`
}

// ValidOfferID reports whether id can be an offer id (a uuid in practice). It
// keeps anything that could change the request path out of it.
func ValidOfferID(id string) bool { return offerIDRE.MatchString(id) }

// AcceptOffer accepts an offer: PATCH /api/v3/delivery/offers/{id}/status. It
// reads no offer details first, because the details endpoint is blocked for
// non-browser clients; Wallapop's own 409 answers for an offer that is closed.
func (c *Client) AcceptOffer(ctx context.Context, id string) (OfferAction, error) {
	if !ValidOfferID(id) {
		return OfferAction{}, Usage("%q is not an offer id", id)
	}
	_, err := c.do(ctx, request{method: http.MethodPatch, base: c.APIBase, path: "/api/v3/delivery/offers/" + url.PathEscape(id) + "/status", auth: true, rawHeaders: deliveryHeaders, body: map[string]string{"status": "ACCEPTED"}}, nil)
	if err != nil {
		return OfferAction{}, offerAnswerError(id, err)
	}
	return OfferAction{Offer: id, Action: "accept", Status: "ACCEPTED"}, nil
}

// CounterOffer sets a new price on an open offer:
// PATCH /api/v3/delivery/offers/{id}/offer-price. The offer stays pending.
func (c *Client) CounterOffer(ctx context.Context, id string, amount float64, currency string) (OfferAction, error) {
	if !ValidOfferID(id) {
		return OfferAction{}, Usage("%q is not an offer id", id)
	}
	if !(amount > 0 && amount <= MaxOfferAmount) {
		return OfferAction{}, Usage("the amount must be above 0 and at most %.2f", MaxOfferAmount)
	}
	body := map[string]any{"offer_price_amount": amount, "offer_price_currency": currency}
	_, err := c.do(ctx, request{method: http.MethodPatch, base: c.APIBase, path: "/api/v3/delivery/offers/" + url.PathEscape(id) + "/offer-price", auth: true, rawHeaders: deliveryHeaders, body: body}, nil)
	if err != nil {
		return OfferAction{}, offerAnswerError(id, err)
	}
	return OfferAction{Offer: id, Action: "counter", Status: "PENDING", Amount: &amount, Currency: currency}, nil
}

// offerAnswerError turns the generic status errors into what they mean for an
// offer answer. A 409 is Wallapop saying the offer is not open any more; a bare
// 403 is Wallapop refusing someone who is not a party to the offer, not bot
// protection (which answers with a page, and stays a blocked error).
func offerAnswerError(id string, err error) error {
	var e *Error
	if !asError(err, &e) {
		return err
	}
	switch {
	case e.Status == http.StatusConflict:
		return &Error{Kind: KindUsage, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: "offer " + id + " is no longer pending (already answered, expired or cancelled); nothing was changed"}
	case e.Status == http.StatusNotFound:
		return &Error{Kind: KindNotFound, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: "offer " + id + " was not found"}
	case e.Status == http.StatusForbidden && (strings.TrimSpace(e.Body) == "" || strings.HasPrefix(strings.TrimSpace(e.Body), "{")):
		return &Error{Kind: KindUsage, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: "you are not allowed to answer offer " + id + "; only its buyer or seller can"}
	}
	return err
}
