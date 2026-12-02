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

type staticTokenSource string

func (s staticTokenSource) AccessToken(context.Context) (string, error) {
	return string(s), nil
}

func TestCounterOfferNormalizesAndValidatesCurrency(t *testing.T) {
	const id = "6e11b01a-22cd-4aaa-8888-123456789abc"
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode body: %v", err)
		}
		bodies = append(bodies, body)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	c := New("test")
	c.APIBase = srv.URL
	c.Tokens = staticTokenSource("tok")

	res, err := c.CounterOffer(context.Background(), id, 72.5, " gbp ")
	if err != nil {
		t.Fatalf("CounterOffer failed: %v", err)
	}
	if res.Currency != "GBP" {
		t.Fatalf("Currency = %q, want GBP", res.Currency)
	}
	if len(bodies) != 1 || bodies[0]["offer_price_currency"] != "GBP" {
		t.Fatalf("request bodies = %+v", bodies)
	}

	for _, bad := range []string{"", " ", "EU", "EURO", "123", "€", "E R"} {
		_, err := c.CounterOffer(context.Background(), id, 50, bad)
		var we *Error
		if !errors.As(err, &we) || we.Kind != KindUsage {
			t.Fatalf("currency %q: err = %v, want KindUsage", bad, err)
		}
	}
	if len(bodies) != 1 {
		t.Fatalf("invalid currencies sent %d extra requests", len(bodies)-1)
	}
}

func TestOfferAnswerErrorPreservesForbiddenMessage(t *testing.T) {
	const id = "6e11b01a-22cd-4aaa-8888-123456789abc"

	cases := []struct {
		name         string
		in           *Error
		wantKind     Kind
		wantSubstr   string
		forbidSubstr string
	}{
		{
			name:         "json 403 preserves server message",
			in:           &Error{Kind: KindBlocked, Status: 403, Body: `{"code":403,"message":"buyer cannot accept own offer"}`},
			wantKind:     KindUsage,
			wantSubstr:   "buyer cannot accept own offer",
			forbidSubstr: "only its buyer or seller can",
		},
		{
			name:         "json 403 preserves arbitrary reason",
			in:           &Error{Kind: KindBlocked, Status: 403, Body: `{"code":403,"message":"account restricted"}`},
			wantKind:     KindUsage,
			wantSubstr:   "account restricted",
			forbidSubstr: "only its buyer or seller can",
		},
		{
			name:         "empty 403 stays generic not allowed without claiming third party",
			in:           &Error{Kind: KindBlocked, Status: 403, Body: ""},
			wantKind:     KindUsage,
			wantSubstr:   "not allowed",
			forbidSubstr: "only its buyer or seller can",
		},
		{
			name:         "json 403 without message stays generic not allowed",
			in:           &Error{Kind: KindBlocked, Status: 403, Body: `{"code":403}`},
			wantKind:     KindUsage,
			wantSubstr:   "not allowed",
			forbidSubstr: "only its buyer or seller can",
		},
		{
			name:       "html 403 stays blocked",
			in:         &Error{Kind: KindBlocked, Status: 403, Body: `<html>The request could not be satisfied (cloudfront)</html>`, Msg: "blocked"},
			wantKind:   KindBlocked,
			wantSubstr: "blocked",
		},
		{
			name:       "409 conflict maps to usage",
			in:         &Error{Kind: KindGeneric, Status: 409, Body: `{"code":409,"message":"invalid offer status"}`},
			wantKind:   KindUsage,
			wantSubstr: "no longer pending",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := OfferAnswerError(id, tc.in)
			var we *Error
			if !errors.As(out, &we) {
				t.Fatalf("expected *Error, got %T: %v", out, out)
			}
			if we.Kind != tc.wantKind {
				t.Fatalf("Kind = %v, want %v (msg=%q)", we.Kind, tc.wantKind, we.Msg)
			}
			if !strings.Contains(we.Msg, tc.wantSubstr) {
				t.Fatalf("Msg = %q, want substring %q", we.Msg, tc.wantSubstr)
			}
			if tc.forbidSubstr != "" && strings.Contains(we.Msg, tc.forbidSubstr) {
				t.Fatalf("Msg = %q must not contain %q", we.Msg, tc.forbidSubstr)
			}
		})
	}
}
