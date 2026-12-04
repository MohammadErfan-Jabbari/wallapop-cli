package cli

import (
	"context"
	"errors"

	"github.com/Microck/wallapop-cli/internal/wallapop"
)

// checkSession makes one authenticated call and reports whether Wallapop
// accepts the session. Only an auth-kind error means it does not; any other
// error, such as a pause, a block or a network failure, decides nothing and
// is returned so it keeps its own exit code (issue #21).
func checkSession(ctx context.Context, c *wallapop.Client) (*bool, error) {
	_, err := c.Me(ctx)
	var we *wallapop.Error
	if err != nil && !(errors.As(err, &we) && we.Kind == wallapop.KindAuth) {
		return nil, err
	}
	valid := err == nil
	return &valid, nil
}
