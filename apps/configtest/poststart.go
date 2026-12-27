// SPDX-License-Identifier: AGPL-3.0-only

package configtest

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// AnsweringDeps returns a Deps whose HTTP factory records every request and
// answers it from a fake service, so PostStart's network phase can run without
// reaching a real app. The fake answers the few protocol shapes the harness
// probes, so a readiness wait converges instead of burning its budget.
func AnsweringDeps(t *testing.T) (configurator.Deps, *Recorder) {
	t.Helper()
	rec := &Recorder{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.recordCall(r.Method, r.URL.Path)
		_, _ = io.Copy(io.Discard, r.Body)
		writeFakeResponse(w, r)
	}))
	t.Cleanup(srv.Close)
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			rec.record(addr)
			var d net.Dialer
			return d.DialContext(ctx, network, srv.Listener.Addr().String())
		},
	}
	t.Cleanup(transport.CloseIdleConnections)
	deps := configurator.Deps{
		Logger:  quietLogger(),
		Secrets: goldenSecrets{},
		HTTP:    answeringFactory{transport: transport, logger: quietLogger()},
		Runtime: configurator.RuntimeDeps{
			Exec: func(_ context.Context, node string, _ map[string]string, cmd []string) ([]byte, error) {
				rec.recordExec(node, cmd)
				return nil, nil
			},
			RestartContainer: func(_ context.Context, node string) error {
				rec.recordRestart(node)
				return nil
			},
			ContainerRunning: func(context.Context, string) (bool, error) { return true, nil },
		},
	}
	return deps, rec
}

// answeringFactory builds clients on the fake transport and shortens the poll
// sleep, so a wait that does not converge ends within the assertion's context
// deadline instead of sleeping for its full backoff.
type answeringFactory struct {
	transport *http.Transport
	logger    *slog.Logger
}

func (f answeringFactory) New(spec appclient.Spec) *appclient.Client {
	if spec.Transport == nil {
		spec.Transport = f.transport
	}
	if spec.Logger == nil {
		spec.Logger = f.logger
	}
	return appclient.New(spec).WithSleeper(func(time.Duration) { time.Sleep(2 * time.Millisecond) })
}

func postStartIdempotent(t *testing.T, tc Case) error {
	t.Helper()

	deps, rec := AnsweringDeps(t)
	cfg := tc.Cfg
	if cfg == nil {
		var err error
		cfg, err = buildConfigurator(tc.Node, deps)
		if err != nil {
			return fmt.Errorf("build configurator for %s: %w", tc.Node, err)
		}
	}

	dir := t.TempDir()
	bloud := t.TempDir()
	if tc.Preseed != nil {
		if err := tc.Preseed(dir); err != nil {
			return fmt.Errorf("preseed %s: %w", tc.Node, err)
		}
	}

	if _, err := cfg.PreStart(context.Background(), tc.State(dir, bloud)); err != nil {
		return fmt.Errorf("%s: PreStart before PostStart: %w", tc.Node, err)
	}

	if err := runPostStartPass(t, cfg, tc, dir, bloud); err != nil {
		return fmt.Errorf("%s: first PostStart: %w", tc.Node, err)
	}

	before, err := snapshotTree(dir, bloud)
	if err != nil {
		return fmt.Errorf("%s: snapshot before second PostStart: %w", tc.Node, err)
	}
	firstCalls := rec.callCount()

	// Give an in-place rewrite a later timestamp even when the filesystem
	// timestamps have coarse granularity.
	time.Sleep(20 * time.Millisecond)

	if err := runPostStartPass(t, cfg, tc, dir, bloud); err != nil {
		return fmt.Errorf("%s: second PostStart: %w", tc.Node, err)
	}

	after, err := snapshotTree(dir, bloud)
	if err != nil {
		return fmt.Errorf("%s: snapshot after second PostStart: %w", tc.Node, err)
	}
	if err := treeDiffFor(tc.Node, "PostStart", before, after); err != nil {
		return err
	}

	if !tc.AllowPostStartCalls {
		if calls := rec.callsSince(firstCalls); len(calls) > 0 {
			return fmt.Errorf("%s: second PostStart made %d call(s) %v; PostStart must converge without calling again, or the conformance table must declare a documented exception",
				tc.Node, len(calls), calls)
		}
	}
	return nil
}

func runPostStartPass(t *testing.T, cfg configurator.NodeLifecycle, tc Case, dir, bloud string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	return cfg.PostStart(ctx, tc.State(dir, bloud))
}

