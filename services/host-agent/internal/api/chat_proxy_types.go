// SPDX-License-Identifier: AGPL-3.0-only

package api

// The pinned Hermes release and the API surface this proxy depends on. The
// contract test checks these values against the pinned image.
const (
	hermesPinnedImage   = "docker.io/nousresearch/hermes-agent:v0.23.6"
	hermesPinnedVersion = "v0.23.6"
	hermesAppID         = "hermes"
	hermesLogsURL       = "/logs?app=hermes"
)

var hermesRequiredCapabilities = []string{
	"run_events_sse",
	"run_approval_response",
	"session_resources",
	"session_chat_streaming",
}

var hermesRequiredEvents = []string{
	"run.started",
	"assistant.delta",
	"assistant.commentary",
	"tool.progress",
	"tool.started",
	"tool.completed",
	"tool.failed",
	"approval.request",
	"assistant.completed",
	"run.completed",
	"error",
	"done",
}

type hermesRequiredEndpoint struct {
	Method string
	Path   string
}

var hermesRequiredEndpoints = []hermesRequiredEndpoint{
	{"GET", "/v1/capabilities"},
	{"GET", "/v1/runs/{run_id}"},
	{"GET", "/v1/runs/{run_id}/events"},
	{"POST", "/v1/runs/{run_id}/approval"},
	{"POST", "/v1/runs/{run_id}/stop"},
	{"GET", "/api/sessions"},
	{"POST", "/api/sessions"},
	{"GET", "/api/sessions/{session_id}"},
	{"PATCH", "/api/sessions/{session_id}"},
	{"DELETE", "/api/sessions/{session_id}"},
	{"GET", "/api/sessions/{session_id}/messages"},
	{"POST", "/api/sessions/{session_id}/chat/stream"},
}

// Chat state values the page understands.
const (
	chatStateNeedsAI   = "needs_ai"
	chatStateStarting  = "starting"
	chatStateReady     = "ready"
	chatStateError     = "error"
	hermesAPIServerSrc = "api_server"
)

type chatStateResponse struct {
	State   string `json:"state"`
	Status  string `json:"status,omitempty"`
	Error   string `json:"error,omitempty"`
	LogsURL string `json:"logs_url,omitempty"`
	Model   string `json:"model,omitempty"`
}

type chatTurnRequest struct {
	SessionID string `json:"session_id"`
	Message   string `json:"message"`
}

type chatSessionRenameRequest struct {
	Title string `json:"title"`
}

type chatApprovalChoiceRequest struct {
	RequestID string `json:"request_id"`
	Choice    string `json:"choice"`
}

type chatApprovalAnswerResponse struct {
	RequestID     string `json:"request_id"`
	Choice        string `json:"choice"`
	CapabilityOff bool   `json:"capability_off,omitempty"`
	Reason        string `json:"reason,omitempty"`
}

// ChatSession is the session shape the chat page uses. It mirrors the safe
// fields Hermes returns from /api/sessions.
type ChatSession struct {
	ID           string  `json:"id"`
	Source       string  `json:"source,omitempty"`
	Title        string  `json:"title,omitempty"`
	Model        string  `json:"model,omitempty"`
	StartedAt    float64 `json:"started_at,omitempty"`
	LastActive   float64 `json:"last_active,omitempty"`
	MessageCount int     `json:"message_count,omitempty"`
	Preview      string  `json:"preview,omitempty"`
	ParentID     string  `json:"parent_session_id,omitempty"`
}

