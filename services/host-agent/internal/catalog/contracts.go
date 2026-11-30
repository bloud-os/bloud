// SPDX-License-Identifier: AGPL-3.0-only

package catalog

// A Contract is one integration contract: the label a consumer declares under
// `integrations:` and a provider declares under `provides:`, plus what must
// travel between them.
//
// This table is the whole vocabulary, and the loader rejects a declaration that
// does not match its entry. docs/specs/contracts.md carries what each contract
// means and why each one is drawn where it is.
type Contract struct {
	// Name is the label appearing in a consumer's `integrations:` and in a
	// provider's `provides:`, e.g. "pvr".
	Name string
	// Secrets lists the credentials a provider must publish. The orchestrator
	// hands them to the consumer in this order, so a single-secret contract
	// needs no name on the consumer side either.
	Secrets []string
	// Values lists the non-secret values a provider must declare.
	Values []ValueSpec
	// SatisfiedBy names contracts that stand in for this one when no provider of
	// it is installed, tried in order and only then: a real provider always
	// wins. A fallback is only safe when the standing-in contract carries the
	// same promise, so most contracts declare none.
	SatisfiedBy []string
}

// ValueSpec is one non-secret value a contract requires of a provider.
type ValueSpec struct {
	// Key is the value's name in the provider's `provides: <contract>: values:`.
	Key string
	// AbsolutePath requires an absolute path, for a value concatenated onto an
	// address. A relative one reaches the consumer as an unusable URL.
	AbsolutePath bool
	// Optional marks a value a provider may omit because it has no such fact to
	// declare. An omitted optional value reads as an empty field, never as an
	// error.
	Optional bool
	// PathSegment requires a value safe to use verbatim as one URL path segment:
	// no separator, no whitespace, no traversal. Set it where the consumer
	// concatenates the value into a *location* rather than reads it as a label,
	// because that is where a declared `../..` becomes a way out of the tree.
	PathSegment bool
}

