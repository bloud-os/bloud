// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary_test

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/apps/radarr"
	"github.com/bloud-os/bloud/pkg/configurator"
	pb "github.com/bloud-os/bloud/pluginboundary"
)

// helperModeEnv selects which node the re-executed test binary serves. Every
// plugin in this file is the test binary itself, which avoids a go build per
// test run. The shipped artifact is cmd/radarr-plugin, and it calls the same
// pb.Serve.
const helperModeEnv = "BLOUD_PLUGIN_HELPER_MODE"

func TestMain(m *testing.M) {
	// go-plugin sets the magic cookie on the child it starts. When it is
	// present this process is a plugin, not a test runner.
	if os.Getenv(pb.MagicCookieKey) == pb.MagicCookieValue {
		serveHelper()
		return
	}
	os.Exit(m.Run())
}

func serveHelper() {
	testLogger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	mode := os.Getenv(helperModeEnv)
	switch mode {
	case "radarr":
		pb.Serve(pb.ServeConfig{
			Node: "apps-radarr",
			App:  "radarr",
			New: func(deps configurator.Deps) configurator.NodeLifecycle {
				return radarr.NewConfigurator(0, deps)
			},
		})
	case "scopecheck":
		pb.Serve(pb.ServeConfig{
			Node: "apps-scopecheck",
			App:  "radarr",
			New:  func(deps configurator.Deps) configurator.NodeLifecycle { return &scopeProbe{deps.Secrets, testLogger} },
		})
	case "sleepy":
		pb.Serve(pb.ServeConfig{
			Node: "apps-sleepy",
			App:  "sleepy",
			New:  func(configurator.Deps) configurator.NodeLifecycle { return sleepyNode{} },
		})
	default:
		testLogger.Error("unknown helper mode", "mode", mode)
		os.Exit(2)
	}
	// Serve returns when the host disconnects.
	os.Exit(0)
}

// scopeProbe writes its own secret, then tries to write another app's.
type scopeProbe struct {
	secrets configurator.AppSecretsProvider
	logger  *slog.Logger
}

func (p *scopeProbe) Name() string { return "apps-scopecheck" }

func (p *scopeProbe) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	if err := p.secrets.SetAppSecret("radarr", "ownKey", "own-value"); err != nil {
		return configurator.NoRestart(), fmt.Errorf("own write refused: %w", err)
	}
	return configurator.NoRestart(), p.secrets.SetAppSecret("immich", "stolen", "x")
}

func (p *scopeProbe) PostStart(context.Context, *configurator.AppState) error { return nil }

// sleepyNode never finishes, so the host has to kill it.
type sleepyNode struct{}

func (sleepyNode) Name() string { return "apps-sleepy" }

func (sleepyNode) PreStart(context.Context, *configurator.AppState) (configurator.PreStartResult, error) {
	time.Sleep(30 * time.Second)
	return configurator.NoRestart(), nil
}

func (sleepyNode) PostStart(context.Context, *configurator.AppState) error { return nil }

// TestPreStartMatchesInProcess is the central claim: a configurator run as a
// separate process produces the same bytes and the same published credential as
// the same configurator run in process.
func TestPreStartMatchesInProcess(t *testing.T) {
	directDir := t.TempDir()
	remoteDir := t.TempDir()
	seedConfigXML(t, directDir)
	seedConfigXML(t, remoteDir)

	// In process, exactly as the orchestrator runs it today.
	directStore := newFakeSecrets()
	direct := radarr.NewConfigurator(0, configurator.Deps{
		Logger:  discardLogger(),
		Secrets: directStore,
	})
	wantRes, err := direct.PreStart(context.Background(), stateFor(directDir))
	if err != nil {
		t.Fatalf("in-process PreStart: %v", err)
	}

	// Out of process, through the plugin boundary.
	remoteStore := newFakeSecrets()
	host := newHost(t, "radarr", "radarr", "apps-radarr", remoteStore, 0)
	gotRes, err := host.Lifecycle().PreStart(context.Background(), stateFor(remoteDir))
	if err != nil {
		t.Fatalf("out-of-process PreStart: %v", err)
	}

	if gotRes != wantRes {
		t.Errorf("PreStartResult differs: remote=%+v in-process=%+v", gotRes, wantRes)
	}

	wantDoc := readFile(t, filepath.Join(directDir, "config", "config.xml"))
	gotDoc := readFile(t, filepath.Join(remoteDir, "config", "config.xml"))

	// Compare semantically, not byte-wise. EnsureExternalAuth builds its
	// desired values as a map, so the order of the two auth elements it adds is
	// not deterministic even between two in-process runs. Element content is
	// the property the product depends on, so that is what this asserts.
	want := xmlElements(t, wantDoc)
	got := xmlElements(t, gotDoc)
	if !reflect.DeepEqual(want, got) {
		t.Errorf("config.xml content differs across the boundary\nin process:    %v\nout of process: %v", want, got)
	}
	if len(want) == 0 {
		t.Fatal("parsed no elements from the in-process config.xml")
	}

	wantKey := directStore.Get("radarr", "apiKey")
	gotKey := remoteStore.Get("radarr", "apiKey")
	if wantKey == "" {
		t.Fatal("in-process PreStart published no apiKey, so the comparison proves nothing")
	}
	if gotKey != wantKey {
		t.Errorf("published apiKey differs: remote=%q in-process=%q", gotKey, wantKey)
	}
	if got["ApiKey"] != wantKey {
		t.Errorf("config.xml carries ApiKey %q, but the published key is %q", got["ApiKey"], wantKey)
	}
	t.Logf("identical %d-element config.xml and identical apiKey across the boundary", len(got))
}

