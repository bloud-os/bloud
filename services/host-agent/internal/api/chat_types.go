// SPDX-License-Identifier: AGPL-3.0-only

package api

// chatSessionEvent is the first SSE event of a chat turn.
type chatSessionEvent struct {
	ID   string `json:"id"`
	Type string `json:"type"`
}

// chatToolEvent is one tool call SSE event.
type chatToolEvent struct {
	App     *string `json:"app,omitempty"`
	Display *string `json:"display,omitempty"`
	Name    string  `json:"name"`
	Tool    *string `json:"tool,omitempty"`
	Type    string  `json:"type"`
}

// chatDeltaEvent is one streamed answer delta.
type chatDeltaEvent struct {
	Text string `json:"text"`
	Type string `json:"type"`
}

// chatDoneEvent ends a completed chat turn.
type chatDoneEvent struct {
	Type string `json:"type"`
}

// chatErrorEvent ends a failed chat turn.
type chatErrorEvent struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}
