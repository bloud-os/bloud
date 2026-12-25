// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"github.com/bloud-os/bloud/services/host-agent/internal/store"
	"github.com/bloud-os/bloud/services/host-agent/internal/system"
)

// ErrorResponse is the shared error body every respondError answer carries.
type ErrorResponse struct {
	Code  string `json:"code"`
	Error string `json:"error"`
}

// HealthResponse is the body of both health probes.
type HealthResponse struct {
	Code   string `json:"code,omitempty"`
	Status string `json:"status"`
}

// StatusResponse is the one-field status acknowledgement several routes return.
type StatusResponse struct {
	Status string `json:"status"`
}

// IntentAcceptedResponse is the 202 answer for a route that only submits an intent.
type IntentAcceptedResponse struct {
	IntentID string `json:"intentId"`
}

// CurrentUserResponse is the signed-in identity returned by GET /api/auth/me.
type CurrentUserResponse struct {
	ID       string     `json:"id"`
	Role     store.Role `json:"role"`
	Username string     `json:"username"`
}

// systemStatusResponse is the host status payload: the cached resource readings
// plus host uptime in seconds, so the Home Server card shows a value the host
// reports rather than a constant.
type systemStatusResponse struct {
	system.Stats
	Uptime uint64 `json:"uptime"`
}
