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
	"strings"

	"github.com/go-chi/chi/v5"
)

func mintTurnToken() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", len(hermesRequiredEvents))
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

// reserveTurn enforces one active turn per session. A retry with the same
// Idempotency-Key is allowed through so Hermes can replay its run.
func (p *chatProxy) reserveTurn(sessionID, key string) (string, bool) {
	if sessionID == "" {
		return mintTurnToken(), true
	}
	activeKey := key
	if activeKey == "" {
		activeKey = mintIdempotencyKey()
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.activeRuns == nil {
		p.activeRuns = map[string]activeChatRun{}
	}
	if current, ok := p.activeRuns[sessionID]; ok {
		if activeKey != "" && current.key == activeKey {
			return "", true
		}
		return "", false
	}
	token := mintTurnToken()
	p.activeRuns[sessionID] = activeChatRun{key: activeKey, token: token}
	return token, true
}

func (p *chatProxy) setActiveRun(sessionID, token, runID string) {
	if sessionID == "" || token == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if current, ok := p.activeRuns[sessionID]; ok && current.token == token {
		current.runID = runID
		p.activeRuns[sessionID] = current
	}
}

func (p *chatProxy) releaseTurn(sessionID, token string) {
	if sessionID == "" || token == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if current, ok := p.activeRuns[sessionID]; ok && current.token == token {
		delete(p.activeRuns, sessionID)
	}
}

func writeChatSSE(w http.ResponseWriter, id string, value any) {
	payload, err := json.Marshal(value)
	if err != nil {
		return
	}
	if id != "" {
		_, _ = fmt.Fprintf(w, "id: %s\n", id)
	}
	_, _ = fmt.Fprintf(w, "data: %s\n\n", payload)
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
}

type hermesSSEFrame struct {
	id   string
	data string
}

func readHermesSSE(r io.Reader, emit func(hermesSSEFrame) bool) error {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	var id string
	var data []string
	flush := func() bool {
		if len(data) == 0 && id == "" {
			return true
		}
		frame := hermesSSEFrame{id: id, data: strings.Join(data, "\n")}
		id = ""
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

func (p *chatProxy) pipeHermesFrames(w http.ResponseWriter, body io.Reader) {
	_ = readHermesSSE(body, func(frame hermesSSEFrame) bool {
		if strings.TrimSpace(frame.data) == "" || frame.data == "[DONE]" {
			return true
		}
		var ev map[string]any
		if json.Unmarshal([]byte(frame.data), &ev) != nil {
			return true
		}
		if translated := p.translateEvent(ev); translated != nil {
			writeChatSSE(w, frame.id, translated)
		}
		return true
	})
}

func (p *chatProxy) streamHermesEvents(w http.ResponseWriter, body io.Reader) error {
	if !setSSEHeaders(w) {
		return fmt.Errorf("streaming unsupported")
	}
	p.pipeHermesFrames(w, body)
	return nil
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

func (p *chatProxy) startHermesRun(ctx context.Context, binding agentAPIBinding, sessionID, message, key string) (string, error) {
	req, err := p.request(ctx, binding, http.MethodPost, "/v1/runs", map[string]any{
		"input":      message,
		"session_id": sessionID,
	})
	if err != nil {
		return "", err
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", &hermesHTTPError{Status: resp.StatusCode, Message: hermesErrorText(raw, resp.StatusCode)}
	}
	var accepted struct {
		RunID string `json:"run_id"`
	}
	if err := json.Unmarshal(raw, &accepted); err != nil {
		return "", fmt.Errorf("decode Hermes run admission: %w", err)
	}
	if accepted.RunID == "" {
		return "", fmt.Errorf("hermes admitted no run_id")
	}
	return accepted.RunID, nil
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
) (string, string, string, bool) {
	if sessionID == "" {
		created, err := p.createHermesSession(r.Context(), binding, titleFromMessage(message))
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return "", "", "", false
		}
		sessionID = created.ID
	}
	key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	if key == "" {
		key = mintIdempotencyKey()
	}
	token, reserved := p.reserveTurn(sessionID, key)
	if !reserved {
		respondError(w, http.StatusConflict, "this session already has an active run")
		return "", "", "", false
	}
	return sessionID, key, token, true
}

func (p *chatProxy) serveTurnStream(
	w http.ResponseWriter,
	r *http.Request,
	binding agentAPIBinding,
	sessionID, runID string,
) {
	resp, err := p.openRunEvents(r.Context(), binding, runID, "")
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
	writeChatSSE(w, "", chatSessionEvent{ID: sessionID, Type: "session"})
	p.pipeHermesFrames(w, resp.Body)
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
		sessionID, key, token, ok := proxy.beginTurn(w, r, binding, sessionID, message)
		if !ok {
			return
		}
		defer proxy.releaseTurn(sessionID, token)

		runID, err := proxy.startHermesRun(r.Context(), binding, sessionID, message, key)
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		proxy.setActiveRun(sessionID, token, runID)
		proxy.serveTurnStream(w, r, binding, sessionID, runID)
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
