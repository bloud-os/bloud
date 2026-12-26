// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
)

func decodeHermesResponse(resp *http.Response) (json.RawMessage, error) {
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &hermesHTTPError{Status: resp.StatusCode, Message: hermesErrorText(raw, resp.StatusCode)}
	}
	return raw, nil
}

func (p *chatProxy) callHermes(ctx context.Context, binding agentAPIBinding, method, path string, body any) (json.RawMessage, error) {
	req, err := p.request(ctx, binding, method, path, body)
	if err != nil {
		return nil, err
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	return decodeHermesResponse(resp)
}

func rawArrayFromEnvelope(raw json.RawMessage, keys ...string) []json.RawMessage {
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		return arr
	}
	var env struct {
		Data    []json.RawMessage `json:"data"`
		Session json.RawMessage   `json:"session"`
	}
	if json.Unmarshal(raw, &env) == nil {
		if len(env.Data) > 0 || len(keys) > 0 && keys[0] == "data" {
			return env.Data
		}
	}
	return nil
}

func decodeSession(raw json.RawMessage) ChatSession {
	var env struct {
		Session json.RawMessage `json:"session"`
	}
	var session ChatSession
	if json.Unmarshal(raw, &env) == nil && len(env.Session) > 0 {
		_ = json.Unmarshal(env.Session, &session)
		return session
	}
	_ = json.Unmarshal(raw, &session)
	return session
}

func (p *chatProxy) hermesReadyForSessions(w http.ResponseWriter, _ *http.Request) (agentAPIBinding, bool) {
	binding, ok := p.resolveAgentBinding()
	if !ok {
		respondError(w, http.StatusServiceUnavailable, "Hermes is not ready")
		return agentAPIBinding{}, false
	}
	return binding, true
}

func (m *chatModule) ProxyListSessionsHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binding, ok := m.proxy().hermesReadyForSessions(w, r)
		if !ok {
			return
		}
		query := r.URL.Query()
		params := url.Values{}
		params.Set("source", hermesAPIServerSrc)
		for _, key := range []string{"limit", "offset", "include_children"} {
			if value := query.Get(key); value != "" {
				params.Set(key, value)
			}
		}
		raw, err := m.proxy().callHermes(r.Context(), binding, http.MethodGet, "/api/sessions?"+params.Encode(), nil)
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		items := rawArrayFromEnvelope(raw)
		sessions := make([]ChatSession, 0, len(items))
		for _, item := range items {
			var probe struct {
				Source string `json:"source"`
			}
			_ = json.Unmarshal(item, &probe)
			if probe.Source != "" && probe.Source != hermesAPIServerSrc {
				continue
			}
			sessions = append(sessions, decodeSession(item))
		}
		respondJSON(w, http.StatusOK, sessions)
	}
}

func (m *chatModule) ProxyCreateSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binding, ok := m.proxy().hermesReadyForSessions(w, r)
		if !ok {
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			respondError(w, http.StatusBadRequest, "invalid request body")
			return
		}
		if body == nil {
			body = map[string]any{}
		}
		// Every browser chat session carries the api_server source, because the
		// list route returns only that source.
		body["source"] = hermesAPIServerSrc
		raw, err := m.proxy().callHermes(r.Context(), binding, http.MethodPost, "/api/sessions", body)
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		session := decodeSession(raw)
		respondJSON(w, http.StatusOK, chatSessionResponse{
			Session:  session,
			Messages: []chatTranscriptBlock{},
			Blocks:   []chatTranscriptBlock{},
		})
	}
}

func (p *chatProxy) fetchSessionRows(ctx context.Context, binding agentAPIBinding, sessionID string) ([]map[string]any, error) {
	pathID := url.PathEscape(sessionID)
	rawMessages, err := p.callHermes(ctx, binding, http.MethodGet, "/api/sessions/"+pathID+"/messages?limit=500&order=latest", nil)
	if err != nil {
		return nil, err
	}
	var rows []map[string]any
	if arr := rawArrayFromEnvelope(rawMessages, "data"); arr != nil {
		rows = make([]map[string]any, 0, len(arr))
		for _, item := range arr {
			var row map[string]any
			if json.Unmarshal(item, &row) == nil {
				rows = append(rows, row)
			}
		}
	} else if direct := rawArrayFromEnvelope(rawMessages); direct != nil {
		for _, item := range direct {
			var row map[string]any
			if json.Unmarshal(item, &row) == nil {
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

func (p *chatProxy) fetchSessionDetail(ctx context.Context, binding agentAPIBinding, sessionID string) (chatSessionResponse, error) {
	pathID := url.PathEscape(sessionID)
	rawSession, err := p.callHermes(ctx, binding, http.MethodGet, "/api/sessions/"+pathID, nil)
	if err != nil {
		return chatSessionResponse{}, err
	}
	session := decodeSession(rawSession)
	rows, err := p.fetchSessionRows(ctx, binding, sessionID)
	if err != nil {
		return chatSessionResponse{}, err
	}
	blocks := p.transcriptBlocks(rows)
	return chatSessionResponse{Session: session, Messages: blocks, Blocks: blocks}, nil
}

func (m *chatModule) ProxyGetSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binding, ok := m.proxy().hermesReadyForSessions(w, r)
		if !ok {
			return
		}
		id := chi.URLParam(r, "id")
		detail, err := m.proxy().fetchSessionDetail(r.Context(), binding, id)
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		respondJSON(w, http.StatusOK, detail)
	}
}

func (m *chatModule) ProxyRenameSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binding, ok := m.proxy().hermesReadyForSessions(w, r)
		if !ok {
			return
		}
		var req chatSessionRenameRequest
		if !decodeJSONBody(w, r, &req) {
			return
		}
		id := chi.URLParam(r, "id")
		raw, err := m.proxy().callHermes(r.Context(), binding, http.MethodPatch, "/api/sessions/"+url.PathEscape(id), map[string]any{"title": req.Title})
		if err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		session := decodeSession(raw)
		respondJSON(w, http.StatusOK, chatSessionResponse{
			Session:  session,
			Messages: []chatTranscriptBlock{},
			Blocks:   []chatTranscriptBlock{},
		})
	}
}

func (m *chatModule) ProxyDeleteSessionHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		binding, ok := m.proxy().hermesReadyForSessions(w, r)
		if !ok {
			return
		}
		id := chi.URLParam(r, "id")
		if _, err := m.proxy().callHermes(r.Context(), binding, http.MethodDelete, "/api/sessions/"+url.PathEscape(id), nil); err != nil {
			respondError(w, hermesStatusFor(err), chatErrorMessage(err))
			return
		}
		respondJSON(w, http.StatusOK, StatusResponse{Status: "deleted"})
	}
}

func chatErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	if httpErr, ok := err.(*hermesHTTPError); ok && httpErr.Message != "" {
		return httpErr.Message
	}
	text := strings.TrimSpace(err.Error())
	if text == "" {
		return "Hermes request failed"
	}
	return text
}
