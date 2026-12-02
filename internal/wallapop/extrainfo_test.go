package wallapop

import "testing"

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
