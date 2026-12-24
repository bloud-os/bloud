// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/rpc"
	"os/exec"
	"sync"
	"time"

	"github.com/hashicorp/go-plugin"

	"github.com/bloud-os/bloud/pkg/configurator"
)

// HostConfig describes one plugin process and the scope it is granted.
//
// One Host drives one node, because a plugin binary owns one node's lifecycle.
// A family bundle that serves several apps is driven by one Host per app, and
// each Host is granted only that app's scope.
type HostConfig struct {
	// BinaryPath is the signed plugin executable. NewHost refuses an empty
	// path when Command is nil.
	BinaryPath string

	// Command overrides BinaryPath. It exists so a test can use its own
	// process as the plugin, which avoids a build step per test run.
	Command *exec.Cmd

	// Node is the graph node name the plugin must drive.
	Node string

	// App is the catalog id the plugin owns. It is the secret scope.
	App string

	// Secrets is the host store. It is required: a plugin with no store would
	// silently report every credential as absent.
	Secrets configurator.AppSecretsProvider

	// Logger records the handshake and the plugin's standard error.
	Logger *slog.Logger

	// OperatorEmail and OperatorUsername are the Identity snapshot the plugin
	// receives at Configure.
	OperatorEmail    string
	OperatorUsername string

	// TraefikPort is the local proxy port, for host-side URLs.
	TraefikPort int

	// Contracts is the declared contract scope sent to the plugin at Configure.
	// The host does not filter PhaseArgs.Integrations by it yet.
	Contracts []string

	// Containers is the declared container scope sent to the plugin at
	// Configure. The host does not wire Runtime callbacks across the boundary
	// yet.
	Containers []string

	// PhaseBudget bounds each phase call. Zero uses configurator.PhaseBudget.
	// The host enforces it by killing the process, so a plugin that ignores
	// its context still cannot wedge the pass.
	PhaseBudget time.Duration

	// SupportedProtocols is what this host can consume. Zero uses
	// SupportedProtocols().
	SupportedProtocols []int
}

// Host is a running plugin process and the typed client for its node.
type Host struct {
	client   *plugin.Client
	node     *nodeRPCClient
	protocol int
	name     string
	cfg      HostConfig
	// closeOnce makes Close safe to call from a phase failure and from a
	// deferred cleanup, which is exactly what the budget path does.
	closeOnce sync.Once
}