// TestSecretScopeIsEnforced proves the boundary narrows the SDK. The SDK lets a
// configurator name any app. The plugin cannot.
func TestSecretScopeIsEnforced(t *testing.T) {
	store := newFakeSecrets()
	host := newHost(t, "scopecheck", "radarr", "apps-scopecheck", store, 0)

	_, err := host.Lifecycle().PreStart(context.Background(), &configurator.AppState{DataPath: t.TempDir()})
	if err == nil {
		t.Fatal("a write to another app's secrets succeeded; the scope is not enforced")
	}
	if !strings.Contains(err.Error(), "outside the granted secret scope") {
		t.Errorf("error does not name the scope violation: %v", err)
	}

	if got := store.Get("radarr", "ownKey"); got != "own-value" {
		t.Errorf("the permitted write did not land: %q", got)
	}
	if got := store.Get("immich", "stolen"); got != "" {
		t.Errorf("another app's secret was written: %q", got)
	}
}

// TestUnsupportedProtocolIsRefused proves a host refuses a version it does not
// speak, instead of calling into a shape it does not understand.
func TestUnsupportedProtocolIsRefused(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = envWith("radarr")
	_, err := pb.NewHost(pb.HostConfig{
		Command:            cmd,
		Node:               "apps-radarr",
		App:                "radarr",
		Secrets:            newFakeSecrets(),
		Logger:             discardLogger(),
		SupportedProtocols: []int{99},
	})
	if err == nil {
		t.Fatal("the host accepted a plugin protocol it does not speak")
	}
	t.Logf("refused as expected: %v", err)
}

// TestHungPluginIsKilled proves the phase budget is enforced by the operating
// system, not by the plugin's cooperation. sleepyNode ignores its context.
func TestHungPluginIsKilled(t *testing.T) {
	host := newHost(t, "sleepy", "sleepy", "apps-sleepy", newFakeSecrets(), 150*time.Millisecond)

	start := time.Now()
	_, err := host.Lifecycle().PreStart(context.Background(), &configurator.AppState{DataPath: t.TempDir()})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("a hung plugin returned success")
	}
	if !strings.Contains(err.Error(), "budget") {
		t.Errorf("error does not name the budget: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("the host waited %s for a 150ms budget", elapsed)
	}
	t.Logf("killed after %s", elapsed.Round(time.Millisecond))
}

// TestShippedArtifactServes builds the real cmd/radarr-plugin and drives it.
// The other tests re-execute the test binary, which proves the boundary. This
// one proves the artifact an operator would actually receive.
func TestShippedArtifactServes(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the plugin binary")
	}
	bin := filepath.Join(t.TempDir(), "radarr-plugin")
	build := exec.Command("go", "build", "-trimpath", "-ldflags=-s -w", "-o", bin, "./cmd/radarr-plugin")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build the artifact: %v\n%s", err, out)
	}
	info, err := os.Stat(bin)
	if err != nil {
		t.Fatalf("stat the artifact: %v", err)
	}

	store := newFakeSecrets()
	host, err := pb.NewHost(pb.HostConfig{
		BinaryPath: bin,
		Node:       "apps-radarr",
		App:        "radarr",
		Secrets:    store,
		Logger:     discardLogger(),
	})
	if err != nil {
		t.Fatalf("NewHost against the artifact: %v", err)
	}
	t.Cleanup(host.Close)

	dataDir := t.TempDir()
	seedConfigXML(t, dataDir)
	if _, err := host.Lifecycle().PreStart(context.Background(), stateFor(dataDir)); err != nil {
		t.Fatalf("artifact PreStart: %v", err)
	}

	elems := xmlElements(t, readFile(t, filepath.Join(dataDir, "config", "config.xml")))
	if elems["AuthenticationMethod"] != "External" {
		t.Errorf("AuthenticationMethod = %q, want External", elems["AuthenticationMethod"])
	}
	if got := store.Get("radarr", "apiKey"); got == "" || got != elems["ApiKey"] {
		t.Errorf("published apiKey %q does not match config.xml ApiKey %q", got, elems["ApiKey"])
	}
	t.Logf("artifact %d bytes, protocol %d, config.xml written through the boundary", info.Size(), host.Protocol())
}

