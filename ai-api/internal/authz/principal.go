// Package authz verifies Keycloak access tokens and decides, from the roles
// in the token and a role-to-permission policy, whether a request may pass
// (TM-AI-MCMP-02 4-1).
package authz

import "context"

// Principal is the caller identified by a verified access token.
type Principal struct {
	Subject  string
	Username string
	Roles    []string
}

type principalKey struct{}

// WithPrincipal returns a context that carries p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the caller stored by the guard; ok is false when the
// request was not authenticated (auth mode off, or a public route).
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
