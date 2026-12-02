package cli_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Microck/wallapop-cli/internal/fakewallapop"
)

type extraInfoOut struct {
	User         string          `json:"user"`
	ResponseRate string          `json:"response_rate"`
	ResponseTime string          `json:"response_time"`
	ScoringStars *float64        `json:"scoring_stars"`
	Rating       *float64        `json:"rating_average"`
	ActivityLvl  string          `json:"activity_level"`
	Validations  json.RawMessage `json:"validations"`
	Other        map[string]any  `json:"other"`
}

func TestUserExtraInfoNormalizesTrustData(t *testing.T) {
	h := newHarness(t)
	r := h.must("", "user", "extra-info", fakewallapop.OtherHash)
	var got extraInfoOut
	decode(t, r.stdout, &got)
	if got.User != fakewallapop.OtherHash || got.ResponseRate != "less_than_one_hour" || got.ActivityLvl != "unknown" {
		t.Fatalf("extra-info = %+v", got)
	}
	if got.ScoringStars == nil || *got.ScoringStars != 98 || got.Rating == nil || *got.Rating != 4.9 {
		t.Fatalf("scores = %+v", got)
	}
	var v struct {
		Level  string `json:"level"`
		Email  *bool  `json:"email"`
		Mobile *bool  `json:"mobile"`
		KYC    *bool  `json:"kyc"`
	}
	if err := json.Unmarshal(got.Validations, &v); err != nil || v.Level != "verified" || v.Email == nil || !*v.Email || v.Mobile == nil || !*v.Mobile || v.KYC == nil || !*v.KYC {
		t.Fatalf("validations = %s (%v)", got.Validations, err)
	}
	if reqs := h.fake.RequestsTo("/api/v3/users/" + fakewallapop.OtherHash + "/extra-info"); len(reqs) != 1 || reqs[0].Method != "GET" {
		t.Fatalf("extra-info requests = %+v", reqs)
	}
}

func TestUserExtraInfoResolvesSlugAndURLLikeUserShow(t *testing.T) {
	h := newHarness(t)
	for _, ref := range []string{"other-seller-68037934", "https://es.wallapop.com/user/other-seller-68037934"} {
		var got extraInfoOut
		decode(t, h.must("", "user", "extra-info", ref).stdout, &got)
		if got.User != fakewallapop.OtherHash {
			t.Fatalf("%s resolved to %q", ref, got.User)
		}
	}
}

func TestUserExtraInfoKeepsAbsentFieldsAbsentAndSurfacesUnknownOnes(t *testing.T) {
	h := newHarness(t)
	h.fake.SetExtraInfo(fakewallapop.OtherHash, `{"response_rate": 87, "scoring_stars": 80, "validations": {"level": "basic"}, "badge": "top_seller"}`)
	var got extraInfoOut
	decode(t, h.must("", "user", "extra-info", fakewallapop.OtherHash).stdout, &got)
	if got.ResponseRate != "87" {
		t.Fatalf("numeric response_rate = %q", got.ResponseRate)
	}
	if got.Rating != nil {
		t.Fatalf("missing rating_average must stay absent, got %v", *got.Rating)
	}
	if strings.Contains(string(got.Validations), "email") || strings.Contains(string(got.Validations), "kyc") {
		t.Fatalf("absent validations must not read as false: %s", got.Validations)
	}
	if got.Other["badge"] != "top_seller" {
		t.Fatalf("unknown key lost: %+v", got.Other)
	}
}

func TestUserExtraInfoPretty(t *testing.T) {
	h := newHarness(t)
	out := h.must("", "user", "extra-info", fakewallapop.OtherHash, "--format", "pretty", "--no-color").stdout
	for _, want := range []string{"response rate", "less_than_one_hour", "verified", "98", "4.9"} {
		if !strings.Contains(out, want) {
			t.Fatalf("pretty output lacks %q:\n%s", want, out)
		}
	}
}

func TestUserExtraInfoErrors(t *testing.T) {
	h := newHarness(t)
	if r := h.run("", "user", "extra-info", "zzzzzzzzzzzz"); r.code != 4 {
		t.Fatalf("unknown user exit = %d\n%s", r.code, r.stderr)
	}
	h.fake.SetExtraInfoStatus(fakewallapop.OtherHash, 500)
	if r := h.run("", "user", "extra-info", fakewallapop.OtherHash); r.code != 1 || !strings.Contains(r.stderr, "HTTP 500") {
		t.Fatalf("server failure exit = %d\n%s", r.code, r.stderr)
	}
	if r := h.run("", "user", "extra-info"); r.code == 0 {
		t.Fatal("missing USER must fail")
	}
}

func TestUserExtraInfoRejectsNonObjectBody(t *testing.T) {
	h := newHarness(t)
	h.fake.SetExtraInfo(fakewallapop.OtherHash, `[1,2]`)
	if r := h.run("", "user", "extra-info", fakewallapop.OtherHash); r.code != 7 {
		t.Fatalf("api change exit = %d\n%s", r.code, r.stderr)
	}
}

func TestUserExtraInfoIsPublicEvenWithPausedSession(t *testing.T) {
	h := newHarness(t)
	h.login()
	h.daemon.mu.Lock()
	h.daemon.tokens = map[string]string{}
	h.daemon.pausedUntil = time.Now().Add(time.Hour)
	h.daemon.mu.Unlock()

	var got extraInfoOut
	decode(t, h.must("", "user", "extra-info", fakewallapop.OtherHash).stdout, &got)
	if got.User != fakewallapop.OtherHash {
		t.Fatalf("extra-info = %+v", got)
	}
	reqs := h.fake.RequestsTo("/api/v3/users/" + fakewallapop.OtherHash + "/extra-info")
	if len(reqs) != 1 || reqs[0].Auth != "" {
		t.Fatalf("extra-info sent auth header: %+v", reqs)
	}
}

func TestUserExtraInfoHandlesNaNAndInfWithoutCrash(t *testing.T) {
	h := newHarness(t)
	h.fake.SetExtraInfo(fakewallapop.OtherHash, `{"scoring_stars":"NaN","rating_average":"Inf","response_rate":"fast"}`)
	var got extraInfoOut
	decode(t, h.must("", "user", "extra-info", fakewallapop.OtherHash).stdout, &got)
	if got.ResponseRate != "fast" || got.ScoringStars != nil || got.Rating != nil {
		t.Fatalf("extra-info = %+v", got)
	}
	if got.Other["scoring_stars"] != "NaN" || got.Other["rating_average"] != "Inf" {
		t.Fatalf("non-finite string fields not preserved in Other: %+v", got.Other)
	}
}

func TestUserExtraInfoPreservesNonObjectValidationsAndUnexpectedTypes(t *testing.T) {
	h := newHarness(t)
	h.fake.SetExtraInfo(fakewallapop.OtherHash, `{"validations":["email","mobile"],"response_time":{"min":5}}`)
	var got extraInfoOut
	decode(t, h.must("", "user", "extra-info", fakewallapop.OtherHash).stdout, &got)
	vals, ok := got.Other["validations"].([]any)
	if !ok || len(vals) != 2 || vals[0] != "email" || vals[1] != "mobile" {
		t.Fatalf("non-object validations lost: %+v", got.Other)
	}
	rt, ok := got.Other["response_time"].(map[string]any)
	if !ok || rt["min"] != 5.0 {
		t.Fatalf("unexpected response_time object lost: %+v", got.Other)
	}
}