func newHost(t *testing.T, mode, app, node string, store *fakeSecrets, budget time.Duration) *pb.Host {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = envWith(mode)
	host, err := pb.NewHost(pb.HostConfig{
		Command:     cmd,
		Node:        node,
		App:         app,
		Secrets:     store,
		Logger:      discardLogger(),
		PhaseBudget: budget,
	})
	if err != nil {
		t.Fatalf("NewHost(%s): %v", mode, err)
	}
	t.Cleanup(host.Close)
	return host
}

func envWith(mode string) []string {
	return append(os.Environ(), helperModeEnv+"="+mode)
}

// seedConfigXML writes a fixed Apikey so EnsureExternalAuth only adds the auth
// elements. Without this the two runs generate different random keys and the
// byte comparison would be meaningless.
func seedConfigXML(t *testing.T, dataDir string) {
	t.Helper()
	dir := filepath.Join(dataDir, "config")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	const seeded = `<?xml version="1.0" encoding="utf-8"?>
<Config>
  <ApiKey>00112233445566778899aabbccddeeff</ApiKey>
  <Port>7878</Port>
</Config>
`
	if err := os.WriteFile(filepath.Join(dir, "config.xml"), []byte(seeded), 0o600); err != nil {
		t.Fatalf("seed config.xml: %v", err)
	}
}

func stateFor(dataDir string) *configurator.AppState {
	return &configurator.AppState{
		DataPath:       dataDir,
		BloudDataPath:  filepath.Join(dataDir, "shared"),
		PrimaryBaseURL: func() string { return "http://localhost:8080" },
	}
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return b
}

// xmlElements flattens a Servarr config.xml into element name to text, so two
// documents can be compared without depending on element order.
func xmlElements(t *testing.T, doc []byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	dec := xml.NewDecoder(bytes.NewReader(doc))
	depth := 0
	var current string
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("parse config.xml: %v", err)
		}
		switch el := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 2 {
				current = el.Name.Local
			}
		case xml.CharData:
			if depth == 2 {
				if v := strings.TrimSpace(string(el)); v != "" {
					out[current] = v
				}
			}
		case xml.EndElement:
			if depth == 2 {
				current = ""
			}
			depth--
		}
	}
	return out
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
}

// fakeSecrets is the host store the plugin talks to over the boundary.
type fakeSecrets struct {
	mu      sync.Mutex
	secrets map[string]map[string]string
	values  map[string]map[string]string
}

func newFakeSecrets() *fakeSecrets {
	return &fakeSecrets{
		secrets: map[string]map[string]string{},
		values:  map[string]map[string]string{},
	}
}

func (f *fakeSecrets) Get(app, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.secrets[app][key]
}

func (f *fakeSecrets) GenerateAppAdminPassword(app string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secrets[app] == nil {
		f.secrets[app] = map[string]string{}
	}
	if v, ok := f.secrets[app]["adminPassword"]; ok {
		return v, nil
	}
	f.secrets[app]["adminPassword"] = "generated-" + app
	return f.secrets[app]["adminPassword"], nil
}

func (f *fakeSecrets) GetAppSecret(app, key string) string {
	return f.Get(app, key)
}

func (f *fakeSecrets) SetAppSecret(app, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.secrets[app] == nil {
		f.secrets[app] = map[string]string{}
	}
	f.secrets[app][key] = value
	return nil
}

func (f *fakeSecrets) SetAppContractValue(app, contract, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.values[app] == nil {
		f.values[app] = map[string]string{}
	}
	f.values[app][contract+"."+key] = value
	return nil
}

func (f *fakeSecrets) GetAppContractValue(app, contract, key string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.values[app][contract+"."+key]
}

func (f *fakeSecrets) DeleteAppSecrets(app string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.secrets, app)
	delete(f.values, app)
	return nil
}
