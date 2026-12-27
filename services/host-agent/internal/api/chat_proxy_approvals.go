// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/go-chi/chi/v5"
)

const (
	mcpWriteOffReason   = "mcp_write_disabled"
	approvalChoiceOnce  = "once"
	approvalChoiceChat  = "session"
	approvalChoiceDeny  = "deny"
	approvalChoiceNever = "always"
)

var errApprovalNotFound = errors.New("no pending approval matches this request")

// filterApprovalChoices keeps only the choices the Bloud chat offers. The
// always grant is never offered, and a destructive tool offers only once and
// deny.
func filterApprovalChoices(raw []string, tier string) []string {
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, choice := range raw {
		switch choice {
		case approvalChoiceNever:
			continue
		case approvalChoiceOnce, approvalChoiceChat, approvalChoiceDeny:
		default:
			continue
		}
		if tier == "destructive" && choice == approvalChoiceChat {
			continue
		}
		if seen[choice] {
			continue
		}
		seen[choice] = true
		out = append(out, choice)
	}
	return out
}

func isBloudWrite(app, tier string) bool {
	return app == "bloud-mcp" && (tier == "change" || tier == "destructive")
}

func (p *chatProxy) approvalCapabilityOff(app, tier string) bool {
	return isBloudWrite(app, tier) && !p.mod.mcpWriteEnabled()
}

func approvalKey(runID, requestID string) string {
	return runID + "\x00" + requestID
}

func (p *chatProxy) rememberApproval(block chatTranscriptBlock) {
	if block.RequestID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.approvals == nil || len(p.approvals) >= 512 {
		p.approvals = map[string]chatTranscriptBlock{}
	}
	p.approvals[approvalKey(block.RunID, block.RequestID)] = block
}

