package operator

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"time"
)

var ErrInvalidSession = errors.New("invalid operator session")

// DefaultSessionLifetime is the absolute lifetime of an operator bearer token.
const DefaultSessionLifetime = 8 * time.Hour

type operatorSession struct {
	operatorID      string
	authenticatedAt time.Time
	expiresAt       time.Time
}

// NewStoreWithClock constructs an operator store with a controlled clock.
// A zero-value Store uses the system clock.
func NewStoreWithClock(clock func() time.Time) *Store {
	return &Store{clock: clock}
}

func (s *Store) now() time.Time {
	if s.clock != nil {
		return s.clock()
	}
	return time.Now()
}

// AuthenticateSession verifies credentials and issues a session in one operation.
// It never changes authentication state for other sessions.
func (s *Store) AuthenticateSession(username, secret string, digest func(string) string, tokenSource func() string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.authenticateLocked(username, secret, digest); err != nil {
		return "", err
	}
	return s.issueSessionLocked(username, tokenSource)
}

// IssueSession supports trusted in-process callers using Authenticate.
func (s *Store) IssueSession(tokenSource func() string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.account == nil || s.authenticatedOperator == "" {
		return "", ErrInvalidCredentials
	}
	return s.issueSessionLocked(s.authenticatedOperator, tokenSource)
}

func (s *Store) issueSessionLocked(username string, tokenSource func() string) (string, error) {
	if tokenSource == nil {
		return "", ErrInvalidCredentials
	}
	token := tokenSource()
	if token == "" {
		return "", ErrInvalidSession
	}
	now := s.now()
	for key, existing := range s.sessions {
		if !existing.expiresAt.After(now) {
			delete(s.sessions, key)
		}
	}
	key := sessionKey(token)
	if _, exists := s.sessions[key]; exists {
		return "", ErrInvalidSession
	}
	if s.sessions == nil {
		s.sessions = make(map[string]operatorSession)
	}
	s.sessions[key] = operatorSession{operatorID: username, authenticatedAt: now, expiresAt: now.Add(DefaultSessionLifetime)}
	return token, nil
}

func (s *Store) ValidateSession(token string) (Actor, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if token == "" || s.account == nil {
		return Actor{}, false
	}
	key := sessionKey(token)
	if !s.sessionValidLocked(key, s.account.Username) {
		return Actor{}, false
	}
	return Actor{ID: s.account.Username, Kind: ActorOperator, sessionKey: key}, true
}

func (s *Store) sessionValidLocked(key, operatorID string) bool {
	session, ok := s.sessions[key]
	return ok && operatorID != "" && session.operatorID == operatorID && session.expiresAt.After(s.now())
}

func (s *Store) RevokeSession(token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" {
		return ErrInvalidSession
	}
	key := sessionKey(token)
	if _, ok := s.sessions[key]; !ok {
		return ErrInvalidSession
	}
	delete(s.sessions, key)
	return nil
}

// ReauthenticateSession verifies the operator's secret and refreshes the
// recent-authentication timestamp on an active session without rotating other sessions.
func (s *Store) ReauthenticateSession(token, secret string, digest func(string) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if token == "" || s.account == nil || digest == nil {
		return ErrInvalidCredentials
	}
	key := sessionKey(token)
	session, ok := s.sessions[key]
	if !ok || session.operatorID != s.account.Username || !session.expiresAt.After(s.now()) {
		return ErrInvalidSession
	}
	valid := subtle.ConstantTimeCompare([]byte(digest(secret)), []byte(s.account.SecretDigest)) == 1
	s.recordLocked("operator.reauthenticate", s.account.Username, valid, "")
	if !valid {
		return ErrInvalidCredentials
	}
	session.authenticatedAt = s.now()
	s.sessions[key] = session
	return nil
}

// RequireRecentAuth verifies the operator actor is currently authorized and
// authenticated within maxAge according to the store's clock.
func (s *Store) RequireRecentAuth(actor Actor, maxAge time.Duration) (time.Time, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if maxAge <= 0 || actor.ID == "" || actor.Kind != ActorOperator || s.account == nil || actor.ID != s.account.Username {
		return time.Time{}, ErrOperatorRequired
	}
	now := s.now()
	var authAt time.Time
	if actor.sessionKey != "" {
		session, ok := s.sessions[actor.sessionKey]
		if !ok || session.operatorID != actor.ID || !session.expiresAt.After(now) {
			return time.Time{}, ErrOperatorRequired
		}
		authAt = session.authenticatedAt
	} else {
		if actor.ID != s.authenticatedOperator {
			return time.Time{}, ErrOperatorRequired
		}
		authAt = s.authenticatedAt
	}
	if authAt.IsZero() || now.Before(authAt) || now.Sub(authAt) > maxAge {
		return time.Time{}, ErrRecentAuthRequired
	}
	return authAt.UTC(), nil
}

func sessionKey(token string) string {
	digest := sha256.Sum256([]byte(token))
	return hex.EncodeToString(digest[:])
}
