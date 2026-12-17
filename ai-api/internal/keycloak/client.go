// Package keycloak is the small slice of the Keycloak admin REST API that the
// RBAC routes need: realm roles, users and their role mappings, and events.
// It signs in as a service account (client credentials) and never handles
// user passwords.
package keycloak

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ai-api/internal/upstream"
)

const service = "Keycloak"

// Errors the RBAC handlers map to HTTP statuses.
var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

// Role is a realm role.
type Role struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// User is a realm user.
type User struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Email     string `json:"email,omitempty"`
	FirstName string `json:"firstName,omitempty"`
	LastName  string `json:"lastName,omitempty"`
	Enabled   bool   `json:"enabled"`
}

// Event is one audit entry: a sign-in event or an admin change.
type Event struct {
	Time      int64  `json:"time"` // Unix milliseconds
	Kind      string `json:"kind"` // "login" or "admin"
	Type      string `json:"type"` // login event type, or the admin operation
	UserID    string `json:"userId,omitempty"`
	IPAddress string `json:"ipAddress,omitempty"`
	Resource  string `json:"resource,omitempty"`
	Error     string `json:"error,omitempty"`
}

// Client talks to one realm.
type Client struct {
	base, realm, clientID, secret string
	timeout                       time.Duration
	http                          *http.Client

	mu     sync.Mutex
	token  string
	expiry time.Time
}

// New returns a client for realm at base (for example http://keycloak:8080).
func New(base, realm, clientID, secret string, timeout time.Duration) *Client {
	return &Client{base: strings.TrimRight(base, "/"), realm: realm, clientID: clientID, secret: secret,
		timeout: timeout, http: &http.Client{}}
}

