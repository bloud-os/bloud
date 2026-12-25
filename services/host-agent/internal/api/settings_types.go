// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"github.com/bloud-os/bloud/pkg/authentik"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// MCPWriteEnabledRequest is the PUT /api/settings/mcp-write-enabled body.
type MCPWriteEnabledRequest struct {
	Enabled bool `json:"enabled"`
}

// UsersResponse is the GET /api/admin/users body.
type UsersResponse struct {
	Users []authentik.ManagedUserInfo `json:"users"`
}

// SetUserRoleResponse is the PUT /api/admin/users/{username}/role body.
type SetUserRoleResponse struct {
	Role     store.Role `json:"role"`
	Username string     `json:"username"`
}

// RemovedResponse is the DELETE /api/settings/ai/endpoints/{id} body.
type RemovedResponse struct {
	Removed string `json:"removed"`
}

// AICapabilityWriteResponse is the PUT /api/settings/ai/capabilities/{capability} body.
type AICapabilityWriteResponse struct {
	EndpointID string `json:"endpointId"`
	Model      string `json:"model"`
}
