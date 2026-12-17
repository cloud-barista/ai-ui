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
	"ai-api/internal/keycloak"
	"ai-api/internal/mock"
)

// fakeKC is an in-memory Keycloak realm.
type fakeKC struct {
	roles      map[string]keycloak.Role
	users      map[string]keycloak.User
	assigned   map[string][]string
	failRemove bool
}

func newFakeKC() *fakeKC {
	k := &fakeKC{roles: map[string]keycloak.Role{}, users: map[string]keycloak.User{}, assigned: map[string][]string{}}
	for _, n := range []string{"admin", "operator", "developer", "offline_access"} {
		k.roles[n] = keycloak.Role{ID: "id-" + n, Name: n}
	}
	k.users["u-dana"] = keycloak.User{ID: "u-dana", Username: "dana", Enabled: true}
	k.users["u-root"] = keycloak.User{ID: "u-root", Username: "root", Enabled: true}
	k.assigned["u-dana"] = []string{"developer", "offline_access"}
	k.assigned["u-root"] = []string{"admin"}
	return k
}

func (k *fakeKC) Roles(context.Context) ([]keycloak.Role, error) {
	var out []keycloak.Role
	for _, r := range k.roles {
		out = append(out, r)
	}
	return out, nil
}
func (k *fakeKC) Role(_ context.Context, n string) (keycloak.Role, error) {
	r, ok := k.roles[n]
	if !ok {
		return r, keycloak.ErrNotFound
	}
	return r, nil
}
func (k *fakeKC) CreateRole(_ context.Context, n, d string) error {
	if _, ok := k.roles[n]; ok {
		return keycloak.ErrConflict
	}
	k.roles[n] = keycloak.Role{ID: "id-" + n, Name: n, Description: d}
	return nil
}
func (k *fakeKC) UpdateRole(_ context.Context, n, d string) error {
	r, ok := k.roles[n]
	if !ok {
		return keycloak.ErrNotFound
	}
	r.Description = d
	k.roles[n] = r
	return nil
}
func (k *fakeKC) DeleteRole(_ context.Context, n string) error {
	if _, ok := k.roles[n]; !ok {
		return keycloak.ErrNotFound
	}
	delete(k.roles, n)
	return nil
}
func (k *fakeKC) Users(_ context.Context, search string, first, max int) ([]keycloak.User, error) {
	var out []keycloak.User
	for _, id := range []string{"u-dana", "u-root"} {
		if u := k.users[id]; strings.Contains(u.Username, search) {
			out = append(out, u)
		}
	}
	return out, nil
}
func (k *fakeKC) User(_ context.Context, id string) (keycloak.User, error) {
	u, ok := k.users[id]
	if !ok {
		return u, keycloak.ErrNotFound
	}
	return u, nil
}
func (k *fakeKC) UserRoles(_ context.Context, id string) ([]keycloak.Role, error) {
	var out []keycloak.Role
	for _, n := range k.assigned[id] {
		out = append(out, k.roles[n])
	}
	return out, nil
}
func (k *fakeKC) AddUserRoles(_ context.Context, id string, rs []keycloak.Role) error {
	for _, r := range rs {
		k.assigned[id] = append(k.assigned[id], r.Name)
	}
	return nil
}
func (k *fakeKC) RemoveUserRoles(_ context.Context, id string, rs []keycloak.Role) error {
	if k.failRemove { // fail once, so the rollback itself can succeed
		k.failRemove = false
		return errors.New("boom")
	}
	for _, r := range rs {
		k.assigned[id] = slices.DeleteFunc(k.assigned[id], func(n string) bool { return n == r.Name })
	}
	return nil
}
func (k *fakeKC) Events(_ context.Context, kind string, _, _ int) ([]keycloak.Event, error) {
	return []keycloak.Event{{Time: 1, Kind: kind, Type: "CREATE"}, {Time: 2, Kind: kind, Type: "UPDATE"}}, nil
}

func newRBAC(t *testing.T) (*httptest.Server, *fakeKC, *authz.Policy) {
	t.Helper()
	w, err := mock.Load(fixtures.FS(), "gpu-vm")
	if err != nil {
		t.Fatal(err)
	}
	pol, err := authz.NewPolicy(authz.FileStore{Path: filepath.Join(t.TempDir(), "p.json")})
	if err != nil {
		t.Fatal(err)
	}
	kc := newFakeKC()
	sim := mock.NewSim(w, 0.001)
	srv := &api.Server{Infra: sim.Infra(), App: sim.App(), NS: "gpu-vm", Mode: "mock", Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Policy: pol, Directory: kc,
		Guard: &authz.Guard{Mode: authz.ModeJWT, Policy: pol, Verifier: tokenVerifier{
			"adm": {Subject: "u-root", Username: "root", Roles: []string{"admin"}},
			"op":  {Subject: "u-op", Username: "olga", Roles: []string{"operator"}},
		}}}
	s := httptest.NewServer(srv.Handler())
	t.Cleanup(s.Close)
	return s, kc, pol
}

