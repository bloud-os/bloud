# Plan: a Matrix homeserver Bloud runs

> Status: the homeserver app is built and converged on a live instance. Written
> 2026-10-28 against `main` at `918d448d`, second revision.
> Every homeserver fact below is read from the Tuwunel documentation or from the
> published `v1.9.4` image. Sources are listed at the end.
>
> What is built: the `matrixBot` contract and its binder, the Hermes wiring, and
> `apps/tuwunel` (config, bot registration, allowlist). What the live install changed is
> recorded in `apps/tuwunel/INTEGRATION.md`, and three items from this plan are still
> open: the install surface does not warn that `server_name` is permanent, no e2e spec
> covers sign-in through the public port, and the TLS prerequisite below is unresolved.

## Why

The first revision of this plan split Matrix into two phases: notifications first,
using a homeserver the operator already had, and a homeserver app second. That split
was wrong, and the shape of the first half is what showed it.

Every integration in Bloud gets filled by installing an app. Authentik fills `sso`,
Traefik fills `proxy`, Jellyfin fills `mediaServer`. Nobody types a database URL into
Settings. `source: setting` is the exception, and it exists for exactly three
contracts: `inference`, `transcription`, and `embeddings`. All three are stateless
HTTP endpoints a person is unlikely to want running on a home server, so they point
at an API and paste a key. The escape hatch is for "I will not run this here".

A Matrix homeserver is the opposite case. It is stateful, it has accounts, rooms, and
a database, and running it is what Bloud is for. Putting it in the escape hatch left
the operator doing the homeserver's job by hand: register a bot on someone else's
server, mint a token there, create a room, copy its internal ID, and paste four
values into a form. That is a self-hosting tutorial with a text box.

So this is one plan. Bloud runs the homeserver, and the homeserver app provides the
chat bot identity to whatever consumes it. Bloud registers the bot, mints the token,
and publishes both, because it administers the server. No operator types any of it.

## What the Matrix side actually needs

Three values:

| What | Example | Who supplies it |
| --- | --- | --- |
| Homeserver URL | `https://matrix.bloud.example.com` | The app, from its own routed host |
| Access token | a long-lived token for a bot account | The app, minted through the admin API |
| Who may drive the agent | `@daniel:matrix.bloud.example.com` | The app, from the accounts it provisioned |

The sender calls `PUT /_matrix/client/v3/rooms/{room}/sendEvent/{type}/{txn}` with
`Authorization: Bearer <token>`. That is the whole integration.

Two facts shape what Bloud should promise:

- **An application service needs homeserver admin config.** An appservice is
  registered by listing it in the homeserver's own configuration
  (`[global.appservice.<name>]` in Tuwunel). Bloud would administer that server, so
  it could register one. It still should not: a bot token is the same amount of work
  from the inside and does not make the catalog depend on a server-specific
  extension. So this plan uses a bot token.
- **Bloud does not write the Matrix call.** Hermes' gateway does, and its plugin
  carries the crypto stack: `mautrix`, the `olm` Python module, and `libolm` are in
  the pinned image. So an encrypted room is not a Bloud problem. Bloud also does
  not configure encryption, the recovery key, or device trust; the operator does,
  inside Hermes.

## Bloud owns the bot, and the operator owns the rooms

The line is drawn at machine identity versus user content.

A Matrix room is permanent and federated. The strongest thing any homeserver can do
with an unwanted room is tombstone it, and the ID stays burned. So a room Bloud
creates on the operator's server is litter with no undo, and creating one needs an
identity to create it as, which drags in the bot question anyway.

The bot is the other case. It is plumbing with no human behind it, and if the
operator creates it they must mint a token and hand it over. So Bloud registers the
bot, mints its token, and publishes both.

Nothing has to be pasted into Bloud to pick a room, because Hermes already solved
that inside Matrix. Three facts from the adapter in the pinned image:

- `MATRIX_ALLOWED_ROOMS` is a whitelist, and **DMs are exempt from it**.
- "any room with <=2 joined members is auto-classified as a DM".
- `/set-home`, run inside Matrix, sets where Hermes delivers.

So the operator DMs the bot, types `/set-home`, and Bloud never learns or needs a
room ID. `room` is not in the contract.

## The allowlist is the only boundary, and empty means open

Because DMs bypass the room whitelist, `matrix.allowed_users` is the whole security
boundary for who can drive the agent. Hermes treats it as open when unset: its own
setup prompt reads "Allowed user IDs (comma-separated, leave empty for open
access)". An authorized sender holds the agent's full tool access.

So Bloud must never enable the platform with an empty allowlist. The provider knows
the accounts, so the provider publishes the allowlist, and the default is the
accounts whose Bloud role is admin. That is the narrowest set that is still
 derivable, and it matches the invariant that the operator grants admin once, in
Bloud.

---

# The `matrixBot` contract

## The consumer already exists

Hermes ships a Matrix platform plugin, and the pinned image carries its
dependencies. Checked inside `docker.io/nousresearch/hermes-agent:v2026.9.24` on
2026-10-28: `mautrix 0.21.1`, the `olm` Python module, and `libolm.so.3` are all
present. So the bot speaks Matrix, including end-to-end encryption, with nothing
installed at runtime.

Bloud already runs the process that hosts it. `apps/hermes/metadata.yaml` sets
`command: ["gateway", "run"]`, and its comment records why that matters: "any
platform the operator configures now actually connects, which is the point of the
app rather than a side effect."

So the consumer side is not a notification library and not a new container. It is one
contract and one block written into a file Bloud already edits.

