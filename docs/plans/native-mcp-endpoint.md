> Status: draft. Revised 2026-12-20. The endpoint architecture is unchanged from
> the first draft; the tool surface grows from read-only diagnostics to the full
> control plane, and a per-app target config primitive is added. Four decisions
> are recorded: writes are opt-in through a settings row, per-app config is a
> metadata-declared schema in a `config` column, the endpoint serves on
> loopback and trusted nets only, and the exec tool logs the command it runs.

# Plan: a Bloud-native MCP endpoint

**Last updated:** 2026-12-20

## Why

Bloud's differentiator is that it holds the integration knowledge: which app
depends on which, what credential joins them, and whether the relationship still
works. [features/mcp.md](../features/mcp.md) makes an app that serves MCP an
ordinary catalog app, and that is right for a tool surface over **one** target.

It cannot express the tool surface that would actually be worth having, which is
the one that spans apps. "Why is this film not playable" needs Radarr, Sonarr,
the download client and Jellyfin in one answer. "What is broken right now" needs
the orchestrator. "Who has an account here" needs Authentik. No wrapper can write
any of those, because a wrapper is outside the graph and can only see what its own
one contract hands it.

This plan proposes that Bloud serve those tools itself, from the same resolved
bindings the dashboard already consumes.

The scope has two halves. The first half is the read-only diagnostic set: the
questions a wrapper cannot ask because the wrapper cannot see the graph, the
bindings, the identity layer, or the routing picture. The second half is the
control plane: everything an operator can do in the dashboard, an agent should be
able to do over MCP. Install an app, change the public address, create a user,
set a per-app option. The dashboard is a client of the host-agent API. The MCP
endpoint is a second client of the same services. One path stays one path.

The control plane also closes a gap the dashboard cannot. Bloud's defaults are
opinionated: an app's ports, volumes, and wiring are declared in `metadata.yaml`
and materialized by the configurator. An operator who wants a different value has
to fork the catalog. The second half of this plan adds a mutable layer, a
per-app target config, that an operator or an agent sets and the reconciler holds.

## Where this came from

