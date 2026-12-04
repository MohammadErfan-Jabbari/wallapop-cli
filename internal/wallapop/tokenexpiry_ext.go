package wallapop

import "time"

// TokenExpiry reads exp from an access token's JWT claims, zero when the token
// is not a JWT or carries no exp. It does not verify the token.
func TokenExpiry(tok string) time.Time { return jwtExpiry(tok) }
