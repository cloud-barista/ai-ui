package auth

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"ai-web/internal/upstream"
)

const issuer = "http://keycloak.test/realms/ai-mcmp"

func b64(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

// fakeKeycloak serves the realm discovery, the keys and the token endpoint,
// and remembers what the authorization request asked for.
type fakeKeycloak struct {
	t   *testing.T
	key *rsa.PrivateKey
	srv *httptest.Server

	mu          sync.Mutex
	challenge   string
	nonce       string
	refreshFail bool
	refreshes   int
	badNonce    bool
}

func newFakeKeycloak(t *testing.T) *fakeKeycloak {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	k := &fakeKeycloak{t: t, key: key}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/protocol/openid-connect/auth",
			"token_endpoint": k.srv.URL + "/token", "jwks_uri": k.srv.URL + "/jwks",
			"end_session_endpoint":                  issuer + "/protocol/openid-connect/logout",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/jwks", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kty": "RSA", "alg": "RS256", "use": "sig", "kid": "k1",
			"n": b64(key.N.Bytes()), "e": b64(big.NewInt(int64(key.E)).Bytes())}}})
	})
	mux.HandleFunc("POST /token", k.token)
	k.srv = httptest.NewServer(mux)
	t.Cleanup(k.srv.Close)
	return k
}

func (k *fakeKeycloak) sign(claims map[string]any) string {
	head, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT", "kid": "k1"})
	body, _ := json.Marshal(claims)
	in := b64(head) + "." + b64(body)
	sum := sha256.Sum256([]byte(in))
	sig, err := rsa.SignPKCS1v15(rand.Reader, k.key, crypto.SHA256, sum[:])
	if err != nil {
		k.t.Fatal(err)
	}
	return in + "." + b64(sig)
}

func (k *fakeKeycloak) tokens(roles ...string) map[string]any {
	now := time.Now()
	access := k.sign(map[string]any{"iss": issuer, "sub": "u1", "exp": now.Add(5 * time.Minute).Unix(),
		"realm_access": map[string]any{"roles": roles}})
	nonce := k.nonce
	if k.badNonce {
		nonce = "other"
	}
	id := k.sign(map[string]any{"iss": issuer, "sub": "u1", "aud": "portal", "preferred_username": "alice",
		"nonce": nonce, "exp": now.Add(5 * time.Minute).Unix(), "iat": now.Unix()})
	return map[string]any{"access_token": access, "id_token": id, "refresh_token": "r1", "token_type": "Bearer", "expires_in": 300}
}

