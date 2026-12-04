package cli

import (
	"context"
	"time"

	"github.com/Microck/wallapop-cli/internal/wallapop"
)

// tokenMargin is how close to its exp a bearer token counts as expired. It is
// the margin wallapop.Session keeps for tokens it mints itself.
const tokenMargin = 30 * time.Second

// nearExpiry reports whether the token's exp is known and less than tokenMargin
// away. A token with no readable exp is never near expiry: Galleton v0.1.1
// stores no expiry for Wallapop's token, so only the JWT can say (issue #21).
func nearExpiry(tok string) bool {
	exp := wallapop.TokenExpiry(tok)
	return !exp.IsZero() && time.Until(exp) < tokenMargin
}

// accessToken returns Galleton's bearer token. Galleton serves a token it
// holds without an expiry whenever a renewal is put off, so an expired one
// can come back. When the JWT says so, accessToken forces a renewal first.
func (s *managedSession) accessToken(ctx context.Context) (string, error) {
	tok, err := s.bearer(ctx)
	if err != nil || !nearExpiry(tok) {
		return tok, err
	}
	if _, err := s.client.Refresh(ctx, s.id); err != nil {
		return "", managedError(err)
	}
	return s.renewed(ctx)
}

// renewed fetches the bearer token after a forced renewal and fails when it
// is still expired, rather than hand out a token Wallapop will refuse.
func (s *managedSession) renewed(ctx context.Context) (string, error) {
	tok, err := s.bearer(ctx)
	if err == nil && nearExpiry(tok) {
		return "", &wallapop.Error{Kind: wallapop.KindAuth, Msg: "Galleton's session renewal did not produce a fresh access token. Run `wallapop auth refresh`, and check `wallapop auth service status` if it happens again"}
	}
	return tok, err
}
