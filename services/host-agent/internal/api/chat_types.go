// SPDX-License-Identifier: AGPL-3.0-only

package api

// chatSessionEvent is the first SSE event of a chat turn.
type chatSessionEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}
