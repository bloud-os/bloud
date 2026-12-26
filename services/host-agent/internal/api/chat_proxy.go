// SPDX-License-Identifier: AGPL-3.0-only

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bloud-os/bloud/services/host-agent/internal/hostset"
)

type chatProxy struct {
	mod *chatModule
	// hosts resolves the public origin used to compose the Hermes routed
	// endpoint. Nil falls back to the built-in localhost origin.
	hosts *hostset.Resolver
	// client is the HTTP client used for Hermes calls. Tests can replace it.
	client *http.Client

	mu         sync.Mutex
	caps       *hermesCapabilities
	capsErr    string
	activeRuns map[string]*activeChatRun
}

type activeChatRun struct {
	runID string
	key   string
	token string

	mu      sync.Mutex
	frames  []string
	done    bool
	changed chan struct{}
}

type hermesCapabilities struct {
	Features map[string]any `json:"features"`
}

type agentAPIBinding struct {
	Endpoint string
	// GatewayURL is the loopback origin of the agent API listener. Its root serves
	// /api/*, while the routed Endpoint only forwards the /v1 prefix.
	GatewayURL string
	APIKey     string
	ModelName  string
	Version    string
}

// proxy returns the module's proxy state, building it on first use.
func (m *chatModule) proxy() *chatProxy {
	m.proxyOnce.Do(func() {
		m.proxyState = &chatProxy{
			mod:        m,
			client:     &http.Client{},
			activeRuns: map[string]*activeChatRun{},
		}
	})
	return m.proxyState
}

// SetProxyHosts points the proxy at the live address resolver.
func (m *chatModule) SetProxyHosts(hosts *hostset.Resolver) {
	m.proxy().mu.Lock()
	m.proxy().hosts = hosts
	m.proxy().mu.Unlock()
}

// SetProxyHTTPClient substitutes the HTTP client used to dial Hermes.
func (m *chatModule) SetProxyHTTPClient(client *http.Client) {
	if client == nil {
		return
	}
	m.proxy().mu.Lock()
	m.proxy().client = client
	m.proxy().mu.Unlock()
}

func (p *chatProxy) httpClient() *http.Client {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.client == nil {
		p.client = &http.Client{}
	}
	return p.client
}

func (p *chatProxy) publicBaseURL() string {
	p.mu.Lock()
	hosts := p.hosts
	p.mu.Unlock()
	if hosts == nil {
		return hostset.DefaultPublicURL
	}
	return hosts.Get().PrimaryBaseURL()
}

func buildAppSubdomainURL(baseURL, appName string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return baseURL
	}
	parsed.Host = appName + "." + parsed.Host
	return parsed.String()
}

func imageTag(image string) string {
	name := image
	if idx := strings.LastIndex(name, "/"); idx >= 0 {
		name = name[idx+1:]
	}
	if idx := strings.LastIndex(name, ":"); idx >= 0 && idx+1 < len(name) {
		return name[idx+1:]
	}
	return ""
}

func (p *chatProxy) hermesVersion() string {
	if p.mod.catalog == nil {
		return hermesPinnedVersion
	}
	app, err := p.mod.catalog.Get(hermesAppID)
	if err != nil || app == nil {
		return hermesPinnedVersion
	}
	if app.Version != "" {
		return app.Version
	}
	for _, c := range app.Containers {
		if tag := imageTag(c.Image); tag != "" {
			return tag
		}
	}
	return hermesPinnedVersion
}

// resolveAgentBinding reads the Hermes agentApi offer the same way the
// orchestrator does: routed origin plus the gateway port's path prefix, the
// published bearer, and the runtime model name.
func (p *chatProxy) resolveAgentBinding() (agentAPIBinding, bool) {
	if p.mod.catalog == nil || p.mod.secrets == nil {
		return agentAPIBinding{}, false
	}
	app, err := p.mod.catalog.Get(hermesAppID)
	if err != nil || app == nil {
		return agentAPIBinding{}, false
	}
	offer, has := app.Provides["agentApi"]
	if !has {
		return agentAPIBinding{}, false
	}
	key := p.mod.secrets.GetAppSecret(hermesAppID, "apiKey")
	if key == "" {
		return agentAPIBinding{}, false
	}
	prefix := ""
	gatewayURL := ""
	if offer.Port != "" {
		ep := app.ExtraPort(offer.Port)
		if ep == nil {
			return agentAPIBinding{}, false
		}
		prefix = ep.PathPrefix
		gatewayURL = fmt.Sprintf("http://127.0.0.1:%d", ep.Port)
	}
	endpoint := buildAppSubdomainURL(p.publicBaseURL(), app.CatalogID) + prefix
	modelName := offer.Values["modelName"]
	if sliceContainsString(offer.RuntimeValues, "modelName") {
		if v := p.mod.secrets.GetAppContractValue(hermesAppID, "agentApi", "modelName"); v != "" {
			modelName = v
		}
	}
	return agentAPIBinding{
		Endpoint:   endpoint,
		GatewayURL: gatewayURL,
		APIKey:     key,
		ModelName:  modelName,
		Version:    p.hermesVersion(),
	}, true
}

