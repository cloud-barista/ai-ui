package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"ai-api/internal/authz"
	"ai-api/internal/keycloak"
	"ai-api/internal/upstream"
)

// Directory is the Keycloak realm as the RBAC routes use it.
type Directory interface {
	Roles(ctx context.Context) ([]keycloak.Role, error)
	Role(ctx context.Context, name string) (keycloak.Role, error)
	CreateRole(ctx context.Context, name, description string) error
	UpdateRole(ctx context.Context, name, description string) error
	DeleteRole(ctx context.Context, name string) error
	Users(ctx context.Context, search string, first, max int) ([]keycloak.User, error)
	User(ctx context.Context, id string) (keycloak.User, error)
	UserRoles(ctx context.Context, id string) ([]keycloak.Role, error)
	AddUserRoles(ctx context.Context, id string, roles []keycloak.Role) error
	RemoveUserRoles(ctx context.Context, id string, roles []keycloak.Role) error
	Events(ctx context.Context, kind string, first, max int) ([]keycloak.Event, error)
}

func (s *Server) rbacRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/rbac/roles", s.rbac(s.listRoles))
	mux.HandleFunc("POST /v1/rbac/roles", s.rbac(s.createRole))
	mux.HandleFunc("GET /v1/rbac/roles/{name}", s.rbac(s.getRole))
	mux.HandleFunc("PUT /v1/rbac/roles/{name}", s.rbac(s.updateRole))
	mux.HandleFunc("DELETE /v1/rbac/roles/{name}", s.rbac(s.deleteRole))
	mux.HandleFunc("GET /v1/rbac/users", s.rbac(s.listUsers))
	mux.HandleFunc("GET /v1/rbac/users/{id}", s.rbac(s.getUser))
	mux.HandleFunc("PUT /v1/rbac/users/{id}/roles", s.rbac(s.setUserRoles))
	mux.HandleFunc("GET /v1/rbac/audit", s.rbac(s.auditLog))
}

// rbac answers 501 when the permission policy or Keycloak is not set up.
func (s *Server) rbac(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Policy == nil || s.Directory == nil {
			s.fail(w, r, http.StatusNotImplemented, "NOT_ENABLED",
				"권한 관리가 꺼져 있습니다 (AIAPI_AUTH_MODE=jwt와 AIAPI_KEYCLOAK_* 설정이 필요)", nil)
			return
		}
		h(w, r)
	}
}

// audit records who changed what. Keycloak's own admin events name the AI-API
// service account as the actor, so the signed-in user is logged here.
func (s *Server) audit(r *http.Request, action, target string) {
	actor := "-"
	if p, ok := authz.FromContext(r.Context()); ok {
		actor = p.Username
	}
	s.Log.Info("rbac change", "traceId", upstream.TraceID(r.Context()), "actor", actor, "action", action, "target", target)
}

// rbacErr maps the errors of the policy and of Keycloak to the standard codes.
func (s *Server) rbacErr(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, authz.ErrRoleProtected):
		s.fail(w, r, http.StatusConflict, "ROLE_PROTECTED", "admin 역할은 바꾸거나 지울 수 없습니다", nil)
	case errors.Is(err, authz.ErrInvalid):
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", err.Error(), nil)
	case errors.Is(err, authz.ErrRoleNotFound), errors.Is(err, keycloak.ErrNotFound):
		s.fail(w, r, http.StatusNotFound, "NOT_FOUND", "대상을 찾을 수 없습니다", nil)
	case errors.Is(err, keycloak.ErrConflict):
		s.fail(w, r, http.StatusConflict, "CONFLICT", "이미 있습니다", nil)
	default:
		s.handleErr(w, r, err)
	}
}

type roleView struct {
	Name        string             `json:"name"`
	Description string             `json:"description"`
	Protected   bool               `json:"protected"`
	Permissions []authz.Permission `json:"permissions,omitempty"`
	Count       int                `json:"permissionCount"`
}

func (s *Server) roleView(name, description string, perms []authz.Permission, withPerms bool) roleView {
	v := roleView{Name: name, Description: description, Protected: name == authz.AdminRole, Count: len(perms)}
	if withPerms {
		v.Permissions = perms
		if v.Permissions == nil {
			v.Permissions = []authz.Permission{}
		}
	}
	return v
}

