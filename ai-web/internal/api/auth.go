package api

import (
	"errors"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"

	"ai-web/internal/aiapi"
	"ai-web/internal/upstream"
)

// authRoutes adds the sign-in routes and, when AI-API is configured, the
// pass-through of /api/v1/me and /api/v1/rbac/* to it.
func (s *Server) authRoutes(mux *http.ServeMux) error {
	if s.Auth != nil {
		mux.HandleFunc("GET /auth/login", s.Auth.Login)
		mux.HandleFunc("GET /auth/callback", s.Auth.Callback)
		mux.HandleFunc("POST /auth/logout", s.Auth.Logout)
	}
	if s.AIAPIURL == "" {
		return nil
	}
	target, err := url.Parse(s.AIAPIURL)
	if err != nil {
		return err
	}
	p := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.Out.URL.Path = "/v1" + strings.TrimPrefix(pr.In.URL.Path, "/api/v1")
			pr.Out.URL.RawPath = ""
			pr.Out.Header.Del("Cookie") // the session cookie is for the BFF only
			pr.Out.Header.Del("Origin")
			if id := upstream.TraceID(pr.In.Context()); id != "" {
				pr.Out.Header.Set("X-Trace-Id", id)
			}
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			s.Log.Warn("ai-api proxy", "traceId", upstream.TraceID(r.Context()), "err", err)
			s.fail(w, r, http.StatusBadGateway, "UPSTREAM_ERROR", "ai-api 호출에 실패했습니다",
				map[string]any{"upstream": "ai-api"})
		},
	}
	h := func(w http.ResponseWriter, r *http.Request) {
		// With sign-in on, the user's own token goes to AI-API.
		if src := upstream.Bearer(r.Context()); src != nil {
			tok, err := src(r.Context())
			if err != nil {
				s.handleErr(w, r, err)
				return
			}
			r.Header.Set("Authorization", "Bearer "+tok)
		}
		p.ServeHTTP(w, r)
	}
	mux.HandleFunc("/api/v1/me", h)
	mux.HandleFunc("/api/v1/rbac/", h)
	return nil
}

// guard checks the session of an /api request and the Origin of a request
// that changes something. It reports whether the request may go on.
func (s *Server) guard(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if s.Auth == nil {
		return r, true
	}
	path := r.URL.Path
	changes := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	if changes && (strings.HasPrefix(path, "/api/") || path == "/auth/logout") {
		// The cookie is SameSite=Lax; this also refuses a cross-site form post.
		if o := r.Header.Get("Origin"); o != "" && o != s.Auth.PublicOrigin() {
			s.fail(w, r, http.StatusForbidden, "FORBIDDEN", "다른 사이트에서 보낸 요청입니다", nil)
			return r, false
		}
	}
	if !strings.HasPrefix(path, "/api/") || path == "/api/v1/status" {
		return r, true
	}
	sess, ok := s.Auth.FromRequest(r)
	if !ok {
		s.fail(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "로그인이 필요합니다", nil)
		return r, false
	}
	return r.WithContext(upstream.WithBearer(r.Context(), s.Auth.BearerFor(sess))), true
}

// authErr maps the sign-in errors of a call to AI-API; ok is false for any
// other error.
func (s *Server) authErr(w http.ResponseWriter, r *http.Request, err error) (ok bool) {
	switch {
	case errors.Is(err, upstream.ErrUnauthenticated):
		s.fail(w, r, http.StatusUnauthorized, "UNAUTHENTICATED", "로그인이 필요합니다", nil)
	case errors.Is(err, aiapi.ErrForbidden):
		s.fail(w, r, http.StatusForbidden, "FORBIDDEN", "권한이 없습니다", nil)
	default:
		return false
	}
	return true
}
