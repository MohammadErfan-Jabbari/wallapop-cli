package wallapop

import (
	"context"
	"math"
	"net/http"
	"net/url"
	"strconv"
)

// ExtraInfo is a seller's trust data from GET /api/v3/users/{hash}/extra-info:
// how fast they answer, how they score, which account checks they passed. A
// field Wallapop did not send stays absent (nil pointer, empty string) rather
// than reading as zero or false: a missing check is not a failed check.
type ExtraInfo struct {
	User          string      `json:"user"`
	ResponseRate  string      `json:"response_rate,omitempty"`
	ResponseTime  string      `json:"response_time,omitempty"`
	ScoringStars  *float64    `json:"scoring_stars,omitempty"`
	RatingAverage *float64    `json:"rating_average,omitempty"`
	Validations   Validations `json:"validations"`
	ActivityLevel string      `json:"activity_level,omitempty"`
	// Other carries top-level keys this cli does not know yet, untouched.
	Other map[string]any `json:"other,omitempty"`
}

// Validations are the account checks a seller passed.
type Validations struct {
	Level  string `json:"level,omitempty"`
	Email  *bool  `json:"email,omitempty"`
	Mobile *bool  `json:"mobile,omitempty"`
	KYC    *bool  `json:"kyc,omitempty"`
	// Other carries validation keys this cli does not know yet, untouched.
	Other map[string]any `json:"other,omitempty"`
}

// UserExtraInfo returns a seller's trust data. The endpoint is public and sends
// no session credentials, matching User, UserItemsPage, and UserReviews.
func (c *Client) UserExtraInfo(ctx context.Context, hash string) (ExtraInfo, error) {
	var raw map[string]any
	_, err := c.do(ctx, request{method: http.MethodGet, base: c.APIBase, path: "/api/v3/users/" + url.PathEscape(hash) + "/extra-info", auth: false}, &raw)
	if err != nil {
		return ExtraInfo{}, err
	}
	if raw == nil {
		return ExtraInfo{}, &Error{Kind: KindAPIChanged, Endpoint: "GET /api/v3/users/{hash}/extra-info", Msg: "extra-info came back without an object the cli can read"}
	}
	return normalizeExtraInfo(hash, raw), nil
}

// normalizeExtraInfo maps the loosely typed payload to ExtraInfo. Wallapop's
// unofficial API has changed value types before (a rate as text, then as a
// number), so each field accepts text or number and keeps unexpected types in
// Other instead of dropping them.
func normalizeExtraInfo(hash string, raw map[string]any) ExtraInfo {
	info := ExtraInfo{User: hash}
	rest := map[string]any{}
	keepUnexpected := func(k string, v any) {
		if v != nil && !isNonFiniteFloat(v) {
			rest[k] = v
		}
	}
	for k, v := range raw {
		switch k {
		case "response_rate":
			if s, ok := looseString(v); ok {
				info.ResponseRate = s
			} else {
				keepUnexpected(k, v)
			}
		case "response_time":
			if s, ok := looseString(v); ok {
				info.ResponseTime = s
			} else {
				keepUnexpected(k, v)
			}
		case "scoring_stars":
			if f := looseNumber(v); f != nil {
				info.ScoringStars = f
			} else {
				keepUnexpected(k, v)
			}
		case "rating_average":
			if f := looseNumber(v); f != nil {
				info.RatingAverage = f
			} else {
				keepUnexpected(k, v)
			}
		case "activity_level":
			if s, ok := looseString(v); ok {
				info.ActivityLevel = s
			} else {
				keepUnexpected(k, v)
			}
		case "validations":
			if m, ok := v.(map[string]any); ok {
				info.Validations = normalizeValidations(m)
			} else {
				keepUnexpected(k, v)
			}
		default:
			if !isNonFiniteFloat(v) {
				rest[k] = v
			}
		}
	}
	if len(rest) > 0 {
		info.Other = rest
	}
	return info
}

func normalizeValidations(m map[string]any) Validations {
	var v Validations
	rest := map[string]any{}
	keepUnexpected := func(k string, val any) {
		if val != nil && !isNonFiniteFloat(val) {
			rest[k] = val
		}
	}
	for k, val := range m {
		switch k {
		case "level":
			if s, ok := looseString(val); ok {
				v.Level = s
			} else {
				keepUnexpected(k, val)
			}
		case "email":
			if b := looseBool(val); b != nil {
				v.Email = b
			} else {
				keepUnexpected(k, val)
			}
		case "mobile":
			if b := looseBool(val); b != nil {
				v.Mobile = b
			} else {
				keepUnexpected(k, val)
			}
		case "kyc":
			if b := looseBool(val); b != nil {
				v.KYC = b
			} else {
				keepUnexpected(k, val)
			}
		default:
			if !isNonFiniteFloat(val) {
				rest[k] = val
			}
		}
	}
	if len(rest) > 0 {
		v.Other = rest
	}
	return v
}

func isNonFiniteFloat(v any) bool {
	f, ok := v.(float64)
	return ok && (math.IsNaN(f) || math.IsInf(f, 0))
}

func looseString(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return "", false
		}
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}

func looseNumber(v any) *float64 {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return nil
		}
		return &x
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return &f
		}
	}
	return nil
}

func looseBool(v any) *bool {
	if b, ok := v.(bool); ok {
		return &b
	}
	return nil
}
