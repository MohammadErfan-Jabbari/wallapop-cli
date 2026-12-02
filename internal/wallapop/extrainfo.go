package wallapop

import (
	"context"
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

// UserExtraInfo returns a seller's trust data. The endpoint is public; the
// session is sent too when there is one, as the web client does.
func (c *Client) UserExtraInfo(ctx context.Context, hash string) (ExtraInfo, error) {
	var raw map[string]any
	_, err := c.do(ctx, request{method: http.MethodGet, base: c.APIBase, path: "/api/v3/users/" + url.PathEscape(hash) + "/extra-info", auth: c.Tokens != nil}, &raw)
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
// number), so each field accepts text or number and ignores anything else.
func normalizeExtraInfo(hash string, raw map[string]any) ExtraInfo {
	info := ExtraInfo{User: hash}
	rest := map[string]any{}
	for k, v := range raw {
		switch k {
		case "response_rate":
			info.ResponseRate = looseString(v)
		case "response_time":
			info.ResponseTime = looseString(v)
		case "scoring_stars":
			info.ScoringStars = looseNumber(v)
		case "rating_average":
			info.RatingAverage = looseNumber(v)
		case "activity_level":
			info.ActivityLevel = looseString(v)
		case "validations":
			if m, ok := v.(map[string]any); ok {
				info.Validations = normalizeValidations(m)
			}
		default:
			rest[k] = v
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
	for k, val := range m {
		switch k {
		case "level":
			v.Level = looseString(val)
		case "email":
			v.Email = looseBool(val)
		case "mobile":
			v.Mobile = looseBool(val)
		case "kyc":
			v.KYC = looseBool(val)
		default:
			rest[k] = val
		}
	}
	if len(rest) > 0 {
		v.Other = rest
	}
	return v
}

func looseString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	}
	return ""
}

func looseNumber(v any) *float64 {
	switch x := v.(type) {
	case float64:
		return &x
	case string:
		if f, err := strconv.ParseFloat(x, 64); err == nil {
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
