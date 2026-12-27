// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

func (p *chatProxy) rememberRunTool(runID string, identity hermesToolIdentity) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.runTools == nil {
		p.runTools = map[string]hermesToolIdentity{}
	}
	if len(p.runTools) >= 512 {
		p.runTools = map[string]hermesToolIdentity{}
	}
	p.runTools[runID] = identity
}

func (p *chatProxy) lastRunTool(runID string) (hermesToolIdentity, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if identity, ok := p.runTools[runID]; ok {
		return identity, true
	}
	identity, ok := p.runTools[""]
	return identity, ok
}

// applyBloudApprovalIdentity hides Hermes' trust-gate boilerplate for a known
// Bloud tool: the title and effect already say what happens.
func applyBloudApprovalIdentity(block *chatTranscriptBlock, identity hermesToolIdentity, args map[string]any) {
	if identity.Tier == "" {
		return
	}
	block.Description = ""
	block.Command = identity.Command
	block.Preview = previewFromArgs(args)
}

func (p *chatProxy) translateApproval(ev map[string]any) chatTranscriptBlock {
	args := eventArguments(ev)
	if args == nil {
		args = map[string]any{}
	}
	runID := stringValue(ev, "run_id")
	toolName := stringValue(ev, "tool")
	if toolName == "" {
		toolName = stringValue(ev, "tool_name")
	}
	if toolName == "" {
		toolName = stringValue(ev, "name")
	}
	identity := hermesToolIdentity{}
	if toolName != "" {
		identity = p.enrichTool(toolName, args)
	} else if stored, ok := p.lastRunTool(runID); ok {
		identity = stored
		toolName = stored.Name
	}
	choices := filterApprovalChoices(stringsFromAny(ev["choices"]), identity.Tier)
	block := chatTranscriptBlock{
		Type:                "approval",
		RequestID:           stringValue(ev, "request_id"),
		RunID:               runID,
		Title:               identity.Title,
		Description:         stringValue(ev, "description"),
		Preview:             identity.Preview,
		Command:             stringValue(ev, "command"),
		Choices:             choices,
		App:                 identity.App,
		Display:             identity.Display,
		Icon:                identity.Icon,
		Tool:                identity.Tool,
		Name:                toolName,
		Tier:                identity.Tier,
		Effect:              identity.Effect,
		executionGeneration: ev["execution_generation"],
	}
	if block.Preview == "" {
		block.Preview = previewFromArgs(args)
	}
	if block.Title == "" && block.Description != "" {
		block.Title = block.Description
	}
	if block.Command == "" {
		block.Command = identity.Command
	}
	if block.Effect == "" {
		block.Effect = identity.Effect
	}
	applyBloudApprovalIdentity(&block, identity, args)
	if p.approvalCapabilityOff(block.App, block.Tier) {
		block.CapabilityOff = true
		block.Reason = mcpWriteOffReason
	}
	p.rememberApproval(block)
	return block
}

func numPointer(value any) *float64 {
	if value == nil {
		return nil
	}
	switch v := value.(type) {
	case float64:
		return &v
	case int:
		f := float64(v)
		return &f
	case json.Number:
		f, err := v.Float64()
		if err == nil {
			return &f
		}
	}
	return nil
}

func mapAny(raw any) map[string]any {
	m, _ := raw.(map[string]any)
	return m
}

func (p *chatProxy) translateEvent(ev map[string]any) any {
	if out := p.translateRunLifecycle(ev); out != nil {
		return out
	}
	if out := p.translateMessageEvent(ev); out != nil {
		return out
	}
	return p.translateToolEvent(ev)
}

func (p *chatProxy) translateRunLifecycle(ev map[string]any) any {
	name := stringValue(ev, "event")
	switch name {
	case "run.started", "run.queued":
		status := stringValue(ev, "status")
		if status == "" {
			status = strings.TrimPrefix(name, "run.")
			if status == "started" {
				status = "running"
			}
		}
		return chatRunStateEvent{Type: "run_state", Status: status, RunID: stringValue(ev, "run_id")}
	case "run.completed":
		status := stringValue(ev, "status")
		if status == "" {
			status = "completed"
		}
		output := stringValue(ev, "output")
		if output == "" {
			output = stringValue(ev, "content")
		}
		if output == "" {
			output = lastAssistantContent(ev["messages"])
		}
		return chatProxyDoneEvent{Type: "done", Output: output, Usage: mapAny(ev["usage"]), Status: status}
	case "run.cancelled", "run.interrupted":
		return chatProxyDoneEvent{Type: "done", Status: strings.TrimPrefix(name, "run."), Cancelled: true}
	case "run.failed", "error":
		message := stringValue(ev, "error")
		if message == "" {
			message = stringValue(ev, "message")
		}
		if message == "" {
			message = "the assistant failed to answer"
		}
		return chatProxyErrorEvent{Type: "error", Message: message}
	case "replay.truncated":
		return chatResyncEvent{Type: "resync"}
	}
	return nil
}

func lastAssistantContent(raw any) string {
	rows, ok := raw.([]any)
	if !ok {
		return ""
	}
	for i := len(rows) - 1; i >= 0; i-- {
		row, ok := rows[i].(map[string]any)
		if !ok || jsonString(row, "role") != "assistant" {
			continue
		}
		if calls := parseToolCalls(row["tool_calls"]); len(calls) > 0 {
			continue
		}
		if text := strings.TrimSpace(contentText(row["content"])); text != "" {
			return text
		}
	}
	return ""
}

