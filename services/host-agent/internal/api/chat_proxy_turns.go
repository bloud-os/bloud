// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

const chatIdempotencyRetention = 24 * time.Hour

func mintTurnToken() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("turn-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func mintIdempotencyKey() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return mintTurnToken()
	}
	return hex.EncodeToString(b)
}

func (p *chatProxy) setActiveRun(sessionID, token, runID string) {
	if sessionID == "" || token == "" || runID == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if current, ok := p.activeRuns[sessionID]; ok && current.token == token {
		current.runID = runID
	}
}

func (p *chatProxy) releaseTurn(sessionID, token string) {
	if sessionID == "" || token == "" {
		return
	}
	p.mu.Lock()
	var run *activeChatRun
	if current, ok := p.activeRuns[sessionID]; ok && current.token == token {
		run = current
		delete(p.activeRuns, sessionID)
		if run.key != "" && p.idempotent[run.key] == run {
			if run.hasFrames() {
				run.expires = time.Now().Add(chatIdempotencyRetention)
			} else {
				delete(p.idempotent, run.key)
			}
		}
	}
	p.mu.Unlock()
	if run != nil {
		run.finish()
	}
}

func (r *activeChatRun) hasFrames() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.frames) > 0
}

func (r *activeChatRun) publish(frame string) {
	r.mu.Lock()
	if r.done {
		r.mu.Unlock()
		return
	}
	r.frames = append(r.frames, frame)
	close(r.changed)
	r.changed = make(chan struct{})
	r.mu.Unlock()
}

func (r *activeChatRun) finish() {
	r.mu.Lock()
	if !r.done {
		r.done = true
		close(r.changed)
	}
	r.mu.Unlock()
}

func formatChatSSE(id string, value any) string {
	payload, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	if id != "" {
		return fmt.Sprintf("id: %s\ndata: %s\n\n", id, payload)
	}
	return fmt.Sprintf("data: %s\n\n", payload)
}

