package authz

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

const issuer = "http://keycloak.test/realms/ai-mcmp"

type idp struct {
	key *rsa.PrivateKey
	srv *httptest.Server
}

func newIDP(t *testing.T) *idp {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	i := &idp{key: key}
	i.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(i.srv.Close)
	return i
}

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func (i *idp) token(t *testing.T, claims map[string]any) string {
	t.Helper()
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, _ := json.Marshal(claims)
	in := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, i.key, crypto.SHA256, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	return in + "." + b64(sig)
}

func claims(roles ...string) map[string]any {
	return map[string]any{
		"iss": issuer, "sub": "u1", "preferred_username": "alice", "aud": "account",
		"exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(),
		"realm_access": map[string]any{"roles": roles},
	}
}

func newGuard(t *testing.T, audience string) (*Guard, *idp) {
	t.Helper()
	p := newIDP(t)
	v, err := NewOIDCVerifier(context.Background(), issuer, p.srv.URL, audience)
	if err != nil {
		t.Fatal(err)
	}
	pol, err := NewPolicy(FileStore{Path: filepath.Join(t.TempDir(), "permissions.json")})
	if err != nil {
		t.Fatal(err)
	}
	return &Guard{
		Mode: ModeJWT, Verifier: v, Policy: pol,
		Public:        []Permission{{Method: "GET", Path: "/v1/status"}},
		Authenticated: []Permission{{Method: "GET", Path: "/v1/me"}},
	}, p
}

func check(t *testing.T, g *Guard, token, method, path string) Decision {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	_, d, _ := g.Check(r)
	return d
}

func TestGuardDecisions(t *testing.T) {
	g, p := newGuard(t, "")
	cases := []struct {
		name, token, method, path string
		want                      Decision
	}{
		{"public route needs no token", "", "GET", "/v1/status", Allow},
		{"no token", "", "GET", "/v1/infra/nodes", Unauthenticated},
		{"garbage token", "abc.def.ghi", "GET", "/v1/infra/nodes", Unauthenticated},
		{"developer reads infra", p.token(t, claims("developer")), "GET", "/v1/infra/nodes", Allow},
		{"developer cannot write infra", p.token(t, claims("developer")), "POST", "/v1/infra/infras/x/node-groups", Forbidden},
		{"developer deploys apps", p.token(t, claims("developer")), "POST", "/v1/app/deployments", Allow},
		{"operator writes infra", p.token(t, claims("operator")), "DELETE", "/v1/infra/infras/x/nodes/n1", Allow},
		{"operator cannot use rbac", p.token(t, claims("operator")), "GET", "/v1/rbac/roles", Forbidden},
		{"admin uses rbac", p.token(t, claims("admin")), "PUT", "/v1/rbac/roles/x/permissions", Allow},
		{"any user reads /v1/me", p.token(t, claims("nobody")), "GET", "/v1/me", Allow},
		{"unknown role is refused", p.token(t, claims("nobody")), "GET", "/v1/infra/nodes", Forbidden},
	}
	for _, c := range cases {
		if got := check(t, g, c.token, c.method, c.path); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func TestTokenChecks(t *testing.T) {
	g, p := newGuard(t, "account")
	expired := claims("admin")
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	wrongIss := claims("admin")
	wrongIss["iss"] = "http://evil.test/realms/x"
	wrongAud := claims("admin")
	wrongAud["aud"] = "other"
	other := newIDP(t) // a different signing key
	for name, tok := range map[string]string{
		"expired":        p.token(t, expired),
		"wrong issuer":   p.token(t, wrongIss),
		"wrong audience": p.token(t, wrongAud),
		"foreign key":    other.token(t, claims("admin")),
	} {
		if got := check(t, g, tok, "GET", "/v1/infra/nodes"); got != Unauthenticated {
			t.Errorf("%s: got %d, want Unauthenticated", name, got)
		}
	}
	if got := check(t, g, p.token(t, claims("admin")), "GET", "/v1/infra/nodes"); got != Allow {
		t.Errorf("valid token: got %d", got)
	}
}

func TestModeOffAllowsEverything(t *testing.T) {
	g := &Guard{Mode: ModeOff}
	if got := check(t, g, "", "DELETE", "/v1/infra/nodes"); got != Allow {
		t.Fatalf("got %d", got)
	}
}

func TestPolicyChangesArePersistedAndProtected(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.json")
	pol, err := NewPolicy(FileStore{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	perms := []Permission{{Method: "GET", Path: "/v1/infra/**"}}
	if err := pol.Set("auditor", perms); err != nil {
		t.Fatal(err)
	}
	if !pol.Allows([]string{"auditor"}, "GET", "/v1/infra/nodes") || pol.Allows([]string{"auditor"}, "POST", "/v1/infra/nodes") {
		t.Fatal("auditor should only read infra")
	}
	again, err := NewPolicy(FileStore{Path: path}) // a restart reads the saved file
	if err != nil || !again.Allows([]string{"auditor"}, "GET", "/v1/infra/nodes") {
		t.Fatalf("not persisted: %v", err)
	}
	if err := pol.Set(AdminRole, nil); !errors.Is(err, ErrRoleProtected) {
		t.Errorf("admin edit: %v", err)
	}
	if err := pol.Delete(AdminRole); !errors.Is(err, ErrRoleProtected) {
		t.Errorf("admin delete: %v", err)
	}
	if err := pol.Delete("missing"); !errors.Is(err, ErrRoleNotFound) {
		t.Errorf("delete missing: %v", err)
	}
	if err := pol.Delete("auditor"); err != nil || pol.Allows([]string{"auditor"}, "GET", "/v1/infra/nodes") {
		t.Errorf("delete: %v", err)
	}
}

func TestPermissionValidation(t *testing.T) {
	pol, err := NewPolicy(FileStore{Path: filepath.Join(t.TempDir(), "p.json")})
	if err != nil {
		t.Fatal(err)
	}
	for name, perms := range map[string][]Permission{
		"lower-case method": {{Method: "get", Path: "/v1/x"}},
		"outside /v1":       {{Method: "GET", Path: "/admin"}},
		"** in the middle":  {{Method: "GET", Path: "/v1/**/x"}},
	} {
		if err := pol.Set("r", perms); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
	if err := pol.Set("bad name", nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("role name: %v", err)
	}
}

func TestFailedSaveKeepsThePolicy(t *testing.T) {
	dir := t.TempDir()
	pol, err := NewPolicy(FileStore{Path: filepath.Join(dir, "sub", "p.json")})
	if err != nil {
		t.Fatal(err)
	}
	pol.store = FileStore{Path: filepath.Join(dir, "sub", "p.json", "x")} // its parent is a file: saving fails
	if err := pol.Set("r", nil); err == nil {
		t.Fatal("expected a save error")
	}
	if _, err := pol.Permissions("r"); !errors.Is(err, ErrRoleNotFound) {
		t.Fatal("a failed save must not change the running policy")
	}
}