func (c *Client) accessToken(ctx context.Context) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.token != "" && time.Now().Before(c.expiry) {
		return c.token, nil
	}
	form := url.Values{"grant_type": {"client_credentials"}, "client_id": {c.clientID}, "client_secret": {c.secret}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.base+"/realms/"+url.PathEscape(c.realm)+"/protocol/openid-connect/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", upstream.Wrap(service, "token", 0, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", upstream.Wrap(service, "token", 0, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", upstream.Wrap(service, "token", resp.StatusCode, errors.New("service account sign-in refused"))
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.AccessToken == "" {
		return "", upstream.Wrap(service, "token", resp.StatusCode, errors.New("unexpected token response"))
	}
	c.token = out.AccessToken
	c.expiry = time.Now().Add(time.Duration(out.ExpiresIn)*time.Second - 30*time.Second)
	return c.token, nil
}

// do sends one admin request. in is sent as JSON; out, when set, receives
// the JSON answer. 404 and 409 come back as ErrNotFound and ErrConflict.
func (c *Client) do(ctx context.Context, op, method, path string, q url.Values, in, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	tok, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	u := c.base + "/admin/realms/" + url.PathEscape(c.realm) + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("encode %s: %w", op, err)
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return upstream.Wrap(service, op, 0, err)
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return upstream.Wrap(service, op, 0, err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return upstream.Wrap(service, op, resp.StatusCode, ErrNotFound)
	case resp.StatusCode == http.StatusConflict:
		return upstream.Wrap(service, op, resp.StatusCode, ErrConflict)
	case resp.StatusCode/100 != 2:
		return upstream.Wrap(service, op, resp.StatusCode, errors.New("request refused"))
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out); err != nil {
		return upstream.Wrap(service, op, resp.StatusCode, fmt.Errorf("decode answer: %w", err))
	}
	return nil
}

// Roles lists the realm roles.
func (c *Client) Roles(ctx context.Context) ([]Role, error) {
	var out []Role
	err := c.do(ctx, "list roles", http.MethodGet, "/roles", url.Values{"max": {"1000"}}, nil, &out)
	return out, err
}

// Role reads one realm role.
func (c *Client) Role(ctx context.Context, name string) (Role, error) {
	var out Role
	err := c.do(ctx, "read role", http.MethodGet, "/roles/"+url.PathEscape(name), nil, nil, &out)
	return out, err
}

// CreateRole adds a realm role.
func (c *Client) CreateRole(ctx context.Context, name, description string) error {
	return c.do(ctx, "create role", http.MethodPost, "/roles", nil, Role{Name: name, Description: description}, nil)
}

// UpdateRole changes the description of a realm role.
func (c *Client) UpdateRole(ctx context.Context, name, description string) error {
	return c.do(ctx, "update role", http.MethodPut, "/roles/"+url.PathEscape(name), nil, Role{Name: name, Description: description}, nil)
}

// DeleteRole removes a realm role (Keycloak also drops it from every user).
func (c *Client) DeleteRole(ctx context.Context, name string) error {
	return c.do(ctx, "delete role", http.MethodDelete, "/roles/"+url.PathEscape(name), nil, nil, nil)
}

// Users lists users, without the service accounts. The page may hold fewer
// than max entries when service accounts were left out.
func (c *Client) Users(ctx context.Context, search string, first, max int) ([]User, error) {
	q := url.Values{"first": {strconv.Itoa(first)}, "max": {strconv.Itoa(max)}, "briefRepresentation": {"true"}}
	if search != "" {
		q.Set("search", search)
	}
	var all []User
	if err := c.do(ctx, "list users", http.MethodGet, "/users", q, nil, &all); err != nil {
		return nil, err
	}
	users := all[:0]
	for _, u := range all {
		if !strings.HasPrefix(u.Username, "service-account-") {
			users = append(users, u)
		}
	}
	return users, nil
}

// User reads one user.
func (c *Client) User(ctx context.Context, id string) (User, error) {
	var out User
	err := c.do(ctx, "read user", http.MethodGet, "/users/"+url.PathEscape(id), nil, nil, &out)
	return out, err
}

// UserRoles returns the realm roles assigned directly to a user.
func (c *Client) UserRoles(ctx context.Context, id string) ([]Role, error) {
	var out []Role
	err := c.do(ctx, "read user roles", http.MethodGet, "/users/"+url.PathEscape(id)+"/role-mappings/realm", nil, nil, &out)
	return out, err
}

// AddUserRoles assigns realm roles (each needs its ID, from Role).
func (c *Client) AddUserRoles(ctx context.Context, id string, roles []Role) error {
	return c.do(ctx, "assign roles", http.MethodPost, "/users/"+url.PathEscape(id)+"/role-mappings/realm", nil, roles, nil)
}

// RemoveUserRoles takes realm roles away from a user.
func (c *Client) RemoveUserRoles(ctx context.Context, id string, roles []Role) error {
	return c.do(ctx, "remove roles", http.MethodDelete, "/users/"+url.PathEscape(id)+"/role-mappings/realm", nil, roles, nil)
}

// Events reads one page of audit entries, newest first. kind is "login" (user
// sign-in events) or "admin" (changes made through the admin API).
func (c *Client) Events(ctx context.Context, kind string, first, max int) ([]Event, error) {
	q := url.Values{"first": {strconv.Itoa(first)}, "max": {strconv.Itoa(max)}}
	switch kind {
	case "login":
		var raw []struct {
			Time      int64  `json:"time"`
			Type      string `json:"type"`
			UserID    string `json:"userId"`
			IPAddress string `json:"ipAddress"`
			Error     string `json:"error"`
		}
		if err := c.do(ctx, "read events", http.MethodGet, "/events", q, nil, &raw); err != nil {
			return nil, err
		}
		out := make([]Event, 0, len(raw))
		for _, e := range raw {
			out = append(out, Event{Time: e.Time, Kind: kind, Type: e.Type, UserID: e.UserID, IPAddress: e.IPAddress, Error: e.Error})
		}
		return out, nil
	case "admin":
		var raw []struct {
			Time          int64  `json:"time"`
			OperationType string `json:"operationType"`
			ResourceType  string `json:"resourceType"`
			ResourcePath  string `json:"resourcePath"`
			Error         string `json:"error"`
			AuthDetails   struct {
				UserID    string `json:"userId"`
				IPAddress string `json:"ipAddress"`
			} `json:"authDetails"`
		}
		if err := c.do(ctx, "read admin events", http.MethodGet, "/admin-events", q, nil, &raw); err != nil {
			return nil, err
		}
		out := make([]Event, 0, len(raw))
		for _, e := range raw {
			out = append(out, Event{Time: e.Time, Kind: kind, Type: e.OperationType, UserID: e.AuthDetails.UserID,
				IPAddress: e.AuthDetails.IPAddress, Resource: e.ResourceType + " " + e.ResourcePath, Error: e.Error})
		}
		return out, nil
	}
	return nil, fmt.Errorf("unknown audit kind %q", kind)
}