func (s *Server) listRoles(w http.ResponseWriter, r *http.Request) {
	kc, err := s.Directory.Roles(r.Context())
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	desc := map[string]string{}
	for _, k := range kc {
		desc[k.Name] = k.Description
	}
	out := []roleView{}
	for _, name := range s.Policy.Roles() {
		perms, err := s.Policy.Permissions(name)
		if err != nil {
			s.rbacErr(w, r, err)
			return
		}
		out = append(out, s.roleView(name, desc[name], perms, false))
	}
	s.list(w, r, out, len(out))
}

func (s *Server) getRole(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	perms, err := s.Policy.Permissions(name)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	kc, err := s.Directory.Role(r.Context(), name)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	s.ok(w, r, s.roleView(name, kc.Description, perms, true))
}

type roleBody struct {
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Permissions *[]authz.Permission `json:"permissions"`
}

func (s *Server) createRole(w http.ResponseWriter, r *http.Request) {
	var b roleBody
	if err := decodeJSON(r, &b); err != nil || b.Name == "" {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "name이 필요합니다", nil)
		return
	}
	var perms []authz.Permission
	if b.Permissions != nil {
		perms = *b.Permissions
	}
	desc := ""
	if b.Description != nil {
		desc = *b.Description
	}
	if err := authz.Validate(b.Name, perms); err != nil {
		s.rbacErr(w, r, err)
		return
	}
	if _, err := s.Policy.Permissions(b.Name); err == nil {
		s.rbacErr(w, r, keycloak.ErrConflict)
		return
	}
	if err := s.Directory.CreateRole(r.Context(), b.Name, desc); err != nil {
		s.rbacErr(w, r, err)
		return
	}
	if err := s.Policy.Set(b.Name, perms); err != nil {
		// Keep the two stores equal: take the Keycloak role back.
		if derr := s.Directory.DeleteRole(r.Context(), b.Name); derr != nil {
			s.Log.Error("rbac rollback failed: role left in Keycloak", "role", b.Name, "err", derr)
		}
		s.rbacErr(w, r, err)
		return
	}
	s.audit(r, "create role", b.Name)
	s.send(w, r, http.StatusCreated, s.roleView(b.Name, desc, perms, true), Meta{})
}

func (s *Server) updateRole(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var b roleBody
	if err := decodeJSON(r, &b); err != nil || (b.Description == nil && b.Permissions == nil) {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "description 또는 permissions가 필요합니다", nil)
		return
	}
	old, err := s.Policy.Permissions(name)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	if name == authz.AdminRole {
		s.rbacErr(w, r, authz.ErrRoleProtected)
		return
	}
	if b.Permissions != nil {
		if err := s.Policy.Set(name, *b.Permissions); err != nil {
			s.rbacErr(w, r, err)
			return
		}
	}
	if b.Description != nil {
		if err := s.Directory.UpdateRole(r.Context(), name, *b.Description); err != nil {
			if b.Permissions != nil {
				if rerr := s.Policy.Set(name, old); rerr != nil {
					s.Log.Error("rbac rollback failed: permissions changed", "role", name, "err", rerr)
				}
			}
			s.rbacErr(w, r, err)
			return
		}
	}
	s.audit(r, "update role", name)
	s.getRole(w, r)
}

func (s *Server) deleteRole(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	old, err := s.Policy.Permissions(name)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	if err := s.Policy.Delete(name); err != nil {
		s.rbacErr(w, r, err)
		return
	}
	if err := s.Directory.DeleteRole(r.Context(), name); err != nil && !errors.Is(err, keycloak.ErrNotFound) {
		if rerr := s.Policy.Set(name, old); rerr != nil {
			s.Log.Error("rbac rollback failed: permissions removed", "role", name, "err", rerr)
		}
		s.rbacErr(w, r, err)
		return
	}
	s.audit(r, "delete role", name)
	s.ok(w, r, map[string]string{"name": name})
}

type userView struct {
	keycloak.User
	Roles []string `json:"roles"`
}

