// SPDX-License-Identifier: AGPL-3.0-only

package hermes

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

func matrixBotState(dir string, b bindings.MatrixBotBinding) *configurator.AppState {
	st := &configurator.AppState{DataPath: dir}
	if b.BaseURL != "" || b.LocalURL != "" {
		st.Integrations.MatrixBots = []bindings.MatrixBotBinding{b}
	}
	return st
}

func testMatrixBot() bindings.MatrixBotBinding {
	return bindings.MatrixBotBinding{
		ProviderRef:  bindings.ProviderRef{BaseURL: "https://matrix.bloud.example.com/"},
		AccessToken:  "syt_b_abc",
		Bot:          "@bloud:matrix.bloud.example.com",
		AllowedUsers: "@daniel:matrix.bloud.example.com, @other:matrix.bloud.example.com",
	}
}

func preStartConfig(t *testing.T, dir string, state *configurator.AppState) (map[string]any, configurator.PreStartResult) {
	t.Helper()
	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger(), HTTP: appclient.Factory{}})
	changed, err := c.PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("PreStart: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "data", "config.yaml"))
	if os.IsNotExist(err) {
		// Nothing was written, which is itself the answer a caller asserting
		// "Bloud wired nothing" wants.
		return nil, changed
	}
	if err != nil {
		t.Fatalf("reading written config: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("written config is not valid yaml: %v", err)
	}
	return doc, changed
}

func TestPreStartWritesTheMatrixBot(t *testing.T) {
	dir := t.TempDir()
	doc, changed := preStartConfig(t, dir, matrixBotState(dir, testMatrixBot()))

	if !changed.RestartNeeded {
		t.Fatal("expected a rewrite when the bot is newly wired")
	}
	platform := nested(t, doc, platformsKey, matrixPlatformKey)
	if platform["enabled"] != true {
		t.Errorf("enabled = %v, want true", platform["enabled"])
	}
	if platform["token"] != "syt_b_abc" {
		t.Errorf("token = %v", platform["token"])
	}
	// The trailing slash is trimmed: a homeserver URL with one produces a
	// doubled slash in every request path the adapter builds from it.
	if platform["homeserver"] != "https://matrix.bloud.example.com" {
		t.Errorf("homeserver = %v, want the origin with no trailing slash", platform["homeserver"])
	}

	section := nested(t, doc, matrixSectionKey)
	users := section["allowed_users"]
	list, ok := users.([]any)
	if !ok {
		t.Fatalf("allowed_users = %#v, want a list", users)
	}
	if len(list) != 2 || list[0] != "@daniel:matrix.bloud.example.com" {
		t.Errorf("allowed_users = %v, want both ids with the space stripped", list)
	}
}

// Hermes runs in the host network namespace, so the container name the app network
// resolves is a name Hermes cannot look up.
func TestPreStartDialsTheHomeserverOnTheHostLoopback(t *testing.T) {
	dir := t.TempDir()
	bot := testMatrixBot()
	bot.BaseURL = "http://apps-tuwunel:8008"
	bot.LocalURL = "http://localhost:8008"

	doc, _ := preStartConfig(t, dir, matrixBotState(dir, bot))

	platform := nested(t, doc, platformsKey, matrixPlatformKey)
	if platform["homeserver"] != "http://localhost:8008" {
		t.Errorf("homeserver = %v, want the host loopback address Hermes can resolve", platform["homeserver"])
	}
}

// Hermes reads an absent allowlist as open access, and an authorized sender holds
// the agent's full tool access. A provider with no one to name must not get a
// wired gateway.
func TestPreStartRefusesAnEmptyAllowlist(t *testing.T) {
	for _, empty := range []string{"", "  ", ",", " , "} {
		dir := t.TempDir()
		b := testMatrixBot()
		b.AllowedUsers = empty
		doc, _ := preStartConfig(t, dir, matrixBotState(dir, b))

		if platforms, ok := doc[platformsKey].(map[string]any); ok {
			if _, wired := platforms[matrixPlatformKey]; wired {
				t.Errorf("AllowedUsers %q wired the gateway", empty)
			}
		}
		if section, ok := doc[matrixSectionKey].(map[string]any); ok {
			if _, present := section["allowed_users"]; present {
				t.Errorf("AllowedUsers %q wrote an allowlist", empty)
			}
		}
	}
}

func TestPreStartMatrixBotIdempotent(t *testing.T) {
	dir := t.TempDir()
	state := matrixBotState(dir, testMatrixBot())
	if _, changed := preStartConfig(t, dir, state); !changed.RestartNeeded {
		t.Fatal("first pass should write")
	}

	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger(), HTTP: appclient.Factory{}})
	changed, err := c.PreStart(context.Background(), state)
	if err != nil {
		t.Fatalf("second PreStart: %v", err)
	}
	if changed.RestartNeeded {
		t.Fatal("a steady-state pass must touch nothing")
	}
}

