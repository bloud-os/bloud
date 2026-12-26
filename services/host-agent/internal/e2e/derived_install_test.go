// SPDX-License-Identifier: AGPL-3.0-only

//go:build integration

package e2e

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// derivedApp is one installed app with the derived flag this test checks.
type derivedApp struct {
	CatalogID string `json:"catalog_id"`
	Status    string `json:"status"`
	Derived   bool   `json:"derived"`
}

func fetchDerivedInstalled(t *testing.T) map[string]derivedApp {
	t.Helper()
	resp := agentGet(t, hostAgentURL+"/api/apps/installed")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /api/apps/installed: status %d: %s", resp.StatusCode, data)
	}
	var payload struct {
		Apps []derivedApp `json:"apps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	out := make(map[string]derivedApp, len(payload.Apps))
	for _, app := range payload.Apps {
		out[app.CatalogID] = app
	}
	return out
}

func waitForInstallPresence(t *testing.T, catalogID string, want bool, timeout time.Duration) derivedApp {
	t.Helper()
	deadline := time.Now().Add(timeout)
	last := "not installed"
	for time.Now().Before(deadline) {
		installed := fetchDerivedInstalled(t)
		app, ok := installed[catalogID]
		if !ok {
			last = "not installed"
			if !want {
				return app
			}
		} else {
			last = app.Status
			if want && app.Status == "running" {
				return app
			}
		}
		time.Sleep(3 * time.Second)
	}
	t.Fatalf("%s did not become %v within %s (last state %q)", catalogID, want, timeout, last)
	return derivedApp{}
}

func setInferenceSelection(t *testing.T, endpointID, model string) {
	t.Helper()
	body := fmt.Sprintf(`{"endpointId":%q,"model":%q}`, endpointID, model)
	agentPut(t, hostAgentURL+"/api/settings/ai/capabilities/inference", body, http.StatusOK)
}

func deleteAIEndpoint(t *testing.T, id string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodDelete, hostAgentURL+"/api/settings/ai/endpoints/"+id, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := agentClient(t).Do(req)
	if err != nil {
		t.Fatalf("DELETE endpoint: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNotFound {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("DELETE endpoint: status %d: %s", resp.StatusCode, data)
	}
}

func catalogIDs(t *testing.T) map[string]bool {
	t.Helper()
	resp := agentGet(t, hostAgentURL+"/api/apps")
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("GET /api/apps: status %d: %s", resp.StatusCode, data)
	}
	var payload struct {
		Apps []struct {
			CatalogID string `json:"catalogId"`
		} `json:"apps"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, app := range payload.Apps {
		out[app.CatalogID] = true
	}
	return out
}

func expectDerivedRefusal(t *testing.T, action, catalogID string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost,
		fmt.Sprintf("%s/api/apps/%s/%s", hostAgentURL, catalogID, action), strings.NewReader(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := agentClient(t).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", action, catalogID, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("%s %s: status %d (want 409): %s", action, catalogID, resp.StatusCode, data)
	}
	if !strings.Contains(string(data), "inference") {
		t.Fatalf("%s %s refusal does not name the controlling condition: %s", action, catalogID, data)
	}
}

// TestDerivedInstallFromInference drives the real derived-install pass:
// installing a target app while inference resolves brings Hermes and the
// target's wrapper; clearing inference removes them and keeps their data;
// setting inference again restores them.
func TestDerivedInstallFromInference(t *testing.T) {
	const target = "radicale"
	const wrapper = "dav-mcp"

	// Clean slate: no inference, no target, no endpoint from an earlier run.
	setInferenceSelection(t, "", "")
	ensureAppUninstalled(t, target)
	waitForInstallPresence(t, "hermes", false, 2*time.Minute)
	waitForInstallPresence(t, wrapper, false, 2*time.Minute)

	postJSON(t, hostAgentURL+"/api/apps/"+target+"/install", `{}`, http.StatusAccepted)
	waitAppRunning(t, target, 6*time.Minute)

	installed := fetchDerivedInstalled(t)
	if _, ok := installed["hermes"]; ok {
		t.Fatal("hermes installed while inference is unset")
	}
	if _, ok := installed[wrapper]; ok {
		t.Fatalf("%s installed while inference is unset", wrapper)
	}

	endpoint := createTranscriptionEndpoint(t, "https://inference.invalid.test/v1")
	setInferenceSelection(t, endpoint.ID, "e2e-model")

	// Cleanup: clear inference and uninstall the manual target so the next test
	// starts from the same clean state. The endpoint is removed after the
	// capability is cleared, so no endpoint record outlives the test.
	defer func() {
		setInferenceSelection(t, "", "")
		waitForInstallPresence(t, "hermes", false, 5*time.Minute)
		waitForInstallPresence(t, wrapper, false, 5*time.Minute)
		deleteAIEndpoint(t, endpoint.ID)
		if appStatus(t, target) != "" {
			_ = postUninstall(target)
		}
	}()

	hermes := waitForInstallPresence(t, "hermes", true, 10*time.Minute)
	if !hermes.Derived {
		t.Fatal("hermes is installed but not marked derived")
	}
	dav := waitForInstallPresence(t, wrapper, true, 10*time.Minute)
	if !dav.Derived {
		t.Fatalf("%s is installed but not marked derived", wrapper)
	}
	if _, ok := fetchDerivedInstalled(t)["arr-mcp"]; ok {
		t.Fatal("arr-mcp installed with none of its targets installed")
	}

	catalog := catalogIDs(t)
	for _, id := range []string{"hermes", wrapper} {
		if catalog[id] {
			t.Errorf("%s appears in the catalog listing", id)
		}
	}

	expectDerivedRefusal(t, "install", "hermes")
	expectDerivedRefusal(t, "uninstall", "hermes")

	// A sentinel in the wrapper's own data tree proves keep-data removal later.
	marker := filepath.Join(appDataDir(wrapper), "keep-data-marker")
	if err := os.MkdirAll(filepath.Dir(marker), 0o755); err != nil {
		t.Fatalf("create wrapper data directory: %v", err)
	}
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatalf("write keep-data marker: %v", err)
	}

	setInferenceSelection(t, "", "")
	waitForInstallPresence(t, "hermes", false, 5*time.Minute)
	waitForInstallPresence(t, wrapper, false, 5*time.Minute)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("keep-data removal deleted the wrapper data: %v", err)
	}

	setInferenceSelection(t, endpoint.ID, "e2e-model")
	waitForInstallPresence(t, "hermes", true, 10*time.Minute)
	waitForInstallPresence(t, wrapper, true, 10*time.Minute)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("setting inference again did not restore the wrapper with its data: %v", err)
	}
}
