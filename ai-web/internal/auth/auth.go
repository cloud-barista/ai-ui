// Package auth signs users in to the portal with Keycloak (authorization code
// flow with PKCE) and keeps their tokens in server-side sessions
// (TM-AI-MCMP-02 4-1, 6-3). The browser gets an httpOnly cookie with an opaque
// session ID, never a token. The BFF sends the user's access token to AI-API,
// which decides what each role may do.
package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"ai-web/internal/upstream"
)

const (
	// SessionCookie holds the session ID.
	SessionCookie = "aimcmp_session"
	loginCookie   = "aimcmp_login"
	loginTTL      = 10 * time.Minute
	// refreshMargin renews the access token a little before it expires.
	refreshMargin = 30 * time.Second
)

// Config is how the portal reaches and identifies itself to Keycloak.
type Config struct {
	// Issuer is the realm address the browser uses; it is the "iss" of tokens.
	Issuer string
	// DiscoveryURL is where the realm's discovery document is read from. It
	// may be the in-network address of Keycloak. Empty: Issuer.
	DiscoveryURL string
	ClientID     string
	// PublicURL is the address the browser uses for the portal.
	PublicURL string
	// IdleTimeout and MaxLifetime bound a session. Zero: 30 minutes and 8 hours.
	IdleTimeout, MaxLifetime time.Duration
}

// Service handles sign-in, sessions and sign-out.
type Service struct {
	oauth      oauth2.Config
	verifier   *oidc.IDTokenVerifier
	endSession string
	publicURL  string
	secure     bool
	log        *slog.Logger
	sessions   *store
	http       *http.Client

	mu      sync.Mutex
	pending map[string]pendingLogin
}

type pendingLogin struct {
	verifier, nonce, next string
	expires               time.Time
}

// New contacts Keycloak for the realm's endpoints. ctx drives the key refresh
// and the expiry sweep, so it must live as long as the service.
func New(ctx context.Context, cfg Config, log *slog.Logger) (*Service, error) {
	if cfg.Issuer == "" || cfg.ClientID == "" || cfg.PublicURL == "" {
		return nil, errors.New("issuer, client ID and public URL are required")
	}
	pub, err := url.Parse(cfg.PublicURL)
	if err != nil || pub.Scheme == "" || pub.Host == "" {
		return nil, fmt.Errorf("public URL %q is not a URL", cfg.PublicURL)
	}
	if cfg.IdleTimeout == 0 {
		cfg.IdleTimeout = 30 * time.Minute
	}
	if cfg.MaxLifetime == 0 {
		cfg.MaxLifetime = 8 * time.Hour
	}
	discovery := cfg.DiscoveryURL
	if discovery == "" {
		discovery = cfg.Issuer
	}
	hc := &http.Client{Timeout: 15 * time.Second}
	octx := oidc.ClientContext(ctx, hc)
	// The realm is reached at the in-network address but answers with the
	// browser address as its issuer.
	provider, err := oidc.NewProvider(oidc.InsecureIssuerURLContext(octx, cfg.Issuer), discovery)
	if err != nil {
		return nil, fmt.Errorf("read the Keycloak realm at %s: %w", discovery, err)
	}
	var extra struct {
		EndSession string `json:"end_session_endpoint"`
	}
	if err := provider.Claims(&extra); err != nil {
		return nil, fmt.Errorf("read the realm's end_session_endpoint: %w", err)
	}
	s := &Service{
		oauth: oauth2.Config{
			ClientID:    cfg.ClientID,
			Endpoint:    provider.Endpoint(),
			RedirectURL: strings.TrimRight(cfg.PublicURL, "/") + "/auth/callback",
			Scopes:      []string{oidc.ScopeOpenID},
		},
		verifier:   provider.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
		endSession: extra.EndSession,
		publicURL:  strings.TrimRight(cfg.PublicURL, "/"),
		secure:     pub.Scheme == "https",
		log:        log,
		sessions:   newStore(cfg.IdleTimeout, cfg.MaxLifetime),
		http:       hc,
		pending:    map[string]pendingLogin{},
	}
	go s.sweepLoop(ctx)
	return s, nil
}

func (s *Service) sweepLoop(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			s.sessions.sweep(now)
			s.mu.Lock()
			for k, p := range s.pending {
				if now.After(p.expires) {
					delete(s.pending, k)
				}
			}
			s.mu.Unlock()
		}
	}
}

// PublicOrigin is scheme://host of the portal, for the Origin check.
func (s *Service) PublicOrigin() string {
	u, err := url.Parse(s.publicURL)
	if err != nil {
		return s.publicURL // New already parsed it
	}
	return u.Scheme + "://" + u.Host
}

// safeNext keeps only a path on this portal, so the sign-in cannot be used to
// bounce the user to another site.
func safeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") {
		return "/"
	}
	return next
}

func (s *Service) cookie(name, value string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode}
}

// Login starts the sign-in: GET /auth/login[?next=/path].
func (s *Service) Login(w http.ResponseWriter, r *http.Request) {
	state, err1 := randomID()
	nonce, err2 := randomID()
	if err := errors.Join(err1, err2); err != nil {
		s.log.Error("login", "err", err)
		http.Error(w, "sign-in failed", http.StatusInternalServerError)
		return
	}
	verifier := oauth2.GenerateVerifier()
	s.mu.Lock()
	s.pending[state] = pendingLogin{verifier: verifier, nonce: nonce, next: safeNext(r.URL.Query().Get("next")), expires: time.Now().Add(loginTTL)}
	s.mu.Unlock()
	http.SetCookie(w, s.cookie(loginCookie, state, int(loginTTL.Seconds())))
	http.Redirect(w, r, s.oauth.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oidc.Nonce(nonce)), http.StatusFound)
}