func sliceContainsString(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func (p *chatProxy) apiURL(binding agentAPIBinding, path string) string {
	if strings.HasPrefix(path, "/api/") || path == "/api" {
		return strings.TrimRight(binding.GatewayURL, "/") + path
	}
	base := strings.TrimRight(binding.Endpoint, "/")
	if strings.HasPrefix(path, "/v1/") {
		path = strings.TrimPrefix(path, "/v1")
	}
	return base + path
}

func (p *chatProxy) request(ctx context.Context, binding agentAPIBinding, method, path string, body any) (*http.Request, error) {
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = strings.NewReader(string(encoded))
	}
	req, err := http.NewRequestWithContext(ctx, method, p.apiURL(binding, path), reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+binding.APIKey)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return req, nil
}

func (p *chatProxy) doJSON(ctx context.Context, binding agentAPIBinding, method, path string, body any, out any) (int, error) {
	req, err := p.request(ctx, binding, method, path, body)
	if err != nil {
		return 0, err
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, &hermesHTTPError{Status: resp.StatusCode, Message: hermesErrorText(raw, resp.StatusCode)}
	}
	if out != nil && len(raw) > 0 {
		if err := json.Unmarshal(raw, out); err != nil {
			return resp.StatusCode, fmt.Errorf("decode Hermes response: %w", err)
		}
	}
	return resp.StatusCode, nil
}

func hermesErrorText(raw []byte, status int) string {
	var envelope struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(raw, &envelope) == nil && envelope.Error != nil {
		switch v := envelope.Error.(type) {
		case string:
			if v != "" {
				return v
			}
		case map[string]any:
			if msg := stringValue(v, "message"); msg != "" {
				return msg
			}
		}
	}
	var simple struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(raw, &simple) == nil && simple.Error != "" {
		return simple.Error
	}
	if status > 0 {
		return fmt.Sprintf("Hermes answered %d", status)
	}
	return "Hermes request failed"
}

// capabilities fetches and caches /v1/capabilities. A missing required flag is
// remembered as an error naming the Hermes version.
func (p *chatProxy) capabilities(ctx context.Context, binding agentAPIBinding) error {
	p.mu.Lock()
	if p.caps != nil {
		if err := p.missingCapabilityError(p.caps); err != nil {
			p.mu.Unlock()
			return err
		}
		p.mu.Unlock()
		return nil
	}
	if p.capsErr != "" {
		err := errors.New(p.capsErr)
		p.mu.Unlock()
		return err
	}
	p.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var caps hermesCapabilities
	status, err := p.doJSON(callCtx, binding, http.MethodGet, "/v1/capabilities", nil, &caps)
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		if status == 0 {
			return err
		}
		text := fmt.Sprintf("Hermes %s capabilities failed: %v", binding.Version, err)
		p.mu.Lock()
		p.capsErr = text
		p.mu.Unlock()
		return errors.New(text)
	}
	if err := p.missingCapabilityError(&caps); err != nil {
		p.mu.Lock()
		p.capsErr = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	p.caps = &caps
	p.capsErr = ""
	p.mu.Unlock()
	return nil
}

func (p *chatProxy) missingCapabilityError(caps *hermesCapabilities) error {
	for _, name := range hermesRequiredCapabilities {
		value, ok := caps.Features[name]
		if !ok {
			return fmt.Errorf("hermes %s does not offer the required %q capability", p.hermesVersion(), name)
		}
		if admitted, isBool := value.(bool); isBool && !admitted {
			return fmt.Errorf("hermes %s does not offer the required %q capability", p.hermesVersion(), name)
		}
	}
	return nil
}

func (p *chatProxy) appStatus() (string, *chatStateResponse) {
	if p.mod.apps == nil {
		return "", nil
	}
	app, err := p.mod.apps.GetByCatalogID(hermesAppID)
	if err != nil {
		return "", &chatStateResponse{State: chatStateError, Error: "could not read the Hermes app state", LogsURL: hermesLogsURL}
	}
	if app == nil {
		return "", &chatStateResponse{State: chatStateStarting, Status: "installing"}
	}
	status := string(app.Status)
	if app.Status == "error" || app.Status == "failed" {
		message := app.LastError
		if message == "" {
			message = "Hermes reported an error"
		}
		return status, &chatStateResponse{State: chatStateError, Status: status, Error: message, LogsURL: hermesLogsURL}
	}
	if app.Status != "running" {
		return status, &chatStateResponse{State: chatStateStarting, Status: status}
	}
	return status, nil
}

func (p *chatProxy) state(ctx context.Context) chatStateResponse {
	if p.mod.ai == nil {
		return chatStateResponse{State: chatStateNeedsAI}
	}
	if _, _, ok := p.mod.ai.ResolveInference(); !ok {
		return chatStateResponse{State: chatStateNeedsAI}
	}
	appStatus, problem := p.appStatus()
	if problem != nil {
		return *problem
	}
	binding, ok := p.resolveAgentBinding()
	if !ok {
		return chatStateResponse{State: chatStateStarting, Status: appStatus}
	}
	if err := p.capabilities(ctx, binding); err != nil {
		p.mu.Lock()
		capsErr := p.capsErr
		p.mu.Unlock()
		if capsErr != "" {
			return chatStateResponse{State: chatStateError, Status: appStatus, Error: err.Error(), LogsURL: hermesLogsURL}
		}
		return chatStateResponse{State: chatStateStarting, Status: appStatus}
	}
	return chatStateResponse{State: chatStateReady, Status: appStatus, Model: binding.ModelName}
}

func (m *chatModule) ChatStateHandler() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		respondJSON(w, http.StatusOK, m.proxy().state(r.Context()))
	}
}
