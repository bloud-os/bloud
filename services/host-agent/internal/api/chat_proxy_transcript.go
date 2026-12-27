// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"encoding/json"
	"fmt"
	"strings"
)

func messageIDString(m map[string]any) string {
	if id, ok := m["id"]; ok && id != nil {
		return fmt.Sprint(id)
	}
	return ""
}

func contentText(raw any) string {
	switch v := raw.(type) {
	case string:
		return v
	case []any:
		var parts []string
		for _, item := range v {
			part, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if text := jsonString(part, "text"); text != "" {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "")
	case map[string]any:
		return jsonString(v, "text")
	}
	return ""
}

func parseToolCalls(raw any) []map[string]any {
	var calls []map[string]any
	switch v := raw.(type) {
	case []any:
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				calls = append(calls, m)
			}
		}
	case string:
		_ = json.Unmarshal([]byte(v), &calls)
	}
	return calls
}

func toolCallParts(call map[string]any) (id, name string, args map[string]any) {
	id = stringValue(call, "id")
	fn, _ := call["function"].(map[string]any)
	if fn == nil {
		fn = call
	}
	name = stringValue(fn, "name")
	args = parseArguments(fn["arguments"])
	if args == nil {
		args = parseArguments(call["arguments"])
	}
	return id, name, args
}

// Hermes can store MCP calls inside its tool_call wrapper. Expand the inner
// calls so the transcript keeps the provider identity the live event carried.
func unwrapToolCalls(calls []map[string]any) []map[string]any {
	var out []map[string]any
	for _, call := range calls {
		id, name, args := toolCallParts(call)
		innerRows, isWrapper := args["calls"].([]any)
		if name != "tool_call" || !isWrapper || len(innerRows) == 0 {
			out = append(out, call)
			continue
		}
		for i, rawInner := range innerRows {
			inner, ok := rawInner.(map[string]any)
			if !ok {
				continue
			}
			innerName := stringValue(inner, "name")
			if innerName == "" {
				continue
			}
			innerID := id
			if len(innerRows) > 1 {
				innerID = fmt.Sprintf("%s-%d", id, i)
			}
			out = append(out, map[string]any{
				"id": innerID,
				"function": map[string]any{
					"name":      innerName,
					"arguments": inner["arguments"],
				},
			})
		}
	}
	if len(out) == 0 {
		return calls
	}
	return out
}

func stringsFromAny(raw any) []string {
	switch v := raw.(type) {
	case string:
		if strings.TrimSpace(v) == "" {
			return nil
		}
		return []string{v}
	case []any:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func removeExactSegments(text string, segments []string) string {
	out := text
	for _, seg := range segments {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = strings.Replace(out, seg, "", 1)
		}
	}
	return strings.TrimSpace(out)
}

func skipTranscriptRow(row map[string]any) bool {
	role := jsonString(row, "role")
	if role == "system" || role == "session_meta" || jsonString(row, "display_kind") == "hidden" {
		return true
	}
	return jsonBool(row, "_compressed_summary")
}

func (p *chatProxy) transcriptBlocks(rows []map[string]any) []chatTranscriptBlock {
	blocks := make([]chatTranscriptBlock, 0, len(rows))
	toolIndex := map[string]int{}
	seq := 0
	nextID := func(prefix string) string {
		seq++
		return fmt.Sprintf("%s-%d", prefix, seq)
	}
	for _, row := range rows {
		if len(row) == 0 || skipTranscriptRow(row) {
			continue
		}
		role := jsonString(row, "role")
		baseID := messageIDString(row)
		if baseID == "" {
			baseID = nextID("m")
		}
		switch role {
		case "user":
			blocks = p.appendUserBlock(blocks, row, baseID)
		case "assistant":
			blocks = p.appendAssistantBlocks(blocks, row, baseID, toolIndex, nextID)
		case "tool", "function":
			blocks = p.appendToolRow(blocks, row, baseID, toolIndex)
		}
	}
	return blocks
}

func (p *chatProxy) appendUserBlock(blocks []chatTranscriptBlock, row map[string]any, baseID string) []chatTranscriptBlock {
	text := contentText(row["content"])
	if text == "" {
		return blocks
	}
	return append(blocks, chatTranscriptBlock{Type: "user", ID: baseID, Role: "user", Text: text})
}

func toolResultStatus(raw string) (status string, hasError bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "completed", false
	}
	var envelope map[string]any
	if json.Unmarshal([]byte(text), &envelope) != nil {
		return "completed", false
	}
	switch strings.ToLower(stringValue(envelope, "status")) {
	case "blocked", "denied", "error", "failed":
		return "error", true
	}
	if errorText := stringValue(envelope, "error"); errorText != "" {
		return "error", true
	}
	if failed, ok := envelope["error"].(bool); ok && failed {
		return "error", true
	}
	if exitCode, ok := envelope["exit_code"].(float64); ok && exitCode != 0 {
		return "error", true
	}
	return "completed", false
}