// fakeJSONResponses are the exact-path fake answers whose shape satisfies the
// apps' readiness and verification probes.
var fakeJSONResponses = map[string]string{
	"/mcp":                              `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2024-11-05","capabilities":{},"serverInfo":{"name":"conformance","version":"1"},"structuredContent":{"degraded":[]},"content":[]}}`,
	"/api/status":                       `{"auth_required":true,"auth_providers":["self-hosted"]}`,
	"/api/v2/app/preferences":           `{"queueing_enabled":true}`,
	"/v1/default/banks":                 `{"banks":[]}`,
	"/identity/sso/prevalidate":         `{"token":"conformance-sso-token"}`,
	"/System/Info/Public":               `{"StartupWizardCompleted":true}`,
	"/api/onboarding":                   `[{"step":"user","done":true},{"step":"core_config","done":true},{"step":"analytics","done":true},{"step":"integration","done":true}]`,
	"/api/auth/status":                  `{"require_auth":true}`,
	"/api/auth/login":                   `{"token":"conformance-token","accessToken":"conformance-token"}`,
	"/auth/login":                       `{"token":"conformance-token"}`,
	"/auth/createAdmin":                 `{"token":"conformance-token"}`,
	"/api/v3/core/users/":               `{"results":[]}`,
	"/api/token/":                       `{"token":"conformance-token"}`,
	"/_matrix/client/v3/login":          `{"user_id":"@bloud-bot:localhost","access_token":"conformance-token","device_id":"DEVICE"}`,
	"/_matrix/client/v3/account/whoami": `{"user_id":"@bloud-bot:localhost"}`,
	"/api/api-keys/me":                  `{}`,
	"/Library/VirtualFolders":           `[]`,
	"/api/v1/rootfolder":                `[]`,
	"/api/v3/rootfolder":                `[]`,
	"/api/v1/applications":              `[]`,
	"/api/v1/metadataprofile":           `[{"id":1}]`,
	"/api/v1/qualityprofile":            `[{"id":1}]`,
}

func writeFakeResponse(w http.ResponseWriter, r *http.Request) {
	status := http.StatusOK
	contentType := "application/json"
	body := fakeJSONResponses[r.URL.Path]
	if body == "" {
		var special bool
		body, contentType, status, special = fakeSpecialResponse(w, r)
		if !special {
			body = "{}"
		}
	}
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

func fakeSpecialResponse(w http.ResponseWriter, r *http.Request) (body, contentType string, status int, handled bool) {
	if body, status, handled = fakeMethodResponse(r); handled {
		return body, "application/json", status, true
	}
	contentType = "application/json"
	status = http.StatusOK
	switch {
	case strings.HasSuffix(r.URL.Path, "/config/host"):
		return `{"authenticationMethod":"external","authenticationRequired":"enabled"}`, contentType, status, true
	case strings.HasSuffix(r.URL.Path, "/api/oauth/preflight"):
		return `{"url":"http://sso.localhost:8080/application/o/authorize/"}`, contentType, status, true
	case r.URL.Path == "/js/config.js":
		return `var penpotFlags = "enable-mcp enable-admin-console disable-registration enable-login-with-oidc enable-oidc-registration";`, "application/javascript", status, true
	case r.URL.Path == "/identity/connect/authorize" || strings.HasPrefix(r.URL.Path, "/accounts/oidc/"):
		w.Header().Set("Location", "http://sso.localhost:8080/application/o/authorize/")
		return "", contentType, http.StatusFound, true
	case r.URL.Path == "/accounts/login/":
		return `<input name="csrfmiddlewaretoken" value="conformance-csrf"> /accounts/oidc/bloud/login/`, "text/html", status, true
	case r.URL.Path == "/bloud-probe/":
		return "{}", contentType, http.StatusUnauthorized, true
	}
	return "", contentType, status, false
}

func fakeMethodResponse(r *http.Request) (body string, status int, handled bool) {
	switch r.URL.Path {
	case "/_synapse/admin/v1/register":
		if r.Method == http.MethodGet {
			return `{"nonce":"conformance-nonce"}`, http.StatusOK, true
		}
		return `{"user_id":"@bloud-bot:localhost","access_token":"conformance-token","device_id":"DEVICE"}`, http.StatusOK, true
	case "/api/auth/admin-sign-up":
		return "{}", http.StatusCreated, true
	case "/api/api-keys":
		return `{"id":"1","secret":"conformance-secret"}`, http.StatusCreated, true
	case "/api/auth/users":
		if r.Method == http.MethodPost {
			return `{}`, http.StatusCreated, true
		}
		return `{"users":[]}`, http.StatusOK, true
	case "/api/groups/":
		if r.Method == http.MethodPost {
			return `{}`, http.StatusCreated, true
		}
		return `{"results":[]}`, http.StatusOK, true
	case "/api/user":
		if r.Method == http.MethodGet {
			return "[]", http.StatusOK, true
		}
		return "{}", http.StatusOK, true
	}
	if strings.HasSuffix(r.URL.Path, "/displayname") {
		if r.Method == http.MethodGet {
			return `{"displayname":"Bloud Bot"}`, http.StatusOK, true
		}
		return "{}", http.StatusOK, true
	}
	return "", http.StatusOK, false
}
