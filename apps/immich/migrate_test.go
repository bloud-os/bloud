// SPDX-License-Identifier: AGPL-3.0-only

package immich

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// legacyImmich is a stateful fake of the Immich API surface the legacy-admin
// migration drives. It keeps real user rows, sessions, and API keys so a
// migration that seeds the pre-#87 state can be asserted on what the server
// would report afterwards: who owns the stored key, which accounts exist, and
// how many keys were minted. The endpoint contracts match immich-server
// v3.4.2 (verified against its source: auth.service.ts, user.service.ts,
// user-admin.service.ts, api-key.service.ts).
type legacyImmich struct {
	mu     sync.Mutex
	users  []*fakeUser
	keys   []*fakeKey
	tokens map[string]string
	faults []fakeFault
	mints  int
	seq    int
}

// fakeFault makes the fake answer one exact method+path with one status, so
// a test can drive a migration step to a non-transient failure and assert the
// retry contract: nothing is recorded as done, and the next pass repairs.
type fakeFault struct {
	method string
	path   string
	status int
}

type fakeUser struct {
	id       string
	email    string
	password string
	isAdmin  bool
	oauthId  string
}

type fakeKey struct {
	id      string
	secret  string
	userID  string
	name    string
	revoked bool
}

func (f *legacyImmich) nextID(prefix string) string {
	f.seq++
	return fmt.Sprintf("%s-%d", prefix, f.seq)
}

func (f *legacyImmich) seedUser(email, password string, isAdmin bool, oauthId string) *fakeUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := &fakeUser{id: f.nextID("user"), email: email, password: password, isAdmin: isAdmin, oauthId: oauthId}
	f.users = append(f.users, u)
	return u
}

// seedKey plants a companion key without counting it as a mint: the test
// seeds the state a pre-#87 install already carries.
func (f *legacyImmich) seedKey(userID, secret string) *fakeKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := &fakeKey{id: f.nextID("key"), secret: secret, userID: userID, name: companionKeyName}
	f.keys = append(f.keys, k)
	return k
}

func (f *legacyImmich) userByEmail(email string) *fakeUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.users {
		if strings.EqualFold(u.email, email) {
			return u
		}
	}
	return nil
}

func (f *legacyImmich) countEmail(email string) int {
	n := 0
	for _, u := range f.users {
		if strings.EqualFold(u.email, email) {
			n++
		}
	}
	return n
}

func (f *legacyImmich) keyByKey(secret string) *fakeKey {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.keyByKeyLocked(secret)
}

func (f *legacyImmich) keyByKeyLocked(secret string) *fakeKey {
	for _, k := range f.keys {
		if k.secret == secret {
			return k
		}
	}
	return nil
}

// keyOwner resolves which user account a key belongs to.
func (f *legacyImmich) keyOwner(secret string) *fakeUser {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := f.keyByKeyLocked(secret)
	if k == nil {
		return nil
	}
	return f.userByIDLocked(k.userID)
}

// mintCount reports how many keys the server minted through the API.
func (f *legacyImmich) mintCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mints
}

// authUserLocked resolves the account a request acts as: a session token or
// an API key, the two credentials the endpoints accept. The caller holds the
// lock.
func (f *legacyImmich) authUserLocked(r *http.Request) *fakeUser {
	if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Bearer ") {
		if uid, ok := f.tokens[strings.TrimPrefix(auth, "Bearer ")]; ok {
			return f.userByIDLocked(uid)
		}
	}
	if key := r.Header.Get("x-api-key"); key != "" {
		for _, k := range f.keys {
			if k.secret == key && !k.revoked {
				return f.userByIDLocked(k.userID)
			}
		}
	}
	return nil
}

func (f *legacyImmich) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.answerFault(w, r) {
		return
	}
	f.route(w, r)
}