`apps/hermes/INTEGRATION.md` currently says messaging gateways are "registered
dynamically by the user inside the app; Bloud neither configures nor needs them".
That position was written when Bloud had nothing to contribute. A bot on a homeserver
Bloud runs is something to contribute, and the consumer side reverses the position on
purpose. `INTEGRATION.md` changes in the same commit.

## The shape

One contract, provided by the homeserver app and consumed by Hermes.

```go
// services/host-agent/internal/catalog/contracts.go
{
    Name:    "matrixBot",
    Secrets: []string{"accessToken"},
    Values: []ValueSpec{{Key: "bot"}, {Key: "allowedUsers"}},
},
```

| Field | What it is | Why the consumer cannot derive it |
| --- | --- | --- |
| `ProviderRef.BaseURL` | `https://matrix.bloud.example.com` | The consumer does not know which app runs the server |
| `accessToken` | a long-lived token for the bot account | Only the provider can mint it |
| `bot` | `@bloud:matrix.bloud.example.com` | The operator needs it to know who to message |
| `allowedUsers` | CSV of Matrix user IDs allowed to drive the agent | Only the provider knows the accounts |

```yaml
# apps/hermes/metadata.yaml
integrations:
  matrixBot:
    required: false
    requires: [accessToken]
    compatible:
      - app: matrix
        default: true
```

The provider side declares the same contract it satisfies:

```yaml
# apps/tuwunel/metadata.yaml
provides:
  matrixBot:
    secrets: [accessToken]
    values:
      bot: {value: "@bloud:matrix.bloud.example.com"}
```

That is the whole wiring, and it needs no UI. The catalog loader rejects a provider
that does not match the contract, the resolver fills the binding from the installed
app, and the graph draws the edge. This is the shape every other provider uses.

`allowedUsers` is a value the provider computes rather than a field anyone types, and
the provider must never publish it empty. See the section above.

## Where the values land

Not in `$HERMES_HOME/.env`. Hermes owns that file and mints its own agent key into
it, and `apps/hermes/INTEGRATION.md` says so. Not in a container environment
variable either, because a resolved binding is not a static template value. That
is the same reasoning the memory plugin's notes already record, and it reaches the
same answer: the carrier is the `config.yaml` Bloud already merges.

The `matrix:` section of `config.yaml` will not do. Its bridge table
(`_YAML_BRIDGE` in `plugins/platforms/matrix/adapter.py`) carries only the
behavioural keys: `require_mention`, `allowed_users`, `allowed_rooms`,
`session_scope`, and friends. Homeserver, token, and home room are not in it.

The platform block will. `PlatformConfig` reads typed `token` keys, and the adapter
reads the homeserver address off the block itself:

```yaml
platforms:
  matrix:
    enabled: true
    token: <matrixBot accessToken>
    homeserver: <matrixBot ProviderRef.BaseURL>
  # and, from the matrix: section:
matrix:
  allowed_users:
    - <each entry of matrixBot allowedUsers>
```

Bloud writes no `home_channel`. The operator sets it with `/set-home` inside Matrix,
and a value Bloud wrote there would silently move a delivery target the operator
chose.

The rule from `docs/features/transcription.md` applies unchanged: no binding means
write nothing, never clear. An operator who configured the Matrix gateway by hand
before Bloud had an opinion keeps it.

## Work

| # | Change | Notes |
| --- | --- | --- |
| 1 | Contract entry in `contracts.go` | One entry, one secret, two values |
| 2 | `MatrixBotBinding` in `pkg/bindings` | `ProviderRef` plus `AccessToken Secret` plus `Bot string` plus `AllowedUsers string` |
| 3 | One `contractBinders` entry | The completeness test fails a payload contract with no binder, so a forgotten wiring is a build failure |
| 4 | `docs/specs/contracts.md` entry | The doc states why each contract exists |
| 5 | Hermes declares the integration and merges the block above into `config.yaml` | Same merge shape as the SSO and inference keys |
| 6 | `apps/hermes/INTEGRATION.md` | Replace the "Bloud neither configures nor needs them" position, and record why `matrix:` could not carry the credentials |
| 7 | The Tuwunel app, and it is the provider | Everything below in this document |

There is no UI work. The provider is an installed app, so the picker, the form, and
the settings route all stay out of this. An earlier revision of this plan added a
generic picker for a bare contract, and it was deleted: it existed only to collect
values an installed app can supply itself.

## The alternative: a `matrix-mcp` wrapper app

The catalog's MCP wrappers (`navidrome-mcp`, `dav-mcp`, `affine-mcp`, `ha-mcp`) each
run an **upstream** MCP server image. Bloud's `pkg/mcpwrapper` owns only the shared
half: mint the bearer, render the config, prove the endpoint, and add an nginx
bearer gate when the wrapped server has no bearer notion of its own.

A `matrix-mcp` app would be the richer answer, because Hermes would then get real
tools: send, read, list rooms, create a room. The bot contract gives Hermes a
delivery channel, not a tool. The agent can push to a room; it cannot go and read
one.

It has one blocker.

