// SPDX-License-Identifier: AGPL-3.0-only

// Package agent holds the built-in chat agent runtime: the loop that carries a
// conversation to an OpenAI-compatible endpoint, executes the tools the model
// asks for, and returns the final answer. It is deliberately free of store and
// orchestrator imports, so the API module wires it against any tool set and a
// test can drive it against a fake endpoint.
package agent

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// MaxIterations bounds the tool-call loop. A model that keeps asking for tools
// without converging is a runaway, and the conversation ends with an error
// instead of spending the operator's request budget on it.
const MaxIterations = 8

// requestTimeout bounds one call to the model. A local model on a cold cache
// can be slow, but a call that outlives two minutes is not coming back.
const requestTimeout = 2 * time.Minute

// Message is one turn of the conversation, in the OpenAI chat-completions
// shape. An assistant message that asked for tools carries ToolCalls; the
// message that carries a tool result carries ToolCallID.
type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

// ToolCall is one tool the model asked for. Arguments is the raw JSON object
// the model produced; the tool parses it.
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// FunctionCall names the tool and carries its arguments.
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool is one capability the model can ask for. Fn receives the arguments the
// model produced and returns a value that is JSON-encoded back into the
// conversation. An error from Fn is reported to the model as the tool result,
// so the model can correct itself instead of the loop dying.
type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Fn          func(ctx context.Context, args json.RawMessage) (any, error)
}

// Client dials one OpenAI-compatible endpoint. BaseURL is the canonical
// endpoint URL including any path (the operator's `/v1`); the client appends
// /chat/completions to it, which is the rule the inference package states.
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	Tools   []Tool
	HTTP    *http.Client
}

// NewClient builds a client over the default HTTP client.
func NewClient(baseURL, apiKey, model string, tools []Tool) *Client {
	return &Client{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   model,
		Tools:   tools,
		HTTP:    &http.Client{Timeout: requestTimeout},
	}
}

// chatResponse is one completion the endpoint returned.
type chatResponse struct {
	Message Message
}

// Run carries the conversation to a final assistant answer without streaming.
// It is the non-streaming twin of RunStream, kept for tests and callers that
// only need the final text.
func (c *Client) Run(ctx context.Context, system string, messages []Message) (string, error) {
	msgs := make([]Message, 0, len(messages)+1)
	msgs = append(msgs, Message{Role: "system", Content: system})
	msgs = append(msgs, messages...)

	for range MaxIterations {
		resp, err := c.complete(ctx, msgs)
		if err != nil {
			return "", err
		}
		if len(resp.Message.ToolCalls) == 0 {
			return resp.Message.Content, nil
		}
		msgs = append(msgs, resp.Message)
		for _, tc := range resp.Message.ToolCalls {
			msgs = append(msgs, Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    c.executeTool(ctx, tc),
			})
		}
	}
	return "", fmt.Errorf("the agent did not converge after %d tool rounds", MaxIterations)
}

// RunStream carries the conversation to a final assistant answer, forwarding
// each content delta to onDelta as it arrives and reporting each tool call to
// onTool before it runs. onDelta and onTool may be nil. The returned string is
// the full final answer.
func (c *Client) RunStream(ctx context.Context, system string, messages []Message, onDelta func(string), onTool func(string)) (string, error) {
	msgs := make([]Message, 0, len(messages)+1)
	msgs = append(msgs, Message{Role: "system", Content: system})
	msgs = append(msgs, messages...)

	for range MaxIterations {
		msg, err := c.completeStream(ctx, msgs, onDelta)
		if err != nil {
			return "", err
		}
		if len(msg.ToolCalls) == 0 {
			return msg.Content, nil
		}
		for _, tc := range msg.ToolCalls {
			if onTool != nil {
				onTool(tc.Function.Name)
			}
		}
		msgs = append(msgs, msg)
		for _, tc := range msg.ToolCalls {
			msgs = append(msgs, Message{
				Role:       "tool",
				ToolCallID: tc.ID,
				Content:    c.executeTool(ctx, tc),
			})
		}
	}
	return "", fmt.Errorf("the agent did not converge after %d tool rounds", MaxIterations)
}

