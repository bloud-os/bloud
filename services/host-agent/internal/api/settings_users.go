// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/go-chi/chi/v5"
)

// errAuthentikUnavailable separates "no identity provider" from "no users"
// and from a provider call that failed.
var errAuthentikUnavailable = errors.New("authentik is not available")

// ListManagedUsers returns the managed users from the identity provider.
// A missing client is an error, not an empty list: "no identity provider"
// and "no users" are different answers.
func (m *settingsModule) ListManagedUsers(ctx context.Context) ([]authentik.ManagedUserInfo, error) {
	if m.authentikClient == nil {
		return nil, errAuthentikUnavailable
	}
	return m.authentikClient.ListUsers(ctx)
}

// ListUsersHandler returns all managed users from Authentik with their roles.
func (m *settingsModule) ListUsersHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		users, err := m.ListManagedUsers(r.Context())
		if errors.Is(err, errAuthentikUnavailable) {
			respondError(w, http.StatusServiceUnavailable, err.Error())
			return
		}
		if err != nil {
			m.logger.Error("failed to list users", "error", err)
			respondError(w, http.StatusInternalServerError, "failed to list users")
			return
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"users": users,
		})
	}
}

// CreateManagedUserHandler creates a new user in Authentik and ensures local preferences.
func (m *settingsModule) CreateManagedUserHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.authentikClient == nil {
			respondError(w, http.StatusServiceUnavailable, errAuthentikUnavailable.Error())
			return
		}

		var req createUserRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}

		created, err := m.CreateManagedUser(r.Context(), req.Username, req.Password, req.Role)
		if err != nil {
			switch {
			case errors.Is(err, errAuthentikUnavailable):
				respondError(w, http.StatusServiceUnavailable, err.Error())
			case errors.Is(err, errUserExists):
				respondError(w, http.StatusConflict, err.Error())
			case errors.Is(err, errUserAdminRoleFailed):
				respondError(w, http.StatusInternalServerError, err.Error())
			case errors.Is(err, errCreateUserFieldsRequired),
				errors.Is(err, errUserRoleInvalid):
				respondError(w, http.StatusBadRequest, err.Error())
			default:
				respondError(w, http.StatusInternalServerError, "failed to create user")
			}
			return
		}

		respondJSON(w, http.StatusCreated, created)
	}
}

// createdUser is the record a managed-user create answers with: the
// identity provider's id for the user, the username, and the role the user
// was created with.
type createdUser struct {
	ID       int        `json:"id"`
	Username string     `json:"username"`
	Role     store.Role `json:"role"`
}

// errUserExists reports that the identity provider already holds the name.
// Authentik owns uniqueness, so a taken name only shows up as a failed create.
var errUserExists = errors.New("a user with that name already exists")

// errUserAdminRoleFailed reports that the user was created but the admin
// group step failed, so the instance holds a user whose role is not what the
// caller asked for.
var errUserAdminRoleFailed = errors.New("user created but failed to set admin role")

// errCreateUserFieldsRequired reports an empty username or password.
var errCreateUserFieldsRequired = errors.New("username and password are required")

// errUserRoleInvalid reports a role outside the two the product has.
var errUserRoleInvalid = errors.New("role must be 'admin' or 'member'")

