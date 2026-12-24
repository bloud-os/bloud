// SPDX-License-Identifier: AGPL-3.0-only

package authentik

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

// addUserToGroupID adds a user to a group already resolved to its ID, so a caller
// that needed the group anyway does not look it up twice.
func (c *Client) addUserToGroupID(ctx context.Context, userID int, groupID string) error {
	// Add user to group using the group's add_user endpoint.
	// 204 = success, 200 = already in group (idempotent)
	if err := c.cl.POST("/api/v3/core/groups/"+groupID+"/add_user/").
		JSON(map[string]int{"pk": userID}).
		OK(http.StatusNoContent, http.StatusOK).
		Exec(ctx); err != nil {
		return fmt.Errorf("adding user to group: %w", err)
	}

	return nil
}

// AddUserToGroup adds a user to a group by name.
func (c *Client) AddUserToGroup(ctx context.Context, userID int, groupName string) error {
	groupID, err := c.findGroupID(ctx, groupName)
	if err != nil {
		return err
	}
	return c.addUserToGroupID(ctx, userID, groupID)
}

// CreateUser creates a new user in Authentik and sets their password.
// The user gets a derived identity email (username@<domain>): SSO apps
// (e.g. AFFiNE) require a valid RFC-style email to create app accounts.
func (c *Client) CreateUser(ctx context.Context, username, password string) (int, error) {
	// Create the user
	payload := map[string]any{
		"username":  username,
		"name":      username,
		"email":     c.ManagedUserEmail(username),
		"path":      "users",
		"is_active": true,
	}
	var result struct {
		PK int `json:"pk"`
	}
	if err := c.cl.POST("/api/v3/core/users/").JSON(payload).OK(http.StatusCreated).DoInto(ctx, &result); err != nil {
		return 0, fmt.Errorf("creating user: %w", err)
	}

	// Set the user's password
	if err := c.SetUserPassword(ctx, result.PK, password); err != nil {
		return 0, fmt.Errorf("setting password: %w", err)
	}

	return result.PK, nil
}

// SetUserPassword sets a user's password via the Authentik API.
func (c *Client) SetUserPassword(ctx context.Context, userID int, password string) error {
	// 204 No Content = success
	if err := c.cl.POST(fmt.Sprintf("/api/v3/core/users/%d/set_password/", userID)).
		JSON(map[string]string{"password": password}).
		OK(http.StatusNoContent, http.StatusOK).
		Exec(ctx); err != nil {
		return fmt.Errorf("setting password: %w", err)
	}

	return nil
}

// SetUserEmail sets the user's identity email via the Authentik API.
func (c *Client) SetUserEmail(ctx context.Context, userID int, email string) error {
	return c.cl.PATCH(fmt.Sprintf("/api/v3/core/users/%d/", userID)).
		JSON(map[string]string{"email": email}).
		OK(http.StatusOK).
		Exec(ctx)
}

// RemoveUserFromGroup removes a user from a group by name
func (c *Client) RemoveUserFromGroup(ctx context.Context, userID int, groupName string) error {
	groupID, err := c.findGroupID(ctx, groupName)
	if err != nil {
		return err
	}

	if err := c.cl.POST("/api/v3/core/groups/"+groupID+"/remove_user/").
		JSON(map[string]int{"pk": userID}).
		OK(http.StatusNoContent, http.StatusOK).
		Exec(ctx); err != nil {
		return fmt.Errorf("removing user from group: %w", err)
	}

	return nil
}

// ManagedUserInfo represents a user returned by ListUsers
type ManagedUserInfo struct {
	ID       int    `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	IsAdmin  bool   `json:"is_admin"`
	IsActive bool   `json:"is_active"`
}

// ListUsers fetches internal (non-service) users from Authentik and determines their roles
func (c *Client) ListUsers(ctx context.Context) ([]ManagedUserInfo, error) {
	// Fetch users of type "internal"
	var rawResult struct {
		Results []json.RawMessage `json:"results"`
	}
	if err := c.cl.GET("/api/v3/core/users/").
		Query("type", "internal").
		Query("page_size", "200").
		OK(http.StatusOK).
		DoInto(ctx, &rawResult); err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}

	// Get the admin group members to cross-reference
	group, err := c.lookupGroup(ctx, AdminsGroup)
	if err != nil {
		return nil, fmt.Errorf("getting admin group members: %w", err)
	}
	adminGroupMembers := make(map[int]bool, len(group.Users))
	for _, uid := range group.Users {
		adminGroupMembers[uid] = true
	}

	var users []ManagedUserInfo
	for _, raw := range rawResult.Results {
		var user struct {
			PK       int    `json:"pk"`
			Username string `json:"username"`
			Name     string `json:"name"`
			Email    string `json:"email"`
			IsActive bool   `json:"is_active"`
			Type     string `json:"type"`
		}
		if err := json.Unmarshal(raw, &user); err != nil {
			continue
		}

		// Skip service accounts
		if user.Type == "service_account" {
			continue
		}

		// Skip the akadmin user (Authentik's built-in admin)
		if user.Username == "akadmin" {
			continue
		}

		users = append(users, ManagedUserInfo{
			ID:       user.PK,
			Username: user.Username,
			Name:     user.Name,
			Email:    user.Email,
			IsAdmin:  adminGroupMembers[user.PK],
			IsActive: user.IsActive,
		})
	}

	return users, nil
}

func (c *Client) DeleteUser(ctx context.Context, username string) error {
	// Find the user ID first
	userID, err := c.FindUserID(ctx, username)
	if err != nil {
		return fmt.Errorf("finding user: %w", err)
	}
	if userID == 0 {
		return nil // User doesn't exist, nothing to delete
	}

	// 204 No Content = success, 404 = already deleted
	return c.cl.DELETE(fmt.Sprintf("/api/v3/core/users/%d/", userID)).
		OK(http.StatusNoContent, http.StatusNotFound).
		Exec(ctx)
}
