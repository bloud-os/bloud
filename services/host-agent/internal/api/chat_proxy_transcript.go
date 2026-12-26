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

func commentaryFromCodexItems(raw any) []string {
	var items []any
	switch v := raw.(type) {
	case []any:
		items = v
	case string:
		_ = json.Unmarshal([]byte(v), &items)
	}
	var out []string
	for _, rawItem := range items {
		item, ok := rawItem.(map[string]any)
		if !ok || jsonString(item, "type") != "message" || jsonString(item, "role") != "assistant" {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(jsonString(item, "phase")), "commentary") {
			continue
		}
		if text := strings.TrimSpace(contentText(item["content"])); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func commentaryFromMessage(m map[string]any) []string {
	if parts := stringsFromAny(m["display_commentary"]); len(parts) > 0 {
		return parts
	}
	if parts := stringsFromAny(m["commentary"]); len(parts) > 0 {
		return parts
	}
	return commentaryFromCodexItems(m["codex_message_items"])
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
			blocks = p.appendToolRow(blocks, row, toolIndex)
		}
		blocks = p.appendStoredApproval(blocks, row, baseID)
	}
	return blocks
}

func (p *chatProxy) appendUserBlock(blocks []chatTranscriptBlock, row map[string]any, baseID string) []chatTranscriptBlock {
	text := contentText(row["content"])
	if display := jsonString(row, "display_content"); display != "" {
		text = display
	}
	if text == "" {
		return blocks
	}
	return append(blocks, chatTranscriptBlock{Type: "user", ID: baseID, Role: "user", Text: text})
}

func (p *chatProxy) appendToolRow(blocks []chatTranscriptBlock, row map[string]any, toolIndex map[string]int) []chatTranscriptBlock {
	callID := stringValue(row, "tool_call_id")
	text := truncatePreview(contentText(row["content"]), 500)
	if idx, ok := toolIndex[callID]; ok && callID != "" {
		blocks[idx].Preview = text
		blocks[idx].Status = "completed"
		return blocks
	}
	name := stringValue(row, "tool_name")
	if name == "" {
		name = stringValue(row, "name")
	}
	identity := p.enrichTool(name, nil, "")
	block := chatTranscriptBlock{
		Type: "tool", ID: callID, ToolCallID: callID, Name: name, Tool: identity.Tool,
		Preview: text, App: identity.App, Display: identity.Display, Icon: identity.Icon,
		Tier: identity.Tier, Effect: identity.Effect, Command: identity.Command, Status: "completed",
	}
	if block.ID == "" {
		block.ID = "tool-" + messageIDString(row)
	}
	blocks = append(blocks, block)
	if callID != "" {
		toolIndex[callID] = len(blocks) - 1
	}
	return blocks
}

func assistantContent(row map[string]any) string {
	if display := jsonString(row, "display_content"); display != "" {
		return display
	}
	return contentText(row["content"])
}

func assistantCommentaries(row map[string]any, content string, toolCalls int) []string {
	commentaries := commentaryFromMessage(row)
	if len(commentaries) == 0 && toolCalls > 0 && strings.TrimSpace(content) != "" {
		commentaries = []string{strings.TrimSpace(content)}
	}
	if jsonString(row, "display_kind") == "commentary" && strings.TrimSpace(content) != "" {
		commentaries = append(commentaries, strings.TrimSpace(content))
	}
	return commentaries
}

func assistantReasoning(row map[string]any, commentaries []string) string {
	reasoning := jsonString(row, "display_reasoning")
	if reasoning == "" {
		reasoning = jsonString(row, "reasoning")
	}
	if reasoning == "" {
		reasoning = jsonString(row, "reasoning_content")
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
	calls := parseToolCalls(row["tool_calls"])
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
	identity := p.enrichTool(name, args, preview)
	block := chatTranscriptBlock{
		Type: "tool", ID: callID, ToolCallID: callID, Name: name, Tool: identity.Tool,
		Preview: preview, App: identity.App, Display: identity.Display, Icon: identity.Icon,
		Tier: identity.Tier, Effect: identity.Effect, Command: identity.Command, Status: "started",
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

func (p *chatProxy) appendStoredApproval(blocks []chatTranscriptBlock, row map[string]any, baseID string) []chatTranscriptBlock {
	rawApproval, ok := row["approval"].(map[string]any)
	if !ok {
		rawApproval, ok = row["approval_request"].(map[string]any)
	}
	if !ok {
		return blocks
	}
	evt := p.translateApproval(rawApproval)
	evt.ID = baseID + "-approval"
	blocks = append(blocks, evt)
	if choice := stringValue(row, "choice"); choice != "" {
		blocks = append(blocks, chatTranscriptBlock{
			Type: "approval_answered", ID: baseID + "-approval-answer",
			RequestID: evt.RequestID, Choice: choice,
		})
	}
	return blocks
}