func (k *fakeKeycloak) token(w http.ResponseWriter, r *http.Request) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := r.ParseForm(); err != nil {
		k.t.Error(err)
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.Form.Get("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if r.Form.Get("code") != "good" || b64(sum[:]) != k.challenge {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(k.tokens("admin"))
	case "refresh_token":
		k.refreshes++
		if k.refreshFail || r.Form.Get("refresh_token") != "r1" {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(k.tokens("operator"))
	default:
		http.Error(w, "", http.StatusBadRequest)
	}
}

func newService(t *testing.T, k *fakeKeycloak) *Service {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	s, err := New(ctx, Config{Issuer: issuer, DiscoveryURL: k.srv.URL, ClientID: "portal", PublicURL: "http://portal.test:8080"},
		slog.New(slog.NewTextHandler(testWriter{t}, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// startLogin plays the browser's first step and returns the state and the
// login cookie; the fake Keycloak notes the challenge and nonce.
func startLogin(t *testing.T, s *Service, k *fakeKeycloak, next string) (state string, cookie *http.Cookie) {
	t.Helper()
	rec := httptest.NewRecorder()
	s.Login(rec, httptest.NewRequest("GET", "/auth/login?next="+url.QueryEscape(next), nil))
	if rec.Code != http.StatusFound {
		t.Fatalf("login: %d", rec.Code)
	}
	loc, err := url.Parse(rec.Header().Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	q := loc.Query()
	if !strings.HasPrefix(loc.String(), issuer+"/protocol/openid-connect/auth") || q.Get("code_challenge_method") != "S256" ||
		q.Get("client_id") != "portal" || q.Get("redirect_uri") != "http://portal.test:8080/auth/callback" {
		t.Fatalf("authorization request: %s", loc)
	}
	k.mu.Lock()
	k.challenge, k.nonce = q.Get("code_challenge"), q.Get("nonce")
	k.mu.Unlock()
	for _, c := range rec.Result().Cookies() {
		if c.Name == loginCookie {
			if !c.HttpOnly {
				t.Error("login cookie must be httpOnly")
			}
			return q.Get("state"), c
		}
	}
	t.Fatal("no login cookie")
	return "", nil
}

func callback(s *Service, state, code string, c *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", "/auth/callback?code="+code+"&state="+url.QueryEscape(state), nil)
	if c != nil {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.Callback(rec, req)
	return rec
}

func sessionCookie(rec *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookie && c.MaxAge >= 0 {
			return c
		}
	}
	return nil
}

func TestSignInRefreshAndSignOut(t *testing.T) {
	k := newFakeKeycloak(t)
	s := newService(t, k)

	state, lc := startLogin(t, s, k, "/rbac")
	rec := callback(s, state, "good", lc)
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "/rbac" {
		t.Fatalf("callback: %d %s", rec.Code, rec.Header().Get("Location"))
	}
	sc := sessionCookie(rec)
	if sc == nil || !sc.HttpOnly || sc.SameSite != http.SameSiteLaxMode {
		t.Fatalf("session cookie: %+v", sc)
	}
	if strings.Contains(rec.Body.String()+rec.Header().Get("Location"), "eyJ") {
		t.Fatal("no token may reach the browser")
	}

	req := httptest.NewRequest("GET", "/api/v1/x", nil)
	req.AddCookie(sc)
	sess, ok := s.FromRequest(req)
	if !ok || sess.Username != "alice" || strings.Join(sess.Roles, ",") != "admin" {
		t.Fatalf("session: %+v %v", sess, ok)
	}
	tok1, err := s.Token(context.Background(), sess)
	if err != nil || tok1 == "" {
		t.Fatalf("token: %v", err)
	}
	if k.refreshes != 0 {
		t.Fatal("a fresh token must not be refreshed")
	}

	sess.mu.Lock()
	sess.token.Expiry = time.Now().Add(5 * time.Second) // inside the refresh margin
	sess.mu.Unlock()
	tok2, err := s.Token(context.Background(), sess)
	if err != nil || tok2 == tok1 || k.refreshes != 1 || strings.Join(sess.Roles, ",") != "operator" {
		t.Fatalf("refresh: %v refreshes=%d roles=%v", err, k.refreshes, sess.Roles)
	}

	rec = httptest.NewRecorder()
	out := httptest.NewRequest("POST", "/auth/logout", nil)
	out.AddCookie(sc)
	s.Logout(rec, out)
	var body struct {
		Data struct {
			LogoutURL string `json:"logoutUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	lu, _ := url.Parse(body.Data.LogoutURL)
	if !strings.HasPrefix(body.Data.LogoutURL, issuer+"/protocol/openid-connect/logout?") || lu.Query().Get("id_token_hint") == "" ||
		lu.Query().Get("post_logout_redirect_uri") != "http://portal.test:8080/" {
		t.Fatalf("logout url: %s", body.Data.LogoutURL)
	}
	if _, ok := s.FromRequest(req); ok {
		t.Fatal("the session must be gone after sign-out")
	}
}

func TestRefreshFailureEndsTheSession(t *testing.T) {
	k := newFakeKeycloak(t)
	s := newService(t, k)
	state, lc := startLogin(t, s, k, "/")
	sc := sessionCookie(callback(s, state, "good", lc))
	req := httptest.NewRequest("GET", "/api/v1/x", nil)
	req.AddCookie(sc)
	sess, _ := s.FromRequest(req)

	k.mu.Lock()
	k.refreshFail = true
	k.mu.Unlock()
	sess.mu.Lock()
	sess.token.Expiry = time.Now().Add(-time.Minute)
	sess.mu.Unlock()
	if _, err := s.Token(context.Background(), sess); err == nil || !isUnauthenticated(err) {
		t.Fatalf("want ErrUnauthenticated, got %v", err)
	}
	if _, ok := s.FromRequest(req); ok {
		t.Fatal("a session that cannot be renewed must be dropped")
	}
}

func isUnauthenticated(err error) bool {
	return strings.Contains(err.Error(), upstream.ErrUnauthenticated.Error())
}

func TestCallbackRefusals(t *testing.T) {
	k := newFakeKeycloak(t)
	s := newService(t, k)

	state, lc := startLogin(t, s, k, "/")
	if rec := callback(s, state, "good", nil); rec.Code != http.StatusBadRequest {
		t.Errorf("no login cookie: %d", rec.Code)
	}
	state, lc = startLogin(t, s, k, "/")
	if rec := callback(s, "forged", "good", lc); rec.Code != http.StatusBadRequest {
		t.Errorf("forged state: %d", rec.Code)
	}
	state, lc = startLogin(t, s, k, "/")
	if rec := callback(s, state, "bad-code", lc); rec.Code != http.StatusUnauthorized || sessionCookie(rec) != nil {
		t.Errorf("bad code: %d", rec.Code)
	}
	state, lc = startLogin(t, s, k, "/")
	if rec := callback(s, state, "good", lc); rec.Code != http.StatusFound {
		t.Fatalf("control: %d", rec.Code)
	}
	if rec := callback(s, state, "good", lc); rec.Code != http.StatusBadRequest {
		t.Errorf("a state may be used once: %d", rec.Code)
	}
	k.mu.Lock()
	k.badNonce = true
	k.mu.Unlock()
	state, lc = startLogin(t, s, k, "/")
	if rec := callback(s, state, "good", lc); rec.Code != http.StatusUnauthorized || sessionCookie(rec) != nil {
		t.Errorf("nonce mismatch: %d", rec.Code)
	}
}

func TestSafeNext(t *testing.T) {
	for in, want := range map[string]string{
		"":                     "/",
		"/rbac":                "/rbac",
		"/a?b=c":               "/a?b=c",
		"//evil.example":       "/",
		"https://evil.example": "/",
		"/\\evil.example":      "/",
		"javascript:alert(1)":  "/",
	} {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSessionExpiry(t *testing.T) {
	st := newStore(time.Minute, time.Hour)
	now := time.Now()
	st.add(&Session{ID: "a", created: now, seen: now})
	if _, ok := st.get("a", now.Add(30*time.Second)); !ok {
		t.Error("a used session must live")
	}
	if _, ok := st.get("a", now.Add(30*time.Second+2*time.Minute)); ok {
		t.Error("an idle session must expire")
	}
	st.add(&Session{ID: "b", created: now, seen: now.Add(2 * time.Hour)})
	if _, ok := st.get("b", now.Add(2*time.Hour)); ok {
		t.Error("a session past its maximum lifetime must expire")
	}
}

// testWriter sends the service's log lines to the test log.
type testWriter struct{ t *testing.T }

func (w testWriter) Write(p []byte) (int, error) {
	w.t.Log(strings.TrimSpace(string(p)))
	return len(p), nil
}
