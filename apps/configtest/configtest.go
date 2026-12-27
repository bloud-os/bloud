// SPDX-License-Identifier: AGPL-3.0-only

// Package configtest is the conformance harness for Bloud app configurators.
//
// NodeLifecycle documents what a configurator may do in each phase, but a doc
// comment enforces nothing, and thirteen apps were reading the same contract
// thirteen different ways. This package turns those promises into assertions
// that every app is held to, so a new app is covered the moment it registers
// and a change that breaks one of the rules fails a test instead of quietly
// becoming the new precedent.
//
// The harness asserts externally observable behavior only. It calls the
// public contract and checks what a caller would notice: whether a recreate
// was requested, whether a network call happened, whether a second pass
// changed anything, whether the app's own metadata agrees with its code. It
// never inspects a private field or a call graph.
package configtest

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
	"gopkg.in/yaml.v3"
)

// Metadata mirrors the fields of an app's metadata.yaml that a configurator's
// own constants have to agree with. It is deliberately a partial view: the
// catalog loader owns the full schema, and duplicating it here would create a
// second definition to drift. These are only the fields that appear on both
// sides of the boundary between declarative metadata and configurator code.
type Metadata struct {
	Name       string              `yaml:"name"`
	Port       int                 `yaml:"port"`
	SSO        MetadataSSO         `yaml:"sso"`
	Containers []MetadataContainer `yaml:"containers"`
}

// MetadataSSO is the SSO block a configurator's callback path must match.
type MetadataSSO struct {
	Strategy     string `yaml:"strategy"`
	CallbackPath string `yaml:"callbackPath"`
}

// MetadataContainer is one container definition, enough to check a generated
// config file against the volume that mounts it.
type MetadataContainer struct {
	Name    string   `yaml:"name"`
	Command []string `yaml:"command"`
	// Ports are the container's published host ports. The harness reads them to
	// tell which node of a multi-container app owns the app's declared port.
	Ports []MetadataPort `yaml:"ports"`
	// Environment is the container's static environment block. Per-install and
	// rotatable values live in a file the configurator writes, so anything
	// readable here is a constant a configurator can be pinned against.
	Environment map[string]string `yaml:"environment"`
	Volumes     []MetadataVolume  `yaml:"volumes"`
}

// MetadataPort is one published host port of a container.
type MetadataPort struct {
	Host int `yaml:"host"`
}

// NodePublishesAppPort reports whether the container named node is the one that
// publishes the app's declared port. A multi-container app declares one `port:`
// and exactly one of its containers publishes it: the Radicale feed-sync
// sidecar shares the server's directory, and Penpot's backend writes the env
// file the frontend reads. Those nodes have no port of their own to agree about.
func NodePublishesAppPort(md Metadata, node string) bool {
	for _, c := range md.Containers {
		if c.Name != node {
			continue
		}
		for _, p := range c.Ports {
			if p.Host == md.Port {
				return true
			}
		}
	}
	return false
}

// MetadataVolume is one host-to-container mount.
type MetadataVolume struct {
	Source      string `yaml:"source"`
	Destination string `yaml:"destination"`
	// Options are the mount flags, such as `ro`. A shared tree the reader must
	// not write is declared read-only here, so a test can pin which side owns it.
	Options []string `yaml:"options"`
}

// LoadMetadata reads and parses the metadata.yaml in dir. The apps module
// cannot import the catalog loader (it lives under internal/), so the harness
// carries its own minimal reader. This is the pattern the Vaultwarden test
// introduced; generalising it replaces the hand-rolled line splitter the
// Paperless-ngx test used, which could not see nested keys at all.
func LoadMetadata(t *testing.T, dir string) Metadata {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "metadata.yaml"))
	if err != nil {
		t.Fatalf("read metadata.yaml in %s: %v", dir, err)
	}
	var md Metadata
	if err := yaml.Unmarshal(raw, &md); err != nil {
		t.Fatalf("parse metadata.yaml in %s: %v", dir, err)
	}
	return md
}

// Case is one configurator under test.
type Case struct {
	// Node is the graph node name the configurator is registered under.
	Node string

	// Cfg is the configurator instance under test. Leave it nil to have the
	// harness build it from the factory registered for Node, which is what
	// the table-driven suite does.
	Cfg configurator.NodeLifecycle

	// State builds the AppState for a pass against the given data dir. Each
	// assertion calls it fresh so no assertion inherits another's state.
	State func(dataDir, bloudDataDir string) *configurator.AppState

	// Metadata is the app's parsed metadata.yaml.
	Metadata Metadata

	// Preseed runs against a fresh data dir before each pass, for the few
	// apps whose PreStart short-circuits on a file it installs itself. HA
	// pins a remote component asset: seeding its manifest lets the install
	// skip instead of reaching the network, so the offline and idempotency
	// assertions test the contract rather than the download.
	Preseed func(dataDir string) error

	// AllowNetwork lets PreStart make HTTP calls. Every app should leave this
	// false; it exists so a documented exception is visible in the table
	// rather than absent from the checks.
	AllowNetwork bool

	// AllowRemover lists configurators that genuinely own teardown. A
	// configurator that implements Remover without being listed here is
	// advertising teardown it does not perform.
	AllowRemover bool

	// AllowPostStartCalls allows a second PostStart pass to make HTTP calls.
	// The conformance table sets it only with a documented PostStartException
	// reason, for a configurator that verifies live app state every pass. Every
	// other node must make no call on its second pass.
	AllowPostStartCalls bool

	// GoldenNode is this node's golden snapshot directory, relative to the
	// test working directory or absolute.
	GoldenNode string
}

