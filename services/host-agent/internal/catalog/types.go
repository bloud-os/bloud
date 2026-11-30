// SPDX-License-Identifier: AGPL-3.0-only

package catalog

// Integration is the consumer side of a contract: what an app declares it
// reads from a provider.
type Integration struct {
	Required bool `yaml:"required" json:"required"`
	Multi    bool `yaml:"multi" json:"multi"`
	// Requires lists the secret names this consumer actually reads out of the
	// contract payload. Only those are resolved, so declaring `sso` does not by
	// itself hand an app the identity provider's API token. A name outside the
	// contract's requirements fails the catalog load.
	Requires   []string        `yaml:"requires,omitempty" json:"requires,omitempty"`
	Compatible []CompatibleApp `yaml:"compatible" json:"compatible"`
}

// Provides is the provider side of a contract, keyed by the same contract
// names Integration uses. Keying by contract is what keeps an offer honest: a
// PVR's API key goes to whoever integrates with it *as a PVR*, and a consumer
// declaring one contract can never read another's payload. A declaration that
// does not match its contract fails the catalog load rather than reaching a
// consumer as a half-empty binding.
type Provides map[string]ContractProvides

// ContractProvides is what a provider offers under one contract.
type ContractProvides struct {
	// Port names which of the provider's ports this contract is served on. It is
	// an ExtraPort name, not a number, so the number lives in one place and a
	// consumer cannot be handed an address for a surface the provider moved.
	// Empty means the app's main `port`.
	Port string `yaml:"port,omitempty" json:"port,omitempty"`
	// Secrets lists the credentials this app publishes for this contract, each
	// stored under the app's own name in the host secret store. A name an app
	// does not list here is never handed to another app, however it was stored.
	Secrets []string `yaml:"secrets,omitempty" json:"secrets,omitempty"`
	// SecretLabels renames one credential in the form a remote install is
	// registered with, keyed by the secret name it describes. The secret name is
	// the consumer's wire field, not the operator's vocabulary: the provider
	// knows what its own credential is called, and this is where it says so.
	SecretLabels map[string]string `yaml:"secretLabels,omitempty" json:"secretLabels,omitempty"`
	// SecretHelp explains where one of those credentials comes from, keyed by
	// the secret name it describes. A secret name is not a description, and the
	// remote-install form is generated from this metadata.
	SecretHelp map[string]string `yaml:"secretHelp,omitempty" json:"secretHelp,omitempty"`
	// Values are the non-secret facts this contract carries, e.g. an endpoint
	// path. They travel in the provider's metadata, so they need no publication
	// step.
	Values map[string]string `yaml:"values,omitempty" json:"values,omitempty"`
	// RuntimeValues names value keys the provider fills at runtime instead of
	// declaring, because the value does not exist until the app is up. A
	// configurator fills one with SetAppContractValue. A key that is neither
	// declared statically nor listed here, or listed both ways, fails the load.
	RuntimeValues []string `yaml:"runtimeValues,omitempty" json:"runtimeValues,omitempty"`
	// OperatorValues names value keys the operator must supply when this app is
	// registered as a remote install, even though `Values` declares them: the
	// declared value is true of this install and false of someone else's. Each
	// entry is held to three rules, and one that changes nothing fails the load.
	// See docs/specs/contracts.md#value-sources.
	OperatorValues []string `yaml:"operatorValues,omitempty" json:"operatorValues,omitempty"`
	// ClientAccess declares that this contract's credential is meant to reach a
	// client a human holds, not only a consumer app on the graph, and is what
	// the reveal, rotate, and revoke surface is generated from. Absent means
	// machine-only; a provider that sets it asserts a human may hold the value,
	// so the loader holds it to a stricter account than the rest of the offer.
	ClientAccess *ClientAccess `yaml:"clientAccess,omitempty" json:"clientAccess,omitempty"`
}

// ClientReveal is how long a client credential may be read back by an
// operator.
type ClientReveal string

const (
	// ClientRevealNever: the credential is never displayed. It exists and is
	// wired, and no surface reads it back.
	ClientRevealNever ClientReveal = "never"

	// ClientRevealOnce displays the credential exactly once, in the flow that
	// created it. Copy it now; if it is lost, rotate rather than re-read. That
	// is survivable because rotating does not log out a client that signed in.
	ClientRevealOnce ClientReveal = "once"

	// ClientRevealAlways lets the credential be read back at any time. It is a
	// long-lived plaintext read on an API whose admin position is still
	// forgeable from a client that can add a header, so a provider declaring it
	// ships a remote plaintext endpoint. See docs/operations/tech-debt.md.
	ClientRevealAlways ClientReveal = "always"
)

// ClientRotate names who can produce a new value for this credential. It is a
// separate axis from revocation: rotation changes what authenticates future
// sign-ins and does not end sessions that already exist, because a session
// records no binding to the credential that minted it.
type ClientRotate string