func (p *chatProxy) cachedApproval(runID, requestID string) (chatTranscriptBlock, bool) {
	if requestID == "" {
		return chatTranscriptBlock{}, false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	block, ok := p.approvals[approvalKey(runID, requestID)]
	return block, ok
}

func approvalGenerationValue(raw any) any {
	switch v := raw.(type) {
	case float64:
		if v == float64(int64(v)) {
			return int64(v)
		}
		return v
	case int:
		return int64(v)
	case int64:
		return v
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
	}
	return raw
}

func (p *chatProxy) respondHermesApproval(
	ctx context.Context,
	binding agentAPIBinding,
	runID, requestID, choice string,
	generation ...any,
) error {
	body := map[string]any{"request_id": requestID, "choice": choice}
	if len(generation) > 0 && generation[0] != nil {
		body["execution_generation"] = approvalGenerationValue(generation[0])
	}
	_, err := p.callHermes(
		ctx,
		binding,
		http.MethodPost,
		"/v1/runs/"+url.PathEscape(runID)+"/approval",
		body,
	)
	return err
}

func approvalFromRunStatus(status map[string]any, runID string) map[string]any {
	rawApproval, ok := status["approval"].(map[string]any)
	if !ok {
		rawApproval = approvalFromPendingControls(status["pending_controls"], runID)
	}
	if rawApproval == nil {
		return nil
	}
	if stringValue(rawApproval, "run_id") == "" {
		rawApproval["run_id"] = runID
	}
	return rawApproval
}

func approvalToolName(ev map[string]any) string {
	for _, key := range []string{"tool", "tool_name", "name"} {
		if value := stringValue(ev, key); value != "" {
			return value
		}
	}
	return ""
}

type pendingApprovalTool struct {
	name string
	args map[string]any
}

func completedToolCallIDs(rows []map[string]any) map[string]bool {
	completed := map[string]bool{}
	for _, row := range rows {
		role := jsonString(row, "role")
		if role != "tool" && role != "function" {
			continue
		}
		if id := stringValue(row, "tool_call_id"); id != "" {
			completed[id] = true
		}
	}
	return completed
}

func pendingToolCalls(rows []map[string]any, completed map[string]bool) []pendingApprovalTool {
	var calls []pendingApprovalTool
	for _, row := range rows {
		if jsonString(row, "role") != "assistant" {
			continue
		}
		for _, call := range unwrapToolCalls(parseToolCalls(row["tool_calls"])) {
			id, name, args := toolCallParts(call)
			if name == "" || (id != "" && completed[id]) {
				continue
			}
			if args == nil {
				args = map[string]any{}
			}
			calls = append(calls, pendingApprovalTool{name: name, args: args})
		}
	}
	return calls
}

// pendingToolCallFromRows finds the unresolved tool call in the stored
// transcript. The approval event carries no tool identity, and the in-memory
// cache is empty after a restart.
func pendingToolCallFromRows(rows []map[string]any, approval map[string]any) (string, map[string]any, bool) {
	calls := pendingToolCalls(rows, completedToolCallIDs(rows))
	if len(calls) == 0 {
		return "", nil, false
	}
	if command := stringValue(approval, "command"); command != "" {
		for i := len(calls) - 1; i >= 0; i-- {
			if stringValue(calls[i].args, "command") == command {
				return calls[i].name, calls[i].args, true
			}
		}
	}
	last := calls[len(calls)-1]
	return last.name, last.args, true
}

func (p *chatProxy) resolveApprovalIdentity(
	ctx context.Context,
	binding agentAPIBinding,
	status map[string]any,
	rawApproval map[string]any,
) {
	if approvalToolName(rawApproval) != "" {
		return
	}
	runID := stringValue(rawApproval, "run_id")
	if _, ok := p.lastRunTool(runID); ok {
		return
	}
	sessionID := stringValue(status, "session_id")
	if sessionID == "" {
		sessionID = stringValue(rawApproval, "session_id")
	}
	if sessionID == "" {
		return
	}
	rows, err := p.fetchSessionRows(ctx, binding, sessionID)
	if err != nil {
		return
	}
	name, args, ok := pendingToolCallFromRows(rows, rawApproval)
	if !ok {
		return
	}
	rawApproval["tool"] = name
	rawApproval["arguments"] = args
}

func (p *chatProxy) approvalBlockFromRunStatus(
	ctx context.Context,
	binding agentAPIBinding,
	status map[string]any,
	runID string,
) (chatTranscriptBlock, bool) {
	rawApproval := approvalFromRunStatus(status, runID)
	if rawApproval == nil {
		return chatTranscriptBlock{}, false
	}
	p.resolveApprovalIdentity(ctx, binding, status, rawApproval)
	return p.translateApproval(rawApproval), true
}

func (p *chatProxy) lookupRunApproval(
	ctx context.Context,
	binding agentAPIBinding,
	runID, requestID string,
) (chatTranscriptBlock, error) {
	var status map[string]any
	if _, err := p.doJSON(
		ctx,
		binding,
		http.MethodGet,
		"/v1/runs/"+url.PathEscape(runID),
		nil,
		&status,
	); err != nil {
		return chatTranscriptBlock{}, err
	}
	block, ok := p.approvalBlockFromRunStatus(ctx, binding, status, runID)
	if !ok || block.RequestID != requestID {
		return chatTranscriptBlock{}, errApprovalNotFound
	}
	return block, nil
}

func approvalChoiceError(choice string) string {
	if choice == "" {
		return "choice is required"
	}
	if choice == approvalChoiceNever {
		return "always is never offered"
	}
	switch choice {
	case approvalChoiceOnce, approvalChoiceChat, approvalChoiceDeny:
		return ""
	default:
		return "unknown approval choice"
	}
}

func (p *chatProxy) approvalForRequest(
	ctx context.Context,
	binding agentAPIBinding,
	runID string,
	req chatApprovalChoiceRequest,
) (chatTranscriptBlock, bool, int, string) {
	block, known := p.cachedApproval(runID, req.RequestID)
	if known {
		return block, true, 0, ""
	}
	found, err := p.lookupRunApproval(ctx, binding, runID, req.RequestID)
	if err == nil {
		return found, true, 0, ""
	}
	if errors.Is(err, errApprovalNotFound) {
		return chatTranscriptBlock{}, false, http.StatusConflict, err.Error()
	}
	var hermesErr *hermesHTTPError
	if errors.As(err, &hermesErr) && hermesErr.Status == http.StatusNotFound {
		return chatTranscriptBlock{}, false, 0, ""
	}
	return chatTranscriptBlock{}, false, hermesStatusFor(err), chatErrorMessage(err)
}

// ChatRunApprovalHandler answers one pending approval. It accepts only a
// choice the matching approval request offered, and it answers deny when the
// MCP write capability is off for a Bloud change or destructive tool.
func (m *chatModule) ChatRunApprovalHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proxy := m.proxy()
		binding, ok := proxy.readyBinding(w, r)
		if !ok {
			return
		}
		runID := chi.URLParam(r, "run_id")
		if runID == "" {
			respondError(w, http.StatusBadRequest, "run id is required")
			return
		}
		var req chatApprovalChoiceRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		if req.RequestID == "" {
			respondError(w, http.StatusBadRequest, "request id is required")
			return
		}
		if msg := approvalChoiceError(req.Choice); msg != "" {
			respondError(w, http.StatusBadRequest, msg)
			return
		}

		block, known, status, message := proxy.approvalForRequest(r.Context(), binding, runID, req)
		if status != 0 {
			respondError(w, status, message)
			return
		}
		capabilityOff := proxy.approvalCapabilityOff(block.App, block.Tier)
		forward := req.Choice
		if capabilityOff {
			forward = approvalChoiceDeny
		} else if known && !sliceContainsString(block.Choices, req.Choice) {
			respondError(w, http.StatusBadRequest, "this approval does not offer that choice")
			return
		}
		if err := proxy.respondHermesApproval(r.Context(), binding, runID, req.RequestID, forward, block.executionGeneration); err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		response := chatApprovalAnswerResponse{RequestID: req.RequestID, Choice: forward}
		if capabilityOff {
			response.CapabilityOff = true
			response.Reason = mcpWriteOffReason
		}
		respondJSON(w, http.StatusOK, response)
	}
}