// buildConfigurator instantiates the configurator registered for node from
// the global factory registry using the supplied Deps. Each call gets a fresh
// registry so an instance cached by an earlier assertion cannot mask a
// problem in a later one.
func buildConfigurator(node string, deps configurator.Deps) (configurator.NodeLifecycle, error) {
	reg := configurator.NewRegistry(quietLogger(), deps)
	cfg := reg.Get(node)
	if cfg == nil {
		return nil, fmt.Errorf("no configurator registered for %q", node)
	}
	return cfg, nil
}

// Recorder counts the HTTP dials a configurator makes, so "PreStart touched
// the network" is an observed fact rather than an inference.
type Recorder struct {
	mu    sync.Mutex
	dials []string
	calls []string
}

func (r *Recorder) record(addr string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.dials = append(r.dials, addr)
}

func (r *Recorder) recordCall(method, path string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, method+" "+path)
}

func (r *Recorder) recordExec(node string, cmd []string) {
	r.recordCall("EXEC "+node, strings.Join(cmd, " "))
}

func (r *Recorder) recordRestart(node string) {
	r.recordCall("RESTART", node)
}

func (r *Recorder) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.dials)
}

func (r *Recorder) addresses() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]string, len(r.dials))
	copy(out, r.dials)
	return out
}

func (r *Recorder) callCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.calls)
}

func (r *Recorder) callsSince(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > len(r.calls) {
		n = len(r.calls)
	}
	out := make([]string, len(r.calls)-n)
	copy(out, r.calls[n:])
	return out
}

// OfflineDeps returns a Deps whose HTTP transport records every dial and then
// fails it. A configurator that tries to reach the network during PreStart
// shows up in the recorder instead of reaching a real service.
//
// Scope note: this catches calls made through Deps.HTTP, which is the only
// sanctioned path. A configurator that opened a socket by hand would not be
// caught here, which is why the rule is also stated on the interface.
func OfflineDeps(t *testing.T) (configurator.Deps, *Recorder) {
	t.Helper()
	rec := &Recorder{}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			rec.record(addr)
			return nil, fmt.Errorf("configtest: network is blocked during PreStart (tried %s)", addr)
		},
	}
	deps := configurator.Deps{
		Logger: quietLogger(),
		HTTP: appclient.Factory{
			Transport: transport,
			Logger:    quietLogger(),
		},
	}
	return deps, rec
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError + 1}))
}

// Run applies every conformance assertion to one case.
func Run(t *testing.T, tc Case) {
	t.Helper()

	if tc.Cfg == nil {
		deps, _ := OfflineDeps(t)
		cfg, err := buildConfigurator(tc.Node, deps)
		if err != nil {
			t.Fatalf("%s: %v", tc.Node, err)
		}
		tc.Cfg = cfg
	}

	t.Run("name matches the registered node", func(t *testing.T) {
		AssertNodeName(t, tc)
	})
	t.Run("prestart is offline", func(t *testing.T) {
		AssertPreStartOffline(t, tc)
	})
	t.Run("prestart is idempotent", func(t *testing.T) {
		AssertPreStartIdempotent(t, tc)
	})
	t.Run("prestart leaves the data tree unchanged", func(t *testing.T) {
		AssertPreStartLeavesTreeUnchanged(t, tc)
	})
	t.Run("poststart is idempotent", func(t *testing.T) {
		// Rebuild with the answering fake factory, not the offline deps
		// tc.Cfg was built with for the filesystem assertions.
		ps := tc
		ps.Cfg = nil
		AssertPostStartIdempotent(t, ps)
	})
	t.Run("survives empty deps", func(t *testing.T) {
		AssertNilDepsSafe(t, tc)
	})
	t.Run("teardown is not a lie", func(t *testing.T) {
		AssertTeardownHonest(t, tc)
	})
	t.Run("port matches metadata", func(t *testing.T) {
		AssertPortMatchesMetadata(t, tc)
	})
}