func (p *chatProxy) appendToolRow(
	blocks []chatTranscriptBlock,
	row map[string]any,
	baseID string,
	toolIndex map[string]int,
) []chatTranscriptBlock {
	callID := stringValue(row, "tool_call_id")
	rawContent := contentText(row["content"])
	text := truncatePreview(rawContent, 500)
	status, hasError := toolResultStatus(rawContent)
	if idx, ok := toolIndex[callID]; ok && callID != "" {
		anchor := &blocks[idx]
		if anchor.Preview == "" {
			anchor.Preview = text
		}
		anchor.Status = status
		anchor.Error = hasError
		return p.appendToolApprovalBlocks(blocks, *anchor, baseID, callID, rawContent)
	}
	name := stringValue(row, "tool_name")
	if name == "" {
		name = stringValue(row, "name")
	}
	identity := p.enrichTool(name, nil)
	anchor := chatTranscriptBlock{
		Type: "tool", ID: callID, ToolCallID: callID, Name: name, Tool: identity.Tool,
		Preview: text, App: identity.App, Display: identity.Display, Icon: identity.Icon,
		Tier: identity.Tier, Title: identity.Title, Effect: identity.Effect, Command: identity.Command,
		Status: status, Error: hasError,
	}
	if anchor.ID == "" {
		anchor.ID = "tool-" + baseID
	}
	blocks = append(blocks, anchor)
	if callID != "" {
		toolIndex[callID] = len(blocks) - 1
	}
	return p.appendToolApprovalBlocks(blocks, anchor, baseID, callID, rawContent)
}

func (p *chatProxy) appendToolApprovalBlocks(
	blocks []chatTranscriptBlock,
	anchor chatTranscriptBlock,
	baseID, callID, rawContent string,
) []chatTranscriptBlock {
	choice, description, ok := approvalFromToolResult(rawContent)
	if !ok {
		return blocks
	}
	requestID := callID
	if requestID == "" {
		requestID = baseID
	}
	capabilityOff := p.approvalCapabilityOff(anchor.App, anchor.Tier)
	reason := ""
	if capabilityOff {
		reason = mcpWriteOffReason
	}
	blocks = append(blocks, chatTranscriptBlock{
		Type:          "approval",
		ID:            baseID + "-approval",
		RequestID:     requestID,
		Title:         anchor.Title,
		Description:   description,
		Preview:       anchor.Preview,
		Command:       anchor.Command,
		App:           anchor.App,
		Display:       anchor.Display,
		Icon:          anchor.Icon,
		Tool:          anchor.Tool,
		Name:          anchor.Name,
		Tier:          anchor.Tier,
		Effect:        anchor.Effect,
		Choice:        choice,
		CapabilityOff: capabilityOff,
		Reason:        reason,
	})
	return append(blocks, chatTranscriptBlock{
		Type:      "approval_answered",
		ID:        baseID + "-approval-answer",
		RequestID: requestID,
		Choice:    choice,
	})
}

func approvalDescriptionFromNote(note string) string {
	lower := strings.ToLower(note)
	start := strings.Index(lower, "approval (")
	if start < 0 {
		return ""
	}
	rest := note[start+len("approval ("):]
	end := strings.Index(rest, ")")
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(rest[:end])
}

func approvalDecisionChoice(note string) string {
	// The parenthetical description can contain any word, so read only the
	// decision suffix after it.
	suffix := note
	if idx := strings.LastIndex(suffix, ")"); idx >= 0 {
		suffix = suffix[idx+1:]
	}
	lower := strings.ToLower(suffix)
	if strings.Contains(lower, "session") || strings.Contains(lower, "for this chat") {
		return "session"
	}
	return "once"
}