// CreateManagedUser creates the user in the identity provider, grants the
// admin group for an admin role, and ensures local preferences. It returns
// the created record. Both surfaces call it: the HTTP handler and the MCP
// create-user tool, so the dashboard and MCP create users the same way.
func (m *settingsModule) CreateManagedUser(
	ctx context.Context,
	username, password string,
	role store.Role,
) (createdUser, error) {
	if m.authentikClient == nil {
		return createdUser{}, errAuthentikUnavailable
	}
	if username == "" || password == "" {
		return createdUser{}, errCreateUserFieldsRequired
	}
	if role == "" {
		role = store.RoleMember
	}
	if role != store.RoleAdmin && role != store.RoleMember {
		return createdUser{}, errUserRoleInvalid
	}

	userID, err := m.authentikClient.CreateUser(ctx, username, password)
	if err != nil {
		// Authentik owns uniqueness, so a taken name only shows up as a failed
		// create. The lookup tells that case from a real fault.
		if existingID, findErr := m.authentikClient.FindUserID(ctx, username); findErr == nil && existingID != 0 {
			return createdUser{}, errUserExists
		}
		m.logger.Error("failed to create user in Authentik", "error", err)
		return createdUser{}, err
	}

	if role == store.RoleAdmin {
		if err := m.authentikClient.AddUserToGroup(ctx, userID, "authentik Admins"); err != nil {
			m.logger.Error("failed to add user to admin group", "error", err)
			return createdUser{}, errUserAdminRoleFailed
		}
	}

	if err := m.prefsStore.EnsureUser(username); err != nil {
		m.logger.Error("failed to create local user preferences", "error", err)
	}

	return createdUser{ID: userID, Username: username, Role: role}, nil
}

// DeleteManagedUserHandler deletes a user from Authentik and cleans up local data.
func (m *settingsModule) DeleteManagedUserHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.authentikClient == nil {
			respondError(w, http.StatusServiceUnavailable, "Authentik not available")
			return
		}

		username := chi.URLParam(r, "username")
		if username == "" {
			respondError(w, http.StatusBadRequest, "username is required")
			return
		}

		currentUser := getUserFromContext(r.Context())
		if currentUser != nil && currentUser.Username == username {
			respondError(w, http.StatusBadRequest, "cannot delete your own account")
			return
		}

		if err := m.DeleteManagedUser(r.Context(), username); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to delete user")
			return
		}

		respondJSON(w, http.StatusOK, map[string]string{
			"status": "deleted",
		})
	}
}

// errUsernameRequired reports an empty username.
var errUsernameRequired = errors.New("username is required")

// DeleteManagedUser deletes the user from the identity provider, invalidates
// its sessions, and removes local preferences. Session and preference
// cleanup failures are logged, not fatal: the account is gone either way.
// Both surfaces call it: the HTTP handler and the MCP delete-user tool.
func (m *settingsModule) DeleteManagedUser(ctx context.Context, username string) error {
	if m.authentikClient == nil {
		return errAuthentikUnavailable
	}
	if username == "" {
		return errUsernameRequired
	}

	if err := m.authentikClient.DeleteUser(ctx, username); err != nil {
		m.logger.Error("failed to delete user from Authentik", "error", err)
		return err
	}

	if m.sessionStore != nil {
		if err := m.sessionStore.DeleteByUsername(username); err != nil {
			m.logger.Warn("failed to invalidate user sessions", "username", username, "error", err)
		}
	}

	if err := m.prefsStore.DeleteUser(username); err != nil {
		m.logger.Warn("failed to delete user preferences", "username", username, "error", err)
	}
	return nil
}

// wouldOrphanAdmin reports whether the current admin count is <= 1, i.e.
// demoting another user would leave nobody with admin access.
func (m *settingsModule) wouldOrphanAdmin(ctx context.Context) (bool, error) {
	users, err := m.authentikClient.ListUsers(ctx)
	if err != nil {
		return false, err
	}
	adminCount := 0
	for _, u := range users {
		if u.IsAdmin {
			adminCount++
		}
	}
	return adminCount <= 1, nil
}