// AssertNodeName checks that Name() reports the node the configurator is
// registered under. A mismatch means the orchestrator looks one place and the
// configurator answers another, which is the failure the registry exists to
// prevent.
func AssertNodeName(t *testing.T, tc Case) {
	t.Helper()
	if got := tc.Cfg.Name(); got != tc.Node {
		t.Errorf("Name() = %q, want the registered node %q", got, tc.Node)
	}
}

// AssertPreStartOffline checks that PreStart makes no network call. PreStart
// is the filesystem phase: config files, directories, certificates. A probe
// there couples a phase that must always succeed to a service that may not be
// up yet, and turns a slow or hanging app into a failed install.
func AssertPreStartOffline(t *testing.T, tc Case) {
	t.Helper()
	if tc.AllowNetwork {
		t.Skip("case declares PreStart may use the network")
	}

	deps, rec := OfflineDeps(t)
	cfg, err := buildConfigurator(tc.Node, deps)
	if err != nil {
		t.Fatalf("build configurator for %s: %v", tc.Node, err)
	}

	dir := t.TempDir()
	bloud := t.TempDir()
	if tc.Preseed != nil {
		if err := tc.Preseed(dir); err != nil {
			t.Fatalf("preseed %s: %v", tc.Node, err)
		}
	}
	state := tc.State(dir, bloud)

	_, _ = cfg.PreStart(context.Background(), state)

	if n := rec.count(); n != 0 {
		t.Errorf("PreStart made %d network call(s) %v; the phase is filesystem-only", n, rec.addresses())
	}
}

// AssertPreStartIdempotent checks that a second PreStart pass asks for no
// recreate. PreStart runs on every reconciliation cycle, so a configurator
// that reports a change every time would recreate its container forever.
func AssertPreStartIdempotent(t *testing.T, tc Case) {
	t.Helper()

	deps, _ := OfflineDeps(t)
	cfg, err := buildConfigurator(tc.Node, deps)
	if err != nil {
		t.Fatalf("build configurator for %s: %v", tc.Node, err)
	}

	dir := t.TempDir()
	bloud := t.TempDir()
	if tc.Preseed != nil {
		if err := tc.Preseed(dir); err != nil {
			t.Fatalf("preseed %s: %v", tc.Node, err)
		}
	}

	first, err := cfg.PreStart(context.Background(), tc.State(dir, bloud))
	if err != nil {
		t.Fatalf("first PreStart: %v", err)
	}
	// The first pass against an empty data dir is allowed to need a recreate.
	_ = first

	second, err := cfg.PreStart(context.Background(), tc.State(dir, bloud))
	if err != nil {
		t.Fatalf("second PreStart: %v", err)
	}
	if second.RestartNeeded {
		t.Errorf("second PreStart still asks for a recreate (reason %q); PreStart must converge", second.Reason)
	}
}

// AssertPreStartLeavesTreeUnchanged checks that a second PreStart pass leaves
// the data tree unchanged. PreStart runs on every reconciliation pass, so a
// configurator that rewrites a file every pass costs a write each time even
// when it returns NoRestart.
func AssertPreStartLeavesTreeUnchanged(t *testing.T, tc Case) {
	t.Helper()
	if err := preStartLeavesTreeUnchanged(t, tc); err != nil {
		t.Error(err)
	}
}

func preStartLeavesTreeUnchanged(t *testing.T, tc Case) error {
	t.Helper()
	cfg := tc.Cfg
	if cfg == nil {
		deps, _ := OfflineDeps(t)
		var err error
		cfg, err = buildConfigurator(tc.Node, deps)
		if err != nil {
			return fmt.Errorf("%s: %v", tc.Node, err)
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
		return fmt.Errorf("%s: first PreStart: %w", tc.Node, err)
	}
	before, err := snapshotTree(dir, bloud)
	if err != nil {
		return fmt.Errorf("%s: snapshot before second PreStart: %w", tc.Node, err)
	}

	// Give an in-place rewrite a later timestamp even when the filesystem
	// timestamps have coarse granularity.
	time.Sleep(20 * time.Millisecond)

	if _, err := cfg.PreStart(context.Background(), tc.State(dir, bloud)); err != nil {
		return fmt.Errorf("%s: second PreStart: %w", tc.Node, err)
	}
	after, err := snapshotTree(dir, bloud)
	if err != nil {
		return fmt.Errorf("%s: snapshot after second PreStart: %w", tc.Node, err)
	}
	return treeDiff(tc.Node, before, after)
}

// AssertPostStartIdempotent runs PostStart twice against a fake appclient HTTP
// factory that records and answers each dial. PostStart is the network phase by
// design, so this does not require it to be offline on the first pass. A
// convergent PostStart makes no call on its second pass and leaves the data tree
// unchanged; a node whose PostStart verifies live state every pass must declare
// that exception in the conformance table with a documented reason.
func AssertPostStartIdempotent(t *testing.T, tc Case) {
	t.Helper()
	if err := postStartIdempotent(t, tc); err != nil {
		t.Error(err)
	}
}

// treeEntry is one node's entry in the data-tree manifest. ModTime catches a
// second pass that rewrites identical bytes in place, which the content hash
// and mode cannot see.
type treeEntry struct {
	mode    os.FileMode
	modTime int64
	hash    string
}

func snapshotTree(dataDir, bloudDir string) (map[string]treeEntry, error) {
	manifest := map[string]treeEntry{}
	for _, root := range []struct{ prefix, path string }{
		{"data", dataDir},
		{"bloud", bloudDir},
	} {
		entries, err := treeManifest(root.path)
		if err != nil {
			return nil, err
		}
		for rel, entry := range entries {
			manifest[root.prefix+"/"+rel] = entry
		}
	}
	return manifest, nil
}

func treeManifest(root string) (map[string]treeEntry, error) {
	manifest := map[string]treeEntry{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entry := treeEntry{mode: info.Mode(), modTime: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			entry.hash = fmt.Sprintf("%x", sha256.Sum256(raw))
		}
		manifest[rel] = entry
		return nil
	})
	return manifest, err
}