func send(t *testing.T, s *httptest.Server, method, path, token, body string) (int, env) {
	t.Helper()
	req, _ := http.NewRequest(method, s.URL+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e env
	if err := json.NewDecoder(resp.Body).Decode(&e); err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	return resp.StatusCode, e
}

func TestRBACIsAdminOnly(t *testing.T) {
	s, _, _ := newRBAC(t)
	if code, _ := send(t, s, "GET", "/v1/rbac/roles", "op", ""); code != 403 {
		t.Errorf("operator: %d", code)
	}
	if code, _ := send(t, s, "GET", "/v1/rbac/roles", "adm", ""); code != 200 {
		t.Errorf("admin: %d", code)
	}
}

func TestRoleLifecycle(t *testing.T) {
	s, kc, pol := newRBAC(t)
	code, _ := send(t, s, "POST", "/v1/rbac/roles", "adm",
		`{"name":"auditor","description":"read only","permissions":[{"method":"GET","path":"/v1/infra/**"}]}`)
	if code != 201 || !pol.Allows([]string{"auditor"}, "GET", "/v1/infra/nodes") || kc.roles["auditor"].Description != "read only" {
		t.Fatalf("create: %d", code)
	}
	if code, _ := send(t, s, "POST", "/v1/rbac/roles", "adm", `{"name":"auditor"}`); code != 409 {
		t.Errorf("duplicate: %d", code)
	}
	if code, _ := send(t, s, "POST", "/v1/rbac/roles", "adm", `{"name":"x","permissions":[{"method":"GET","path":"/nope"}]}`); code != 400 {
		t.Errorf("invalid permission: %d", code)
	}
	if _, ok := kc.roles["x"]; ok {
		t.Error("an invalid role must not reach Keycloak")
	}
	code, _ = send(t, s, "PUT", "/v1/rbac/roles/auditor", "adm", `{"permissions":[{"method":"GET","path":"/v1/app/**"}]}`)
	if code != 200 || pol.Allows([]string{"auditor"}, "GET", "/v1/infra/nodes") || !pol.Allows([]string{"auditor"}, "GET", "/v1/app/models") {
		t.Errorf("update: %d", code)
	}
	if code, _ := send(t, s, "PUT", "/v1/rbac/roles/admin", "adm", `{"permissions":[]}`); code != 409 {
		t.Errorf("admin edit: %d", code)
	}
	if code, _ := send(t, s, "DELETE", "/v1/rbac/roles/admin", "adm", ""); code != 409 {
		t.Errorf("admin delete: %d", code)
	}
	if code, _ := send(t, s, "DELETE", "/v1/rbac/roles/auditor", "adm", ""); code != 200 {
		t.Errorf("delete: %d", code)
	}
	if _, ok := kc.roles["auditor"]; ok {
		t.Error("role must be gone from Keycloak")
	}
	if code, _ := send(t, s, "GET", "/v1/rbac/roles/auditor", "adm", ""); code != 404 {
		t.Errorf("after delete: %d", code)
	}
}

func TestRoleListHidesKeycloakOwnRoles(t *testing.T) {
	s, _, _ := newRBAC(t)
	_, e := send(t, s, "GET", "/v1/rbac/roles", "adm", "")
	if strings.Contains(string(e.Data), "offline_access") {
		t.Errorf("Keycloak's own roles must not be listed: %s", e.Data)
	}
}

func TestUserRoleAssignment(t *testing.T) {
	s, kc, _ := newRBAC(t)
	_, e := send(t, s, "GET", "/v1/rbac/users", "adm", "")
	var users []struct {
		Username string   `json:"username"`
		Roles    []string `json:"roles"`
	}
	if err := json.Unmarshal(e.Data, &users); err != nil || len(users) != 2 || strings.Join(users[0].Roles, ",") != "developer" {
		t.Fatalf("users: %v %s", err, e.Data)
	}
	code, _ := send(t, s, "PUT", "/v1/rbac/users/u-dana/roles", "adm", `{"roles":["operator"]}`)
	if code != 200 || !slices.Contains(kc.assigned["u-dana"], "operator") || slices.Contains(kc.assigned["u-dana"], "developer") {
		t.Errorf("assign: %d %v", code, kc.assigned["u-dana"])
	}
	if !slices.Contains(kc.assigned["u-dana"], "offline_access") {
		t.Error("roles the portal does not manage must stay untouched")
	}
	if code, _ := send(t, s, "PUT", "/v1/rbac/users/u-dana/roles", "adm", `{"roles":["nope"]}`); code != 400 {
		t.Errorf("unknown role: %d", code)
	}
	if code, _ := send(t, s, "PUT", "/v1/rbac/users/u-root/roles", "adm", `{"roles":["operator"]}`); code != 409 {
		t.Errorf("an admin must not remove their own admin role: %d", code)
	}
	if code, _ := send(t, s, "PUT", "/v1/rbac/users/ghost/roles", "adm", `{"roles":[]}`); code != 404 {
		t.Errorf("unknown user: %d", code)
	}
}

func TestAssignmentRollsBack(t *testing.T) {
	s, kc, _ := newRBAC(t)
	kc.failRemove = true
	code, _ := send(t, s, "PUT", "/v1/rbac/users/u-dana/roles", "adm", `{"roles":["operator"]}`)
	if code != 500 && code != 502 {
		t.Errorf("code %d", code)
	}
	if slices.Contains(kc.assigned["u-dana"], "operator") {
		t.Errorf("the added role must be taken back: %v", kc.assigned["u-dana"])
	}
}

func TestAuditPaging(t *testing.T) {
	s, _, _ := newRBAC(t)
	_, e := send(t, s, "GET", "/v1/rbac/audit?kind=admin&max=1", "adm", "")
	var events []keycloak.Event
	if err := json.Unmarshal(e.Data, &events); err != nil || len(events) != 1 || e.Meta["hasNext"] != true {
		t.Errorf("paging: %v %s %v", err, e.Data, e.Meta)
	}
	if code, _ := send(t, s, "GET", "/v1/rbac/audit?kind=other", "adm", ""); code != 400 {
		t.Errorf("kind: %d", code)
	}
}

func TestRBACNotEnabled(t *testing.T) {
	s, _ := newServer(t, false)
	if code, _, _ := do(t, s, "GET", "/v1/rbac/roles", ""); code != 501 {
		t.Errorf("got %d", code)
	}
}
