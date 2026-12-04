package oauth

import (
	"context"

	"github.com/devforth/exceptic/internal/storage/store"
)

// grantKey holds the grant Protect checked, for the handlers behind it.
type grantKey struct{}

// GrantOf returns the grant a request behind Protect was authenticated with.
func GrantOf(ctx context.Context) (store.Grant, bool) {
	grant, ok := ctx.Value(grantKey{}).(store.Grant)

	return grant, ok
}