// The homeserver app is the authority on which accounts exist. An entry it stops
// publishing is an account that lost the right to drive the agent, so appending
// would keep that right alive forever.
func TestPreStartMatrixBotReplacesTheAllowlist(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger(), HTTP: appclient.Factory{}})
	if _, err := c.PreStart(context.Background(), matrixBotState(dir, testMatrixBot())); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	b := testMatrixBot()
	b.AllowedUsers = "@daniel:matrix.bloud.example.com"
	if _, err := c.PreStart(context.Background(), matrixBotState(dir, b)); err != nil {
		t.Fatalf("second PreStart: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "data", "config.yaml"))
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	if strings.Contains(string(raw), "@other:") {
		t.Error("the allowlist was appended to, so a revoked account keeps agent access")
	}
}

func TestPreStartStripsTheMatrixBotBloudWrote(t *testing.T) {
	dir := t.TempDir()
	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger(), HTTP: appclient.Factory{}})
	if _, err := c.PreStart(context.Background(), matrixBotState(dir, testMatrixBot())); err != nil {
		t.Fatalf("PreStart: %v", err)
	}

	if _, err := c.PreStart(context.Background(), matrixBotState(dir, bindings.MatrixBotBinding{})); err != nil {
		t.Fatalf("PreStart with no binding: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "data", "config.yaml"))
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("config is not valid yaml: %v", err)
	}

	if platforms, ok := doc[platformsKey].(map[string]any); ok {
		if matrix, ok := platforms[matrixPlatformKey].(map[string]any); ok {
			for _, key := range []string{"enabled", "token", "homeserver"} {
				if _, present := matrix[key]; present {
					t.Errorf("%s survived the unwire", key)
				}
			}
		}
	}
	// With no provider there is no authority to replace the allowlist from, and
	// clearing it would take the gateway down rather than restore it.
	section := nested(t, doc, matrixSectionKey)
	if section["allowed_users"] == nil {
		t.Error("the allowlist was cleared, and Bloud had no authority to replace it")
	}
}

// TestPreStartLeavesAHandWrittenMatrixGateway alone covers the case the strip test
// does not: the operator configured the gateway before Bloud had a homeserver, so no
// claim exists to prove the block is Bloud's.
func TestPreStartLeavesAHandWrittenMatrixGatewayAlone(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	seed := "platforms:\n  matrix:\n    enabled: true\n    token: syt_their_own\n"
	seed += "    homeserver: https://matrix.their-own.example\n"
	if err := os.WriteFile(filepath.Join(cfgDir, configFileName), []byte(seed), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	c := NewConfigurator(0, configurator.Deps{Logger: quietLogger(), HTTP: appclient.Factory{}})
	if _, err := c.PreStart(context.Background(), matrixBotState(dir, bindings.MatrixBotBinding{})); err != nil {
		t.Fatalf("PreStart with no binding: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join(cfgDir, configFileName))
	if err != nil {
		t.Fatalf("reading config: %v", err)
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("config is not valid yaml: %v", err)
	}
	matrix := nested(t, nested(t, doc, platformsKey), matrixPlatformKey)
	for key, want := range map[string]string{
		"token":      "syt_their_own",
		"homeserver": "https://matrix.their-own.example",
	} {
		if got, _ := matrix[key].(string); got != want {
			t.Errorf("Bloud deleted an operator's own %s: got %q, want %q", key, got, want)
		}
	}
}

func TestPreStartMatrixBotKeepsOperatorPlatformKeys(t *testing.T) {
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "data")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	seed := "platforms:\n  matrix:\n    require_mention: true\n"
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(seed), 0o644); err != nil {
		t.Fatalf("seed: %v", err)
	}

	doc, _ := preStartConfig(t, dir, matrixBotState(dir, testMatrixBot()))
	platform := nested(t, doc, platformsKey, matrixPlatformKey)
	if platform["require_mention"] != true {
		t.Error("the operator's own platform key was dropped")
	}
}
