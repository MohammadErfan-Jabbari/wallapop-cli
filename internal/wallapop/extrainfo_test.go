package wallapop

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

type failingTokenSource struct {
	calls int
}

func (f *failingTokenSource) AccessToken(context.Context) (string, error) {
	f.calls++
	return "", &Error{Kind: KindAuth, Msg: "session expired"}
}

func TestUserExtraInfoIsPublicWithoutAuth(t *testing.T) {
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"response_rate":"fast","scoring_stars":95}`))
	}))
	defer srv.Close()

	tokens := &failingTokenSource{}
	c := New("test")
	c.APIBase = srv.URL
	c.Tokens = tokens

	got, err := c.UserExtraInfo(context.Background(), "userhash0001")
	if err != nil {
		t.Fatalf("UserExtraInfo failed with failing token source: %v", err)
	}
	if tokens.calls != 0 || gotAuth != "" {
		t.Fatalf("UserExtraInfo used auth: token calls=%d auth=%q", tokens.calls, gotAuth)
	}
	if got.ResponseRate != "fast" || got.ScoringStars == nil || *got.ScoringStars != 95 {
		t.Fatalf("got = %+v", got)
	}
}

func TestNormalizeExtraInfoToleratesLooseTypes(t *testing.T) {
	got := normalizeExtraInfo("h1", map[string]any{
		"response_rate": 87.0, "response_time": "1h", "scoring_stars": 4.0,
		"validations":    map[string]any{"level": "basic", "mobile": false, "phone_verified": true},
		"activity_level": "high", "extra": []any{1.0},
	})
	if got.ResponseRate != "87" || got.ResponseTime != "1h" || got.ScoringStars == nil || *got.ScoringStars != 4 || got.RatingAverage != nil {
		t.Fatalf("scalars = %+v", got)
	}
	v := got.Validations
	if v.Level != "basic" || v.Mobile == nil || *v.Mobile || v.Email != nil || v.KYC != nil || v.Other["phone_verified"] != true {
		t.Fatalf("validations = %+v", v)
	}
	if got.ActivityLevel != "high" || len(got.Other) != 1 {
		t.Fatalf("rest = %+v", got)
	}
}

func TestNormalizeExtraInfoEmptyObject(t *testing.T) {
	got := normalizeExtraInfo("h1", map[string]any{})
	if got.User != "h1" || got.Other != nil || got.Validations.Other != nil {
		t.Fatalf("empty = %+v", got)
	}
}

func TestNormalizeExtraInfoRejectsNonFiniteNumbers(t *testing.T) {
	for _, rawVal := range []any{"NaN", "nan", "Inf", "+Inf", "-Inf", "Infinity", "-Infinity", math.NaN(), math.Inf(1), math.Inf(-1)} {
		got := normalizeExtraInfo("h1", map[string]any{
			"scoring_stars":  rawVal,
			"rating_average": rawVal,
		})
		if got.ScoringStars != nil || got.RatingAverage != nil {
			t.Fatalf("non-finite %v accepted: stars=%v rating=%v", rawVal, got.ScoringStars, got.RatingAverage)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Fatalf("json.Marshal failed for %v: %v", rawVal, err)
		}
		if s, ok := rawVal.(string); ok {
			if got.Other["scoring_stars"] != s || got.Other["rating_average"] != s {
				t.Fatalf("string %q not preserved in Other: %+v", s, got.Other)
			}
		}
	}
}

func TestNormalizeExtraInfoPreservesUnexpectedTypesInOther(t *testing.T) {
	got := normalizeExtraInfo("h1", map[string]any{
		"validations":    []any{"email", "mobile"},
		"response_rate":  map[string]any{"unit": "hour"},
		"response_time":  nil,
		"scoring_stars":  true,
		"activity_level": []any{"high"},
	})
	if got.ResponseRate != "" || got.ResponseTime != "" || got.ScoringStars != nil || got.ActivityLevel != "" {
		t.Fatalf("unexpected typed values populated: %+v", got)
	}
	for _, k := range []string{"validations", "response_rate", "scoring_stars", "activity_level"} {
		if _, ok := got.Other[k]; !ok {
			t.Fatalf("key %q dropped instead of kept in Other: %+v", k, got.Other)
		}
	}
	if _, ok := got.Other["response_time"]; ok {
		t.Fatalf("nil field must stay absent, not enter Other: %+v", got.Other)
	}

	got2 := normalizeExtraInfo("h1", map[string]any{
		"validations": map[string]any{
			"level":  true,
			"email":  "verified",
			"mobile": nil,
			"kyc":    1.0,
		},
	})
	v := got2.Validations
	if v.Level != "" || v.Email != nil || v.Mobile != nil || v.KYC != nil {
		t.Fatalf("unexpected validation values populated: %+v", v)
	}
	if v.Other["level"] != true || v.Other["email"] != "verified" || v.Other["kyc"] != 1.0 {
		t.Fatalf("unexpected validation fields dropped: %+v", v.Other)
	}
	if _, ok := v.Other["mobile"]; ok {
		t.Fatalf("nil validation field must stay absent: %+v", v.Other)
	}
}