// ChatRunStopHandler cancels one Hermes run.
func (m *chatModule) ChatRunStopHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proxy := m.proxy()
		binding, ok := proxy.readyBinding(w, r)
		if !ok {
			return
		}
		runID := chi.URLParam(r, "run_id")
		if runID == "" {
			respondError(w, http.StatusBadRequest, "run id is required")
			return
		}
		raw, err := proxy.callHermes(
			r.Context(),
			binding,
			http.MethodPost,
			"/v1/runs/"+url.PathEscape(runID)+"/stop",
			nil,
		)
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		var out map[string]any
		if len(raw) > 0 && json.Unmarshal(raw, &out) == nil && out != nil {
			respondJSON(w, http.StatusOK, out)
			return
		}
		respondJSON(w, http.StatusOK, StatusResponse{Status: "cancelled"})
	}
}

func (m *chatModule) ChatRunStatusHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		proxy := m.proxy()
		binding, ok := proxy.readyBinding(w, r)
		if !ok {
			return
		}
		runID := chi.URLParam(r, "run_id")
		if runID == "" {
			respondError(w, http.StatusBadRequest, "run id is required")
			return
		}
		var status map[string]any
		if _, err := proxy.doJSON(r.Context(), binding, http.MethodGet, "/v1/runs/"+runID, nil, &status); err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		if block, hasApproval := proxy.approvalBlockFromRunStatus(r.Context(), binding, status, runID); hasApproval {
			if block.CapabilityOff && block.RequestID != "" {
				_ = proxy.respondHermesApproval(
					r.Context(),
					binding,
					runID,
					block.RequestID,
					approvalChoiceDeny,
					block.executionGeneration,
				)
			}
			status["approval"] = map[string]any{
				"request_id":     block.RequestID,
				"run_id":         block.RunID,
				"title":          block.Title,
				"description":    block.Description,
				"command":        block.Command,
				"preview":        block.Preview,
				"effect":         block.Effect,
				"choices":        block.Choices,
				"app":            block.App,
				"display":        block.Display,
				"icon":           block.Icon,
				"tool":           block.Tool,
				"name":           block.Name,
				"tier":           block.Tier,
				"capability_off": block.CapabilityOff,
				"reason":         block.Reason,
			}
		}
		respondJSON(w, http.StatusOK, status)
	}
}

func approvalFromPendingControls(raw any, runID string) map[string]any {
	rows, ok := raw.([]any)
	if !ok {
		return nil
	}
	for _, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok || stringValue(row, "kind") != "approval" {
			continue
		}
		requestID := stringValue(row, "request_id")
		if requestID == "" {
			requestID = stringValue(row, "prompt_id")
		}
		out := map[string]any{
			"event":                "approval.request",
			"run_id":               runID,
			"request_id":           requestID,
			"description":          stringValue(row, "description"),
			"command":              stringValue(row, "command"),
			"choices":              row["choices"],
			"execution_generation": row["execution_generation"],
		}
		return out
	}
	return nil
}