**No containerized Matrix MCP server is vetted.** My search found source
repositories, for example [Baho73/mcp-server-matrix](https://github.com/Baho73/mcp-server-matrix)
(matrix-nio, Python) and [mjknowles/matrix-mcp-server](https://github.com/mjknowles/matrix-mcp-server)
(TypeScript). None surfaced a published, version-tagged image. A Bloud catalog app
must name a specific version, because `npm run check:image-pins` rejects a floating
tag.

Decision gate before that app is scheduled. The candidate must:

1. publish a version-tagged image, multi-arch if the catalog stays multi-arch,
2. serve streamable HTTP on a port, not stdio only,
3. be safe behind Bloud's nginx bearer gate if it has no auth of its own,
4. hold a license that survives redistribution in a catalog, and
5. show maintenance: a release in the last six months.

If nothing passes, the options are a stdio-to-HTTP proxy sidecar (one more container,
one more moving part) or an upstreaming request. Neither is a reason to block the
bot contract.

## Acceptance

Blocked on TLS. Items 1 to 6 cannot be observed on a phone until the instance serves
a certificate the phone trusts, and that is the first thing to settle.

1. The operator installs Matrix. Bloud registers a bot account, mints its token, and
   publishes the bot's Matrix user ID. Nothing is typed into Bloud.
2. The operator signs into Matrix with their Authentik account and reaches the bot.
   Whether the bot speaks first stays open; see the greeting finding.
3. Hermes' `config.yaml` carries the block above, and the gateway connects.
4. A scheduled Hermes job reaches the operator on their phone.
5. A sender outside `allowed_users` does not get a reply, and a DM from them does not
   bypass that, because the allowlist is the boundary and not the room list.
6. Bloud never writes an empty `allowed_users`. An empty value means open access in
   Hermes, so the wiring refuses to enable the platform on one.
7. Uninstalling Matrix removes the credential with it, so no token is left under a
   provider nothing points at. What else uninstall may destroy stays open.
8. A consumer that declares `matrixBot` without `requires: [accessToken]` receives
   the address, the bot ID, and the allowlist, and no token.
9. An operator who configured the Matrix gateway by hand before the app existed keeps
   every value they wrote, including their own token. Covered by
   `TestPreStartLeavesAHandWrittenMatrixGatewayAlone`.
10. A person who can administer Bloud can drive the agent, and a household member who
    cannot administer Bloud cannot.

Out of scope: media uploads, read receipts, room management, receiving messages
back into Bloud beyond the gateway's own conversation, encrypted rooms Bloud
configures rather than the operator, and a restricted bot for people who are not
Bloud admins.

---

---

# Design: the bot contract, worked backwards from the operator

The sections above this one were written forwards, from what Tuwunel exposes and
what Hermes reads. That produced a contract nobody asked for. This section works
backwards from the experience the operator should have, and lets that decide the
interface.

## The experience to reach

Maya runs Bloud at home. She has never heard of Matrix until a friend mentions it.

1. She opens the catalog and installs Matrix.
2. She opens a Matrix client and signs in with the same password she uses for Bloud.
3. A conversation from **Bloud** is already in her inbox: "I am your Bloud agent.
   Ask me anything here, and job output lands here too."
4. She asks it something. It answers.
5. Next week she makes a family room and invites the bot, so her partner can ask it
   things as well.

Nothing in that list is a form. Nothing asks her what a room id looks like. Step 3 is
the whole trick: **the bot introduces itself.** An operator should never have to find
the bot, because a service that makes you look for it has not finished installing.

## What each step requires

| Step | What must be true | Who makes it true |
| --- | --- | --- |
| 2 | Every Bloud account is a Matrix account | The homeserver app, through OIDC |
| 3 | A bot account exists, and it has messaged her | The homeserver app registers it; something sends the first message |
| 4 | The agent answers her, and nobody else | The consumer's allowlist |
| 5 | The bot joins a room she invites it to, and the partner's rights are a decision | Hermes auto-joins on invite; the allowlist decides the partner's rights |

Step 3 has an ordering problem worth naming: her Matrix account does not exist until
she completes an OIDC sign-in, which Bloud cannot do for her. So the greeting cannot
be a one-shot install action. It is a goal the reconciler holds until it lands, which
is the same shape as every other intent-driven step in Bloud.

## The split that falls out

Working backwards separates three kinds of fact, and the earlier draft mixed them.

| Kind | Examples | Owner |
| --- | --- | --- |
| A fact about the server | its URL, which accounts exist, the bot's own id | the homeserver app |
| A credential | the bot's access token | minted by the app, since it runs the server |
| A policy about the agent | who may drive it, whether it answers in group rooms | the agent's owner, never the chat server |

The earlier draft put the allowlist in the provider's column, on the argument that
the homeserver is the authority on which accounts exist. That is true and
irrelevant: which accounts exist is not the same question as which accounts may
operate an agent with full tool access. A chat server that decides who may drive your
agent has been given a job nobody offered it.

So the allowlist is not provider data. It is derived from the grant Bloud already
has: `bloud_role: admin`, which is `authentik Admins`, granted once in Bloud. The
accounts of those people are the ones allowed to drive the agent, and their Matrix
ids are derivable because Bloud writes the OIDC mapping that creates them.

## The blocking finding: there is no TLS, so there is no phone

Steps 2 through 5 of the experience above happen on a phone. Bloud serves plain HTTP
and ships no certificate story: invariant 10 records that a TLS terminator remains
the planned follow-up. Android blocks cleartext traffic by default since API 28, and
an app must opt back in per destination
([Android network security configuration](https://developer.android.com/privacy-and-security/security-config),
page updated 2026-08-28). Element Android reports
`CLEARTEXT communication not enabled by client` against an http homeserver
([element-hq/riot-android#2495](https://github.com/element-hq/riot-android/issues/2495),
2018-08-07, still the shape of the answer).

This repo already lived one app over: `BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP` exists
because Vaultwarden refuses any non-`https://` server. The Matrix case is the same
wall, and there is no dev switch that fixes it for a phone on the other side of the
house.

I could not verify whether current Element Android opts back into cleartext for
arbitrary hosts, so treat that half as unverified. The decision does not depend on
it: at best a plain-HTTP homeserver is unreliable on mobile, and the feature's whole
promise is the phone.

**So TLS is a prerequisite for this app, not a follow-up.** Nothing in
`apps/tuwunel/` should be built until the instance can serve a certificate the phone
trusts.

## What the review changed

Two reviewers read this document against the shipped code. Both found real errors.

### The invariant 14 argument was wrong, and it blocked the cheap path

This document claimed the allowlist must be resolved by the orchestrator because
invariant 14 keeps `pkg/` from reaching the store. Invariant 14 constrains the `pkg/`
module's imports. It says nothing about what a configurator reads through a contract.
Three shipped configurators already enumerate the identity provider's users and
groups through the `sso` contract's published token: `apps/radicale/sharing.go`,
`apps/affine/members.go`, and `apps/navidrome/configurator.go`.

So a `tuwunel` configurator can enumerate `authentik Admins` and publish the
allowlist as a runtime value with no change to the orchestrator, the binder
signature, or `pkg/`. That also answers the objection the design was stuck on: the
chat server is not deciding who drives the agent. Bloud is, using Bloud's own grant,
and the contract is only the wire.

### The localpart is observed, not derived

The claim that Bloud can compute a Matrix user id because it writes the OIDC mapping
is false. Bloud authors the email and role scope mappings
(`pkg/authentik/scopemapping.go`) and attaches Authentik's *managed* `profile`
mapping (`pkg/authentik/nativeoidc.go`), which is what supplies
`preferred_username`. Bloud never authors it. An Authentik upgrade or an operator
editing that provider silently changes every Matrix id on the server.

The fix is the same shape as the frozen `server_name`: read the id once from the
homeserver, store it, and never recompute it.

### The DM is a room, and the design did not earn its exception

The argument that banned group rooms, permanent, federated, tombstone-only, applies
unchanged to a direct message. A DM has a room id and the same removal story. The
design asserted the exception instead of earning it.

What actually distinguishes a DM is smaller and honest: two members, visible only to
them, and archiving it costs the operator nothing. That is a weaker claim than "not
litter", and the greeting must be argued on it alone.

### The greeting has no sender and no done marker

"Something sends the first message" is not a design. The two candidates fail
 differently: the homeserver app holds the token but is not the agent, and Hermes is
the agent but may not be installed. Install Matrix without Hermes and the bot says
"I am your Bloud agent, ask me anything" and nothing ever answers, which is worse
than silence.

And invariant 2 runs `PreStart` on every pass that touches the node, including the
~60s self-healing pass. A greeting written as a `PreStart` step fires every minute
unless it records that it landed. The frozen `server_name` plan names its marker file;
the greeting names nothing, and rename, delete, add, and restore-from-backup each need
an answer it does not have.

### "Bloud admin" is not the population step 5 needs

Step 5 promises the operator's partner can ask the bot things. A partner is not a
Bloud admin. Under an admin-derived allowlist step 5 is unreachable, and the two
statements sit eleven lines apart.

The resolution this document now takes: **step 5 was the wrong promise.** The agent
behind that bot can install apps, read the shared trees, and run the operator's tools.
Handing that to everyone in a household is not a narrower version of the same feature,
it is a different product with a different trust model. The bot serves the people who
can administer Bloud. A restricted family chatbot is out of scope, and saying so is
cheaper than building an allowlist UI to serve a promise that should not have been made.

### Two document-versus-code contradictions, now closed

| Where | Said | Now |
| --- | --- | --- |
| `docs/specs/contracts.md` | the provider is the authority on the allowlist, so the consumer replaces it wholesale | the doc states what the code does: the provider publishes the value, and the authority behind it is Bloud's admin grant, read through the `sso` contract |
| this plan, "Where the values land" | `platforms.matrix.extra.homeserver` | `apps/hermes/matrixbot.go` writes `platforms.matrix.homeserver`, and the plan now shows that |
| this plan, acceptance 9 | an operator who configured Matrix by hand keeps their values | `TestPreStartLeavesAHandWrittenMatrixGatewayAlone` covers it, and the claim file is what makes it true |

### The shipped bug, now fixed

`stripMatrixBot` in `apps/hermes/matrixbot.go` ran whenever no usable binding
resolved, which includes "the homeserver app was never installed". An operator who
hand-wrote `platforms.matrix` with their own token and their own server had all three
keys deleted on the next Hermes pass, including the token. The function kept
`matrix.allowed_users` for the right reason, that with no provider Bloud has no
authority to replace it, and then deleted a credential it has no more authority over.
The test seeded the keys through Bloud first, so the operator-first path was untested.

The fix follows the convention `stripInference` already uses: prove the value is
Bloud's before deleting it. Bloud now records the homeserver address it wired in
`{{appDataDir}}/state/matrix-bot.json`, and strips only when the live block points at
that address. No claim means Bloud wrote nothing, so Bloud touches nothing. The claim
is host-only (`managedfile.ModeHostOnly`), and a claim this process cannot decode
proves nothing, which reads as "leave it alone".

`TestPreStartLeavesAHandWrittenMatrixGatewayAlone` covers it. Reverting the guard makes
that test fail, which is the check that it tests anything.

## What must be answered before `apps/tuwunel/` is built

1. A certificate the phone trusts. Without it the feature does not reach a phone.
2. What uninstall and restore are allowed to destroy. A homeserver holds the
   operator's message history, and acceptance so far covers only the credential.
3. Whether `server_name` survives a public-URL edit. The public URL is an
   operator-editable setting under invariant 9, and every Matrix id on the server is
   downstream of it.
4. The greeting's sender, its done marker, and its behaviour across rename, delete,
   add, and restore. Or drop the greeting.
5. Encryption. A bot Bloud provisioned shows as unverified, and the greeting is the
   worst possible first message to send over an unverified channel.

## What is settled

- The provider is the homeserver app, not an operator record. No form.
- Bloud creates no group rooms.
- The allowlist's authority is Bloud's admin grant, read through the `sso` contract
  by the matrix configurator, and published as a runtime value.
- The bot serves the people who can administer Bloud, and no one else.
- `multi` is free to change later in the resolver, the graph, and the planner. The
  cost of a second bot is in Hermes, which writes one platform block, so the second
  agent is a Hermes question and not a contract question.

---

## The open questions

Each one is a real fork. None is settled by a fact I have gathered.

### 1. One contract for every chat protocol, or one per protocol

Hermes ships 22 platform plugins: matrix, matrix-adjacent (element calls), mattermost
and irc and simplex, one-way push (ntfy), and the hosted ones (slack, discord,
telegram, whatsapp). Bloud can plausibly run more than one of those: a Mattermost
server, an ntfy server for one-way alerts, an IRC bouncer.

| Option | For | Against |
| --- | --- | --- |
| `matrixBot`, one contract per protocol | each payload is honest about its own protocol; no discriminator to interpret | a second messaging app adds a contract, a payload type, and a binder that is the same code |
| `chatBot`, one generic contract | one binder; a future Mattermost app is a catalog entry, not a Go change | the bot handle is `@user:server` for Matrix and a bare username elsewhere, so the value's meaning depends on a discriminator the type system cannot check |

The deciding question is whether Bloud will ever ship a second self-hosted messaging
app. If yes, generic. If no, specific, and the duplication is the price of honesty.

### 2. Does the bot greet the operator, or wait to be found?

| Option | For | Against |
| --- | --- | --- |
| The bot sends a DM on first use | step 3 above; nothing to find | Bloud creates a room, which this document argues against; the DM is unverified in an E2EE client |
| The operator finds the bot and messages it | Bloud creates nothing | the operator must know the bot's id, which means showing it somewhere in Bloud |

A direct message is not the same object as a group room: it has two members, it
appears only to them, and ignoring it costs nothing. The argument against Bloud
creating rooms is about litter the operator cannot remove, and a DM the operator can
archive is not that. Still a real choice, not an obvious one.

### 3. What does the bot's encryption story look like?

Hermes carries the crypto stack, so an encrypted DM is possible. Bloud cannot complete
device verification headlessly, so a bot Bloud provisioned shows as unverified in
Element, and the operator verifies it by hand or lives with the warning.

This is not a contract question and it is the most likely thing to make the whole
feature feel broken to a real user. It needs a decision before the app ships, not
after.

### 4. One agent, one bot. For how long?

One Hermes means one agent and one bot, so every room reaches the same agent with the
same tools. A second agent, or a restricted family bot, needs a second bot account and
a second token, which makes the contract multi-valued.

Nothing in Bloud has a second agent today. The question is whether the contract should
be multi-shaped now to avoid a breaking change later, and Bloud's own rule is that a
contract entry is cheap and a wrong abstraction is not.

## Constraints this design must respect

- Invariant 15: a consumer declares what it reads, and only those secrets resolve. A
  value is not a secret, so values arrive unasked.
- Invariant 14: `pkg/` never reaches the store. If the allowlist comes from Bloud's
  admin list, the orchestrator resolves it, not the configurator.
- Invariant 1: a setting is written by an API module and applied by a pass. If the
  allowlist becomes operator-editable, it is a setting, not a contract value.

---

# The homeserver app: Tuwunel

## Why Tuwunel and not Synapse

Synapse was the first candidate. Tuwunel won on the two things that decide the
work: one container, and a config surface Bloud can drive without writing a
generated file.

| | Tuwunel | Synapse |
| --- | --- | --- |
| Storage | RocksDB in one directory | PostgreSQL, so a second container and a locale gate |
| Containers | one | two |
| Image | `ghcr.io/matrix-construct/tuwunel:v1.9.4`, multi-arch | `ghcr.io/element-hq/synapse:v1.164.0` |
| Pulled size | 108 MB in two layers | about 290 MB unpacked, plus postgres |
| Config | one TOML file, or `TUWUNEL_*` environment variables | one large YAML file, which the image only produces in a one-shot `generate` run |
| SSO | OIDC identity providers, built in | `oidc_providers`, built in |
| Admin API | serves most of the Synapse admin API | defines it |
| License | Apache-2.0 | Apache-2.0 |
| Backing | full-time staff, deployed by the government of Switzerland | Element |

An independent study (UFC, UFPI, and CEPESC, SBRC 2026) measured one Tuwunel
process against an 18-worker Synapse at 200 users. Tuwunel answered faster in
three of four `/sync` configurations, 9.3x at timeline 1. Synapse was 1.6x
faster at timeline 10 with full member state. That is a real result and it is
not the deciding fact: Bloud's case is one operator, not 200 users.

## Container plan

One node. Invariant 3 says an app owns its infrastructure, and Tuwunel's
infrastructure is one process with an embedded database.

| Node | Image | Network |
| --- | --- | --- |
| `apps-tuwunel` | `ghcr.io/matrix-construct/tuwunel:v1.9.4` | `apps-net` |

`port: 8008`. The image exposes 8008 and 8448. Bloud routes 8008 and publishes no
container port, for the reason under "Federation" below.

Two mounts, both under `{{appDataDir}}`, so the backup and the uninstall reach
everything:

| Host | Container | Holds |
| --- | --- | --- |
| `{{appDataDir}}/config` | `/etc/tuwunel` | `tuwunel.toml`, the signing key, the secret files |
| `{{appDataDir}}/data` | `/var/lib/tuwunel` | RocksDB, the media store, the upload temp dir |

The image has no `USER` line, so the process runs as root inside its own
namespace. Under rootless podman that is the user running host-agent, which owns
the directory `ensureMountDirs` creates. So no `managedfile.EnsureWritable` call
is needed here. `INTEGRATION.md` must say that, because the AGENTS.md rule makes
the next author check the image's `USER` line anyway.

## Health

`tuwunel --health-check` reads the configuration, dials each configured listener,
and requests `/_tuwunel/server_version`.

The docs state the image ships a `HEALTHCHECK` that runs it. The published
`v1.9.4` image carries none: `podman image inspect --format '{{.Config.Healthcheck}}'`
returns nil. So Bloud declares the probe in metadata:

```yaml
healthCheck:
  test: ["CMD", "tuwunel", "--health-check"]
  interval: 10
  timeout: 10
  retries: 30
```

The retry count is not decoration. The first boot after an upgrade can run a
one-time database migration, and the listener does not open until it finishes.
The upstream docs recommend a 30 minute start window for exactly that case.

## The stop grace period is a Bloud gap, and it is a hard one

Tuwunel's docs are blunt about this: `docker stop` and `podman stop` send
`SIGTERM`, then `SIGKILL` ten seconds later, and a kill part way through a
migration "leaves the database half migrated, and no admin command repairs that".

Bloud is worse than the default it criticises. `RemoveContainer(force=true)` is
what the recreate path uses, and `podman.ContainerConfig` carries no stop timeout
field at all. So every Bloud recreate of this app gets podman's 10 second
default, on a server whose own docs ask for 1800.

So the app needs one change outside `apps/tuwunel/`: a `stop_timeout` field on
`podman.ContainerConfig` and a `stop_timeout:` key in the container metadata,
passed through to podman's create body. It is small, it is per-container, and
every app with a slow shutdown wants it. The app does not ship without it.

## The config file Bloud authors

One TOML file, written with `managedfile`, pointed at by `TUWUNEL_CONFIG`. A file
rather than a wall of environment variables because `managedfile` reports
`changed=false` when the bytes match, which is what makes a steady-state resync
the read-only diff invariant 2 asks for.

```toml
# Written by Bloud. An operator edit is overwritten on the next pass.
[global]
server_name = "<frozen at first start, see below>"
database_path = "/var/lib/tuwunel"
address = "0.0.0.0"          # the default loopback pair is unreachable across a container network
port = 8008

allow_registration = true
registration_token_file = "/etc/tuwunel/registration.token"
registration_shared_secret_file = "/etc/tuwunel/registration.secret"

log = "warn"

[[global.identity_provider]]
brand = "Bloud"
name = "Bloud"
issuer_url = "<AppState.OIDC.IssuerURL>"
client_id = "matrix-client"
client_secret_file = "/etc/tuwunel/oidc.secret"
callback_url = "<AppState.OIDC.RedirectURI>"
userid_claims = ["preferred_username"]
unique_id_fallbacks = false
default = true
```

No secret appears in that file. Tuwunel offers a `_file` variant for each one, so
the TOML is safe to read over a shoulder and the secrets live in their own files.

`allow_registration = true` is required for an identity provider to create an
account. The token file keeps password registration shut: Bloud mints a strong
token and never shows it to anyone. `unique_id_fallbacks = false` makes a missing
username claim an error rather than a random localpart.

## The callback URL names the client id

Tuwunel uses the OAuth client id as the provider id, and requires the callback to
be exactly:

```
https://<the app origin>/_matrix/client/unstable/login/sso/callback/<client_id>
```

Bloud names its Authentik client `<catalog id>-client` (`generateClientID` in
`internal/sso/blueprint.go`). That is a pure function of the catalog id, so the
path is a constant Bloud can write in metadata:

```yaml
sso:
  strategy: native-oidc
  callbackPath: /_matrix/client/unstable/login/sso/callback/matrix-client
  userCreation: true
```

`appRedirectURIs` then registers that path against every base URL, and the
configurator writes the primary one into `callback_url`.

One limit worth naming: Tuwunel stores a single `callback_url`, so every round
trip lands on the primary app origin even when the visitor opened a LAN address.
Bloud's per-host redirect list is wider than Tuwunel can use. Nothing breaks.

## The identity problem: `server_name`

This is still the reason a homeserver is not a weekend, and Tuwunel does not soften
it.
The example config says of `server_name`: "YOU NEED TO EDIT THIS. THIS CANNOT BE
CHANGED AFTER WITHOUT A DATABASE WIPE." It is the suffix of every Matrix ID on the
server.

Bloud's public URL is the opposite: a first-class setting the operator may change
at any time (invariant 9). So the two settings conflict by construction.

| Option | `server_name` | What it costs |
| --- | --- | --- |
| A: the app's own routed host | `matrix.bloud.example.com` | Self-consistent today. Ugly IDs. Nothing outside `apps/tuwunel/` changes |
| B: the instance's apex host | `bloud.example.com` | Nice IDs. Needs `/.well-known/matrix/*` served on the apex, which is the dashboard's host |
| C: apex with no delegation | `bloud.example.com` | Broken. Discovery and federation both fail |

**Choose A.** It touches nothing outside `apps/tuwunel/`, and under A the server
name equals the host that serves `/_matrix`, so no delegation is needed at all and
Bloud leaves `[global.well_known]` out.

B is the right end state and it is cheaper here than it looked for Synapse:
Tuwunel generates both well-known documents itself when `[global.well_known]` is
set, so the apex only needs a `PathPrefix` router for `/.well-known/matrix`. That
is still a new kind of routing output under invariant 7, so it stays its own plan.

The freeze rule:

1. On the first pass, compute the value from the live address and write it.
2. Record it once in `{{appDataDir}}/state/server-name`.
3. On every later pass, read that file. Never recompute it.
4. If the live address host no longer matches, log a WARN that names the
   consequence: existing Matrix IDs still carry the old host and no longer resolve.

The consequence is harsher than the WARN suggests. An install made on the default
`http://localhost:8080` freezes `matrix.localhost`, and a later move to a real
domain does not move those IDs. The install surface must say the name is
permanent before the first install, not after it.

## Federation is a separate promise

Federation needs a public DNS name, TLS with a CA-issued certificate, and a
reachable federation port. Bloud serves plain HTTP by default and serves no
certificate at the gateway (invariant 10).

| Deployment | Local chat | Federation |
| --- | --- | --- |
| `http://localhost:8080` (dev, default) | works | impossible |
| `http://bloud.lan` | works | impossible |
| `https://bloud.example.com` behind a TLS terminator | works | works, if the app subdomain resolves and the terminator forwards `/_matrix/federation/*` to Tuwunel |

Do not publish container port 8448. Under a https public URL, federation traffic
arrives at the public entrypoint on the app's own subdomain, which Traefik already
routes. Publishing 8448 would open a second door to the LAN for no gain.

Tuwunel can terminate TLS itself (`[global.tls]`). Bloud does not use that:
Traefik holds the certificate story, and two TLS layers would mean two
certificate lifetimes to keep in step.

`ip_source` stays unset. Setting `rightmost_x_forwarded_for` is the right answer
for a proxy in general, but Traefik shares the container network with every app,
so any app container could post a forged header straight at 8008, and the docs
warn that listing that subnet defeats the setting anyway. This is the same
trade-off the repository already accepts for `BLOUD_TRUSTED_PROXY_NETS` in
invariant 10.

## SSO

Strategy: `native-oidc`. The provider block is the one in the config sketch above.

Tuwunel creates the Matrix account on first sign-in, from `preferred_username`
first and then `username`, `nickname`, `login`, and the local part of `email`.
Bloud's Authentik accounts carry `preferred_username`, so the Matrix ID matches
the Bloud username. That is the same shape every other native-oidc app has.

`trusted` stays false. Trusted mode grants an existing Matrix account to whoever
presents a matching claim, which is safe only because Bloud runs the provider.
Bloud does not need it: there is no pre-existing Matrix account to find.

Two things the provider block cannot do, both real work in `PostStart`:

- **Admin.** An OIDC sign-in never produces a server admin. Bloud promotes its own
  account through the admin API after it exists.
- **The first account.** Bloud mints `registration_shared_secret`, calls
  `GET /_synapse/admin/v1/register` for a nonce, then
  `POST /_synapse/admin/v1/register` with the HMAC-SHA1 the endpoint expects, and
  creates `@bloud:<server_name>` as an admin. Store the returned access token in
  the app secrets store. Confirm at implementation time that Tuwunel's endpoint
  honours the `admin` flag; the docs list both methods as implemented but do not
  restate the flag.

## What Bloud publishes

Nothing in the first release. A `matrix` contract that hands a homeserver URL and
an admin token to a future client or bot app is a real design, and it is a
contract entry, a payload type, and a binder. Add it when a consumer exists.

The `matrixBot` contract above is the consumer-facing half of that, and it is
self-contained: the app creates the bot on the server it runs, so no outside
account is ever in the loop.

## Work

| # | Change | Notes |
| --- | --- | --- |
| 1 | `stop_timeout` on `podman.ContainerConfig`, the container metadata, and the create body | Outside `apps/tuwunel/`, and it lands first. See "The stop grace period is a Bloud gap" |
| 2 | `apps/tuwunel/metadata.yaml` | One container, `port: 8008`, two mounts, the health check above |
| 3 | `apps/tuwunel/icon.png` | From [selfh.st/icons](https://selfh.st/icons/) as usual. If the set carries no Tuwunel glyph, keep the upstream logo and record its source in `INTEGRATION.md` |
| 4 | `apps/tuwunel/configurator.go` and `registration.go` | `PreStart` writes the TOML and the secret files and freezes `server_name`. `PostStart` does the admin bootstrap |
| 5 | `apps/tuwunel/INTEGRATION.md` | The `USER`-line finding, the config-ownership position, the federation requirement, and the `server_name` permanence |
| 6 | `./bloud ports --write` | The catalog is the only place a port is written down, so this adds 8008 to `dev/lima.yaml`, `dev/qemu.yaml`, and the AGENTS.md table |
| 7 | Tests | Unit tests in `apps/tuwunel/`, an integration assertion in `services/host-agent/internal/e2e/`, and `e2e/tests/tuwunel.spec.ts` |

## Open risks

| Risk | Why it bites | Mitigation |
| --- | --- | --- |
| No stop grace period | A recreate during a migration leaves a half-migrated database nothing repairs | The `stop_timeout` change above, landed first |
| `server_name` is permanent | A public-URL host change leaves every Matrix ID pointing at a dead host | Freeze at first start, WARN on drift, warn in the install surface |
| No client ships with it | The tile opens a server, not a chat | Say so in the description; a client app is the natural follow-up |
| Federation over plain HTTP | A user reads "Matrix" and expects to talk to the world | Name the requirement in the description and in `INTEGRATION.md` |
| Spec coverage | Tuwunel reports over 80% of the Complement top-level groups, not 100% | Publish the number rather than imply parity |
| Partial Synapse admin API | Media quarantine and event reports are listed as not served | Do not build on those endpoints |
| Config drift | Tuwunel has a large config and Bloud writes one file | Bloud owns the file; an operator edit is overwritten on the next resync, and `INTEGRATION.md` says so |
| Media and database growth | Chat attachments and RocksDB accumulate forever | Both live under `{{appDataDir}}`, so the backup and the uninstall reach them; the ledger's no-reclaim items 53 and 54 apply |

## Acceptance, the homeserver app

1. `./bloud install matrix` converges one node, and the route appears.
2. `tuwunel --health-check` passes inside the container, and the HealthCheck phase
   uses it.
3. `GET /_matrix/client/versions` answers over the public origin through Traefik.
4. A Bloud account signs in through Authentik on first use and gets a Matrix ID
   without touching a registration form.
5. Bloud's bootstrap account reports as a server admin.
6. A second convergence pass changes nothing: `managedfile` reports `changed=false`
   and no container is recreated (invariant 2).
7. An address change in Settings leaves `server_name` untouched and raises the WARN.
8. Uninstall removes the container and both trees under `{{appDataDir}}`.
9. An e2e spec in `e2e/tests/tuwunel.spec.ts` covers sign-in through the public port.
10. After the `stop_timeout` change lands: a stop during a migration leaves a
    database that opens.

## Out of scope for both phases

- A web client app (Element Web or similar). It is its own catalog app and the
  natural follow-up.
- Matrix Authentication Service. Tuwunel bundles it, and it is the long-term auth
  shape, but `identity_provider` is simpler and supported.
- Application services and bridges (Telegram, Signal, IRC, SMS). Each needs an
  appservice registration file, which means a second config Bloud writes for a
  second container.
- TURN for WebRTC calls. Tuwunel ships none, and it is its own infrastructure.
- End-to-end-encrypted bots.
- Federation over plain HTTP.

## Sources

- [Hermes Agent: Matrix setup](https://hermes-agent.nousresearch.com/docs/user-guide/messaging/matrix),
  read 2026-10-28, for the gateway's behaviour, the allowlist security warning, and
  the `MATRIX_*` variable names.
- The pinned image itself, `docker.io/nousresearch/hermes-agent:v2026.9.24`, read
  2026-10-28. `plugins/platforms/matrix/plugin.yaml` declares `requires_env`
  `MATRIX_HOMESERVER` and `MATRIX_ACCESS_TOKEN`. `_YAML_BRIDGE` in
  `plugins/platforms/matrix/adapter.py` lists the only `config.yaml matrix:` keys
  that bridge to the environment, and none of them is the homeserver or the token.
  `PlatformConfig` in `gateway/config.py` carries typed `token` and `home_channel`,
  and `gateway/config_loader.py` merges a platform block's `extra` through, which
  is the path the credentials take. `check_fn=matrix_deps_present` and the import
  check confirm `mautrix 0.21.1`, `olm`, and `libolm.so.3` ship in the image.
- [Tuwunel documentation](https://matrix-construct.github.io/tuwunel/), read
  2026-10-28. The pages that carry weight here: the generated example
  configuration for `server_name`, `database_path`, `address`, `port`,
  `allow_registration`, `registration_token`, `registration_shared_secret_file`,
  and `ip_source`; [Identity Providers](https://matrix-construct.github.io/tuwunel/authentication/providers.html)
  for the provider table, the callback URL shape, `userid_claims`, `trusted`, and
  the localpart order; and the Docker deployment page for the volume path, the
  health check, and the stop grace period.
- [Tuwunel releases](https://github.com/matrix-construct/tuwunel/releases) for
  v1.9.4, published 2026-10-10.
- [Synapse Admin API support in Tuwunel](https://matrix-construct.github.io/tuwunel/print.html#synapse-admin-api-1)
  for the endpoint table, including `/_synapse/admin/v1/register` and the media
  endpoints listed as not served.
- [A Comparative Performance Study of the Matrix /sync Endpoint on Synapse and
  Tuwunel](https://doi.org/10.5753/sbrc.2026.19722), SBRC 2026, for the 200-user
  `/sync` comparison.
- Registry checks, run 2026-10-28 with podman:
  `ghcr.io/matrix-construct/tuwunel:v1.9.4` resolves, is multi-arch (arm64 and
  amd64), pulls to 112776878 bytes in two layers, exposes 8008 and 8448, sets no
  `USER`, and carries no `HEALTHCHECK`. `ghcr.io/tuwunel/tuwunel` does not exist;
  the namespace is `matrix-construct`.
- Bloud code read the same day: `generateClientID` in
  `services/host-agent/internal/sso/blueprint.go`, `appRedirectURIs` in
  `services/host-agent/internal/sso/oidc.go`, and `ContainerConfig` and
  `RemoveContainer` in `services/host-agent/internal/podman/client.go`.
- Synapse was the first candidate and is dropped here rather than left unmentioned.
  Its facts were read from the v1.164.0 source and configuration manual on the
  same date: it needs PostgreSQL with a `C` locale, its image produces
  `homeserver.yaml` only in a one-shot `generate` run, and its
  `server_name` is equally permanent.