// managedRoles keeps the roles the portal manages: Keycloak's own roles
// (offline_access, default-roles-*) are not shown and never changed.
func (s *Server) managedRoles(rs []keycloak.Role) []string {
	managed := s.Policy.Roles()
	out := []string{}
	for _, r := range rs {
		if slices.Contains(managed, r.Name) {
			out = append(out, r.Name)
		}
	}
	slices.Sort(out)
	return out
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	first, ok1 := intParam(r, "first", 0, 0, 100000)
	max, ok2 := intParam(r, "max", 20, 1, 50)
	if !ok1 || !ok2 {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "first(0 이상), max(1~50)를 확인하세요", nil)
		return
	}
	users, err := s.Directory.Users(r.Context(), strings.TrimSpace(r.URL.Query().Get("search")), first, max+1)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	hasNext := len(users) > max
	if hasNext {
		users = users[:max]
	}
	out := make([]userView, 0, len(users))
	for _, u := range users {
		rs, err := s.Directory.UserRoles(r.Context(), u.ID)
		if err != nil {
			s.rbacErr(w, r, err)
			return
		}
		out = append(out, userView{User: u, Roles: s.managedRoles(rs)})
	}
	s.send(w, r, http.StatusOK, out, Meta{Limit: &max, Offset: &first, HasNext: &hasNext})
}

func (s *Server) getUser(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	u, err := s.Directory.User(r.Context(), id)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	rs, err := s.Directory.UserRoles(r.Context(), id)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	s.ok(w, r, userView{User: u, Roles: s.managedRoles(rs)})
}

// setUserRoles makes the managed roles of a user equal to the request (the
// final state, not a delta). If removing fails after adding, the added roles
// are taken back.
func (s *Server) setUserRoles(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var b struct {
		Roles []string `json:"roles"`
	}
	if err := decodeJSON(r, &b); err != nil || b.Roles == nil {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "roles 배열이 필요합니다", nil)
		return
	}
	managed := s.Policy.Roles()
	for _, name := range b.Roles {
		if !slices.Contains(managed, name) {
			s.fail(w, r, http.StatusBadRequest, "VALIDATION", "알 수 없는 역할입니다: "+name, nil)
			return
		}
	}
	if _, err := s.Directory.User(r.Context(), id); err != nil {
		s.rbacErr(w, r, err)
		return
	}
	cur, err := s.Directory.UserRoles(r.Context(), id)
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	have := s.managedRoles(cur)
	if p, ok := authz.FromContext(r.Context()); ok && p.Subject == id &&
		slices.Contains(have, authz.AdminRole) && !slices.Contains(b.Roles, authz.AdminRole) {
		s.fail(w, r, http.StatusConflict, "SELF_LOCKOUT", "자신의 admin 역할은 뺄 수 없습니다", nil)
		return
	}

	var add, remove []keycloak.Role
	for _, name := range b.Roles {
		if !slices.Contains(have, name) && !slices.ContainsFunc(add, func(x keycloak.Role) bool { return x.Name == name }) {
			role, err := s.Directory.Role(r.Context(), name)
			if err != nil {
				s.rbacErr(w, r, err)
				return
			}
			add = append(add, role)
		}
	}
	for _, name := range have {
		if !slices.Contains(b.Roles, name) {
			role, err := s.Directory.Role(r.Context(), name)
			if err != nil {
				s.rbacErr(w, r, err)
				return
			}
			remove = append(remove, role)
		}
	}
	if len(add) > 0 {
		if err := s.Directory.AddUserRoles(r.Context(), id, add); err != nil {
			s.rbacErr(w, r, err)
			return
		}
	}
	if len(remove) > 0 {
		if err := s.Directory.RemoveUserRoles(r.Context(), id, remove); err != nil {
			if len(add) > 0 {
				if rerr := s.Directory.RemoveUserRoles(r.Context(), id, add); rerr != nil {
					s.Log.Error("rbac rollback failed: roles left assigned", "user", id, "err", rerr)
				}
			}
			s.rbacErr(w, r, err)
			return
		}
	}
	s.audit(r, "set user roles "+strings.Join(b.Roles, ","), id)
	s.getUser(w, r)
}

func (s *Server) auditLog(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind == "" {
		kind = "admin"
	}
	if kind != "admin" && kind != "login" {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "kind는 admin 또는 login입니다", nil)
		return
	}
	first, ok1 := intParam(r, "first", 0, 0, 100000)
	max, ok2 := intParam(r, "max", 50, 1, 200)
	if !ok1 || !ok2 {
		s.fail(w, r, http.StatusBadRequest, "VALIDATION", "first(0 이상), max(1~200)를 확인하세요", nil)
		return
	}
	events, err := s.Directory.Events(r.Context(), kind, first, max+1) // one extra entry tells whether a next page exists
	if err != nil {
		s.rbacErr(w, r, err)
		return
	}
	hasNext := len(events) > max
	if hasNext {
		events = events[:max]
	}
	s.send(w, r, http.StatusOK, events, Meta{Limit: &max, Offset: &first, HasNext: &hasNext})
}