func writeChatSSE(w http.ResponseWriter, id string, value any) {
	frame := formatChatSSE(id, value)
	if frame == "" {
		return
	}
	_, _ = io.WriteString(w, frame)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

type hermesSSEFrame struct {
	id    string
	event string
	data  string
}

func readHermesSSE(r io.Reader, emit func(hermesSSEFrame) bool) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var id string
	var event string
	var data []string
	flush := func() bool {
		if len(data) == 0 && id == "" && event == "" {
			return true
		}
		frame := hermesSSEFrame{id: id, event: event, data: strings.Join(data, "\n")}
		id = ""
		event = ""
		data = nil
		return emit(frame)
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if !flush() {
				return nil
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "id:"):
			id = strings.TrimSpace(strings.TrimPrefix(line, "id:"))
		case strings.HasPrefix(line, "event:"):
			event = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		case strings.HasPrefix(line, "data:"):
			data = append(data, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	flush()
	return nil
}

func decodeSSEEvent(frame hermesSSEFrame) (map[string]any, bool) {
	if strings.TrimSpace(frame.data) == "" || frame.data == "[DONE]" {
		return nil, false
	}
	var ev map[string]any
	if json.Unmarshal([]byte(frame.data), &ev) != nil {
		return nil, false
	}
	if frame.event != "" && stringValue(ev, "event") == "" {
		ev["event"] = frame.event
	}
	return ev, true
}

func (p *chatProxy) openSessionStream(ctx context.Context, binding agentAPIBinding, sessionID, message string) (*http.Response, error) {
	req, err := p.request(ctx, binding, http.MethodPost, "/api/sessions/"+url.PathEscape(sessionID)+"/chat/stream", map[string]any{
		"message": message,
	})
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	return p.httpClient().Do(req)
}

type turnSSESink struct {
	w   http.ResponseWriter
	run *activeChatRun
}

func (s *turnSSESink) write(id string, value any) {
	frame := formatChatSSE(id, value)
	if frame == "" {
		return
	}
	if s.run != nil {
		s.run.publish(frame)
	}
	if s.w != nil {
		_, _ = io.WriteString(s.w, frame)
		if flusher, ok := s.w.(http.Flusher); ok {
			flusher.Flush()
		}
	}
}

type hermesReasoning struct {
	MessageID string
	Text      string
}

func reasoningFromMessages(raw any) []hermesReasoning {
	rows, ok := raw.([]any)
	if !ok {
		return nil
	}
	var out []hermesReasoning
	for _, rawRow := range rows {
		row, ok := rawRow.(map[string]any)
		if !ok || jsonString(row, "role") != "assistant" {
			continue
		}
		text := stringValue(row, "reasoning")
		if text == "" {
			text = stringValue(row, "reasoning_content")
		}
		if text != "" {
			out = append(out, hermesReasoning{MessageID: messageIDString(row), Text: text})
		}
	}
	return out
}

func reasoningAlreadyEmitted(emitted []hermesReasoning, next hermesReasoning) bool {
	for _, prev := range emitted {
		if prev.Text == next.Text {
			return true
		}
	}
	return false
}

func (p *chatProxy) pipeHermesSessionStream(sink *turnSSESink, body io.Reader, onRunID func(string)) {
	var emittedReasoning []hermesReasoning
	err := readHermesSSE(body, func(frame hermesSSEFrame) bool {
		ev, ok := decodeSSEEvent(frame)
		if !ok {
			return true
		}
		if runID := stringValue(ev, "run_id"); runID != "" && onRunID != nil {
			onRunID(runID)
		}
		name := stringValue(ev, "event")
		if name == "done" {
			return true
		}
		if name == "run.completed" {
			for _, reasoning := range reasoningFromMessages(ev["messages"]) {
				if reasoningAlreadyEmitted(emittedReasoning, reasoning) {
					continue
				}
				emittedReasoning = append(emittedReasoning, reasoning)
				sink.write(frame.id, chatReasoningEvent{Type: "reasoning", Text: reasoning.Text, MessageID: reasoning.MessageID})
			}
		}
		if translated := p.translateEvent(ev); translated != nil {
			if reasoning, ok := translated.(chatReasoningEvent); ok && reasoning.Text != "" {
				emittedReasoning = append(emittedReasoning, hermesReasoning{MessageID: reasoning.MessageID, Text: reasoning.Text})
			}
			sink.write(frame.id, translated)
		}
		return true
	})
	if err != nil {
		sink.write("", chatProxyErrorEvent{Type: "error", Message: "the assistant stream ended unexpectedly"})
	}
}

func (p *chatProxy) createHermesSession(ctx context.Context, binding agentAPIBinding, title string) (ChatSession, error) {
	body := map[string]any{"source": hermesAPIServerSrc}
	if strings.TrimSpace(title) != "" {
		body["title"] = title
	}
	var created struct {
		Session ChatSession `json:"session"`
	}
	if _, err := p.doJSON(ctx, binding, http.MethodPost, "/api/sessions", body, &created); err != nil {
		return ChatSession{}, err
	}
	return created.Session, nil
}

type hermesHTTPError struct {
	Status  int
	Message string
}

func (e *hermesHTTPError) Error() string { return e.Message }

func hermesStatusFor(err error) int {
	if httpErr, ok := err.(*hermesHTTPError); ok && httpErr.Status >= 400 {
		return httpErr.Status
	}
	return http.StatusBadGateway
}

func decodeTurnRequest(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	var req chatTurnRequest
	if !decodeJSONBody(w, r, &req) {
		return "", "", false
	}
	message := strings.TrimSpace(req.Message)
	if message == "" {
		respondError(w, http.StatusBadRequest, "the message is empty")
		return "", "", false
	}
	return strings.TrimSpace(req.SessionID), message, true
}

func (p *chatProxy) readyBinding(w http.ResponseWriter, r *http.Request) (agentAPIBinding, bool) {
	state := p.state(r.Context())
	if state.State == chatStateNeedsAI {
		respondError(w, http.StatusConflict, "no AI provider is configured for inference; add an endpoint under Settings, then AI")
		return agentAPIBinding{}, false
	}
	if state.State != chatStateReady {
		respondError(w, http.StatusServiceUnavailable, state.Error)
		return agentAPIBinding{}, false
	}
	binding, ok := p.resolveAgentBinding()
	if !ok {
		respondError(w, http.StatusServiceUnavailable, "Hermes is not ready")
		return agentAPIBinding{}, false
	}
	return binding, true
}

func (p *chatProxy) beginTurn(
	w http.ResponseWriter,
	r *http.Request,
	binding agentAPIBinding,
	sessionID, message string,
) (string, string, string, *activeChatRun, bool) {
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	run, attached, reserved := p.reserveTurn(sessionID, key)
	if !reserved {
		respondError(w, http.StatusConflict, "this session already has an active run")
		return "", "", "", nil, false
	}
	if attached {
		return sessionID, key, "", run, true
	}
	if sessionID == "" {
		created, err := p.createHermesSession(r.Context(), binding, titleFromMessage(message))
		if err != nil {
			p.cancelTurnReservation(run)
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return "", "", "", nil, false
		}
		sessionID = created.ID
		if !p.bindTurnSession(run, sessionID) {
			respondError(w, http.StatusConflict, "this session already has an active run")
			return "", "", "", nil, false
		}
	}
	return sessionID, key, run.token, nil, true
}

func (p *chatProxy) serveAttachedTurn(w http.ResponseWriter, r *http.Request, run *activeChatRun) {
	if !setSSEHeaders(w) {
		respondError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	idx := 0
	for {
		run.mu.Lock()
		frames := append([]string(nil), run.frames[idx:]...)
		idx += len(frames)
		done := run.done
		changed := run.changed
		run.mu.Unlock()
		for _, frame := range frames {
			_, _ = io.WriteString(w, frame)
			if flusher, ok := w.(http.Flusher); ok {
				flusher.Flush()
			}
		}
		if done {
			return
		}
		select {
		case <-changed:
		case <-r.Context().Done():
			return
		}
	}
}

func (p *chatProxy) serveTurnStream(
	w http.ResponseWriter,
	r *http.Request,
	binding agentAPIBinding,
	sessionID, message, token string,
) {
	resp, err := p.openSessionStream(r.Context(), binding, sessionID, message)
	if err != nil {
		respondError(w, http.StatusBadGateway, "could not open the Hermes run stream: "+err.Error())
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		respondError(w, resp.StatusCode, hermesErrorText(raw, resp.StatusCode))
		return
	}
	if !setSSEHeaders(w) {
		respondError(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	p.mu.Lock()
	run := p.activeRuns[sessionID]
	if run != nil && run.token != token {
		run = nil
	}
	p.mu.Unlock()
	sink := &turnSSESink{w: w, run: run}
	sink.write("", chatSessionEvent{ID: sessionID, Type: "session"})
	p.pipeHermesSessionStream(sink, resp.Body, func(runID string) {
		p.setActiveRun(sessionID, token, runID)
	})
}

func (m *chatModule) ChatTurnHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sessionID, message, ok := decodeTurnRequest(w, r)
		if !ok {
			return
		}
		proxy := m.proxy()
		binding, ok := proxy.readyBinding(w, r)
		if !ok {
			return
		}
		sessionID, _, token, attached, ok := proxy.beginTurn(w, r, binding, sessionID, message)
		if !ok {
			return
		}
		if attached != nil {
			proxy.serveAttachedTurn(w, r, attached)
			return
		}
		defer proxy.releaseTurn(sessionID, token)
		proxy.serveTurnStream(w, r, binding, sessionID, message, token)
	}
}

func (m *chatModule) ChatRunEventsHandler() http.HandlerFunc {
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
		lastID := r.Header.Get("Last-Event-ID")
		if lastID == "" {
			lastID = r.URL.Query().Get("last_event_id")
		}
		resp, err := proxy.openRunEvents(r.Context(), binding, runID, lastID)
		if err != nil {
			respondError(w, http.StatusBadGateway, "could not open the Hermes run stream: "+err.Error())
			return
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			raw, _ := io.ReadAll(resp.Body)
			respondError(w, resp.StatusCode, hermesErrorText(raw, resp.StatusCode))
			return
		}
		if err := proxy.streamHermesEvents(w, resp.Body); err != nil {
			respondError(w, http.StatusInternalServerError, err.Error())
		}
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
		if rawApproval, ok := status["approval"].(map[string]any); ok {
			block := proxy.translateApproval(rawApproval)
			status["approval"] = map[string]any{
				"request_id":  block.RequestID,
				"description": block.Description,
				"command":     block.Command,
				"effect":      block.Effect,
				"choices":     block.Choices,
				"app":         block.App,
				"display":     block.Display,
				"icon":        block.Icon,
				"tool":        block.Tool,
				"name":        block.Name,
				"tier":        block.Tier,
			}
		}
		respondJSON(w, http.StatusOK, status)
	}
}
