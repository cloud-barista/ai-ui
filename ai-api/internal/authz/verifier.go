package authz

import (
	"context"
	"errors"
	"fmt"

	"github.com/coreos/go-oidc/v3/oidc"
)

// ErrInvalidToken is returned for any token that fails verification. The
// cause is not exposed to callers, only logged by the guard's owner.
var ErrInvalidToken = errors.New("invalid access token")

// Verifier turns a raw bearer token into a Principal.
type Verifier interface {
	Verify(ctx context.Context, rawToken string) (Principal, error)
}

// OIDCVerifier checks the signature (keys fetched from the JWKS URL), the
// issuer, the audience (when configured) and the expiry.
type OIDCVerifier struct {
	v *oidc.IDTokenVerifier
}

// NewOIDCVerifier builds a verifier. issuer is the exact "iss" the tokens
// carry (the address users reach Keycloak on). jwksURL may differ from it,
// e.g. the in-network address of Keycloak. audience may be empty to skip the
// audience check. ctx must outlive the verifier: it drives the key refresh.
func NewOIDCVerifier(ctx context.Context, issuer, jwksURL, audience string) (*OIDCVerifier, error) {
	if issuer == "" || jwksURL == "" {
		return nil, errors.New("issuer and JWKS URL are required")
	}
	keys := oidc.NewRemoteKeySet(ctx, jwksURL)
	cfg := &oidc.Config{
		ClientID:             audience,
		SkipClientIDCheck:    audience == "",
		SupportedSigningAlgs: []string{oidc.RS256},
	}
	return &OIDCVerifier{v: oidc.NewVerifier(issuer, keys, cfg)}, nil
}

// Verify implements Verifier.
func (o *OIDCVerifier) Verify(ctx context.Context, raw string) (Principal, error) {
	tok, err := o.v.Verify(ctx, raw)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	var claims struct {
		Username    string `json:"preferred_username"`
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if err := tok.Claims(&claims); err != nil {
		return Principal{}, fmt.Errorf("%w: read claims: %v", ErrInvalidToken, err)
	}
	return Principal{Subject: tok.Subject, Username: claims.Username, Roles: claims.RealmAccess.Roles}, nil
}