// NewHost starts the plugin, negotiates a protocol version, and configures the
// scope. It returns an error when the handshake fails, which is what an
// unsupported protocol version looks like from here.
func NewHost(cfg HostConfig) (*Host, error) {
	if cfg.Secrets == nil {
		return nil, errors.New("pluginboundary: HostConfig.Secrets is required")
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	if cfg.PhaseBudget <= 0 {
		cfg.PhaseBudget = configurator.PhaseBudget
	}
	protos := cfg.SupportedProtocols
	if len(protos) == 0 {
		protos = SupportedProtocols()
	}

	cmd := cfg.Command
	if cmd == nil {
		if cfg.BinaryPath == "" {
			return nil, errors.New("pluginboundary: HostConfig.BinaryPath or Command is required")
		}
		cmd = exec.Command(cfg.BinaryPath)
	}

	versioned := make(map[int]plugin.PluginSet, len(protos))
	for _, v := range protos {
		versioned[v] = plugin.PluginSet{PluginName: &nodeClientPlugin{cfg: cfg}}
	}

	client := plugin.NewClient(&plugin.ClientConfig{
		HandshakeConfig:  handshake(),
		VersionedPlugins: versioned,
		Cmd:              cmd,
		AllowedProtocols: []plugin.Protocol{plugin.ProtocolNetRPC},
		Logger:           newPluginLogger(cfg.Logger),
	})

	rpcClient, err := client.Client()
	if err != nil {
		client.Kill()
		return nil, fmt.Errorf("pluginboundary: handshake with %q: %w", cfg.App, err)
	}

	raw, err := rpcClient.Dispense(PluginName)
	if err != nil {
		client.Kill()
		return nil, fmt.Errorf("pluginboundary: dispense %q: %w", PluginName, err)
	}
	node, ok := raw.(*nodeRPCClient)
	if !ok {
		client.Kill()
		return nil, fmt.Errorf("pluginboundary: %q dispensed %T", PluginName, raw)
	}
	protocol := client.NegotiatedVersion()

	h := &Host{
		client:   client,
		node:     node,
		protocol: protocol,
		cfg:      cfg,
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.PhaseBudget)
	defer cancel()
	resp, err := node.Configure(ctx, ConfigureArgs{
		Protocol:         protocol,
		Node:             cfg.Node,
		App:              cfg.App,
		OperatorEmail:    cfg.OperatorEmail,
		OperatorUsername: cfg.OperatorUsername,
		TraefikPort:      cfg.TraefikPort,
		Contracts:        cfg.Contracts,
		Containers:       cfg.Containers,
	})
	if err != nil {
		client.Kill()
		return nil, fmt.Errorf("pluginboundary: configure %q: %w", cfg.App, err)
	}
	if resp.Name != cfg.Node {
		client.Kill()
		return nil, fmt.Errorf("pluginboundary: plugin drives node %q, host expected %q", resp.Name, cfg.Node)
	}
	h.name = resp.Name
	cfg.Logger.Info("plugin configured",
		"app", cfg.App, "node", resp.Name, "protocol", h.protocol, "secrets_bound", cfg.App)
	return h, nil
}

// Protocol reports the negotiated protocol version.
func (h *Host) Protocol() int { return h.protocol }

// Close stops the plugin process. It is idempotent.
func (h *Host) Close() { h.closeOnce.Do(h.client.Kill) }

// Lifecycle adapts the plugin to the SDK interface, so the orchestrator runs a
// remote configurator through the same call it already makes. No orchestrator
// change is needed for a plugin-backed node.
func (h *Host) Lifecycle() configurator.NodeLifecycle {
	return &remoteNode{host: h, node: h.node, name: h.name, budget: h.cfg.PhaseBudget, logger: h.cfg.Logger}
}

// nodeClientPlugin is the host-side half. It consumes the node and serves the
// secrets scope.
type nodeClientPlugin struct {
	cfg HostConfig
}

func (p *nodeClientPlugin) Server(*plugin.MuxBroker) (interface{}, error) {
	return nil, errors.New("pluginboundary: the host does not serve a node")
}

func (p *nodeClientPlugin) Client(b *plugin.MuxBroker, c *rpc.Client) (interface{}, error) {
	return &nodeRPCClient{broker: b, rpc: c, cfg: p.cfg}, nil
}

// nodeRPCClient is the typed node client. net/rpc has no context, so each call
// uses Client.Go and races the deadline, which lets the host abandon a wedged
// plugin instead of blocking the pass.
type nodeRPCClient struct {
	broker *plugin.MuxBroker
	rpc    *rpc.Client
	cfg    HostConfig
}

func (n *nodeRPCClient) Configure(ctx context.Context, args ConfigureArgs) (ConfigureResp, error) {
	id := n.broker.NextId()
	go n.broker.AcceptAndServe(id, &secretsServer{
		provider: n.cfg.Secrets,
		app:      n.cfg.App,
	})
	args.SecretsBrokerID = id

	var resp ConfigureResp
	err := callRPC(ctx, n.rpc, rpcService+".Configure", args, &resp)
	return resp, err
}

func (n *nodeRPCClient) Name(ctx context.Context) (string, error) {
	var resp NameResp
	if err := callRPC(ctx, n.rpc, rpcService+".Name", Empty{}, &resp); err != nil {
		return "", err
	}
	return resp.Name, nil
}

func (n *nodeRPCClient) PreStart(ctx context.Context, args PhaseArgs) (configurator.PreStartResult, error) {
	var resp PreStartResp
	if err := callRPC(ctx, n.rpc, rpcService+".PreStart", args, &resp); err != nil {
		return configurator.NoRestart(), err
	}
	return resp.ToResult(), nil
}

func (n *nodeRPCClient) PostStart(ctx context.Context, args PhaseArgs) error {
	return callRPC(ctx, n.rpc, rpcService+".PostStart", args, &Empty{})
}

// remoteNode is the SDK adapter. It enforces the phase budget by killing the
// process, which is stronger than context cancellation: a configurator that
// ignores its context is stopped anyway.
type remoteNode struct {
	host   *Host
	node   *nodeRPCClient
	name   string
	budget time.Duration
	logger *slog.Logger
}

func (r *remoteNode) Name() string { return r.name }

func (r *remoteNode) PreStart(ctx context.Context, state *configurator.AppState) (configurator.PreStartResult, error) {
	ctx, cancel := context.WithTimeout(ctx, r.budget)
	defer cancel()
	res, err := r.node.PreStart(ctx, PhaseArgsFromState(state))
	if err != nil {
		return configurator.NoRestart(), r.fail("PreStart", err)
	}
	return res, nil
}

func (r *remoteNode) PostStart(ctx context.Context, state *configurator.AppState) error {
	ctx, cancel := context.WithTimeout(ctx, r.budget)
	defer cancel()
	return r.fail("PostStart", r.node.PostStart(ctx, PhaseArgsFromState(state)))
}

// fail turns a deadline into a killed process. A plugin that misses the budget
// is gone for the rest of the host's life, so the next pass starts a fresh one.
func (r *remoteNode) fail(phase string, err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, context.DeadlineExceeded) {
		r.host.Close()
		r.logger.Error("plugin missed its phase budget and was killed",
			"node", r.name, "phase", phase, "budget", r.budget)
		return fmt.Errorf("pluginboundary: %s exceeded its budget %s: %w", phase, r.budget, err)
	}
	return fmt.Errorf("pluginboundary: %s: %w", phase, err)
}

// callRPC runs one net/rpc call and abandons it when the context ends.
func callRPC(ctx context.Context, c *rpc.Client, method string, args, reply any) error {
	call := c.Go(method, args, reply, make(chan *rpc.Call, 1))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-call.Done:
		return call.Error
	}
}

// handshake is the child-process contract. It is not a secret: the signature
// check is the gate that matters.
func handshake() plugin.HandshakeConfig {
	return plugin.HandshakeConfig{
		ProtocolVersion:  uint(ProtocolCurrent),
		MagicCookieKey:   MagicCookieKey,
		MagicCookieValue: MagicCookieValue,
	}
}
