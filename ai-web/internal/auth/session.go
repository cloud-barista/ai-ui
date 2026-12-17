package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// Session is one signed-in browser. The tokens stay here, on the server: the
// browser only holds the opaque session ID in an httpOnly cookie.
type Session struct {
	ID       string
	Subject  string
	Username string
	Roles    []string

	mu      sync.Mutex // guards the fields below and serialises refreshes
	token   *oauth2.Token
	idToken string
	created time.Time
	seen    time.Time
}

// store keeps the sessions in memory. A restart signs everyone out.
type store struct {
	mu       sync.Mutex
	sessions map[string]*Session
	idle     time.Duration
	max      time.Duration
}

func newStore(idle, max time.Duration) *store {
	return &store{sessions: map[string]*Session{}, idle: idle, max: max}
}

func randomID() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random session ID: %w", err)
	}
	return hex.EncodeToString(b), nil
}

func (st *store) add(s *Session) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.sessions[s.ID] = s
}

func (st *store) remove(id string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.sessions, id)
}

// get returns the live session with id and marks it as used.
func (st *store) get(id string, now time.Time) (*Session, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.sessions[id]
	if !ok {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.seen) > st.idle || now.Sub(s.created) > st.max {
		delete(st.sessions, id)
		return nil, false
	}
	s.seen = now
	return s, true
}

// sweep drops the expired sessions.
func (st *store) sweep(now time.Time) {
	st.mu.Lock()
	defer st.mu.Unlock()
	for id, s := range st.sessions {
		s.mu.Lock()
		if now.Sub(s.seen) > st.idle || now.Sub(s.created) > st.max {
			delete(st.sessions, id)
		}
		s.mu.Unlock()
	}
}

// errRefresh means the session's tokens could not be renewed.
var errRefresh = errors.New("session tokens could not be renewed")