The request was to add
[`jhomen368/overseerr-mcp`](https://github.com/jhomen368/overseerr-mcp). It could
not be used: its HTTP transport serves `/mcp` with no credential check at all, so
publishing an `httpToken` for it would be a token that authenticates against
nothing, which is the exact thing the `mcp` contract rule forbids.

The replacement candidate found in its place was
[`bardesss/arr-mcp`](https://github.com/bardesss/arr-mcp), one server for twelve
media services, 76 stars, mandatory bearer, released daily. It was spiked live
against Seerr v3.4.1 and it works. It was adopted, not rejected: arr-mcp shipped it,
with the scope that made the concerns below moot. This document is the case for the
tools no wrapper can write, which arr-mcp does not and cannot cover.

The control-plane and per-app-config scope was added later, from the observation
that the dashboard's blind spot is customizability: a user cannot adjust a setup
beyond the opinionated defaults without editing the catalog. The control plane and
the per-app target config are the answer to that.

## The decision rule

**Bloud serves the tools that only Bloud can write. Third-party wrappers serve
the tools that go deep inside the apps they are configured for.**

That is not a preference, it is a comparison of who has the information:

| Tool shape | Who can write it | Example |
|---|---|---|
| Deep in one app's own model | a specialist wrapper | AFFiNE's 106 document tools |
| Across several apps a wrapper declares contracts for | a multi-contract wrapper | arr-mcp (Radarr, Sonarr, Jellyfin, Seerr) |
| About the instance itself | Bloud only | what is installed, degraded, exposed |
| About the wiring | Bloud only | which contracts are met, which are not |
| About the instance's own controls | Bloud only | install, uninstall, settings, users, per-app config |

A wrapper will always beat Bloud at a single app's document model, because the
wrapper's author spends every day on that app. Bloud will always beat a wrapper
at anything that needs the graph, because the wrapper is not allowed to see it.
Getting this boundary wrong in either direction is expensive, so it is stated
here rather than decided per app.

The last row is new in this revision. The control plane is instance-level by
definition: it operates on the install, the identity layer, and the config store,
none of which a wrapper can reach.

## What only Bloud can see

Five sources. The first four are already in the process; the fifth is added by the
per-app config primitive.

1. **The graph.** Node states, what converged, what is in `ERROR`, what is
   waiting on a provider. `internal/engine/orchestrator`.
2. **The contract bindings.** Which provider satisfies which contract, whether it
   is `Installed`, and what address and credential came out of resolution.
   `pkg/configurator` bindings.
3. **The identity layer.** Users, groups, which app is guarded by which strategy.
   `pkg/authentik`, the user-management router.
4. **The routing and exposure picture.** What Traefik publishes, on what host,
   behind what guard. `internal/traefikgen`.
5. **The per-app config store.** The operator's chosen target for each installed
   app. New. See the per-app config section below.

A wrapper can approximate none of these from outside. That is the reason the endpoint
exists, and it is also the honest scope: anything that does not need one of these five
belongs in a wrapper.

## Architecture

### It lives in host-agent, not in `services/`

Invariant 13 says a directory under `services/` is earned by shipping to a
machine where host-agent does not run. An MCP endpoint over the orchestrator's own
state runs on the same box as the orchestrator, exactly like the API, SSO and the
store, which all stayed as packages under `internal/`. So this is a router under
`internal/api`, not a new service.

### It provides the `mcp` contract through a zero-container app

Hermes consumes `mcp` providers and picks its own set. The native
endpoint should not be special-cased into Hermes; it should look like every other
provider. A catalog app that declares no container does that:

```yaml
name: bloud-mcp
displayName: Bloud MCP
headless: true
isSystem: true
provides:
  mcp:
    secrets: [httpToken]
    values:
      serverName: bloud
      path: /mcp
```

The orchestrator already tolerates an app with no containers:
`primaryContainerNode` returns the app name itself
(`graph_build.go:109-113`) and the all-nodes-running check returns true
trivially (`status.go:154-157`). So the app converges without a node, and the
contract resolves against host-agent's own listener.

This needed verifying rather than assumed: the zero-container path exists in
those two functions, but install, status and removal were not written with a
container-less user app in mind. The whole drive is now pinned by
`internal/engine/orchestrator/zero_container_test.go`.

### The server library

The endpoint builds on the official Go SDK, `github.com/modelcontextprotocol/go-sdk`,
maintained in collaboration with Google. It implements the full MCP spec and
negotiates every protocol revision the SDK supports. It ships both
server and client, the streamable-HTTP transport, and auth primitives, so the
endpoint does not hand-roll protocol plumbing.

The unofficial `mark3labs/mcp-go` was considered and rejected. The largest
adopters, GitHub among them, are migrating to the official SDK, and the
official SDK carries a migration guide from mcp-go. New work has no reason to
start on the library the ecosystem is leaving.

The readiness probe in `pkg/mcp` stays hand-written. It is one initialize
handshake over plain HTTP, and a full SDK in the app-SDK module would add a
dependency where a hundred-line probe works.

### The credential follows the same rule as every other provider

Host-agent mints a bearer, stores it, and verifies it per request. The published
`httpToken` is a credential the provider validates, which is the rule
[features/mcp.md](../features/mcp.md) states and which the spike re-confirmed
matters: an arr-mcp listener returned `401` with no bearer and `401` with a wrong
one, and that behaviour is what made it usable at all.

Nothing new is needed here. `SetAppSecret("bloud-mcp", "httpToken", ...)` is the
same call `dav-mcp` makes.

### It serves on loopback and trusted nets only

The endpoint is a control surface. It can install and uninstall apps, create
users, and change the public address. It must not be reachable from the public
internet by default. It is served on host-agent's own listener, which is already
gated by loopback and `BLOUD_TRUSTED_LOCAL_NETS`. It is not published on the
public Traefik origin. An operator who wants remote access opts in separately;
the default is local. This also answers the reachability question in the first
draft: the endpoint needs to be reachable from a container on `apps-net`, and the
host-agent listener already is.

The implementation does not apply the operator position gate to the route. A
container on `apps-net` dials the listener from an address the trusted set
does not carry by default, so the gate would refuse the consumer the contract
exists for. The bearer is the credential, validated per request, and the
listener stays off the public origin.

### Tools are derived from the graph, and that has a caching consequence

An agent on a Bloud with only Seerr installed should not be offered the Radarr
half of a tool. Deriving `tools/list` from installed apps is the correct
behaviour and it is free, since the resolver already computes it.

The consequence is that the tool list now changes at runtime, and MCP clients
cache it. arr-mcp advertises an hour `ttlMs` for `tools/list` precisely because
its list is static. The read-only diagnostic tools are graph-derived, so their
list is not static. The endpoint must advertise `listChanged` and push a refresh
when the graph changes, or advertise a short `ttlMs`.

The control-plane tools do not have this problem. Install, uninstall, settings,
users, and per-app config are always available regardless of what is installed.
Their tool list is static. Per-app config values are dynamic, but they are
discovered through a schema tool at call time, not through `tools/list`. So the
caching consequence applies to the diagnostic half only.

## The tool surface

The tool surface has two classes. The first is the read-only diagnostic set. The
second is the control plane.

### Read-only diagnostics

Deliberately small, and every one of them impossible for a wrapper:

| Tool | Answers | Needs |
|---|---|---|
| `bloud_stack` | what is installed, each node's state, what is degraded | graph |
| `bloud_diagnose` | why is this title not playable | `pvr` + `mediaServer` + `downloadClient` bindings |
| `bloud_requests` | what has been requested and what is pending | `requestManager` binding |
| `bloud_accounts` | who has accounts, and through which provider | identity layer |
| `bloud_exposure` | what is routed, on what host, behind which SSO strategy | routing + catalog |
| `bloud_wiring` | which declared contracts are satisfied and which are not | resolver |
| `bloud_app_logs` | what an app's container logged recently | container runtime |

`bloud_wiring` is the one to build first: it is read-only, it needs no new client
code at all, and it is the purest demonstration of the thesis. An agent that can
ask "is anything unwired" is doing something no third-party server can.

### The control plane

The control plane mirrors the dashboard. Every tool is a thin call into the same
service the dashboard's HTTP handler uses, so there is one path and invariant 1
holds: the orchestrator stays the single writer of lifecycle state, and every write
tool submits an intent rather than mutating directly.

| Tool | Class | Backing service |
|---|---|---|
| `bloud_list_apps` | read | apps module |
| `bloud_app_status` | read | graph |
| `bloud_install_app` | write | apps module, install intent |
| `bloud_uninstall_app` | write, danger | apps module, uninstall intent |
| `bloud_rename_app` | write | apps module |
| `bloud_refresh_catalog` | write | apps module |
| `bloud_get_settings` | read | settings module |
| `bloud_set_setting` | write | settings module |
| `bloud_list_users` | read | users module |
| `bloud_create_user` | write | users module |
| `bloud_delete_user` | write, danger | users module |
| `bloud_list_external_apps` | read | external apps module |
| `bloud_add_external_app` | write | external apps module |
| `bloud_get_app_config_schema` | read | catalog |
| `bloud_get_app_config` | read | apps module |
| `bloud_set_app_config` | write | apps module, then a reconcile pass |
| `bloud_app_exec` | write, danger | container runtime: one command in an app container |

Two exclusions are deliberate.

`client-credentials/reveal` is excluded. It returns a live secret. An MCP tool
that returns a secret is an exfiltration path through agent logs. The rotate and
revoke tools are in the danger tier; the reveal tool is not in the surface at all.

Dashboard layout is excluded. It is a per-user visual preference stored in
`user_app_positions`, the MCP principal is per-instance rather than per-user, and
it is not target state. There is no single answer to "which user's layout".

## The per-app target config

Bloud's defaults are opinionated. An app's ports, volumes, SSO strategy, and
wiring are declared in `metadata.yaml` and materialized by the configurator. An
operator who wants a different value has to fork the catalog. This section adds a
mutable layer: a per-app target config that the operator or an agent sets, and the
reconciler holds. The operator's value becomes the new target, and the next pass
makes reality match it.

The design has four parts.

**A schema in the catalog.** An app declares the config keys it accepts in
`metadata.yaml`:

```yaml
config:
  ldap_enabled:
    type: bool
    default: false
    description: "Authenticate against LDAP instead of the built-in store"
  library_path:
    type: string
    default: "/data/library"
    description: "Where media lives"
```

Types are `bool`, `string`, `int`, and an optional `enum` of allowed values. The
catalog loader rejects unknown keys and type mismatches at load time, the same
discipline as contract declarations. An app that declares no `config:` accepts no
config, and `bloud_get_app_config_schema` returns an empty schema for it.

**A store.** A `config` JSON column on the `apps` table, mirroring the existing
`integration_config` precedent. One migration. The values are stored as the
operator set them; the schema validates them on write. This is the same shape as
the instance-level `settings` table, scoped to one app instead of the whole
instance.

**An AppState field.** Configurators read the config through a new `AppState`
field, the same way they read `Integrations`. The field is populated on every
pass, so a configurator never holds a stale value.

**Enforcement is free from the resync.** Invariant 2 says `PreStart` runs on every
pass that touches the node, including every pass for a node already at `RUNNING`.
The configurator reads the config fresh on every `PreStart`, writes it into the
app's real config file, and reports `RestartNeeded` only if the container must
restart. The operator's value is the new target, and the reconciler holds it. The
restart watchdog and the resync cost budget already watch for loops, so a config
value that fights the app is announced rather than silently thrashing.

### The scope boundary that matters

Per-app config covers Bloud's opinionated knobs: the ports, volumes, SSO wiring,
and resource limits that Bloud chooses. It does not cover the app's own domain
settings, which are the app's own authority and are reached through the app's API.
Radarr quality profiles, Jellyfin library contents, and qBittorrent download limits
belong to `arr-mcp` and the other wrappers, not to this.

If Bloud's configurator wrote the app's own settings on every resync, it would
fight the app and lose, because the app is the authority on its own internals. The
boundary is stated here so it is not re-litigated per app: Bloud configures the
wiring Bloud owns, and the app owns the rest.

### A write that names a managed property

An agent or an operator can ask for a value Bloud manages: a port, a volume,
the SSO strategy, a route. The `config:` schema refuses the write, because
the key is not declared. A generic "unknown key" answer sends the caller to
guess.

The refusal names the property. It says Bloud manages it, that the value is
declared in the app's catalog metadata, and it points at the setting or the
metadata field that owns it. A refusal that explains saves the caller the
guessing.

The second case is outside the endpoint. An agent can change a Bloud-managed
property through the app's own API, bypassing Bloud, and the endpoint never
sees that write. The reconciler answers it: the resync (invariant 2) resets
the property on the next pass, and the resync restart watchdog announces a
loop. This plan claims a warning at the write tools, not coverage of every
path. The self-healing is the coverage.

### Ship the machinery empty first

The config machinery ships with zero apps declaring config. The schema tool
returns an empty schema, the config tools report "no tunables declared", and no
app's behaviour changes. This is honest and cheap. Then one reference app opts in,
which proves the schema, the store, the AppState field, and the resync
enforcement end to end before a dozen apps depend on the shape.

## Write posture

The endpoint is read-only by default. Write tools exist but refuse until the
operator opts in. This is a decision, not a default: a write-capable MCP endpoint
is remote root on the home server, and the operator should choose when to hand
that over.

**The opt-in is a settings row.** `settings['mcp_write_enabled']`, flipped in the
dashboard or through the read-only API. One bearer, but write tools refuse until
the row is on. This is simple, auditable, and reversible. Two bearers (a read
token and a write token) were considered and rejected: they double the credentials
to mint, store, and rotate, and the settings row already gives the operator a
single switch they can see and flip.

**Destructive operations sit behind a danger tier.** The `pkg/mcp` tool table
sets each tool to `read`, `change`, or `destructive`. Uninstall, user-delete,
credential-rotate, and exec sit in the `destructive` tier; exec runs a command
inside a container. A write tool requires `mcp_write_enabled` and a person's
approval. The `confirm` tool argument is removed: a model cannot consent to its
own action. Hermes receives an `approvals.tools` ask rule for each `change` and
`destructive` tool, and the chat page shows an approval card. The approval binds
to the exact arguments, so an approval for one app never covers another app.

**Every tool call is logged as an activity event.** The same events system the
orchestrator uses. The event carries the tool name and the target, not the
argument values, so the audit trail does not leak secrets. An operator who wants
to know what an agent did can read the event stream. `bloud_app_exec` is the
one exception: the event carries the command. The command is the payload of
that tool, and an audit trail that hides what ran is worth less than one that
might carry a secret. The command ran on a machine the operator administers,
and the event stream is local to it.

**One principal, stated as a limit.** One published bearer means one agent
identity, with no per-human authorization. A write-capable endpoint makes this
sharper, because the principal can administer the instance. This is the same
non-goal the existing MCP design states: Bloud has per-human SSO identity and no
per-harness-user MCP authorization. The write flag is per instance, not per user.

## What this does not replace

**`apps/affine-mcp` stays.** AFFiNE is the deep-single-app case. Its tool surface
is 106 read-write tools over AFFiNE's document model, reached through GraphQL and
WebSocket, and the reason Bloud ships a wrapper at all is that AFFiNE's own
endpoint is read-only and workspace-scoped. Bloud does have the hard part of an
AFFiNE client already, the cookie plus CSRF session and the GraphQL envelope in
`apps/affine/api.go`, but that plumbing exists to settle an owner and a
workspace. Reimplementing a document tool surface in Go would be a large,
permanent, low-differentiation investment against a specialist that is better.

The same reasoning keeps `apps/dav-mcp`.

The two shapes are complementary rather than competing. The native endpoint takes
the class of tool no wrapper can write; wrappers keep contributing their own
namespace through the same contract they use today. Installing a wrapper adds a
tool surface; installing apps adds native capability. Neither has to know about the
other.

There is one AFFiNE-shaped exception worth noting: instance-level facts about
AFFiNE, which workspaces exist and who is in them, are already read by
`apps/affine/members.go`. Those belong to the native endpoint's `bloud_accounts`
question, not to a document tool surface.

## Relationship to arr-mcp

arr-mcp was adopted and shipped as `apps/arr-mcp`. Its shape, several optional
contracts rather than one, is what moves the "across apps" row in the table above
out of Bloud-only reach: a wrapper can join the apps it declares. What it still
cannot see is the instance itself, which is the remaining gap and the subject of
this plan: graph state, the whole wiring picture, the identity and exposure facts,
and now the per-app config store. The two are complementary rather than competing.

## Build order

The phases are sequenced so the easy half lands before the hard half, and so no
phase depends on a decision the next phase has not made.

1. **Phase 1: the read-only endpoint.** The zero-container `bloud-mcp` app, the
   bearer, the `/mcp` listener on loopback. The diagnostic tools, `bloud_wiring`
   first. `bloud_app_logs` joins the set; it needs a logs read path on the
   container runtime, which does not exist yet. Verify the zero-container app
   path end to end before anything else.
2. **Phase 2: the control plane.** The static control-plane tools over the
   existing services. The write flag, the `change` and `destructive` tiers, the
   approval policy, the audit events, and the exec tool. This is the
   "everything in the UI" half.
3. **Phase 3: the per-app config primitive.** The `config` schema in the catalog,
   the `config` column, the AppState field, the resync enforcement. Ship it empty.
4. **Phase 4: a reference app.** One app declares config and opts in, which proves
   the whole loop: schema, store, configurator, resync, restart watchdog.

## Open questions

1. **Zero-container app support.** The orchestrator tolerates it in two functions.
   Whether install, status and removal do is untested. This is the first thing to
   verify, and it gates Phase 1.
2. **`tools/list` invalidation.** The control-plane tools are static and do not
   have this problem. The diagnostic tools are graph-derived and do. The endpoint
   must advertise `listChanged` or a short `ttlMs` for the diagnostic half.
3. **One principal.** One published bearer means one agent identity, with no
   per-human authorization. A write-capable endpoint makes this sharper. Stated
   as a limit, not solved here.
4. **The opt-in is per instance.** One settings row gates all writes. There is no
   per-tool or per-user gating. This is a stated limit.
5. **Which app opts in first.** The reference app for per-app config is not chosen.
   It should be an app whose config surface is small and whose enforcement is easy
   to observe, so the loop is proven before the shape is load-bearing.
6. **Category and presentation.** A native provider is not a productivity app. The
   catalog presentation question left open in
   [features/mcp.md](../features/mcp.md) gets answered by this one either way.

## Related

- [features/mcp.md](../features/mcp.md): the contract, the credential boundary,
  the shipped providers.
- [plans/app-shell.md](app-shell.md): the interactive half of the exec path: a
  per-app terminal in the dashboard over one backend.
- [architecture/overview.md](../architecture/overview.md),
  [guides/contributing-apps.md](../guides/contributing-apps.md).