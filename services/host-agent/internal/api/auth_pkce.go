// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"sync"
	"time"
)

// generatePKCEVerifier returns a PKCE code verifier (RFC 7636): 32 random
// bytes in unpadded base64url, 43 characters, inside the 43-to-128 range the
// specification allows.
func generatePKCEVerifier() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// pkceChallengeS256 returns the S256 challenge of a verifier: the unpadded
// base64url SHA-256 of the verifier itself.
func pkceChallengeS256(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

// pendingAuth is the server-side half of one login this instance started:
// the PKCE verifier and the nonce the authorization request carried, held
// until the callback consumes them. The verifier never travels in the
// authorization request (only its S256 challenge does), and the nonce binds
// the ID token the callback accepts to this login.
type pendingAuth struct {
	verifier string
	nonce    string
	expires  time.Time
}

// pendingAuthStore holds the pending logins keyed by state. An entry lives
// exactly as long as the state cookie (stateCookieMaxAge) and is consumed
// once: a replayed state, or a whole callback URL presented a second time,
// finds no entry and the callback refuses it.
type pendingAuthStore struct {
	mu    sync.Mutex
	items map[string]pendingAuth
}

func newPendingAuthStore() *pendingAuthStore {
	return &pendingAuthStore{items: make(map[string]pendingAuth)}
}

// put records one login's verifier and nonce under its state.
func (s *pendingAuthStore) put(state string, p pendingAuth) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(time.Now())
	s.items[state] = p
}

// take consumes the entry for state and reports whether one existed and had
// not expired. A second call with the same state finds nothing: one login,
// one callback.
func (s *pendingAuthStore) take(state string) (pendingAuth, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	s.pruneLocked(now)
	p, ok := s.items[state]
	if !ok {
		return pendingAuth{}, false
	}
	delete(s.items, state)
	if now.After(p.expires) {
		return pendingAuth{}, false
	}
	return p, true
}

// pruneLocked drops entries past their lifetime. Callers hold the lock.
func (s *pendingAuthStore) pruneLocked(now time.Time) {
	for k, p := range s.items {
		if now.After(p.expires) {
			delete(s.items, k)
		}
	}
}
