// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"github.com/bloud-os/bloud/services/host-agent/internal/catalog"
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
)

// CatalogResponse is the GET /api/apps body.
type CatalogResponse struct {
	Apps            []*catalog.App      `json:"apps"`
	InstallBlockers map[string][]string `json:"installBlockers,omitempty"`
}

// InstalledAppsResponse is the GET /api/apps/installed body.
type InstalledAppsResponse struct {
	Apps []installedAppResponse `json:"apps"`
}

// InstallResponse is the 202 answer for a submitted install intent.
type InstallResponse struct {
	App      *installedAppResponse `json:"app,omitempty"`
	IntentID string                `json:"intentId"`
}

// InstallBlockedResponse is the 409 answer when a required contract is not configured.
type InstallBlockedResponse struct {
	Blockers []string `json:"blockers"`
	Code     string   `json:"code"`
	Error    string   `json:"error"`
}

// InsufficientSpaceResponse is the 400 answer when an install estimate does not fit.
type InsufficientSpaceResponse struct {
	Code       string `json:"code"`
	Error      string `json:"error"`
	EstimateMB int    `json:"estimateMB"`
	FreeMB     int    `json:"freeMB"`
}

// UninstallRequest is the optional POST /api/apps/{name}/uninstall body.
type UninstallRequest struct {
	ClearData bool `json:"clearData"`
}

// RenameAppRequest is the PATCH /api/apps/{name}/rename body.
type RenameAppRequest struct {
	DisplayName string `json:"displayName"`
}

// SetLayoutRequest is the PUT /api/user/layout body.
type SetLayoutRequest struct {
	Revision  *int             `json:"revision"`
	Positions []store.Position `json:"positions"`
}

// SetLayoutResponse is the PUT /api/user/layout success body.
type SetLayoutResponse struct {
	Revision int    `json:"revision"`
	Status   string `json:"status"`
}

// LayoutConflictResponse is the 409 answer when the layout revision is stale.
type LayoutConflictResponse struct {
	Error    string `json:"error"`
	Revision int    `json:"revision"`
}
