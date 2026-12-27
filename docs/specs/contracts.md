# Integration contracts

Bloud holds the integration knowledge between apps: which API key, which OIDC
client, which LDAP wiring. A **contract** is the unit of that knowledge. It is
the label a consumer puts under `integrations:` and a provider puts under
`provides:`, and it fixes what travels between them.

The registry itself is `internal/catalog/contracts.go`. That file is a table.
This document is the reasoning behind the table, so the table can stay a table.

| Topic | Section |
|---|---|
| How a contract resolves | [The resolution model](#the-resolution-model) |
| When another contract may stand in | [Fallbacks](#fallbacks-satisfiedby) |
| Where a value comes from | [Value sources](#value-sources) |
| One section per contract | [The registry](#the-registry) |

## The resolution model

An integration declares a **dependency set**, not a menu. A consumer lists every
provider that can satisfy a contract under `compatible:`, and every one of them
is a provider. Bloud wires each installed one and never picks between them.

Whether a provider is wired is answered the same way for every consumer. A
catalog app is wired when it is installed. The instance is wired when the
operator filled the matching Settings row. `required` only says whether
installing the consumer also installs the default provider. It plays no part in
which providers the set contains.

`DeclaredProviders` (`internal/catalog/resolution.go`) is the one function that
computes the set. Three consumers call it:

- the orchestrator's resolver, which hands a consumer its bindings
  (`engine/orchestrator/integrations.go:resolveProviders`);
- the dependency edges that order those bindings on the graph
  (`engine/orchestrator/graph_build.go:computeAppDeps`);
- the developer graph, which draws what the resolver actually wired.

Two separate bugs came from copies of this rule drifting apart: #227 in the CLI's
graph generator, and #233 in the developer graph. Both are fixed by the single
function. A fourth reader must call it too, not reimplement it.

There used to be a recorded "choice" per contract in `integration_config`. That
choice system was never built: no UI writes it, the install path always passes
nil user choices, and treating the recorded value as authoritative hid a
provider installed after the record was written. Hermes recorded
`mcp: affine-mcp` when that was the only MCP provider, so `dav-mcp` never drew
on the graph. The record is now write-only provenance. Nothing reads it as a
resolution input.

## Fallbacks: `SatisfiedBy`

`SatisfiedBy` names other contracts that can stand in when no provider of this
one is installed. The resolver falls back in order, and only when the contract
itself has no installed provider. A real provider always wins, so installing a
gateway retires the fallback rather than competing with it.

The rule lives in the registry rather than in the resolver. A person reading a
consumer's metadata can then see why an unmet contract still resolves, instead
of finding the exception buried in Go.

Most contracts declare no fallback, and that is the correct default. A fallback
is only safe when the standing-in contract carries the same promise. `inference`
accepts `modelSource` because both promise completions. `mcp`, `memory`,
`agentApi`, `transcription`, and `embeddings` declare none, because each promises
a capability nothing else in the registry promises. See
[Why this is not the `inference` contract](../features/transcription.md#why-this-is-not-the-inference-contract)
and [Why `mcp` has no `SatisfiedBy`](../features/mcp.md#why-mcp-has-no-satisfiedby).

## Value sources

A contract value is a non-secret fact a provider declares: an endpoint path, a
model id, a plugin name. A value has exactly one authoritative source, and the
loader rejects any other arrangement.

| Source | Declared in | Use it when |
|---|---|---|
| Static | `provides: <contract>: values:` | the fact is true of the app and fits in a file |
| Runtime | `runtimeValues:` | the fact does not exist until the app is up |
| Operator | `operatorValues:` | the fact is true of *this* install only |

AFFiNE's MCP endpoint is `/api/workspaces/<id>/mcp`, and AFFiNE mints the id on
first boot, so no metadata file could state it. That is a `runtimeValues` entry,
filled by the configurator with `SetAppContractValue`.

A static value is not always a fact about the app. A Radarr feed path is: someone
else's Radarr serves the same path. A username Bloud minted for the account it
created is not: `bloud-bootstrap-admin` is true of the Jellyfin this instance
booted and false of the one down the hall, whose admin is whatever that operator
named. Copying the local constant into a remote install record does not leave a
gap. It writes a confident wrong answer, and the failure surfaces much later as a
login error in whichever consumer received it. `operatorValues` is how a provider
says "this declared value is a local default, ask the operator instead".

Each of these lists is held to a no-op guard: an entry that changes nothing fails
the catalog load. An `operatorValues` key that the offer does not declare
statically asks nothing new of the operator. A `secretLabels` key that names no
published secret decorates a box no generated form renders. Both would sit in the
metadata long enough to go stale against the declaration around them. This is the
same rule the `EXCEPTIONS` table in `scripts/pinned-images.mjs` follows: an
exemption that guards nothing is itself a defect.

## The registry

One section per contract. A contract with its own feature document is summarised
here and covered there.

| Contract | Provider | Consumer | Carries |
|---|---|---|---|
| `proxy` | Traefik | any app it routes | address only |
| `downloadClient` | qBittorrent | Prowlarr, Sonarr, Radarr, Lidarr | address only |
| `database` | an app's own postgres or redis | its own app | address only |
| `pvr` | Sonarr, Radarr, Lidarr | Prowlarr, Seerr, arr-mcp | `apiKey` |
| `prowlarr` | Prowlarr | none today | `apiKey` |
| `requestManager` | Seerr | arr-mcp | `password`, `username` |
| `icsFeed` | Sonarr, Radarr, Lidarr | Radicale | `apiKey`, `path`, `calendarName` |
| `mediaServer` | Jellyfin, Navidrome | Seerr, arr-mcp, navidrome-mcp | `adminPassword`, `adminUsername` |
| `sso` | Authentik | any app that mirrors users | `apiToken` |
| `modelSource` | the instance, or a local runtime | a gateway | `path` |
| `inference` | a gateway app, or the AI endpoint pool | an application | `apiKey`, `path` |
| `transcription` | the AI endpoint pool | Podly, Hermes | `apiKey`, `model` |
| `embeddings` | the AI endpoint pool | an embedding index | `apiKey`, `model` |
| `tts` | the AI endpoint pool | Hermes | `apiKey`, `model` |
| `caldav` | Radicale | a calendar or contacts client | `path` |
| `mcp` | an MCP server app | an agent harness | `httpToken`, `path`, `serverName` |
| `memory` | Hindsight | an agent harness | `httpToken`, three plugin values |
| `agentApi` | Hermes | anything routing work to the agent | `apiKey`, `modelName` |
| `appApi` | AFFiNE, Home Assistant | a companion wrapper | `password`, `username`, `workspaceId` |
| `clientPassword` | an app with a human-facing client | a person, not an app | `password` |
| `matrixBot` | the homeserver app | Hermes | `accessToken`, `bot`, `allowedUsers` |
| `matrixHomeserver` | the homeserver app | a Matrix client | nothing |

### `proxy`, `downloadClient`, `database`

Address and reachability only. The consumer reaches the provider's own API and
authenticates by whatever means it already holds. Sonarr, Radarr, and Lidarr
reach qBittorrent this way, and Traefik reaches every app it routes this way.

`database` is the odd one: the provider and the consumer are the same app. An app
owns its postgres and redis containers (invariant 3), and the contract exists so
the graph orders them before the app that dials them.

### `pvr`

The provider hands its consumer the key its own API authenticates with. Prowlarr
pushes indexers into a PVR, Seerr hands it requests, and arr-mcp reads the
libraries it wires through it.

### `prowlarr`

Prowlarr's own API key, for an app that reads the indexer set rather than pushing
into a library.

It is a separate contract from `pvr` because Prowlarr is not a PVR. It holds no
library and takes no requests: it configures indexers and hands them to the
Servarrs. A Sonarr key cannot stand in for a Prowlarr one, and a consumer that
means "the indexer manager" must not receive a Sonarr binding.

`apps/arr-mcp` consumes it. Without the service block the image answers
`get_indexers` with an empty set and nothing marked degraded, so a harness reads
"no indexers" about a stack that has a running Prowlarr.

A single `pvr` offer would break on the common case. An instance that runs both
Sonarr and Prowlarr, with Prowlarr under `pvr`, would hand the consumer two `pvr`
bindings and no way to tell which one is the indexer manager.

### `requestManager`

Seerr's admin account is created from a Jellyfin login, so its credential is a
Jellyfin username and password. The consumer logs into Seerr with them and reads
Seerr's `main.apiKey` out of its settings.

The username is a value and the password is the secret. The username is also the
label the manager shows: it is the account's display name, and requests are
attributed to it.

### `icsFeed`

A calendar server subscribes to the provider's ICS feed on the user's behalf. The
provider hands over the path to its feed and the key that authenticates it. The
consumer is Radicale's `ics-sync` storage plugin: it fetches the feed
server-side and projects the events into one of Radicale's own collections. The
user adds one CalDAV account and inherits every feed the instance publishes.

`apiKey` is the provider's own API key, the same credential its `pvr` offer
publishes. The Servarr feed endpoint authenticates with `?apikey=`, which is the
only form that works here. A calendar client, and the storage plugin that stands
in for one, cannot set an `X-Api-Key` header.

`calendarName` is the collection the consumer creates for the feed. One
declaration covers both halves of it: the collection's path segment and the
display name a calendar client shows. Naming them separately is how the two get
edited apart.

It is a provider fact, and not something the consumer may derive from the app id.
Naming the collection after the app is what produced
`calendar-service/radarr` in a family member's calendar: the internal service
account leaked into the thing a person actually reads.

Because `calendarName` names one collection in one shared CalDAV tree, two
providers that pick the same name collide. Neither app's own metadata shows it,
and it reads at runtime as one feed quietly absorbing another's events.
`validateSharedNamespaces` fails the load instead. Per-app validation cannot see
this, and neither can the apps' authors, working one file at a time.

### `mediaServer`

The provider hands the consumer the bootstrap admin login it was given, so the
consumer can log in and mint its own key.

The username is a value and the password is the secret, because that is what they
are. One is a label anyone who can see the login screen can learn. The other is
the credential. It is also what makes an off-host provider usable. A
Bloud-booted Jellyfin has the managed bootstrap account Bloud named for it. A
Jellyfin the operator registered from down the hall has whatever account they
made there, and a hardcoded constant cannot describe both.

The contract carries the login and makes no promise about how the consumer spends
it. Most consumers trade it for a long-lived API key of their own and cache that.
A server reached over the Subsonic protocol has no key to mint, so
`apps/navidrome-mcp` signs every request with the account itself and holds
nothing it could revoke. Both are honest uses of the same two fields, and minting
a key is not part of the contract. It is `apps/jellyfin`'s `EnsureAPIKey` helper,
which a consumer reuses when its provider offers one.

What decides which providers arrive is the consumer's `compatible:` list, not the
contract name. A household runs Jellyfin for the TV and Navidrome for the music.
Each consumer names the providers it means, so neither is ever handed the other's
login.

### `sso`

Authentik hands the consumer the API token it generated for the host, so an app
can mirror its users.

### `modelSource` and `inference`

`modelSource` is an OpenAI-compatible upstream that something else can route to:
the operator's own server, provided by the instance through Settings, or a local
model runtime such as Ollama. A gateway consumes it. An application does not.

The contract carries no secret. A local runtime on a trusted network has no
credential to publish, and a mandatory secret would force Ollama to invent one.
The instance's own credential is resolved from the secrets manager under the
instance scope, not through this contract. A binding's `APIKey` is therefore
empty for a keyless provider and populated for the operator's external server.

`inference` is the endpoint an application dials: base URL, a key, a default
model. A gateway app provides it, and it also arrives by promotion from any
`modelSource` when no gateway is installed. The promotion is what keeps a
consumer's metadata identical whether it reaches a raw upstream or a gateway.
Adding the gateway later changes nothing on the consumer side.

Only a gateway provides `inference` directly, and a gateway always has a
credential, so the secret is mandatory there even though its `modelSource`
fallback is keyless. A promoted binding from a keyless provider carries an empty
`APIKey`, which is the correct answer for a local runtime.

### `transcription`

An OpenAI-compatible `/v1/audio/transcriptions` that a consumer can POST audio
to. The AI endpoint pool provides it for a server the operator runs or rents.
Nothing in the catalog provides it today.

Covered in full by
[features/transcription.md](../features/transcription.md), including
[why it is not the `inference` contract](../features/transcription.md#why-this-is-not-the-inference-contract).

### `embeddings`

An OpenAI-compatible `/v1/embeddings`. The consumer is anything that stores or
searches an embedding index. The provider is an endpoint the operator declares in
the AI endpoint pool.

This is a third contract rather than a flag on `inference` for the reason that
made `transcription` its own: the promise is different, and the same box does not
always keep all three. A local runtime that answers chat and transcribes can
still have no embedding route, and a gateway that serves embeddings for one model
family serves them for a fixed set of dimensions.

The cost of getting this wrong is not a degraded feature. An embedding consumer
builds a vector index against the model it is given, and the index's dimensions
are fixed by that model. Handing a consumer a chat endpoint it mistakes for an
embedding endpoint fails at the first write. A model changed after the fact does
not match the vectors already stored. So the operator states this one explicitly,
and nothing promotes another contract into this slot.

`apiKey` is the bearer for the endpoint, held by the instance rather than by any
app, because it is the operator's own credential. `model` is optional: an
endpoint has its own default, and a consumer that omits the model asks for that
default rather than inventing one.

### `tts`

An OpenAI-compatible `/v1/audio/speech`: text in, audio out. Hermes consumes it
to speak the reply in a voice conversation.

It shipped ahead of its first consumer for one reason: the AI endpoint pool offers
four capability rows, and a row with no contract behind it would be a control
that saves nothing. The operator who points "Text to speech" at a server has
made a statement Bloud should hold, so the contract exists and the resolver
fills it, and the first app that declares it finds the wiring already there.

The payload is the same shape as `transcription` and `embeddings`, for the same
reason: one bearer the operator owns, and an optional model id the endpoint would
otherwise take from its own default.

### The pool behind the four rows

`inference`, `transcription`, `embeddings`, and `tts` are the four capabilities an
operator fills from Settings → AI. They are the only contracts a person rather
than a catalog app provides, and they share one store: a list of endpoints and one
row per capability naming an endpoint and a model.

The pool assumes every endpoint can serve every capability, because an
OpenAI-compatible server that answers `/models` gives no honest answer about
which routes behind it work. The operator states the pairing instead. That is a
deliberate reversal of invariant 15's rule for provider apps: there the graph
answers which provider is installed, and here a person answers which server they
expect to work.

The resolver projects each filled row into the same external-record shape a
provider app publishes, so the binder table stays the only place a contract's
payload is written down. An endpoint no row points at is not wiring, and the
developer graph leaves it off rather than drawing a connection nothing dials.

### `caldav`

The endpoint a calendar or contacts client speaks DAV to. Radicale provides it,
and anything that wants to show the user the calendars Bloud already serves
consumes it instead of making them type a server address from memory.

The contract carries no credential, and that is the design rather than an
omission. A DAV server authenticates the *person*: the password they typed into
Thunderbird or DAVx⁵, which the server verifies against the identity provider
itself. There is no machine credential for Bloud to hand over, and a contract
that could carry one would be a contract for reading a user's password and
handing it to a second app. A consumer gets the address and nothing else, which
is also exactly what it needs: the client authenticates the user directly, end to
end.

`path` is the DAV root on the provider's address. It is a value rather than a
hardcoded `/` so a provider mounted under a prefix, such as Nextcloud's
`/remote.php/dav`, declares its own truth instead of every consumer assuming the
shape of the one server in this catalog.

### `mcp`

A streamable-HTTP MCP server an agent harness registers as a tool namespace.

Covered in full by [features/mcp.md](../features/mcp.md). Two points belong with
the registry:

The binding carries no composed URL on purpose. The provider may be reachable
from the consumer's network position by one address and not another, because a
host-networked harness cannot resolve a container name. The binding hands over
`BaseURL`, `LocalURL`, and the path, and the consumer composes the one its own
topology can dial.

`httpToken` is the bearer the provider's own MCP listener expects. The provider
mints a scoped one through its own mechanism, so revoking it revokes MCP access
and nothing else. It is not the provider's admin credential and never the
credential of an app behind it.

### `memory`

A long-term memory server an agent harness keeps facts in.

Covered in full by [features/memory.md](../features/memory.md), including the
table of what `mcp` and `memory` make the harness do differently, and why the
harness activates exactly one memory provider.

A provider may declare `clientAccess` on this offer, and Hindsight does. The
audience is then a person rather than an app. A harness that runs outside Bloud,
on a machine no intent queue reaches, cannot be handed a binding, so the operator
copies the address and the bearer once. It is the same field the sign-in offers
use because the shape is the same: stored by Bloud, shown once, rotatable,
disclosed in a sentence. Only the holder differs.

`pluginCommit` is the pin. A harness that installs the plugin by catalog name
follows the vendor's pin, which moves without this repository reviewing it. The
commit belongs in the metadata beside the container image digests for the same
reason they do. See [the image pin rule](../operations/packaging.md) and
`npm run check:image-pins`.

### `agentApi`

An agent endpoint: an OpenAI-compatible API whose far side is not a model but an
agent, which answers in the same wire format and then goes and does things.

Covered in full by [features/agent-api.md](../features/agent-api.md), including
[why `agentApi` is its own contract](../features/agent-api.md#why-agentapi-is-its-own-contract).

The contract carries no `path` value. The endpoint prefix is a property of the
port the provider serves this contract on, so it is declared once on that
`extraPorts` entry and read from there. Declaring it here as well would give the
Traefik route and the consumer's URL two sources to drift apart.

### `appApi`

A credential into another app's own API, for a companion that is not a browser
and cannot join the identity provider: an MCP wrapper, a bot, a bridge process.

Covered in full by [the `appApi` contract](../features/mcp.md#the-appapi-contract).

The secret is a credential the provider's own sign-in validates, not a Bloud
invention. A string Bloud invented and published would authenticate against
nothing. Usually that is the account's real password, because for a target that
removed programmatic tokens (AFFiNE 0.27 removed its personal-access-token API)
the password is the only credential left. It may instead be a token the provider
mints through its own API when the provider has one and the password is worth
keeping out of the consumer: Home Assistant publishes a long-lived access token
it issued for the account, which is revocable inside the provider and never
leaves as a password. Either way the rule is the same, and it is what the
provider's own auth layer answers, not what Bloud calls it.

Because the secret name is the consumer's wire field rather than the operator's
vocabulary, a provider can rename it in the form a remote install is registered
with. `appApi` calls its credential `password` because that is the field the
companion's binding carries, and for AFFiNE that is literally true. Home
Assistant's is a long-lived access token minted on a profile page, and a box
labeled "Password" invites the operator to type the one string that will be
refused on every call. `secretLabels` and `secretHelp` are where the provider
says what its own credential is called and where it comes from.

### `clientPassword`

A credential meant to be copied by a human into a third-party client that cannot
join the identity provider: a native phone app, a desktop sync tool, a device
with no browser.

Covered in full by [features/client-credentials.md](../features/client-credentials.md).

This is the other half of the audience split. Every other contract answers "what
does a consumer app get?". This one answers "what does a person holding a phone
get?", and `clientAccess` on the offer is what makes that second audience
explicit rather than implicit. The distinction matters because the two need
different controls. A machine credential is rotated by an operator and never
displayed. A human credential has to be shown at least once, copied by hand, and
survive losing.

It is a separate contract from `appApi` rather than a flag on it. The `appApi`
payload is a real account's real password, deliberately handed to a companion
process that Bloud itself configured. Folding a human-copyable credential into it
would put that same value on a surface designed to be copied onto a phone, and the
two have different blast radii: a companion's credential is one process Bloud
placed, a human-copied one is wherever the person put it. Invariant 15 makes a new
capability a new contract entry for exactly this reason.

The contract itself carries no policy. Reveal, rotate, and the disclosure all live
on the provider's `clientAccess` block, because they are facts about the app being
revealed rather than about the shape of the credential.

### `matrixBot`

A chat bot on a homeserver: the server to dial, the bearer that authenticates as the
bot, the bot's own user id, and the senders the consumer may answer.

Planned in [plans/matrix.md](../plans/matrix.md). The provider is `apps/tuwunel`, the
Tuwunel homeserver, and the consumer is the Hermes gateway.

The provider is the app that runs the homeserver, and that placement is the design.
Only that app can register the bot and mint its token, because registering an
account is an act the server's owner performs. An earlier shape of this contract was
filled by an operator record and carried a room, which put the homeserver's work in
front of the operator: register a bot elsewhere, mint a token there, create a room,
copy its id, and paste four values into a form.

There is no room in the contract, and Bloud creates none. A Matrix room is permanent
and federated, and the strongest thing any homeserver can do with an unwanted one is
tombstone it while the id stays burned. Hermes resolves its own delivery target
inside Matrix, where a direct message bypasses the room allowlist and `/set-home`
chooses where output goes.

`allowedUsers` is required rather than optional, and that is the entry's whole
design. The consumer that uses it reads an absent allowlist as open access, and an
authorized sender holds the agent's full tool access. A provider with no one to name
publishes an empty value, and a consumer reads empty as "do not enable the platform",
so the safe setting is the only one that can reach a consumer.

The provider publishes the value, and it is not the authority behind it. Which accounts
exist is the homeserver's business. Which accounts may operate an agent that holds the
operator's tools is Bloud's, and the homeserver app that fills this entry publishes the
accounts holding Bloud's admin grant, read live through the `sso` contract. The grant
is granted once, in Bloud, and the contract is the wire. That is also why the consumer
replaces its allowlist wholesale rather than appending: an entry the provider stops
publishing is an account that lost the right to drive the agent.

The token is a plain bot bearer, not a Matrix application service. An appservice is
registered in the homeserver's own configuration, and a bot token does the same work
without making the catalog depend on a server-specific extension.

### `matrixHomeserver`

The address of a homeserver, and nothing else. The consumer is a Matrix client, which
must name the server it signs into before its user exists. It needs the address and
holds no credential the provider minted.

The entry exists to keep a client away from `matrixBot`. That contract also names the
homeserver, and a client that declared it to learn the address would receive the bot's
own bearer with it, which lets the client speak as the bot. This entry carries no
secret and no value, so there is nothing to over-grant.

The provider is the app that runs the server, the same app that provides `matrixBot`.
An instance can run more than one homeserver, so a consumer that declares this contract
gets one binding per installed provider rather than a choice, which is what invariant
15 states for every contract.

`TestContractRegistryGolden` pins the contract table as a reviewed diff. It
compares `AllContracts()` with `internal/catalog/testdata/contracts.golden`.
The golden records each contract's name, secrets, value flags, and
`SatisfiedBy` list. A change to any field fails the test until someone
regenerates and reviews the diff:

```bash
cd services/host-agent
go test ./internal/catalog -run TestContractRegistryGolden -update
```

## Where the code lives

| Concern | File |
|---|---|
| The registry table | `internal/catalog/contracts.go` |
| The contract registry golden test | `internal/catalog/contracts_test.go` |
| The contract registry golden snapshot | `internal/catalog/testdata/contracts.golden` |
| The metadata types for both sides | `internal/catalog/types.go` |
| Load-time validation of both sides | `internal/catalog/loader.go` |
| The provider set | `internal/catalog/resolution.go` |
| Resolving a set into typed bindings | `internal/engine/orchestrator/integrations.go` |
| The binder table and its completeness test | `internal/engine/orchestrator/`, `pkg/bindings` |

Invariant 15 in [AGENTS.md](../../AGENTS.md) is the short statement of the rules
this document explains.
