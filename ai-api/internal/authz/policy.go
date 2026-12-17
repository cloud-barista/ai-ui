package authz

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"sync"
)

// AdminRole always keeps full access: it cannot be edited or deleted, so the
// permission screens can never lock everyone out.
const AdminRole = "admin"

// Permission is one API path and method a role may call. Method is an HTTP
// method or "*". Path is matched segment by segment: "*" stands for one
// segment, a final "**" for the rest of the path.
type Permission struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

// Errors the RBAC handlers map to HTTP statuses.
var (
	ErrRoleNotFound  = errors.New("role not found")
	ErrRoleProtected = errors.New("the admin role cannot be changed")
	ErrInvalid       = errors.New("invalid permission")
)

// Store keeps the role-to-permission mapping. The file implementation can be
// replaced (for example by a database) without touching the guard.
type Store interface {
	Load() (map[string][]Permission, error)
	Save(map[string][]Permission) error
}

// Policy is the in-memory role-to-permission mapping, saved through a Store
// on every change.
type Policy struct {
	mu    sync.RWMutex
	roles map[string][]Permission
	store Store
}

// NewPolicy loads the mapping from store.
func NewPolicy(store Store) (*Policy, error) {
	roles, err := store.Load()
	if err != nil {
		return nil, fmt.Errorf("load permissions: %w", err)
	}
	if _, ok := roles[AdminRole]; !ok {
		return nil, fmt.Errorf("permissions have no %q role", AdminRole)
	}
	return &Policy{roles: roles, store: store}, nil
}

// Allows reports whether any of roles has a permission for method and path.
func (p *Policy) Allows(roles []string, method, path string) bool {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, r := range roles {
		for _, perm := range p.roles[r] {
			if perm.matches(method, path) {
				return true
			}
		}
	}
	return false
}

// For returns the permissions that any of roles has, without repeats.
func (p *Policy) For(roles []string) []Permission {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := []Permission{}
	for _, r := range roles {
		for _, perm := range p.roles[r] {
			if !slices.Contains(out, perm) {
				out = append(out, perm)
			}
		}
	}
	return out
}

// Roles lists the role names in order.
func (p *Policy) Roles() []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	names := make([]string, 0, len(p.roles))
	for n := range p.roles {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// Permissions returns a copy of the permissions of role.
func (p *Policy) Permissions(role string) ([]Permission, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	perms, ok := p.roles[role]
	if !ok {
		return nil, ErrRoleNotFound
	}
	return append([]Permission(nil), perms...), nil
}

// Set replaces the permissions of role, creating the role if needed.
func (p *Policy) Set(role string, perms []Permission) error {
	if role == AdminRole {
		return ErrRoleProtected
	}
	if err := Validate(role, perms); err != nil {
		return err
	}
	return p.change(func(m map[string][]Permission) error {
		m[role] = append([]Permission{}, perms...)
		return nil
	})
}

// Delete removes role.
func (p *Policy) Delete(role string) error {
	if role == AdminRole {
		return ErrRoleProtected
	}
	return p.change(func(m map[string][]Permission) error {
		if _, ok := m[role]; !ok {
			return ErrRoleNotFound
		}
		delete(m, role)
		return nil
	})
}

// change applies fn to a copy, saves it, and only then makes it current, so
// a failed save leaves the running policy as it was.
func (p *Policy) change(fn func(map[string][]Permission) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := make(map[string][]Permission, len(p.roles)+1)
	for k, v := range p.roles {
		next[k] = v
	}
	if err := fn(next); err != nil {
		return err
	}
	if err := p.store.Save(next); err != nil {
		return fmt.Errorf("save permissions: %w", err)
	}
	p.roles = next
	return nil
}

// Validate checks a role name and its permissions before they are stored.
func Validate(role string, perms []Permission) error {
	if strings.TrimSpace(role) == "" || len(role) > 64 || strings.ContainsAny(role, " /\\") {
		return fmt.Errorf("%w: role name must be 1-64 characters without spaces or slashes", ErrInvalid)
	}
	for _, perm := range perms {
		if perm.Method != "*" && perm.Method != strings.ToUpper(perm.Method) || perm.Method == "" {
			return fmt.Errorf("%w: method %q must be an upper-case HTTP method or *", ErrInvalid, perm.Method)
		}
		if !strings.HasPrefix(perm.Path, "/v1/") {
			return fmt.Errorf("%w: path %q must start with /v1/", ErrInvalid, perm.Path)
		}
		segs := strings.Split(perm.Path, "/")
		for i, s := range segs {
			if s == "**" && i != len(segs)-1 {
				return fmt.Errorf("%w: ** is only allowed as the last segment of %q", ErrInvalid, perm.Path)
			}
		}
	}
	return nil
}

func (perm Permission) matches(method, path string) bool {
	if perm.Method != "*" && perm.Method != method {
		return false
	}
	return matchPath(perm.Path, path)
}

func matchPath(pattern, path string) bool {
	ps, xs := strings.Split(pattern, "/"), strings.Split(path, "/")
	for i, seg := range ps {
		if seg == "**" {
			return true
		}
		if i >= len(xs) || (seg != "*" && seg != xs[i]) {
			return false
		}
	}
	return len(ps) == len(xs)
}