// complete sends one chat-completions request and reads back one message.
func (c *Client) complete(ctx context.Context, msgs []Message) (chatResponse, error) {
	body, err := json.Marshal(map[string]any{
		"model":    c.Model,
		"messages": msgs,
		"tools":    c.toolSchemas(),
	})
	if err != nil {
		return chatResponse{}, fmt.Errorf("build request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return chatResponse{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return chatResponse{}, fmt.Errorf("could not reach the model endpoint: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body; nothing to act on

	var parsed struct {
		Choices []struct {
			Message Message `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return chatResponse{}, fmt.Errorf("the model endpoint did not answer in the OpenAI shape: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if parsed.Error != nil && parsed.Error.Message != "" {
			return chatResponse{}, fmt.Errorf("the model endpoint returned %s: %s", resp.Status, parsed.Error.Message)
		}
		return chatResponse{}, fmt.Errorf("the model endpoint returned %s", resp.Status)
	}
	if len(parsed.Choices) == 0 {
		return chatResponse{}, fmt.Errorf("the model endpoint returned no choices")
	}
	return chatResponse{Message: parsed.Choices[0].Message}, nil
}

// streamChunk is one OpenAI streaming delta. reasoning_content is deliberately
// absent: it is the model's scratchpad, not the answer, and forwarding it would
// bury the reply.
type streamChunk struct {
	Choices []struct {
		Delta streamDelta `json:"delta"`
	} `json:"choices"`
}

type streamDelta struct {
	Content   string            `json:"content"`
	ToolCalls []streamToolDelta `json:"tool_calls"`
}

type streamToolDelta struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// completeStream sends one streaming chat-completions request, forwarding each
// content delta to onDelta as it arrives, and returns the assembled message.
// Tool calls arrive split across deltas and are reassembled by index.
func (c *Client) completeStream(ctx context.Context, msgs []Message, onDelta func(string)) (Message, error) {
	body, err := json.Marshal(map[string]any{
		"model":    c.Model,
		"messages": msgs,
		"tools":    c.toolSchemas(),
		"stream":   true,
	})
	if err != nil {
		return Message{}, fmt.Errorf("build request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return Message{}, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return Message{}, fmt.Errorf("could not reach the model endpoint: %w", err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only response body; nothing to act on

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Message{}, streamError(resp)
	}
	return readStream(resp.Body, onDelta)
}

// streamError turns a non-2xx model response into an error, carrying the
// endpoint's own message when it sent one.
func streamError(resp *http.Response) error {
	var parsed struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&parsed)
	if parsed.Error != nil && parsed.Error.Message != "" {
		return fmt.Errorf("the model endpoint returned %s: %s", resp.Status, parsed.Error.Message)
	}
	return fmt.Errorf("the model endpoint returned %s", resp.Status)
}

// readStream reads one server-sent-events body, folding each delta into the
// assembled message and forwarding content deltas to onDelta as they arrive.
func readStream(body io.Reader, onDelta func(string)) (Message, error) {
	var acc Message
	var tools []streamTool

	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		delta := chunk.Choices[0].Delta
		if delta.Content != "" {
			acc.Content += delta.Content
			if onDelta != nil {
				onDelta(delta.Content)
			}
		}
		for _, tc := range delta.ToolCalls {
			tools = foldToolCall(tools, tc)
		}
	}
	if err := scanner.Err(); err != nil {
		return Message{}, fmt.Errorf("read the stream: %w", err)
	}

	for _, t := range tools {
		if t.ID == "" && t.Name == "" {
			continue
		}
		acc.ToolCalls = append(acc.ToolCalls, ToolCall{
			ID:       t.ID,
			Type:     "function",
			Function: FunctionCall{Name: t.Name, Arguments: t.Args},
		})
	}
	return acc, nil
}

// streamTool is one tool call being reassembled from deltas that split it.
type streamTool struct {
	ID   string
	Name string
	Args string
}

// foldToolCall merges one tool-call delta into the reassembly list, growing the
// list to reach the delta's index.
func foldToolCall(tools []streamTool, tc streamToolDelta) []streamTool {
	for len(tools) <= tc.Index {
		tools = append(tools, streamTool{})
	}
	if tc.ID != "" {
		tools[tc.Index].ID = tc.ID
	}
	if tc.Function.Name != "" {
		tools[tc.Index].Name = tc.Function.Name
	}
	tools[tc.Index].Args += tc.Function.Arguments
	return tools
}

// toolSchemas renders the tool list for the request. An empty list is omitted,
// because a server that does not support tools rejects a present-but-empty
// array.
func (c *Client) toolSchemas() []map[string]any {
	if len(c.Tools) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(c.Tools))
	for _, t := range c.Tools {
		out = append(out, map[string]any{
			"type": "function",
			"function": map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"parameters":  t.InputSchema,
			},
		})
	}
	return out
}

// executeTool runs one tool call and renders the result as the string that
// goes back into the conversation. A tool that errors reports its error as the
// result, so the model sees the failure and can act on it.
func (c *Client) executeTool(ctx context.Context, tc ToolCall) string {
	for _, t := range c.Tools {
		if t.Name != tc.Function.Name {
			continue
		}
		args := json.RawMessage(tc.Function.Arguments)
		if len(bytes.TrimSpace(args)) == 0 {
			args = json.RawMessage("{}")
		}
		out, err := t.Fn(ctx, args)
		if err != nil {
			return fmt.Sprintf("error: %s", err)
		}
		encoded, err := json.Marshal(out)
		if err != nil {
			return fmt.Sprintf("error: %s", err)
		}
		return string(encoded)
	}
	return fmt.Sprintf("error: no such tool %q", tc.Function.Name)
}
