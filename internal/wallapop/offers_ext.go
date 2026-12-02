package wallapop

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// MaxOfferAmount is the largest price Wallapop's offer endpoints take.
const MaxOfferAmount = 99999999.99

var (
	offerIDRE  = regexp.MustCompile(`^[A-Za-z0-9-]{8,64}$`)
	currencyRE = regexp.MustCompile(`^[A-Z]{3}$`)
)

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

// NormalizeCurrency trims and uppercases a 3-letter ISO 4217 currency code.
func NormalizeCurrency(code string) (string, error) {
	c := strings.ToUpper(strings.TrimSpace(code))
	if !currencyRE.MatchString(c) {
		return "", Usage("currency %q must be a 3-letter ISO 4217 code such as EUR", code)
	}
	return c, nil
}

// AcceptOffer accepts an offer: PATCH /api/v3/delivery/offers/{id}/status. It
// reads no offer details first, because the details endpoint is blocked for
// non-browser clients; Wallapop's own 409 answers for an offer that is closed.
func (c *Client) AcceptOffer(ctx context.Context, id string) (OfferAction, error) {
	if !ValidOfferID(id) {
		return OfferAction{}, Usage("%q is not an offer id", id)
	}
	_, err := c.do(ctx, request{method: http.MethodPatch, base: c.APIBase, path: "/api/v3/delivery/offers/" + url.PathEscape(id) + "/status", auth: true, rawHeaders: deliveryHeaders, body: map[string]string{"status": "ACCEPTED"}}, nil)
	if err != nil {
		return OfferAction{}, OfferAnswerError(id, err)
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
	curr, err := NormalizeCurrency(currency)
	if err != nil {
		return OfferAction{}, err
	}
	body := map[string]any{"offer_price_amount": amount, "offer_price_currency": curr}
	_, err = c.do(ctx, request{method: http.MethodPatch, base: c.APIBase, path: "/api/v3/delivery/offers/" + url.PathEscape(id) + "/offer-price", auth: true, rawHeaders: deliveryHeaders, body: body}, nil)
	if err != nil {
		return OfferAction{}, OfferAnswerError(id, err)
	}
	return OfferAction{Offer: id, Action: "counter", Status: "PENDING", Amount: &amount, Currency: curr}, nil
}

// OfferAnswerError turns generic HTTP status errors into what they mean for an
// offer answer (accept, counter, or decline). A 409 means the offer is no
// longer open. A bare or JSON 403 is Wallapop refusing the action rather than
// bot protection, which returns a non-JSON block page and stays KindBlocked.
func OfferAnswerError(id string, err error) error {
	var e *Error
	if !asError(err, &e) {
		return err
	}
	switch {
	case e.Status == http.StatusConflict:
		return &Error{Kind: KindUsage, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: "offer " + id + " is no longer pending (already answered, expired or cancelled); nothing was changed"}
	case e.Status == http.StatusNotFound:
		return &Error{Kind: KindNotFound, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: "offer " + id + " was not found"}
	case e.Status == http.StatusForbidden && isAPIForbiddenBody(e.Body):
		msg := "you are not allowed to answer offer " + id
		if srv := apiErrorMessage(e.Body); srv != "" {
			msg += ": " + srv
		}
		return &Error{Kind: KindUsage, Status: e.Status, APICode: e.APICode, Endpoint: e.Endpoint, Body: e.Body, Msg: msg}
	}
	return err
}

func isAPIForbiddenBody(body string) bool {
	s := strings.TrimSpace(body)
	if s == "" {
		return true
	}
	return strings.HasPrefix(s, "{") && (json.Valid([]byte(s)) || strings.HasSuffix(s, "…"))
}

func apiErrorMessage(body string) string {
	var env struct {
		Message string `json:"message"`
	}
	if json.Unmarshal([]byte(body), &env) == nil {
		return strings.TrimSpace(env.Message)
	}
	return ""
}