// contracts is the integration vocabulary. Order is not significant. Each entry
// states what it carries; docs/specs/contracts.md states why.
var contracts = []Contract{
	// Address and reachability only: the consumer reaches the provider's own API
	// and authenticates by the means it already holds. `database` is the odd case,
	// where provider and consumer are the same app and the contract only orders
	// the graph. See docs/specs/contracts.md#proxy-downloadclient-database.
	{Name: "proxy"},
	{Name: "downloadClient"},
	{Name: "database"},

	// The provider hands its consumer the key its own API authenticates with:
	// what Prowlarr pushes indexers with and Seerr hands requests with.
	{Name: "pvr", Secrets: []string{"apiKey"}},

	// Prowlarr's own ApiKey, for an app that reads the indexer set. Separate from
	// `pvr` because Prowlarr is not a PVR: it hands requests to the Servarrs and
	// holds no library of its own, and a consumer that means "the indexer
	// manager" must not get a Sonarr binding when both are installed.
	{Name: "prowlarr", Secrets: []string{"apiKey"}},

	// Seerr's login, which is a Jellyfin login: the consumer signs in with these
	// and reads Seerr's own API key out of its settings. The username is a value
	// because it is also the display name requests are attributed to.
	{Name: "requestManager", Secrets: []string{"password"}, Values: []ValueSpec{{Key: "username"}}},

	// An ICS feed a calendar server subscribes to on the user's behalf: Radicale
	// fetches it server-side and projects it into one of its own collections.
	// `calendarName` names one collection in a shared tree, so the loader rejects
	// a name two providers both claim. The feed authenticates with `?apikey=`,
	// because a calendar client cannot set a header. See
	// docs/specs/contracts.md#icsfeed.
	{
		Name:    "icsFeed",
		Secrets: []string{"apiKey"},
		Values: []ValueSpec{
			{Key: "path", AbsolutePath: true},
			{Key: "calendarName", PathSegment: true},
		},
	},

	// The bootstrap admin login the provider was given, so the consumer can sign
	// in and mint its own key. What the consumer does with it is its own business:
	// some mint a key, some sign every request with the account itself. See
	// docs/specs/contracts.md#mediaserver.
	{Name: "mediaServer", Secrets: []string{"adminPassword"}, Values: []ValueSpec{{Key: "adminUsername"}}},

	// The identity provider's host API token, for an app that mirrors its users.
	{Name: "sso", Secrets: []string{"apiToken"}},

	// An OpenAI-compatible upstream a gateway can route to: the operator's own
	// server through Settings, or a local runtime. Deliberately keyless, so a
	// runtime with no credential to publish need not invent one.
	{
		Name:   "modelSource",
		Values: []ValueSpec{{Key: "path", AbsolutePath: true}},
	},

	// The endpoint an application dials: base URL, a key, a default model. Also
	// arrives by promotion from any modelSource when no gateway is installed, so
	// adding a gateway later changes nothing on the consumer side.
	{
		Name:        "inference",
		Secrets:     []string{"apiKey"},
		Values:      []ValueSpec{{Key: "path", AbsolutePath: true}},
		SatisfiedBy: []string{"modelSource"},
	},

	// An OpenAI-compatible API whose far side is an agent: it answers in the
	// completion wire format and then goes and does things. Not `inference`,
	// because a consumer that asked for a model must never be handed a thing
	// with tools and a terminal. See docs/features/agent-api.md.
	{
		Name:    "agentApi",
		Secrets: []string{"apiKey"},
		Values: []ValueSpec{
			// The model id a consumer should request. Optional because an
			// agent may have no preference and a consumer's own default
			// then stands.
			{Key: "modelName", Optional: true},
		},
	},

	// An OpenAI-compatible `/v1/audio/transcriptions` the operator declares.
	// Never promoted: an endpoint that completes text is not one that transcribes
	// audio, and a consumer cannot detect the absence. See
	// docs/features/transcription.md.
	{
		Name:    "transcription",
		Secrets: []string{"apiKey"},
		Values:  []ValueSpec{{Key: "model", Optional: true}},
	},

	// An OpenAI-compatible `/v1/embeddings` the operator declares. Never promoted:
	// a vector index is fixed to the dimensions of the model it was built with, so
	// a wrong endpoint corrupts the index rather than degrading a feature. See
	// docs/specs/contracts.md#embeddings.
	{
		Name:    "embeddings",
		Secrets: []string{"apiKey"},
		Values:  []ValueSpec{{Key: "model", Optional: true}},
	},

	// An OpenAI-compatible `/v1/audio/speech` the operator declares. Never
	// promoted, for the reason recorded for `transcription`: a server that answers
	// one route on an address is not known to answer the others, and a consumer
	// cannot tell the difference.
	{
		Name:    "tts",
		Secrets: []string{"apiKey"},
		Values:  []ValueSpec{{Key: "model", Optional: true}},
	},

	// The DAV root a calendar or contacts client speaks to. It carries no
	// credential on purpose: a DAV server authenticates the person, and a
	// contract that could carry one would be a contract for handing a user's
	// password to a second app.
	{
		Name:   "caldav",
		Values: []ValueSpec{{Key: "path", AbsolutePath: true}},
	},

	// A streamable-HTTP MCP server a harness registers as a tool namespace. The
	// binding carries no composed URL, because only the consumer knows which of
	// the provider's addresses its own network can dial. See docs/features/mcp.md.
	{
		Name:    "mcp",
		Secrets: []string{"httpToken"},
		Values: []ValueSpec{
			{Key: "path", AbsolutePath: true},
			{Key: "serverName"},
		},
	},

	// A memory server the harness itself writes to: it captures every turn and
	// injects what it learned, with no tool call in between. That is why this is
	// not `mcp`, and why exactly one is active. The three values are the
	// harness's half, and only the provider knows them. See
	// docs/features/memory.md.
	{
		Name:    "memory",
		Secrets: []string{"httpToken"},
		Values: []ValueSpec{
			{Key: "pluginName"},
			{Key: "pluginCommit"},
			{Key: "pluginConfigPath"},
		},
	},

	// A credential into another app's own API, for a companion that is not a
	// browser and cannot join the identity provider. The provider's own sign-in
	// validates it, so it is never a string Bloud invented. See
	// docs/features/mcp.md#the-appapi-contract.
	{
		Name:    "appApi",
		Secrets: []string{"password"},
		Values: []ValueSpec{
			{Key: "username"},
			// The scope a companion addresses by default, where the provider's API
			// is organized into scopes. A provider with no scope omits it.
			{Key: "workspaceId", Optional: true},
		},
	},

	// A credential meant for a person to copy into a third-party client that
	// cannot join the identity provider. The other half of the audience split:
	// every other contract answers what an app gets, this one answers what a
	// person holding a phone gets. See docs/features/client-credentials.md.
	{
		Name:    "clientPassword",
		Secrets: []string{"password"},
	},

	// A chat bot on a homeserver, so a consumer can talk to it. Provided by the
	// app that runs the server, because only that app can register the bot and
	// mint its token.
	//
	// `allowedUsers` is required rather than optional, and the provider must never
	// publish it empty. The consumer that uses it treats an empty allowlist as open
	// access, and an authorized sender holds the agent's full tool access. See
	// docs/plans/matrix.md.
	{
		Name:    "matrixBot",
		Secrets: []string{"accessToken"},
		Values:  []ValueSpec{{Key: "bot"}, {Key: "allowedUsers"}},
	},

	// The address of a homeserver, and nothing else. A Matrix client needs to know
	// which server to dial, and it must not be handed `matrixBot` to learn it: that
	// contract's payload is a bot's own bearer, and a client holding it can speak as
	// the bot. Address-only, so no credential can ride along. See
	// docs/specs/contracts.md#matrixhomeserver.
	{Name: "matrixHomeserver"},
}

// ContractFor returns the contract with the given name.
func ContractFor(name string) (Contract, bool) {
	for _, contract := range contracts {
		if contract.Name == name {
			return contract, true
		}
	}
	return Contract{}, false
}

// ContractNames returns every known contract name, for error messages.
func ContractNames() []string {
	names := make([]string, 0, len(contracts))
	for _, contract := range contracts {
		names = append(names, contract.Name)
	}
	return names
}

// AllContracts returns every known contract, in registry order, so a test can
// prove the orchestrator's binder table covers every payload-bearing contract.
func AllContracts() []Contract {
	out := make([]Contract, len(contracts))
	copy(out, contracts)
	return out
}
