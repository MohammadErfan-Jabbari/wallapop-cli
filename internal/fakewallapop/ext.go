package fakewallapop

import (
	"bytes"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
)

// Ext holds the fake's extra-info and offer-answer state. Server embeds it, so
// these fields and methods read as part of Server; it lives in its own file so
// upstream merges of fake.go and offers.go stay clean.
type Ext struct {
	// ExtraInfo overrides the GET /api/v3/users/{hash}/extra-info body per user.
	ExtraInfo map[string]json.RawMessage
	// ExtraInfoStatus makes extra-info answer this HTTP status for a user.
	ExtraInfoStatus map[string]int
	// OfferCounteredBySeller marks offers whose latest counter came from the
	// seller, allowing the buyer to accept them.
	OfferCounteredBySeller map[string]bool
	// patches records every PATCH to /api/v3/delivery/offers/{id}/....
	patches []OfferPatch
	// FailPath answers every request to a path with a fixed failure.
	FailPath map[string]Failure
}

// Failure is a canned non-2xx answer: a status and a raw body.
type Failure struct {
	Status int
	Body   string
}

// failPath writes the canned failure for r's path and reports whether one was set.
func (s *Server) failPath(w http.ResponseWriter, r *http.Request) bool {
	s.mu.Lock()
	f, ok := s.FailPath[r.URL.Path]
	s.mu.Unlock()
	if !ok {
		return false
	}
	w.WriteHeader(f.Status)
	io.WriteString(w, f.Body)
	return true
}

// OfferPatch is one offer-answer PATCH the fake received.
type OfferPatch struct {
	Path string
	Body string
}

// defaultExtraInfo mirrors a public seller's extra-info answer.
const defaultExtraInfo = `{"response_rate":"less_than_one_hour","scoring_stars":98.0,"rating_average":4.9,"validations":{"email":true,"mobile":true,"level":"verified","kyc":true},"activity_level":"unknown"}`

// SetExtraInfo replaces the extra-info body served for a user.
func (s *Server) SetExtraInfo(hash, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ExtraInfo == nil {
		s.ExtraInfo = map[string]json.RawMessage{}
	}
	s.ExtraInfo[hash] = json.RawMessage(body)
}

// SetExtraInfoStatus makes extra-info answer an HTTP failure for a user.
func (s *Server) SetExtraInfoStatus(hash string, status int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ExtraInfoStatus == nil {
		s.ExtraInfoStatus = map[string]int{}
	}
	s.ExtraInfoStatus[hash] = status
}

// OfferPatches returns the offer-answer PATCHes received, oldest first.
func (s *Server) OfferPatches() []OfferPatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]OfferPatch(nil), s.patches...)
}

// extraInfo answers GET /api/v3/users/{hash}/extra-info for a known user.
func (s *Server) extraInfo(w http.ResponseWriter, hash string) {
	s.mu.Lock()
	status, body := s.ExtraInfoStatus[hash], s.ExtraInfo[hash]
	s.mu.Unlock()
	if status != 0 {
		writeJSON(w, status, map[string]any{"code": status, "message": "fake failure"})
		return
	}
	if body == nil {
		body = json.RawMessage(defaultExtraInfo)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(200)
	_, _ = w.Write(body)
}

// extDelivery serves the offer answers upstream's fake lacks: ACCEPTED on
// /status and /offer-price. It reports whether it handled the request; the
// caller holds s.mu. Either party of an offer, its buyer or the item's seller,
// may answer it, and only while it is PENDING (409 otherwise, as Wallapop's
// "invalid offer status").
func (s *Server) extDelivery(w http.ResponseWriter, r *http.Request) bool {
	const prefix = "/api/v3/delivery/offers/"
	if r.Method != http.MethodPatch || !strings.HasPrefix(r.URL.Path, prefix) {
		return false
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, prefix), "/")
	if action != "status" && action != "offer-price" {
		return false
	}
	raw, _ := io.ReadAll(r.Body)
	r.Body = io.NopCloser(bytes.NewReader(raw))
	var body struct {
		Status   string   `json:"status"`
		Amount   *float64 `json:"offer_price_amount"`
		Currency string   `json:"offer_price_currency"`
	}
	valid := json.Unmarshal(raw, &body) == nil
	if action == "status" && (!valid || body.Status != "ACCEPTED") {
		return false // DECLINED stays with upstream's handler
	}
	s.patches = append(s.patches, OfferPatch{Path: r.URL.Path, Body: string(raw)})
	o := s.Offers[id]
	if o == nil {
		w.WriteHeader(404)
		return true
	}
	wantCurrency := o.Currency
	if wantCurrency == "" {
		wantCurrency = "EUR"
	}
	if action == "offer-price" && (!valid || body.Currency != wantCurrency || body.Amount == nil || *body.Amount <= 0 || math.Abs(*body.Amount*100-math.Round(*body.Amount*100)) > 1e-8) {
		w.WriteHeader(400)
		return true
	}
	it := s.Items[o.ItemHash]
	isBuyer := o.Buyer == UserHash
	isSeller := it != nil && it.Seller == UserHash
	if !isBuyer && !isSeller {
		w.WriteHeader(403)
		return true
	}
	if action == "status" && !isSeller && !s.OfferCounteredBySeller[id] {
		writeJSON(w, 403, map[string]any{"code": 403, "message": "buyer cannot accept own offer"})
		return true
	}
	if o.Status != "PENDING" {
		writeJSON(w, 409, map[string]any{"code": 409, "message": "invalid offer status"})
		return true
	}
	if action == "status" {
		o.Status, o.Headline = "ACCEPTED", "Oferta aceptada"
	} else {
		o.Amount = *body.Amount
		if isSeller {
			if s.OfferCounteredBySeller == nil {
				s.OfferCounteredBySeller = map[string]bool{}
			}
			s.OfferCounteredBySeller[id] = true
		} else {
			delete(s.OfferCounteredBySeller, id)
		}
	}
	s.appendOfferMessage(o)
	w.WriteHeader(200)
	return true
}