func (p *chatProxy) translateMessageEvent(ev map[string]any) any {
	switch stringValue(ev, "event") {
	case "message.delta", "assistant.delta":
		// Deltas are token fragments, so their leading and trailing spaces are text.
		text := jsonString(ev, "delta")
		if text == "" {
			text = jsonString(ev, "text")
		}
		return chatProxyDeltaEvent{Type: "delta", Text: text, MessageID: stringValue(ev, "message_id")}
	case "message.interim", "assistant.commentary":
		return chatCommentaryEvent{Type: "commentary", Text: stringValue(ev, "text"), MessageID: stringValue(ev, "message_id")}
	case "reasoning.available":
		return chatReasoningEvent{Type: "reasoning", Text: stringValue(ev, "text"), MessageID: stringValue(ev, "message_id")}
	case "tool.progress":
		if stringValue(ev, "tool_name") == "_thinking" {
			text := stringValue(ev, "delta")
			if text == "" {
				text = stringValue(ev, "text")
			}
			return chatReasoningEvent{Type: "reasoning", Text: text, MessageID: stringValue(ev, "message_id")}
		}
	}
	return nil
}

func (p *chatProxy) translateToolEvent(ev map[string]any) any {
	name := stringValue(ev, "event")
	switch name {
	case "tool.started", "tool.completed", "tool.failed":
		return p.translateToolProgress(name, ev)
	case "approval.request":
		block := p.translateApproval(ev)
		return chatApprovalEvent{
			Type:                "approval",
			RequestID:           block.RequestID,
			RunID:               block.RunID,
			Title:               block.Title,
			Description:         block.Description,
			Command:             block.Command,
			Preview:             block.Preview,
			Effect:              block.Effect,
			Choices:             block.Choices,
			App:                 block.App,
			Display:             block.Display,
			Icon:                block.Icon,
			Tool:                block.Tool,
			Name:                block.Name,
			Tier:                block.Tier,
			CapabilityOff:       block.CapabilityOff,
			Reason:              block.Reason,
			executionGeneration: block.executionGeneration,
		}
	case "approval.responded":
		return chatApprovalAnsweredEvent{
			Type:      "approval_answered",
			RequestID: stringValue(ev, "request_id"),
			Choice:    stringValue(ev, "choice"),
		}
	}
	return nil
}

func (p *chatProxy) translateToolProgress(name string, ev map[string]any) chatProxyToolEvent {
	toolName := stringValue(ev, "tool")
	if toolName == "" {
		toolName = stringValue(ev, "tool_name")
	}
	preview := stringValue(ev, "preview")
	args := eventArguments(ev)
	if preview == "" {
		preview = previewFromArgs(args)
	}
	identity := p.enrichTool(toolName, args)
	identity.Preview = preview
	if name == "tool.started" {
		p.rememberRunTool(stringValue(ev, "run_id"), identity)
	}
	out := chatProxyToolEvent{
		Type:       "tool_" + strings.TrimPrefix(name, "tool."),
		ToolCallID: stringValue(ev, "tool_call_id"),
		Name:       toolName,
		Tool:       identity.Tool,
		Preview:    preview,
		App:        identity.App,
		Display:    identity.Display,
		Icon:       identity.Icon,
		Tier:       identity.Tier,
		Effect:     identity.Effect,
		Command:    identity.Command,
		Title:      identity.Title,
	}
	if name == "tool.failed" {
		out.Error = true
		out.Type = "tool_completed"
	}
	if name == "tool.completed" || name == "tool.failed" {
		out.Duration = numPointer(ev["duration"])
		out.Error = out.Error || jsonBool(ev, "error")
	}
	return out
}

func (p *chatProxy) openRunEvents(ctx context.Context, binding agentAPIBinding, runID, lastEventID string) (*http.Response, error) {
	req, err := p.request(ctx, binding, http.MethodGet, "/v1/runs/"+runID+"/events", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if lastEventID != "" {
		req.Header.Set("Last-Event-ID", lastEventID)
	}
	return p.httpClient().Do(req)
}

type proxyEventTarget struct {
	ctx     context.Context
	binding agentAPIBinding
}

func (p *chatProxy) autoDenyApproval(
	translated any,
	runID string,
	target *proxyEventTarget,
) any {
	approval, ok := translated.(chatApprovalEvent)
	if !ok {
		return translated
	}
	if approval.RunID == "" {
		approval.RunID = runID
	}
	if approval.CapabilityOff && target != nil && approval.RequestID != "" && approval.RunID != "" {
		_ = p.respondHermesApproval(
			target.ctx,
			target.binding,
			approval.RunID,
			approval.RequestID,
			approvalChoiceDeny,
			approval.executionGeneration,
		)
	}
	return approval
}

func (p *chatProxy) pipeHermesFrames(
	w http.ResponseWriter,
	body io.Reader,
	targets ...*proxyEventTarget,
) {
	var target *proxyEventTarget
	if len(targets) > 0 {
		target = targets[0]
	}
	err := readHermesSSE(body, func(frame hermesSSEFrame) bool {
		ev, ok := decodeSSEEvent(frame)
		if !ok {
			return true
		}
		if translated := p.translateEvent(ev); translated != nil {
			translated = p.autoDenyApproval(translated, stringValue(ev, "run_id"), target)
			writeChatSSE(w, frame.id, translated)
		}
		return true
	})
	if err != nil {
		writeChatSSE(w, "", chatProxyErrorEvent{Type: "error", Message: "the assistant stream ended unexpectedly"})
	}
}

func (p *chatProxy) streamHermesEvents(
	w http.ResponseWriter,
	body io.Reader,
	targets ...*proxyEventTarget,
) error {
	if !setSSEHeaders(w) {
		return fmt.Errorf("streaming unsupported")
	}
	p.pipeHermesFrames(w, body, targets...)
	return nil
}
