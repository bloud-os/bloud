// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/rpc"
	"os"
	"sync"

	"github.com/hashicorp/go-plugin"

	"github.com/bloud-os/bloud/pkg/appclient"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// ServeConfig describes the node a plugin binary serves.
type ServeConfig struct {
	// Node is the graph node name, which is also the container name.
	Node string

	// App is the catalog id this binary owns. It must match the scope the
	// host grants, or Configure refuses.
	App string

	// New builds the real configurator. It receives Deps whose Secrets field
	// is an RPC client bound to this app, so the configurator code is
	// unchanged from the in-process form.
	New func(deps configurator.Deps) configurator.NodeLifecycle
}

// Serve runs the plugin until the host closes the connection. It never returns:
// go-plugin exits the process. A binary that does not present the magic cookie
// exits immediately without serving, so an unrelated executable cannot be
// talked into acting as a configurator.
func Serve(cfg ServeConfig) {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))

	plugin.Serve(&plugin.ServeConfig{
		HandshakeConfig: handshake(),
		VersionedPlugins: map[int]plugin.PluginSet{
			// Only V2 is served: V1 is the unscoped shape, and a new binary
			// must not be able to hand out another app's credentials.
			ProtocolV2: {PluginName: &nodeServerPlugin{cfg: cfg, logger: logger}},
		},
		Logger: newPluginLogger(logger),
	})
}

// nodeServerPlugin is the plugin-side half. It serves the node and consumes the
// secrets scope the host publishes.
type nodeServerPlugin struct {
	cfg    ServeConfig
	logger *slog.Logger
}

func (p *nodeServerPlugin) Server(b *plugin.MuxBroker) (interface{}, error) {
	return &nodeRPCServer{cfg: p.cfg, broker: b, logger: p.logger}, nil
}

func (p *nodeServerPlugin) Client(*plugin.MuxBroker, *rpc.Client) (interface{}, error) {
	return nil, errors.New("pluginboundary: the plugin does not consume a node")
}

// nodeRPCServer is the net/rpc shape of the node. Each method converts the wire
// value, calls the real configurator, and converts the answer back.
type nodeRPCServer struct {
	cfg    ServeConfig
	broker *plugin.MuxBroker
	logger *slog.Logger

	once sync.Once
	node configurator.NodeLifecycle
	err  error

	// baseURL is the address snapshot from the last phase call. Deps is built
	// once at Configure, so the closure reads this field rather than a value
	// captured at construction.
	baseMu  sync.RWMutex
	baseURL string
}

// Configure binds the scope and builds the configurator. It runs once per
// process and refuses a mismatch rather than serving a wrong shape.
func (s *nodeRPCServer) Configure(args ConfigureArgs, resp *ConfigureResp) error {
	if args.Protocol != ProtocolV2 {
		return fmt.Errorf("pluginboundary: this binary speaks protocol %d, host offered %d",
			ProtocolV2, args.Protocol)
	}
	if args.Node != s.cfg.Node {
		return fmt.Errorf("pluginboundary: binary serves node %q, host asked for %q", s.cfg.Node, args.Node)
	}
	if args.App != s.cfg.App {
		return fmt.Errorf("pluginboundary: binary owns app %q, host granted %q", s.cfg.App, args.App)
	}

	conn, err := s.broker.Dial(args.SecretsBrokerID)
	if err != nil {
		return fmt.Errorf("pluginboundary: dialing the secrets scope: %w", err)
	}
	secrets := &rpcSecrets{client: rpc.NewClient(conn), ownApp: args.App, logger: s.logger}

	s.once.Do(func() {
		s.node = s.cfg.New(configurator.Deps{
			Logger:  s.logger.With("app", args.App),
			Secrets: secrets,
			// appclient and appasset live in pkg/, so the plugin builds them
			// itself. This is why the boundary needs about twelve methods
			// instead of about thirty.
			HTTP: appclient.Factory{Logger: s.logger.With("app", args.App)},
			Identity: configurator.IdentityDeps{
				OperatorEmail:    args.OperatorEmail,
				OperatorUsername: func() string { return args.OperatorUsername },
			},
			Address: configurator.AddressDeps{
				PrimaryBaseURL: s.currentBaseURL,
				TraefikPort:    args.TraefikPort,
			},
		})
	})
	if s.node == nil {
		return fmt.Errorf("pluginboundary: %q built no configurator", args.Node)
	}

	resp.Name = s.node.Name()
	s.logger.Info("plugin configured", "node", resp.Name, "app", args.App, "protocol", args.Protocol)
	return nil
}

func (s *nodeRPCServer) currentBaseURL() string {
	s.baseMu.RLock()
	defer s.baseMu.RUnlock()
	return s.baseURL
}

func (s *nodeRPCServer) setPhase(phase PhaseArgs) {
	s.baseMu.Lock()
	s.baseURL = phase.PrimaryBaseURL
	s.baseMu.Unlock()
}

// Name reports the node this plugin drives.
func (s *nodeRPCServer) Name(_ Empty, resp *NameResp) error {
	if s.node == nil {
		return errors.New("pluginboundary: Name before Configure")
	}
	resp.Name = s.node.Name()
	return nil
}

// PreStart runs the real PreStart.
//
// The context is Background: net/rpc carries no deadline, and the host enforces
// the phase budget by killing this process. A configurator that ignores its
// context is therefore still stopped, which is stronger than the in-process
// cancellation it replaces.
func (s *nodeRPCServer) PreStart(args PhaseArgs, resp *PreStartResp) error {
	if s.node == nil {
		return errors.New("pluginboundary: PreStart before Configure")
	}
	s.setPhase(args)
	res, err := s.node.PreStart(context.Background(), args.ToState())
	if err != nil {
		return err
	}
	resp.RestartNeeded = res.RestartNeeded
	resp.Reason = res.Reason
	return nil
}

// PostStart runs the real PostStart.
func (s *nodeRPCServer) PostStart(args PhaseArgs, _ *Empty) error {
	if s.node == nil {
		return errors.New("pluginboundary: PostStart before Configure")
	}
	s.setPhase(args)
	return s.node.PostStart(context.Background(), args.ToState())
}
