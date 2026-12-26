// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"strings"
)

func (p *chatProxy) translateApproval(ev map[string]any) chatTranscriptBlock {
	args := eventArguments(ev)
	if args == nil {
		args = map[string]any{}
	}
	toolName := stringValue(ev, "tool")
	if toolName == "" {
		toolName = stringValue(ev, "tool_name")
	}
	if toolName == "" {
		toolName = stringValue(ev, "name")
	}
	identity := p.enrichTool(toolName, args, stringValue(ev, "preview"))
	choices := stringsFromAny(ev["choices"])
	block := chatTranscriptBlock{
		Type:        "approval",
		RequestID:   stringValue(ev, "request_id"),
		Description: stringValue(ev, "description"),
		Command:     stringValue(ev, "command"),
		Choices:     choices,
		App:         identity.App,
		Display:     identity.Display,
		Icon:        identity.Icon,
		Tool:        identity.Tool,
		Name:        toolName,
		Tier:        identity.Tier,
		Effect:      identity.Effect,
	}
	if block.Command == "" {
		block.Command = identity.Command
	}
	if block.Effect == "" {
		block.Effect = identity.Effect
	}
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
		return chatRunStateEvent{Type: "run_state", Status: status}
	case "run.completed":
		status := stringValue(ev, "status")
		if status == "" {
			status = "completed"
		}
		return chatProxyDoneEvent{Type: "done", Output: stringValue(ev, "output"), Usage: mapAny(ev["usage"]), Status: status}
	case "run.cancelled", "run.interrupted":
		return chatProxyDoneEvent{Type: "done", Status: strings.TrimPrefix(name, "run."), Cancelled: true}
	case "run.failed":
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

func (p *chatProxy) translateMessageEvent(ev map[string]any) any {
	switch stringValue(ev, "event") {
	case "message.delta":
		text := stringValue(ev, "delta")
		if text == "" {
			text = stringValue(ev, "text")
		}
		return chatProxyDeltaEvent{Type: "delta", Text: text, MessageID: stringValue(ev, "message_id")}
	case "message.interim":
		return chatCommentaryEvent{Type: "commentary", Text: stringValue(ev, "text"), MessageID: stringValue(ev, "message_id")}
	case "reasoning.available":
		return chatReasoningEvent{Type: "reasoning", Text: stringValue(ev, "text"), MessageID: stringValue(ev, "message_id")}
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
			Type:        "approval",
			RequestID:   block.RequestID,
			Description: block.Description,
			Command:     block.Command,
			Effect:      block.Effect,
			Choices:     block.Choices,
			App:         block.App,
			Display:     block.Display,
			Icon:        block.Icon,
			Tool:        block.Tool,
			Name:        block.Name,
			Tier:        block.Tier,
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
	identity := p.enrichTool(toolName, eventArguments(ev), preview)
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