// answerFault answers an injected fault and reports whether it did.
func (f *legacyImmich) answerFault(w http.ResponseWriter, r *http.Request) bool {
	for _, fault := range f.faults {
		if fault.method == r.Method && fault.path == r.URL.Path {
			w.WriteHeader(fault.status)
			return true
		}
	}
	return false
}

func (f *legacyImmich) route(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/admin/users/") && r.Method == http.MethodPut {
		f.handleSetUserPassword(w, r)
		return
	}
	if strings.HasPrefix(path, "/api/api-keys/") && r.Method == http.MethodDelete {
		f.handleDeleteApiKey(w, r)
		return
	}
	switch r.Method + " " + path {
	case "GET /api/server/ping":
		w.WriteHeader(http.StatusOK)
	case "POST /api/auth/login":
		f.handleLogin(w, r)
	case "POST /api/auth/admin-sign-up":
		f.handleAdminSignUp(w, r)
	case "GET /api/admin/users":
		f.handleListUsers(w, r)
	case "PUT /api/users/me":
		f.handleUpdateMyEmail(w, r)
	case "POST /api/api-keys":
		f.handleCreateApiKey(w, r)
	case "GET /api/api-keys/me":
		f.handleMyApiKey(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// fault sets a fault on one method+path. Tests call it before the pass that
// must fail, and clear it (f.faults = nil) for the repair pass.
func (f *legacyImmich) fault(method, path string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.faults = append(f.faults, fakeFault{method: method, path: path, status: status})
}

func (f *legacyImmich) handleLogin(w http.ResponseWriter, r *http.Request) {
	var body struct{ Email, Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, u := range f.users {
		if strings.EqualFold(u.email, body.Email) {
			// Immich rejects an account with no password (an SSO-only
			// account) exactly like a wrong password: 401.
			if u.password != "" && u.password == body.Password {
				token := f.nextID("tok")
				f.tokens[token] = u.id
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"accessToken":"` + token + `"}`))
				return
			}
			break
		}
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func (f *legacyImmich) handleAdminSignUp(w http.ResponseWriter, r *http.Request) {
	var body struct{ Name, Email, Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, u := range f.users {
		if u.isAdmin {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"Admin setup is not available"}`))
			return
		}
	}
	u := &fakeUser{id: f.nextID("user"), email: body.Email, password: body.Password, isAdmin: true}
	f.users = append(f.users, u)
	w.WriteHeader(http.StatusCreated)
}

func (f *legacyImmich) handleListUsers(w http.ResponseWriter, r *http.Request) {
	actor := f.authUserLocked(r)
	if actor == nil || !actor.isAdmin {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	type row struct {
		ID      string `json:"id"`
		Email   string `json:"email"`
		IsAdmin bool   `json:"isAdmin"`
		OauthID string `json:"oauthId"`
	}
	rows := make([]row, 0, len(f.users))
	for _, u := range f.users {
		rows = append(rows, row{ID: u.id, Email: u.email, IsAdmin: u.isAdmin, OauthID: u.oauthId})
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(rows)
}

func (f *legacyImmich) handleUpdateMyEmail(w http.ResponseWriter, r *http.Request) {
	actor := f.authUserLocked(r)
	if actor == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var body struct{ Email string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, u := range f.users {
		if u.id != actor.id && strings.EqualFold(u.email, body.Email) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"Email is not available"}`))
			return
		}
	}
	actor.email = body.Email
	w.WriteHeader(http.StatusOK)
}

func (f *legacyImmich) handleSetUserPassword(w http.ResponseWriter, r *http.Request) {
	actor := f.authUserLocked(r)
	if actor == nil || !actor.isAdmin {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/admin/users/")
	var body struct{ Password string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	for _, u := range f.users {
		if u.id == id {
			u.password = body.Password
			w.WriteHeader(http.StatusOK)
			return
		}
	}
	w.WriteHeader(http.StatusBadRequest)
}

func (f *legacyImmich) handleCreateApiKey(w http.ResponseWriter, r *http.Request) {
	actor := f.authUserLocked(r)
	if actor == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	var body struct{ Name string }
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mints++
	k := &fakeKey{id: f.nextID("key"), secret: f.nextID("secret"), userID: actor.id, name: body.Name}
	f.keys = append(f.keys, k)
	w.WriteHeader(http.StatusCreated)
	_ = json.NewEncoder(w).Encode(map[string]string{"id": k.id, "secret": k.secret})
}

func (f *legacyImmich) handleMyApiKey(w http.ResponseWriter, r *http.Request) {
	key := r.Header.Get("x-api-key")
	for _, k := range f.keys {
		if k.secret == key && !k.revoked {
			w.WriteHeader(http.StatusOK)
			_ = json.NewEncoder(w).Encode(map[string]string{"id": k.id, "name": k.name})
			return
		}
	}
	w.WriteHeader(http.StatusUnauthorized)
}

func (f *legacyImmich) handleDeleteApiKey(w http.ResponseWriter, r *http.Request) {
	actor := f.authUserLocked(r)
	id := strings.TrimPrefix(r.URL.Path, "/api/api-keys/")
	if actor == nil {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	for _, k := range f.keys {
		// Immich only lets a key be deleted by its owner, and the caller
		// authenticates with the key itself.
		if k.id == id && !k.revoked && k.userID == actor.id {
			k.revoked = true
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	w.WriteHeader(http.StatusBadRequest)
}

func (f *legacyImmich) userByIDLocked(id string) *fakeUser {
	for _, u := range f.users {
		if u.id == id {
			return u
		}
	}
	return nil
}

const testOperatorEmail = "operator@example.com"

// newLegacyTestConfigurator wires a configurator whose API client points at
// the stateful fake and whose operator identity is the given address.
func newLegacyTestConfigurator(t *testing.T, fake *legacyImmich, secrets *companionSecrets, operatorEmail string) *Configurator {
	t.Helper()
	c := NewConfigurator(0, configurator.Deps{
		Secrets:  secrets,
		Identity: configurator.IdentityDeps{OperatorEmail: operatorEmail},
		HTTP:     appclient.Factory{},
	})
	c.api = newTestAPI(t, fake.ServeHTTP)
	c.logger = quietLogger()
	return c
}

// TestPostStart_ConvergesLegacyAdminToTheOperatorAccount reproduces the state
// an install carried before PR #87 and upgraded: the admin sits at the
// synthetic email with the stored bootstrap password, the operator already has
// an SSO account at their own email with no password, and the stored companion
// key belongs to the synthetic account, so its library is empty. One pass must
// converge the key onto the operator account without touching the accounts'
// data, and a second pass must change nothing.
func TestPostStart_ConvergesLegacyAdminToTheOperatorAccount(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	synthetic := fake.seedUser(fallbackAdminEmail, "bootstrap-password", true, "")
	sso := fake.seedUser(testOperatorEmail, "", false, "sso-sub-1")
	fake.seedKey(synthetic.id, "legacy-key-1")

	secrets := newCompanionSecrets()
	require.NoError(t, secrets.SetAppSecret(appName, companionKeySecret, "legacy-key-1"))
	c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	// No account was created or deleted: the SSO account stays the one user at
	// the operator email, the synthetic admin stays the internal admin.
	assert.Equal(t, 2, len(fake.users))
	assert.Equal(t, 1, fake.countEmail(testOperatorEmail))
	assert.NotNil(t, fake.userByEmail(fallbackAdminEmail))
	assert.Equal(t, "sso-sub-1", fake.userByEmail(testOperatorEmail).oauthId,
		"the operator account keeps its OAuth id, so SSO sign-in still lands on it")

	// The operator account is now the one that can hold a session: it carries
	// the bootstrap password.
	assert.Equal(t, "bootstrap-password", fake.userByEmail(testOperatorEmail).password)

	// The stored key was replaced and belongs to the operator account.
	stored := secrets.GetAppSecret(appName, companionKeySecret)
	require.NotEmpty(t, stored)
	assert.NotEqual(t, "legacy-key-1", stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner, "the stored key must still authenticate")
	assert.Equal(t, sso.id, owner.id, "the companion key belongs to the account that owns the library")

	// The old key is revoked, so no valid credential is left on the empty
	// synthetic account.
	old := fake.keyByKey("legacy-key-1")
	require.NotNil(t, old)
	assert.True(t, old.revoked)
	assert.Equal(t, 1, fake.mintCount(), "exactly one key was minted")

	// A second pass converges nothing further: the bootstrap fast path signs
	// in as the operator account, the stored key is kept, and no key or user
	// is added.
	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))
	assert.Equal(t, 1, fake.mintCount(), "the second pass must not mint a second key")
	assert.Equal(t, 2, len(fake.users))
	assert.Equal(t, stored, secrets.GetAppSecret(appName, companionKeySecret))
}

// TestPostStart_AdoptsLegacyAdminWhenTheOperatorEmailIsFree covers the legacy
// install whose operator never signed in through SSO: no account holds the
// operator email, so the synthetic admin adopts it. The stored key stays
// valid under the same account, and the account carries no OAuth id yet,
// which is what Immich links the operator's SSO login by email.
func TestPostStart_AdoptsLegacyAdminWhenTheOperatorEmailIsFree(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	synthetic := fake.seedUser(fallbackAdminEmail, "bootstrap-password", true, "")
	fake.seedKey(synthetic.id, "legacy-key-1")

	secrets := newCompanionSecrets()
	require.NoError(t, secrets.SetAppSecret(appName, companionKeySecret, "legacy-key-1"))
	c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	// The admin moved to the operator email; no second user exists.
	assert.Equal(t, 1, len(fake.users))
	admin := fake.userByEmail(testOperatorEmail)
	require.NotNil(t, admin)
	assert.Equal(t, synthetic.id, admin.id)
	assert.True(t, admin.isAdmin)
	assert.Empty(t, admin.oauthId,
		"an account with no OAuth id is what Immich links an SSO login to by email")

	// The stored key is kept and still authenticates as the same account,
	// which now carries the operator email.
	stored := secrets.GetAppSecret(appName, companionKeySecret)
	assert.Equal(t, "legacy-key-1", stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner)
	assert.Equal(t, admin.id, owner.id)
	assert.Equal(t, 0, fake.mintCount(), "a kept key is not re-minted")

	// A second pass changes nothing.
	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))
	assert.Equal(t, 1, len(fake.users))
	assert.Equal(t, 0, fake.mintCount())
	assert.Nil(t, fake.userByEmail(fallbackAdminEmail),
		"the synthetic address is gone: the admin moved to the operator email")
}

// TestPostStart_FreshInstallCreatesTheOperatorEmailAdmin pins the PR #87
// behavior against the migration: a fresh install still creates the bootstrap
// admin through admin-sign-up at the operator email, and the companion key
// belongs to it. The migration must not create a second admin or a second
// key on any pass.
func TestPostStart_FreshInstallCreatesTheOperatorEmailAdmin(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	secrets := newCompanionSecrets()
	c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	assert.Equal(t, 1, len(fake.users))
	admin := fake.userByEmail(testOperatorEmail)
	require.NotNil(t, admin, "the first admin carries the operator email")
	assert.True(t, admin.isAdmin)
	assert.Equal(t, "bootstrap-password", admin.password)
	assert.Nil(t, fake.userByEmail(fallbackAdminEmail), "no synthetic admin is created")

	stored := secrets.GetAppSecret(appName, companionKeySecret)
	require.NotEmpty(t, stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner)
	assert.Equal(t, admin.id, owner.id)
	assert.Equal(t, 1, fake.mintCount())

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))
	assert.Equal(t, 1, len(fake.users))
	assert.Equal(t, 1, fake.mintCount())
	assert.Equal(t, stored, secrets.GetAppSecret(appName, companionKeySecret))
}

// seedLegacyState builds the pre-#87 state the migration exists for: the
// admin at the synthetic email with the stored bootstrap password, an SSO
// account at the operator email with no password, and a valid companion key
// owned by the synthetic account.
func seedLegacyState(t *testing.T, fake *legacyImmich, secrets *companionSecrets) (*fakeUser, *fakeUser) {
	t.Helper()
	synthetic := fake.seedUser(fallbackAdminEmail, "bootstrap-password", true, "")
	sso := fake.seedUser(testOperatorEmail, "", false, "sso-sub-1")
	fake.seedKey(synthetic.id, "legacy-key-1")
	require.NoError(t, secrets.SetAppSecret(appName, companionKeySecret, "legacy-key-1"))
	return synthetic, sso
}

// TestPostStart_RetriesWhenAMigrationStepFails pins the retry contract: a
// step that fails with a non-transient status leaves the migration unmarked,
// so the next pass runs it again, and the node itself never fails over it.
// Each case fails one step of the legacy flow and asserts the state before
// the failure point is untouched.
func TestPostStart_RetriesWhenAMigrationStepFails(t *testing.T) {
	tests := []struct {
		name    string
		synthes bool // seed the converge state (SSO account present) instead of the adopt state
		fault   func(sso *fakeUser) fakeFault
		assert  func(t *testing.T, fake *legacyImmich, sso *fakeUser)
	}{
		{
			name:    "user list unreadable",
			synthes: true,
			fault:   func(*fakeUser) fakeFault { return fakeFault{http.MethodGet, "/api/admin/users", http.StatusForbidden} },
			assert: func(t *testing.T, fake *legacyImmich, sso *fakeUser) {
				assert.Empty(t, sso.password, "no account was changed")
			},
		},
		{
			name:  "email change refused",
			fault: func(*fakeUser) fakeFault { return fakeFault{http.MethodPut, "/api/users/me", http.StatusForbidden} },
			assert: func(t *testing.T, fake *legacyImmich, _ *fakeUser) {
				assert.NotNil(t, fake.userByEmail(fallbackAdminEmail), "the admin kept its synthetic address")
			},
		},
		{
			name:    "password set refused",
			synthes: true,
			fault: func(sso *fakeUser) fakeFault {
				return fakeFault{http.MethodPut, "/api/admin/users/" + sso.id, http.StatusForbidden}
			},
			assert: func(t *testing.T, _ *legacyImmich, sso *fakeUser) {
				assert.Empty(t, sso.password, "the operator account was not given a password")
			},
		},
		{
			name:    "sign-in refused",
			synthes: true,
			fault:   func(*fakeUser) fakeFault { return fakeFault{http.MethodPost, "/api/auth/login", http.StatusForbidden} },
			assert: func(t *testing.T, fake *legacyImmich, _ *fakeUser) {
				assert.NotNil(t, fake.userByEmail(fallbackAdminEmail))
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &legacyImmich{tokens: map[string]string{}}
			secrets := newCompanionSecrets()
			var sso *fakeUser
			if tt.synthes {
				_, sso = seedLegacyState(t, fake, secrets)
			} else {
				fake.seedUser(fallbackAdminEmail, "bootstrap-password", true, "")
			}
			fake.faults = append(fake.faults, tt.fault(sso))

			c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			require.NoError(t, c.PostStart(ctx, &configurator.AppState{}),
				"the migration is a retry, never a node failure")
			assert.Equal(t, "", secrets.GetAppSecret(appName, legacyAdminMarker),
				"an unfinished migration must not be marked done")
			tt.assert(t, fake, sso)
		})
	}
}

// TestPostStart_RepairsAConvergeThatFailedAtTheMint is the retry window the
// marker exists for: the converge branch sets the password and then fails to
// mint the replacement key. The bootstrap fast path succeeds on later passes,
// so the absent marker is the only thing that brings the migration back, and
// the next pass must finish the job instead of leaving the key on the
// synthetic account.
func TestPostStart_RepairsAConvergeThatFailedAtTheMint(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	secrets := newCompanionSecrets()
	_, sso := seedLegacyState(t, fake, secrets)
	fake.fault(http.MethodPost, "/api/api-keys", http.StatusForbidden)

	c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))
	assert.Equal(t, "bootstrap-password", sso.password, "the password step already ran")
	assert.Equal(t, "", secrets.GetAppSecret(appName, legacyAdminMarker),
		"the unfinished migration must not be marked done")
	assert.Equal(t, "legacy-key-1", secrets.GetAppSecret(appName, companionKeySecret),
		"the old key is still the stored one")

	fake.faults = nil
	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	assert.Equal(t, "1", secrets.GetAppSecret(appName, legacyAdminMarker))
	stored := secrets.GetAppSecret(appName, companionKeySecret)
	assert.NotEqual(t, "legacy-key-1", stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner)
	assert.Equal(t, sso.id, owner.id, "the replacement key belongs to the operator account")
	assert.True(t, fake.keyByKey("legacy-key-1").revoked, "the old key is revoked")
	assert.Equal(t, 1, fake.mintCount(), "only the replacement key was minted")
	assert.Equal(t, 2, len(fake.users))
}

// TestPostStart_CompletesWhenTheOldKeyCannotBeRevoked pins the bypass rule
// for the revoke step: the replacement key is already stored when the revoke
// runs, and a revoke that fails must not fail the migration or rerun it,
// because a rerun would mint a second key.
func TestPostStart_CompletesWhenTheOldKeyCannotBeRevoked(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	secrets := newCompanionSecrets()
	_, sso := seedLegacyState(t, fake, secrets)
	old := fake.keyByKey("legacy-key-1")
	require.NotNil(t, old)
	fake.fault(http.MethodDelete, "/api/api-keys/"+old.id, http.StatusForbidden)

	c := newLegacyTestConfigurator(t, fake, secrets, testOperatorEmail)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	assert.Equal(t, "1", secrets.GetAppSecret(appName, legacyAdminMarker),
		"the migration completed despite the failed revoke")
	stored := secrets.GetAppSecret(appName, companionKeySecret)
	assert.NotEqual(t, "legacy-key-1", stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner)
	assert.Equal(t, sso.id, owner.id)
	assert.False(t, fake.keyByKey("legacy-key-1").revoked, "the revoke failed, as injected")
	assert.Equal(t, 1, fake.mintCount(), "the failed revoke did not trigger a second mint")
}

// TestPostStart_MigrationSkippedWithoutAnOperatorEmail covers the CLI-shaped
// install with no operator identity: the bootstrap admin already carries the
// fallback address, there is nothing legacy to migrate, and the pass still
// marks the migration done and mints the companion key.
func TestPostStart_MigrationSkippedWithoutAnOperatorEmail(t *testing.T) {
	fake := &legacyImmich{tokens: map[string]string{}}
	secrets := newCompanionSecrets()
	synthetic := fake.seedUser(fallbackAdminEmail, "bootstrap-password", true, "")

	c := newLegacyTestConfigurator(t, fake, secrets, "")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	require.NoError(t, c.PostStart(ctx, &configurator.AppState{}))

	assert.Equal(t, "1", secrets.GetAppSecret(appName, legacyAdminMarker))
	assert.Equal(t, 1, len(fake.users))
	stored := secrets.GetAppSecret(appName, companionKeySecret)
	require.NotEmpty(t, stored)
	owner := fake.keyOwner(stored)
	require.NotNil(t, owner)
	assert.Equal(t, synthetic.id, owner.id)
	assert.Equal(t, 1, fake.mintCount())
}