// approvalFromToolResult recovers the decision the pinned /messages projection
// retains inside a tool result row. Hermes stores no separate approval row.
func approvalFromToolResult(raw string) (choice, description string, ok bool) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", "", false
	}
	var envelope map[string]any
	if json.Unmarshal([]byte(text), &envelope) == nil {
		if note := stringValue(envelope, "approval"); note != "" && strings.Contains(strings.ToLower(note), "approved") {
			return approvalDecisionChoice(note), approvalDescriptionFromNote(note), true
		}
		errorText := stringValue(envelope, "error")
		summary := stringValue(envelope, "user_summary")
		status := strings.ToLower(stringValue(envelope, "status"))
		combined := strings.ToLower(errorText + " " + summary)
		if status == "blocked" || strings.Contains(combined, "denied") || strings.Contains(combined, "did not approve") {
			return "deny", "", true
		}
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "approved by the user") {
		return approvalDecisionChoice(text), approvalDescriptionFromNote(text), true
	}
	if strings.Contains(lower, "did not approve") || strings.Contains(lower, "user denied") {
		return "deny", "", true
	}
	return "", "", false
}

func assistantContent(row map[string]any) string {
	return contentText(row["content"])
}

func assistantCommentaries(row map[string]any, content string, toolCalls int) []string {
	if strings.TrimSpace(content) == "" {
		return nil
	}
	if toolCalls > 0 || jsonString(row, "display_kind") == "commentary" {
		return []string{strings.TrimSpace(content)}
	}
	return nil
}

func assistantReasoning(row map[string]any, commentaries []string) string {
	reasoning := stringValue(row, "reasoning")
	if reasoning == "" {
		reasoning = stringValue(row, "reasoning_content")
	}
	if reasoning == "" {
		return ""
	}
	if len(commentaries) > 0 {
		reasoning = removeExactSegments(reasoning, commentaries)
	}
	return strings.TrimSpace(reasoning)
}

func (p *chatProxy) appendAssistantBlocks(
	blocks []chatTranscriptBlock,
	row map[string]any,
	baseID string,
	toolIndex map[string]int,
	nextID func(string) string,
) []chatTranscriptBlock {
	calls := unwrapToolCalls(parseToolCalls(row["tool_calls"]))
	content := assistantContent(row)
	commentaries := assistantCommentaries(row, content, len(calls))
	if reasoning := assistantReasoning(row, commentaries); reasoning != "" {
		blocks = append(blocks, chatTranscriptBlock{Type: "reasoning", ID: baseID + "-reasoning", Text: reasoning})
	}
	for i, text := range commentaries {
		blocks = append(blocks, chatTranscriptBlock{
			Type: "commentary", ID: fmt.Sprintf("%s-commentary-%d", baseID, i), Text: text,
		})
	}
	for _, call := range calls {
		blocks = p.appendToolCall(blocks, call, toolIndex, nextID)
	}
	if strings.TrimSpace(content) != "" && len(calls) == 0 {
		blocks = append(blocks, chatTranscriptBlock{Type: "assistant", ID: baseID, Role: "assistant", Text: content})
	}
	return blocks
}

func (p *chatProxy) appendToolCall(
	blocks []chatTranscriptBlock,
	call map[string]any,
	toolIndex map[string]int,
	nextID func(string) string,
) []chatTranscriptBlock {
	callID, name, args := toolCallParts(call)
	preview := previewFromArgs(args)
	identity := p.enrichTool(name, args)
	block := chatTranscriptBlock{
		Type: "tool", ID: callID, ToolCallID: callID, Name: name, Tool: identity.Tool,
		Preview: preview, App: identity.App, Display: identity.Display, Icon: identity.Icon,
		Tier: identity.Tier, Title: identity.Title, Effect: identity.Effect, Command: identity.Command,
		Status: "started",
	}
	if block.Command == "" {
		block.Command = stringValue(args, "command")
	}
	if block.ID == "" {
		block.ID = nextID("tool")
	}
	blocks = append(blocks, block)
	if callID != "" {
		toolIndex[callID] = len(blocks) - 1
	}
	return blocks
}
