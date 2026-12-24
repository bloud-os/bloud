// SPDX-License-Identifier: AGPL-3.0-only

package pluginboundary

import (
	"github.com/bloud-os/bloud/pkg/bindings"
	"github.com/bloud-os/bloud/pkg/configurator"
)

// Handshake values. The child process must present the magic cookie before it
// may serve, so an unrelated binary cannot be talked into acting as a plugin.
const (
	// MagicCookieKey is the environment variable go-plugin reads to decide
	// whether the process it just started is a plugin.
	MagicCookieKey = "BLOUD_CONFIGURATOR_PLUGIN"

	// MagicCookieValue must match the key. It is not a secret: it only marks
	// the child as a plugin, and the signature check is the real gate.
	MagicCookieValue = "bloud-configurator-plugin"

	// PluginName is the entry in the plugin set the host dispenses. One name
	// is enough because one binary serves one lifecycle family.
	PluginName = "node"

	// rpcService is the name go-plugin registers on every broker stream. Both
	// the node stream and the secrets stream use it, so the two are told apart
	// by which connection the call travels on, not by the method name. See
	// MuxBroker.AcceptAndServe: "The served interface is always registered to
	// the Plugin name."
	rpcService = "Plugin"
)

// Protocol versions.
//
// V1 mirrors the in-process SDK: the secret methods take an app name, so a
// configurator can name any app.
//
// V2 removes the app name from the wire. The host binds the owning app when it
// builds the secrets service, so a plugin cannot ask for another app's
// credential at all. See docs/plans/configurator-executables.md.
//
// The host supports both at the same time. It never requires one exact version,
// because a single required version is the failure mode that Go plugins, Python
// C extensions, and Node native addons all share.
const (
	ProtocolV1      = 1
	ProtocolV2      = 2
	ProtocolCurrent = ProtocolV2
)

// SupportedProtocols is what this host can consume. The order matters only for
// reporting; negotiation picks the highest version both sides offer.
func SupportedProtocols() []int { return []int{ProtocolV2, ProtocolV1} }

// Empty is the argument type for a call that carries nothing.
type Empty struct{}

// ConfigureArgs is the first call the host makes. It carries the immutable
// inputs a plugin needs before any phase can run, and the permission scope the
// host will enforce for the life of the process.
type ConfigureArgs struct {
	// Protocol is the version the host negotiated. A plugin that does not
	// support it must refuse in Configure rather than serve a wrong shape.
	Protocol int

	// Node is the graph node name to drive. It is also the container name the
	// host reconciles, so it is not a label the plugin may change.
	Node string

	// App is the catalog id this plugin owns. It is the secret scope: the host
	// binds every credential call to this app.
	App string

	// OperatorEmail and OperatorUsername are value snapshots of
	// Deps.Identity. They are snapshots because the boundary carries values,
	// not closures, and both phases already run on every pass.
	OperatorEmail    string
	OperatorUsername string

	// TraefikPort is Deps.Address.TraefikPort.
	TraefikPort int

	// SecretsBrokerID is the mux broker id the host serves the secrets service
	// on. The plugin dials it once and reuses the connection.
	SecretsBrokerID uint32

	// Contracts lists the contracts this plugin declares it reads. The host
	// carries the list in Configure, but PhaseArgs still sends every resolved
	// integration. Filtering is not implemented yet.
	Contracts []string

	// Containers lists the container names this plugin declares it may act on.
	// The host carries the list in Configure. Runtime callbacks are not wired
	// across the boundary yet.
	Containers []string
}

// ConfigureResp reports the node name the plugin will drive, so the host can
// compare it against the registration it expects.
type ConfigureResp struct {
	Name string
}

// NameResp is the reply to Name. Name takes no argument.
type NameResp struct {
	Name string
}

// PhaseArgs is the AppState a phase call carries. It is a value snapshot, not a
// live handle: a phase that reads it twice sees the same answer, which is what
// AppState already promises for one pass.
type PhaseArgs struct {
	DataPath       string
	BloudDataPath  string
	SSOEnabled     bool
	LDAP           *configurator.LDAPOutput
	OIDC           *configurator.OIDCOutput
	PrimaryBaseURL string
	Integrations   bindings.Integrations
}

// ToState converts the wire value into the SDK type. PrimaryBaseURL becomes a
// closure over the snapshot so AppState.AppExternalURL keeps working unchanged.
func (a PhaseArgs) ToState() *configurator.AppState {
	return &configurator.AppState{
		DataPath:       a.DataPath,
		BloudDataPath:  a.BloudDataPath,
		SSOEnabled:     a.SSOEnabled,
		LDAP:           a.LDAP,
		OIDC:           a.OIDC,
		Integrations:   a.Integrations,
		PrimaryBaseURL: func() string { return a.PrimaryBaseURL },
	}
}

// PhaseArgsFromState converts an AppState into the wire value. A nil state is
// legal: several configurators tolerate it in tests, so the host must not crash
// converting one.
func PhaseArgsFromState(state *configurator.AppState) PhaseArgs {
	if state == nil {
		return PhaseArgs{}
	}
	var base string
	if state.PrimaryBaseURL != nil {
		base = state.PrimaryBaseURL()
	}
	return PhaseArgs{
		DataPath:       state.DataPath,
		BloudDataPath:  state.BloudDataPath,
		SSOEnabled:     state.SSOEnabled,
		LDAP:           state.LDAP,
		OIDC:           state.OIDC,
		PrimaryBaseURL: base,
		Integrations:   state.Integrations,
	}
}

// PreStartResp is PreStartResult on the wire. The field names match the SDK so
// a reader comparing the two never has to translate.
type PreStartResp struct {
	RestartNeeded bool
	Reason        string
}

// ToResult converts the wire value into the SDK type.
func (r PreStartResp) ToResult() configurator.PreStartResult {
	if !r.RestartNeeded {
		return configurator.NoRestart()
	}
	return configurator.MustRestart(r.Reason)
}

// SetSecretArgs carries a credential write. It deliberately has no app field:
// the host binds the owning app when it constructs the secrets service, so the
// wire cannot express a cross-app write.
type SetSecretArgs struct {
	Key   string
	Value string
}

// ContractValueArgs carries a non-secret contract value. It has no app field
// for the same reason SetSecretArgs has none.
type ContractValueArgs struct {
	Contract string
	Key      string
	Value    string
}