type chatTranscriptBlock struct {
	Type          string   `json:"type"`
	ID            string   `json:"id,omitempty"`
	Role          string   `json:"role,omitempty"`
	Text          string   `json:"text,omitempty"`
	ToolCallID    string   `json:"tool_call_id,omitempty"`
	Name          string   `json:"name,omitempty"`
	Tool          string   `json:"tool,omitempty"`
	Preview       string   `json:"preview,omitempty"`
	App           string   `json:"app,omitempty"`
	Display       string   `json:"display,omitempty"`
	Icon          string   `json:"icon,omitempty"`
	Tier          string   `json:"tier,omitempty"`
	Effect        string   `json:"effect,omitempty"`
	Command       string   `json:"command,omitempty"`
	Status        string   `json:"status,omitempty"`
	Error         bool     `json:"error,omitempty"`
	Duration      *float64 `json:"duration,omitempty"`
	RequestID     string   `json:"request_id,omitempty"`
	RunID         string   `json:"run_id,omitempty"`
	Title         string   `json:"title,omitempty"`
	Description   string   `json:"description,omitempty"`
	Choices       []string `json:"choices,omitempty"`
	Choice        string   `json:"choice,omitempty"`
	CapabilityOff bool     `json:"capability_off,omitempty"`
	Reason        string   `json:"reason,omitempty"`
	Cancelled     bool     `json:"cancelled,omitempty"`
	Message       string   `json:"message,omitempty"`

	executionGeneration any
}

type chatSessionResponse struct {
	Session  ChatSession           `json:"session"`
	Messages []chatTranscriptBlock `json:"messages"`
	Blocks   []chatTranscriptBlock `json:"blocks"`
}

// Event shapes emitted by the chat proxy over SSE. Type selects the variant.
type chatRunStateEvent struct {
	Type   string `json:"type"`
	Status string `json:"status"`
	RunID  string `json:"run_id,omitempty"`
}

type chatProxyDeltaEvent struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	MessageID string `json:"message_id,omitempty"`
}

type chatCommentaryEvent struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	MessageID string `json:"message_id,omitempty"`
}

type chatReasoningEvent struct {
	Type      string `json:"type"`
	Text      string `json:"text"`
	MessageID string `json:"message_id,omitempty"`
}

type chatProxyToolEvent struct {
	Type       string   `json:"type"`
	ToolCallID string   `json:"tool_call_id,omitempty"`
	Name       string   `json:"name,omitempty"`
	Tool       string   `json:"tool,omitempty"`
	Preview    string   `json:"preview,omitempty"`
	App        string   `json:"app,omitempty"`
	Display    string   `json:"display,omitempty"`
	Icon       string   `json:"icon,omitempty"`
	Tier       string   `json:"tier,omitempty"`
	Effect     string   `json:"effect,omitempty"`
	Command    string   `json:"command,omitempty"`
	Title      string   `json:"title,omitempty"`
	Duration   *float64 `json:"duration,omitempty"`
	Error      bool     `json:"error,omitempty"`
}

type chatApprovalEvent struct {
	Type          string   `json:"type"`
	RequestID     string   `json:"request_id,omitempty"`
	RunID         string   `json:"run_id,omitempty"`
	Title         string   `json:"title,omitempty"`
	Description   string   `json:"description,omitempty"`
	Command       string   `json:"command,omitempty"`
	Preview       string   `json:"preview,omitempty"`
	Effect        string   `json:"effect,omitempty"`
	Choices       []string `json:"choices,omitempty"`
	App           string   `json:"app,omitempty"`
	Display       string   `json:"display,omitempty"`
	Icon          string   `json:"icon,omitempty"`
	Tool          string   `json:"tool,omitempty"`
	Name          string   `json:"name,omitempty"`
	Tier          string   `json:"tier,omitempty"`
	CapabilityOff bool     `json:"capability_off,omitempty"`
	Reason        string   `json:"reason,omitempty"`

	executionGeneration any
}

type chatApprovalAnsweredEvent struct {
	Type      string `json:"type"`
	RequestID string `json:"request_id,omitempty"`
	Choice    string `json:"choice"`
}

type chatProxyDoneEvent struct {
	Type      string         `json:"type"`
	Output    string         `json:"output,omitempty"`
	Usage     map[string]any `json:"usage,omitempty"`
	Status    string         `json:"status,omitempty"`
	Cancelled bool           `json:"cancelled,omitempty"`
}

type chatProxyErrorEvent struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

type chatResyncEvent struct {
	Type string `json:"type"`
}
