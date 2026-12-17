package authz

import (
	"errors"
	"net/http"
	"strings"
)

// Mode selects whether requests are checked.
type Mode string

const (
	// ModeOff lets every request through (local development, mock demos).
	ModeOff Mode = "off"
	// ModeJWT requires a valid Keycloak access token and a role that allows
	// the route.
	ModeJWT Mode = "jwt"
)

// Decision is the outcome of Guard.Check.
type Decision int

const (
	Allow Decision = iota
	// Unauthenticated: no token, or the token is invalid (401).
	Unauthenticated
	// Forbidden: valid token, but no role allows the route (403).
	Forbidden
)

// Guard decides for each request. Public routes need no token; the
// authenticated routes need a valid token but no particular role.
type Guard struct {
	Mode          Mode
	Verifier      Verifier
	Policy        *Policy
	Public        []Permission
	Authenticated []Permission
}

// Check returns the decision and, when the request carries a valid token,
// the caller. The error explains an Unauthenticated decision for logging; it
// must not be sent to the client, and the token must never be logged.
func (g *Guard) Check(r *http.Request) (Principal, Decision, error) {
	if g.Mode == ModeOff {
		return Principal{}, Allow, nil
	}
	if matchesAny(g.Public, r.Method, r.URL.Path) {
		return Principal{}, Allow, nil
	}
	raw, ok := bearer(r)
	if !ok {
		return Principal{}, Unauthenticated, errors.New("no bearer token")
	}
	p, err := g.Verifier.Verify(r.Context(), raw)
	if err != nil {
		return Principal{}, Unauthenticated, err
	}
	if matchesAny(g.Authenticated, r.Method, r.URL.Path) || g.Policy.Allows(p.Roles, r.Method, r.URL.Path) {
		return p, Allow, nil
	}
	return p, Forbidden, nil
}

func matchesAny(perms []Permission, method, path string) bool {
	for _, perm := range perms {
		if perm.matches(method, path) {
			return true
		}
	}
	return false
}

func bearer(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(token) == "" {
		return "", false
	}
	return strings.TrimSpace(token), true
}
