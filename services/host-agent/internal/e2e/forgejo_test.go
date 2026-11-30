// SPDX-License-Identifier: AGPL-3.0-only

//go:build integration

package e2e

import (
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var forgejoURL = getEnvDefault("BLOUD_E2E_FORGEJO_URL", "http://localhost:9418")

// TestForgejoInstallViaAPI installs Forgejo through the API. The graph is one
// container: the image ships SQLite, so there is no database node to wait on.
func TestForgejoInstallViaAPI(t *testing.T) {
	postJSON(t, hostAgentURL+"/api/apps/forgejo/install", `{}`, http.StatusAccepted)
	waitAppRunning(t, "forgejo", 10*time.Minute)
	waitHTTPOrFatal(t, 60*time.Second, forgejoURL+"/api/healthz")
}

// TestForgejoRunsOnItsOwnSQLite pins the reason the app is one container. The
// store is the app's own file inside its mounted volume, and nothing else in the
// graph is a database, so a backup of the app directory is a backup of the forge.
func TestForgejoRunsOnItsOwnSQLite(t *testing.T) {
	waitAppRunning(t, "forgejo", 2*time.Minute)

	out, err := exec.Command("podman", "exec", "apps-forgejo",
		"test", "-f", "/var/lib/gitea/data/gitea.db").CombinedOutput()
	if err != nil {
		t.Errorf("Forgejo created no SQLite database: %v: %s", err, strings.TrimSpace(string(out)))
	}

	managed, err := exec.Command("podman", "ps", "-a", "--filter",
		"label=io.bloud.app=forgejo", "--format", "{{.Names}}").Output()
	if err != nil {
		t.Fatalf("podman ps: %v", err)
	}
	names := strings.Fields(string(managed))
	if len(names) != 1 || names[0] != "apps-forgejo" {
		t.Errorf("forgejo graph = %v, want exactly [apps-forgejo]", names)
	}
}

// TestForgejoOffersTheBloudSignIn checks the configurator's outcome where it is
// observable: the source exists in the app's own table, and the sign-in page the
// app serves offers it. A source written to the database but not offered is the
// failure this distinguishes.
func TestForgejoOffersTheBloudSignIn(t *testing.T) {
	waitAppRunning(t, "forgejo", 2*time.Minute)

	out, err := exec.Command("podman", "exec", "apps-forgejo",
		"forgejo", "admin", "auth", "list").CombinedOutput()
	if err != nil {
		t.Fatalf("forgejo admin auth list: %v: %s", err, strings.TrimSpace(string(out)))
	}
	var row string
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && fields[1] == "bloud" {
			row = line
		}
	}
	if row == "" {
		t.Fatalf("no `bloud` sign-in source in the app's table, got: %s", strings.TrimSpace(string(out)))
	}
	if fields := strings.Fields(row); fields[3] != "true" {
		t.Errorf("the bloud sign-in source is disabled: %q", row)
	}

	resp, err := http.Get(forgejoURL + "/user/login")
	if err != nil {
		t.Fatalf("GET /user/login: %v", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(body), `/user/oauth2/bloud`) {
		t.Errorf("the sign-in page offers no Bloud provider, got status %d", resp.StatusCode)
	}
}

// TestForgejoUninstallCleanup uninstalls Forgejo through the API and asserts the
// full cleanup: store entry, container, data directory, routes, and the
// identity-provider objects Bloud created for it on install.
func TestForgejoUninstallCleanup(t *testing.T) {
	postJSON(t, hostAgentURL+"/api/apps/forgejo/uninstall",
		`{"clearData":true}`, http.StatusAccepted)

	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if appStatus(t, "forgejo") == "" {
			break
		}
		time.Sleep(3 * time.Second)
	}
	if status := appStatus(t, "forgejo"); status != "" {
		t.Fatalf("forgejo still listed as installed (status %q)", status)
	}

	if _, err := exec.Command("podman", "container", "exists", "apps-forgejo").CombinedOutput(); err == nil {
		t.Error("apps-forgejo container still exists after uninstall")
	}

	if os.Getenv("BLOUD_DATA_DIR") != "" {
		dataPath := appDataDir("forgejo")
		if _, err := os.Stat(dataPath); err == nil {
			t.Errorf("data directory %s still exists after clearData uninstall", dataPath)
		}
	}

	traefikDir := os.Getenv("BLOUD_TRAEFIK_DYNAMIC_DIR")
	if traefikDir != "" {
		routesPath := filepath.Join(traefikDir, "apps-routes.yml")
		routes, err := os.ReadFile(routesPath)
		if err != nil {
			t.Fatalf("reading %s: %v", routesPath, err)
		}
		if strings.Contains(string(routes), "forgejo") {
			t.Errorf("apps-routes.yml still references forgejo after uninstall")
		}
	}
	t.Log("forgejo fully uninstalled: store, container, data, and routes cleaned up")

	// An orphaned OAuth2 client is stale trust in Authentik with no app behind
	// it, invisible to the dashboard and growing across install cycles.
	if authentikApplicationExists(t, "forgejo") {
		t.Errorf("Authentik application %q still exists after uninstall", "forgejo")
	}
	if p := authentikProviderOrNil(t, "Forgejo OAuth2 Provider"); p != nil {
		t.Errorf("Authentik OAuth2 provider %q still exists after uninstall", p.Name)
	}
	t.Log("forgejo SSO deprovisioned: Authentik application and OAuth2 provider are gone")
}