func treeDiff(node string, before, after map[string]treeEntry) error {
	return treeDiffFor(node, "PreStart", before, after)
}

func treeDiffFor(node, phase string, before, after map[string]treeEntry) error {
	var changed []string
	for path, was := range before {
		now, ok := after[path]
		if !ok {
			changed = append(changed, "removed "+path)
			continue
		}
		if was != now {
			changed = append(changed, "rewrote "+path)
		}
	}
	for path := range after {
		if _, ok := before[path]; !ok {
			changed = append(changed, "added "+path)
		}
	}
	if len(changed) == 0 {
		return nil
	}
	sort.Strings(changed)
	return fmt.Errorf("%s: second %s changed the data tree (%s); %s must read first and write only on a difference",
		node, phase, strings.Join(changed, ", "), phase)
}

// AssertNilDepsSafe checks that a configurator built with a zero Deps does not
// panic. Factories are documented to tolerate a missing secrets provider and a
// missing runtime, because CLI and test contexts supply neither.
func AssertNilDepsSafe(t *testing.T, tc Case) {
	t.Helper()

	cfg, err := buildConfigurator(tc.Node, configurator.Deps{})
	if err != nil {
		// A factory that refuses to build with nothing is a clean answer.
		t.Skipf("factory for %s declines empty deps: %v", tc.Node, err)
	}

	dir := t.TempDir()
	bloud := t.TempDir()
	state := tc.State(dir, bloud)

	// The assertion is the absence of a panic; the error is not the point.
	_, _ = cfg.PreStart(context.Background(), state)
}

// AssertTeardownHonest checks that a configurator implementing Remover is one
// that was declared to own teardown. The orchestrator type-asserts the
// interface, so a no-op implementation is dead code that still advertises
// "this app owns its teardown" to everyone reading the type.
func AssertTeardownHonest(t *testing.T, tc Case) {
	t.Helper()
	_, implements := tc.Cfg.(configurator.Remover)
	if implements && !tc.AllowRemover {
		t.Errorf("%s implements configurator.Remover but is not declared a teardown owner; "+
			"either drop the method (the orchestrator removes containers and data itself) "+
			"or declare it as an owner", tc.Node)
	}
}

// AssertPortMatchesMetadata checks the app's defaultPort against the port the
// catalog publishes. They are the same fact written twice, and only one of
// them routes traffic.
// AssertPortMatchesMetadata checks the port the configurator reports against
// the port the catalog publishes. They are the same fact written twice, and only
// one of them routes traffic.
//
// The configurator is the source, so a configurator declares its port by
// implementing configurator.PortReporter. Whether the check applies is decided
// by metadata, not by the configurator: a node that does not publish the app's
// port has none to agree about. A node that does publish it and reports nothing
// fails here, so dropping the method cannot quietly remove the check.
func AssertPortMatchesMetadata(t *testing.T, tc Case) {
	t.Helper()
	if tc.Metadata.Port == 0 {
		t.Skip("no port in metadata")
	}
	reporter, ok := tc.Cfg.(configurator.PortReporter)
	if !ok {
		if !NodePublishesAppPort(tc.Metadata, tc.Node) {
			t.Skipf("%s does not publish the app port, so it reports none", tc.Node)
		}
		t.Errorf("%s publishes the app port %d in metadata, but its configurator does not implement configurator.PortReporter",
			tc.Node, tc.Metadata.Port)
		return
	}
	if got := reporter.Port(); got != tc.Metadata.Port {
		t.Errorf("configurator Port() = %d, metadata.yaml port = %d; these must be the same value",
			got, tc.Metadata.Port)
	}
}