const (
	// ClientRotateBloud means Bloud owns the value: it mints it, stores it,
	// and can regenerate it on demand.
	ClientRotateBloud ClientRotate = "bloud"

	// ClientRotateProvider means the app owns the value. Bloud can ask for a
	// rotation but the app performs it through its own mechanism, so the
	// new value may not round-trip through Bloud's secret store.
	ClientRotateProvider ClientRotate = "provider"

	// ClientRotateNone means the credential is fixed: set once by the
	// provider or the operator and never regenerated. Reveal is still a
	// separate question, which is why the two are separate fields.
	ClientRotateNone ClientRotate = "none"
)

// Client snippet shapes: the rendered form the reveal surface hands the user,
// because "here is a secret" is less useful than "here is what to type".
const (
	// SnippetURLAndPassword renders the instance URL and the credential as
	// the two fields a mobile client asks for.
	SnippetURLAndPassword = "url-and-password"
	// SnippetURLAndKey renders the instance URL and a bearer-style key.
	SnippetURLAndKey = "url-and-key"
	// SnippetConfigBlock renders a copy-paste config fragment.
	SnippetConfigBlock = "config-block"
)

// ClientAccess is the provider's declaration that a contract's credential is
// meant to be handed to a client a human holds. It is small on purpose and it
// requires prose: `reaches` is the sentence a person reads before copying a
// credential onto a phone, and a surface that shows a secret without saying
// what it opens trains people to click through the warning.
type ClientAccess struct {
	// Secret names which of the offer's published secrets this block
	// describes. Required when the offer publishes more than one, so a
	// provider cannot leave it ambiguous which credential a reveal surface is
	// about to print. With exactly one published secret it may be omitted and
	// that secret is meant.
	Secret string `yaml:"secret,omitempty" json:"secret,omitempty"`
	// Reveal is the read-back policy. Empty is treated as `never`.
	Reveal ClientReveal `yaml:"reveal,omitempty" json:"reveal,omitempty"`
	// Rotate names who can produce a new value. Empty is treated as `none`.
	Rotate ClientRotate `yaml:"rotate,omitempty" json:"rotate,omitempty"`
	// Label is the short human name for this credential, shown wherever the
	// surface lists more than one.
	Label string `yaml:"label,omitempty" json:"label,omitempty"`
	// Reaches is the one-sentence disclosure of what holding this credential
	// grants, written for the person copying it rather than for the integrator.
	// Required whenever Reveal is not `never`.
	Reaches string `yaml:"reaches,omitempty" json:"reaches,omitempty"`
	// Snippet names the rendered form of the reveal. Empty means the surface
	// shows the bare value.
	Snippet string `yaml:"snippet,omitempty" json:"snippet,omitempty"`
}

// Revealable reports whether this credential may be shown to an operator at
// all. A nil block is not revealable, so a contract that predates this field
// stays out of the reveal surface without having to say so.
func (c *ClientAccess) Revealable() bool {
	return c != nil && c.Reveal != ClientRevealNever && c.Reveal != ""
}

// RotateAllowed reports whether Bloud can regenerate the value.
func (c *ClientAccess) RotateAllowed() bool {
	return c != nil && (c.Rotate == ClientRotateBloud || c.Rotate == ClientRotateProvider)
}

// EffectiveReveal returns the reveal policy with the default applied, so a
// caller never has to re-derive "empty means never".
func (c *ClientAccess) EffectiveReveal() ClientReveal {
	if c == nil || c.Reveal == "" {
		return ClientRevealNever
	}
	return c.Reveal
}

// EffectiveRotate returns the rotate policy with the default applied.
func (c *ClientAccess) EffectiveRotate() ClientRotate {
	if c == nil || c.Rotate == "" {
		return ClientRotateNone
	}
	return c.Rotate
}

// CompatibleApp names one provider that can fulfill an integration. Exactly
// one of App and Source names it: App is an installed catalog app, and
// Source: "setting" is a value the operator configured in Settings, which
// creates no graph node and has no container.
type CompatibleApp struct {
	App      string `yaml:"app,omitempty" json:"app,omitempty"`
	Source   string `yaml:"source,omitempty" json:"source,omitempty"`
	Default  bool   `yaml:"default,omitempty" json:"default,omitempty"`
	Category string `yaml:"category,omitempty" json:"category,omitempty"`
}

// SettingProviderSource is the CompatibleApp.Source value naming an
// operator-declared setting as a contract provider, and the ProviderRef.App
// value it carries. It is reserved: no catalog app may be named "setting".
const SettingProviderSource = "setting"

// IntegrationRef is a back-pointer: which app needs this app, for what integration
type IntegrationRef struct {
	App         string `json:"app"`
	Integration string `json:"integration"`
}

// ConfigTask represents a configuration action to perform
type ConfigTask struct {
	Target      string `json:"target"`
	Source      string `json:"source"`
	Integration string `json:"integration"`
}
