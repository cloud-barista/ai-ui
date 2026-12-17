package keycloak

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func newTestServer(t *testing.T, tokens *atomic.Int32) *Client {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/r/protocol/openid-connect/token", func(w http.ResponseWriter, r *http.Request) {
		tokens.Add(1)
		if err := r.ParseForm(); err != nil || r.Form.Get("client_secret") != "s3" || r.Form.Get("grant_type") != "client_credentials" {
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "tok", "expires_in": 300})
	})
	auth := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer tok" {
				http.Error(w, "", http.StatusUnauthorized)
				return
			}
			h(w, r)
		}
	}
	mux.HandleFunc("GET /admin/realms/r/users", auth(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"1","username":"dana"},{"id":"2","username":"service-account-ai-api"}]`))
	}))
	mux.HandleFunc("GET /admin/realms/r/roles/missing", auth(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "", http.StatusNotFound)
	}))
	mux.HandleFunc("POST /admin/realms/r/roles", auth(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "", http.StatusConflict)
	}))
	mux.HandleFunc("GET /admin/realms/r/admin-events", auth(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"time":5,"operationType":"CREATE","resourceType":"REALM_ROLE","resourcePath":"roles/x","authDetails":{"userId":"u1","ipAddress":"10.0.0.1"}}]`))
	}))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return New(s.URL, "r", "ai-api", "s3", 5*time.Second)
}

func TestClient(t *testing.T) {
	var tokens atomic.Int32
	c := newTestServer(t, &tokens)
	ctx := context.Background()

	users, err := c.Users(ctx, "", 0, 10)
	if err != nil || len(users) != 1 || users[0].Username != "dana" {
		t.Fatalf("service accounts must be left out: %v %+v", err, users)
	}
	if _, err := c.Role(ctx, "missing"); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	if err := c.CreateRole(ctx, "x", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("409: %v", err)
	}
	ev, err := c.Events(ctx, "admin", 0, 10)
	if err != nil || len(ev) != 1 || ev[0].Type != "CREATE" || ev[0].UserID != "u1" || ev[0].Resource != "REALM_ROLE roles/x" {
		t.Errorf("admin events: %v %+v", err, ev)
	}
	if got := tokens.Load(); got != 1 {
		t.Errorf("the service account token must be cached, signed in %d times", got)
	}
}

func TestWrongSecret(t *testing.T) {
	var tokens atomic.Int32
	c := newTestServer(t, &tokens)
	c.secret = "wrong"
	if _, err := c.Users(context.Background(), "", 0, 10); err == nil {
		t.Fatal("a refused sign-in must be an error")
	}
}