// SetUserRoleHandler changes a user's role by adding/removing from Authentik Admins group.
func (m *settingsModule) SetUserRoleHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m.authentikClient == nil {
			respondError(w, http.StatusServiceUnavailable, "Authentik not available")
			return
		}

		username := chi.URLParam(r, "username")
		if username == "" {
			respondError(w, http.StatusBadRequest, "username is required")
			return
		}

		req, ok := decodeUserRoleRequest(w, r)
		if !ok {
			return
		}

		if m.isSelfDemotion(r, username, req.Role) {
			respondError(w, http.StatusBadRequest, "cannot demote your own account")
			return
		}

		userID, ok := m.lookupRoleUser(w, r.Context(), username)
		if !ok {
			return
		}

		if m.isLastAdminDemotion(w, r.Context(), req.Role) {
			return
		}

		if err := m.applyRole(r.Context(), userID, req.Role); err != nil {
			respondError(w, http.StatusInternalServerError, "failed to update role")
			return
		}

		if m.sessionStore != nil {
			if err := m.sessionStore.DeleteByUsername(username); err != nil {
				m.logger.Warn("failed to invalidate user sessions", "username", username, "error", err)
			}
		}

		respondJSON(w, http.StatusOK, map[string]any{
			"username": username,
			"role":     req.Role,
		})
	}
}

// decodeUserRoleRequest reads and validates the role payload: only the two
// roles the product has are accepted.
func decodeUserRoleRequest(w http.ResponseWriter, r *http.Request) (setUserRoleRequest, bool) {
	var req setUserRoleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		respondError(w, http.StatusBadRequest, "invalid request body")
		return setUserRoleRequest{}, false
	}
	if req.Role != store.RoleAdmin && req.Role != store.RoleMember {
		respondError(w, http.StatusBadRequest, "role must be 'admin' or 'member'")
		return setUserRoleRequest{}, false
	}
	return req, true
}

// isSelfDemotion reports whether the caller is demoting the account they are
// logged in as, which is how an admin removes their own way back in.
func (m *settingsModule) isSelfDemotion(r *http.Request, username string, role store.Role) bool {
	if role != store.RoleMember {
		return false
	}
	currentUser := getUserFromContext(r.Context())
	return currentUser != nil && currentUser.Username == username
}

// isLastAdminDemotion reports, and answers, a demotion that would leave the
// instance with no admin at all. The count check runs after the user lookup so
// a request naming nobody still gets 404 rather than a confusing
// last-admin message.
func (m *settingsModule) isLastAdminDemotion(w http.ResponseWriter, ctx context.Context, role store.Role) bool {
	if role != store.RoleMember {
		return false
	}
	lastAdmin, err := m.wouldOrphanAdmin(ctx)
	if err != nil {
		m.logger.Error("failed to list users for last-admin check", "error", err)
		respondError(w, http.StatusInternalServerError, "failed to verify admin count")
		return true
	}
	if lastAdmin {
		respondError(w, http.StatusBadRequest, "cannot demote the last admin")
		return true
	}
	return false
}

// lookupRoleUser resolves a username to its Authentik id, answering 404 when no
// such user exists.
func (m *settingsModule) lookupRoleUser(w http.ResponseWriter, ctx context.Context, username string) (int, bool) {
	userID, err := m.authentikClient.FindUserID(ctx, username)
	if err != nil {
		m.logger.Error("failed to find user", "error", err)
		respondError(w, http.StatusInternalServerError, "failed to find user")
		return 0, false
	}
	if userID == 0 {
		respondError(w, http.StatusNotFound, "user not found")
		return 0, false
	}
	return userID, true
}

// applyRole moves the user into, or out of, the Authentik admins group.
func (m *settingsModule) applyRole(ctx context.Context, userID int, role store.Role) error {
	if role == store.RoleAdmin {
		if err := m.authentikClient.AddUserToGroup(ctx, userID, "authentik Admins"); err != nil {
			m.logger.Error("failed to add user to admin group", "error", err)
			return err
		}
		return nil
	}
	if err := m.authentikClient.RemoveUserFromGroup(ctx, userID, "authentik Admins"); err != nil {
		m.logger.Error("failed to remove user from admin group", "error", err)
		return err
	}
	return nil
}

// ---- Router ----

// setUserRoleRequest is the request body for PUT /api/admin/users/{username}/role.
type setUserRoleRequest struct {
	Role store.Role `json:"role"`
}
