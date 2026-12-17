package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"ai-api/internal/api"
	"ai-api/internal/authz"
	"ai-api/internal/fixtures"
	"ai-api/internal/mock"
)

// tokenVerifier accepts a fixed set of tokens; the signature checks are
// tested in package authz.
type tokenVerifier map[string]authz.Principal

func (v tokenVerifier) Verify(_ context.Context, raw string) (authz.Principal, error) {
	if p, ok := v[raw]; ok {
		return p, nil
	}
	return authz.Principal{}, errors.New("unknown token")
}

func newGuarded(t *testing.T) *httptest.Server {
	t.Helper()
	w, err := mock.Load(fixtures.FS(), "gpu-vm")
	if err != nil {
		t.Fatal(err)
	}
	sim := mock.NewSim(w, 0.001)
	pol, err := authz.NewPolicy(authz.FileStore{Path: filepath.Join(t.TempDir(), "p.json")})
	if err != nil {
		t.Fatal(err)
	}
	srv := &api.Server{Infra: sim.Infra(), App: sim.App(), NS: "gpu-vm", Mode: "mock", Actions: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Policy: pol,
		Guard: &authz.Guard{
			Mode: authz.ModeJWT, Policy: pol,
			Verifier: tokenVerifier{
				"dev": {Subject: "u1", Username: "dana", Roles: []string{"developer"}},
				"adm": {Subject: "u2", Username: "root", Roles: []string{"admin"}},
			},
			Public:        []authz.Permission{{Method: "GET", Path: "/v1/status"}},
			Authenticated: []authz.Permission{{Method: "GET", Path: "/v1/me"}},
		}}
	s := httptest.NewServer(srv.Handler())
	t.Cleanup(s.Close)
	return s
}

func do(t *testing.T, s *httptest.Server, method, path, token string) (int, env, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, s.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e env
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatalf("%s %s: not an envelope: %v", method, path, err)
	}
	return resp.StatusCode, e, resp.Header
}

func TestAuthAnswers(t *testing.T) {
	s := newGuarded(t)

	if code, _, _ := do(t, s, "GET", "/v1/status", ""); code != 200 {
		t.Errorf("status must stay public (the container health check), got %d", code)
	}

	code, e, h := do(t, s, "GET", "/v1/infra/nodes", "")
	if code != 401 || e.Error == nil || e.Error.Code != "UNAUTHENTICATED" || h.Get("WWW-Authenticate") != "Bearer" {
		t.Errorf("no token: %d %+v %v", code, e.Error, h)
	}
	if code, _, _ := do(t, s, "GET", "/v1/infra/nodes", "bogus"); code != 401 {
		t.Errorf("bad token: %d", code)
	}

	code, e, _ = do(t, s, "POST", "/v1/infra/infras/x/node-groups", "dev")
	if code != 403 || e.Error == nil || e.Error.Code != "FORBIDDEN" {
		t.Errorf("developer writing infra: %d %+v", code, e.Error)
	}
	if code, _, _ := do(t, s, "GET", "/v1/infra/nodes", "dev"); code != 200 {
		t.Errorf("developer reading infra: %d", code)
	}

	code, e, _ = do(t, s, "GET", "/v1/me", "dev")
	var me struct {
		Username    string             `json:"username"`
		Roles       []string           `json:"roles"`
		Permissions []authz.Permission `json:"permissions"`
	}
	if code != 200 {
		t.Fatalf("me: %d", code)
	}
	if err := json.Unmarshal(e.Data, &me); err != nil || me.Username != "dana" || strings.Join(me.Roles, ",") != "developer" ||
		!slices.Contains(me.Permissions, authz.Permission{Method: "GET", Path: "/v1/infra/**"}) {
		t.Errorf("me: %v %+v", err, me)
	}
}

func TestMeWithAuthOff(t *testing.T) {
	s, _ := newServer(t, false)
	if code, _, _ := do(t, s, "GET", "/v1/me", ""); code != 404 {
		t.Errorf("auth off: got %d", code)
	}
}
