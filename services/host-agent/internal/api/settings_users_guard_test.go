// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// The user-management surface has two guards whose whole job is to stop an
// operator from locking themselves out: a demotion that would leave no admin,
// and a request that demotes or deletes the caller. Both were untested, and
// both fail in a way nothing else notices: the API answers 200 and the next
// login finds no admin.

type userAdminHarness struct {
	mod *settingsModule
	ak  *FakeSettingsAuthentikClient
}

func newUserAdminHarness(t *testing.T) *userAdminHarness {
	t.Helper()
	mod := newSettingsModule(t, nil)
	ak, ok := mod.authentikClient.(*FakeSettingsAuthentikClient)
	require.True(t, ok, "the settings harness must carry the fake Authentik client")
	return &userAdminHarness{mod: mod, ak: ak}
}

// addUser creates one user in Authentik and returns its id.
func (h *userAdminHarness) addUser(t *testing.T, username string, admin bool) int {
	t.Helper()
	id, err := h.ak.CreateUser(context.Background(), username, "pw")
	require.NoError(t, err)
	if admin {
		require.NoError(t, h.ak.AddUserToGroup(context.Background(), id, "authentik Admins"))
	}
	return id
}

func (h *userAdminHarness) role(t *testing.T, target, role string, caller *store.User) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Put("/admin/users/{username}/role", h.mod.SetUserRoleHandler())

	req := httptest.NewRequest(http.MethodPut, "/admin/users/"+target+"/role",
		strings.NewReader(`{"role":"`+role+`"}`))
	req.Header.Set("Content-Type", "application/json")
	if caller != nil {
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, caller))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func (h *userAdminHarness) remove(t *testing.T, target string, caller *store.User) *httptest.ResponseRecorder {
	t.Helper()
	r := chi.NewRouter()
	r.Delete("/admin/users/{username}", h.mod.DeleteManagedUserHandler())

	req := httptest.NewRequest(http.MethodDelete, "/admin/users/"+target, nil)
	if caller != nil {
		req = req.WithContext(context.WithValue(req.Context(), userContextKey, caller))
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func (h *userAdminHarness) isAdmin(t *testing.T, username string) bool {
	t.Helper()
	user, ok := h.ak.users[username]
	require.True(t, ok, "user %q is missing", username)
	return user.IsAdmin
}

// The last-admin guard: a member asks to demote the only admin, and the API
// refuses before Authentik is touched.
func TestSetUserRole_RefusesToDemoteTheLastAdmin(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)
	h.addUser(t, "member", false)

	w := h.role(t, "admin", string(store.RoleMember), &store.User{Username: "member"})

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "cannot demote the last admin")
	assert.True(t, h.isAdmin(t, "admin"), "the refused demotion must not reach Authentik")
}

// With a second admin the demotion is legal: the guard counts admins, not
// demotions.
func TestSetUserRole_AllowsADemotionWhenAnotherAdminRemains(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)
	h.addUser(t, "second", true)
	h.addUser(t, "member", false)

	w := h.role(t, "admin", string(store.RoleMember), &store.User{Username: "member"})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.False(t, h.isAdmin(t, "admin"))
	assert.True(t, h.isAdmin(t, "second"))
}

// An admin demoting themselves loses their own way back in, so the request is
// refused even when another admin exists.
func TestSetUserRole_RefusesToDemoteYourself(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)
	h.addUser(t, "second", true)

	w := h.role(t, "admin", string(store.RoleMember), &store.User{Username: "admin", Role: store.RoleAdmin})

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "cannot demote your own account")
	assert.True(t, h.isAdmin(t, "admin"))
}

func TestSetUserRole_PromotesToAdmin(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)
	h.addUser(t, "member", false)

	w := h.role(t, "member", string(store.RoleAdmin), &store.User{Username: "admin", Role: store.RoleAdmin})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	assert.True(t, h.isAdmin(t, "member"))
}

func TestSetUserRole_RejectsAnUnknownRole(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)

	w := h.role(t, "admin", "owner", &store.User{Username: "admin", Role: store.RoleAdmin})

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "role must be")
}

// Deleting your own account is the delete-side version of the same mistake.
func TestDeleteManagedUser_RefusesToDeleteYourself(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)

	w := h.remove(t, "admin", &store.User{Username: "admin", Role: store.RoleAdmin})

	assert.Equal(t, http.StatusBadRequest, w.Code)
	assert.Contains(t, w.Body.String(), "cannot delete your own account")
	_, stillThere := h.ak.users["admin"]
	assert.True(t, stillThere)
}

func TestDeleteManagedUser_RemovesTheAccountAndItsPreferences(t *testing.T) {
	h := newUserAdminHarness(t)
	h.addUser(t, "admin", true)
	h.addUser(t, "bob", false)
	_ = h.mod.prefsStore.EnsureUser("bob")

	w := h.remove(t, "bob", &store.User{Username: "admin", Role: store.RoleAdmin})

	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	_, stillThere := h.ak.users["bob"]
	assert.False(t, stillThere)
	_, hasPrefs := h.mod.prefsStore.(*FakePreferencesStore).users["bob"]
	assert.False(t, hasPrefs)
}