// Callback finishes the sign-in: GET /auth/callback?code=...&state=...
func (s *Service) Callback(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, s.cookie(loginCookie, "", -1))
	q := r.URL.Query()
	state := q.Get("state")
	c, err := r.Cookie(loginCookie)
	s.mu.Lock()
	p, ok := s.pending[state]
	delete(s.pending, state)
	s.mu.Unlock()
	if err != nil || c.Value != state || !ok || time.Now().After(p.expires) {
		s.fail(w, "the sign-in expired or did not start here", http.StatusBadRequest)
		return
	}
	if e := q.Get("error"); e != "" {
		s.log.Info("sign-in refused by Keycloak", "error", e)
		s.fail(w, "Keycloak did not sign you in", http.StatusUnauthorized)
		return
	}
	ctx := oidc.ClientContext(r.Context(), s.http)
	tok, err := s.oauth.Exchange(ctx, q.Get("code"), oauth2.VerifierOption(p.verifier))
	if err != nil {
		s.log.Warn("code exchange failed", "err", err)
		s.fail(w, "the sign-in could not be completed", http.StatusUnauthorized)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := s.verifier.Verify(ctx, raw)
	if err != nil || idt.Nonce != p.nonce {
		s.log.Warn("id token refused", "err", err)
		s.fail(w, "the sign-in could not be verified", http.StatusUnauthorized)
		return
	}
	var claims struct {
		Username string `json:"preferred_username"`
	}
	if err := idt.Claims(&claims); err != nil {
		s.fail(w, "the sign-in could not be verified", http.StatusUnauthorized)
		return
	}
	id, err := randomID()
	if err != nil {
		s.log.Error("session", "err", err)
		s.fail(w, "the sign-in could not be completed", http.StatusInternalServerError)
		return
	}
	now := time.Now()
	sess := &Session{ID: id, Subject: idt.Subject, Username: claims.Username, Roles: rolesOf(tok.AccessToken),
		token: tok, idToken: raw, created: now, seen: now}
	s.sessions.add(sess)
	http.SetCookie(w, s.cookie(SessionCookie, id, 0))
	http.Redirect(w, r, p.next, http.StatusFound)
}

func (s *Service) fail(w http.ResponseWriter, msg string, code int) {
	http.Error(w, msg+". Go back and sign in again.", code)
}

// rolesOf reads the realm roles from an access token that came straight from
// the token endpoint (the signature is not checked again here; AI-API checks
// it on every call).
func rolesOf(access string) []string {
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return []string{}
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return []string{}
	}
	var c struct {
		RealmAccess struct {
			Roles []string `json:"roles"`
		} `json:"realm_access"`
	}
	if json.Unmarshal(raw, &c) != nil || c.RealmAccess.Roles == nil {
		return []string{}
	}
	return c.RealmAccess.Roles
}

// FromRequest returns the live session of the request's cookie.
func (s *Service) FromRequest(r *http.Request) (*Session, bool) {
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		return nil, false
	}
	return s.sessions.get(c.Value, time.Now())
}

// Token returns a valid access token of the session, renewing it with the
// refresh token when it is about to expire. A session that cannot be renewed
// is dropped.
func (s *Service) Token(ctx context.Context, sess *Session) (string, error) {
	sess.mu.Lock()
	defer sess.mu.Unlock()
	if sess.token.Expiry.IsZero() || time.Until(sess.token.Expiry) > refreshMargin {
		return sess.token.AccessToken, nil
	}
	ctx = oidc.ClientContext(ctx, s.http)
	// Setting Expiry in the past makes the token source refresh at once.
	old := &oauth2.Token{RefreshToken: sess.token.RefreshToken, Expiry: time.Now().Add(-time.Minute)}
	fresh, err := s.oauth.TokenSource(ctx, old).Token()
	if err != nil {
		s.log.Info("session refresh failed", "user", sess.Username, "err", err)
		s.sessions.remove(sess.ID)
		return "", fmt.Errorf("%w: %w", upstream.ErrUnauthenticated, errRefresh)
	}
	sess.token = fresh
	if raw, ok := fresh.Extra("id_token").(string); ok && raw != "" {
		sess.idToken = raw
	}
	sess.Roles = rolesOf(fresh.AccessToken)
	return fresh.AccessToken, nil
}

// BearerFor is the token source of a session, for upstream.WithBearer.
func (s *Service) BearerFor(sess *Session) upstream.BearerSource {
	return func(ctx context.Context) (string, error) { return s.Token(ctx, sess) }
}

// Logout ends the session: POST /auth/logout. It answers with the Keycloak
// address that ends the single sign-on session too; the screens go there.
func (s *Service) Logout(w http.ResponseWriter, r *http.Request) {
	redirect := s.publicURL + "/"
	if c, err := r.Cookie(SessionCookie); err == nil {
		if sess, ok := s.sessions.get(c.Value, time.Now()); ok {
			sess.mu.Lock()
			q := url.Values{"post_logout_redirect_uri": {redirect}, "client_id": {s.oauth.ClientID}}
			if sess.idToken != "" {
				q.Set("id_token_hint", sess.idToken)
			}
			sess.mu.Unlock()
			redirect = s.endSession + "?" + q.Encode()
			s.sessions.remove(sess.ID)
		}
	}
	http.SetCookie(w, s.cookie(SessionCookie, "", -1))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err := json.NewEncoder(w).Encode(map[string]any{"data": map[string]string{"logoutUrl": redirect}, "error": nil}); err != nil {
		s.log.Warn("logout answer", "err", err)
	}
}
