# arr-mcp integration

Wires [`bardesss/arr-mcp`](https://github.com/bardesss/arr-mcp) into Bloud as one
MCP provider over the request and arr stack. The image serves MCP, `/healthz`
and a config UI from one port, and reads everything from a mounted
`/config/config.yaml` that Bloud writes.

## Credential model

Two directions, both the standard wrapper shapes.

**Inbound** is the `mcp` contract's `httpToken`. Bloud mints a bearer, writes its
`sha256:<hex>` hash into `auth.tokens`, and publishes the plaintext under
`provides.mcp.secrets.httpToken`. The listener rejects a missing or wrong bearer,
so the published credential is checked by the thing it was given.

**Outbound** is one credential per contract:

- `requestManager` (Seerr): the Jellyfin login Seerr's admin was created from,
  published by `apps/seerr` under the same contract. This app logs into Seerr
  with that pair (`apps/seerr`'s `DeriveAPIKey`) and derives Seerr's own
  `main.apiKey`, which is what it then writes into `config.yaml` as
  `api_key`; the username becomes `default_user`. Seerr has no token-minting
  endpoint, so deriving its key is the only way to hand it over without asking
  the operator to copy it out of the UI.
- `pvr` (Radarr/Sonarr/Lidarr): the key each Servarr publishes under its own
  `pvr` offer. Lidarr answers on `/api/v1` where the other two answer on
  `/api/v3`, and the image takes that difference itself.
- `prowlarr` (Prowlarr): the key Prowlarr publishes under its own contract. It is
  a separate contract rather than another `pvr` provider because Prowlarr holds no
  library. Without this block `get_indexers` answers an empty set with nothing
  degraded, so a harness reads "no indexers" about a stack that has a running
  Prowlarr, and `manage_indexer` cannot reach the service at all.
- `mediaServer` (Jellyfin): a named API key this app mints through the bootstrap
  admin login the contract publishes, then stores privately.

## The Jellyfin mint

Lookup before create, through the single client in `apps/jellyfin/api.go`
(`EnsureAPIKey`). The key shows up in Jellyfin's Dashboard -> Security -> API
Keys under
the name `arr-mcp`, so the operator can revoke the agent without rotating the
admin password. The admin *account* is not a constant: it arrives on the
binding, because a Jellyfin Bloud booted and one the operator registered from
off-host publish different accounts.

## The config UI password

arr-mcp's config UI is the only place a human can add services or mint and revoke
tokens, so it cannot be left unclaimed: an unclaimed instance serves its setup
page to whoever reaches it first. Bloud claims it by minting a password and
writing its scrypt hash into `auth.password_hash`. The login is username `bloud`.

Nothing reveals that password, and that is the design. The operator installs an
MCP server, not a page to log in to, and everything the UI would be opened for
reaches the config file through the contracts instead. So the password stays in
Bloud's secrets store as a private secret, the same standing as the Jellyfin API
key, and `provides` names only the `mcp` bearer a harness consumes.

The hash format (`scrypt$<salt>$<hash>`) matches the image's own verifier, and the
salt is derived from the password so a steady-state resync writes the same bytes
instead of a fresh salt every pass.

## Config file ownership

Bloud owns `config.yaml` and rewrites it on every reconciliation with
`managedfile.Write`. The image's config UI also saves over the same file, so
the two writers share it. The boundary is drawn per token:

- **Bloud owns one token**, the `bloud-hermes` bearer it mints and publishes
  under the `mcp` contract. It rewrites that entry from the secrets store on
  every pass, so revoking it in the UI does not stick: the next pass
  re-appends it. Bloud owns that credential's lifecycle end to end.
- **Every other token survives.** A token the operator mints in the config UI
  lives only in `config.yaml`, so the rewrite reads the file first and carries
  every token it did not mint back into the new bytes, as raw YAML nodes. That
  preserves fields Bloud does not model, like `expires`, exactly as the file
  held them. A client holding a UI-minted token keeps working across a
  reconcile.
- **A rewrite that would still drop a token logs it.** If the file cannot be
  parsed, or a token would disappear for any other reason, the configurator
  logs the token's name at warn level before replacing the file. Silent
  destruction is the failure this rule exists to prevent; a logged, named
  removal is recoverable knowledge.

Services and the UI password are not merged: Bloud manages the services from
the contracts and the UI password from its own store, and a service or setting
the operator adds in the UI is overwritten on the next pass. That is a
first-cut limit, not a goal. Tokens are the exception because a destroyed
token silently 401s every client holding it, with no signal from Bloud.

## Permission tiers

arr-mcp gates a write twice, and refuses unless both gates allow it: the tier of
the token that presented the bearer, and a `permissions` block on the service
the write targets. The image defaults that block to all-false, so raising only
the token tier would still refuse every write; the refusal names the YAML key to
set, which is the only clue a harness gets.

Bloud writes both. The single token it mints carries `tier: write`, and every
service it wires gets `safe_write: true, destructive: false`. So the agent can
file and approve a request, add a film, start a search, monitor, pause a
download, and generally run the stack; it cannot delete media, delete a request
record, or clear a queue. That is the line arr-mcp itself draws: a `safe` write
is one the service can undo, a `destructive` one loses something.

The tier is one constant (`tokenTier` in `configurator.go`), and every write the
agent makes lands in the image's own audit table regardless of tier. There is
deliberately no environment switch for it: a default that can be flipped by an
env var nobody remembers setting is a default nobody can reason about.

## Health and readiness

`/healthz` is liveness only: it answers 200 even when the config failed
validation. The functional gate is `PostStart`, which completes the MCP
handshake with the bearer (a broken config answers 503 on `/mcp`, a missing
bearer 401) and then calls `get_stack_health`, which reports a service whose
credential was refused as a degraded entry.

## Icon

No `icon.png` ships yet. The upstream project's logo has not been fetched into
the tree; the dashboard falls back to a letter avatar. Add the upstream logo
before this stops being true.

## No tile

The app is `headless: true`. It serves an MCP endpoint and nothing to click, so
the dashboard draws no tile, and the config UI stays Bloud's own. The catalog
loader refuses a revealable `clientAccess` credential on a headless app, because
the reveal control is an item in the tile's menu: a headless app that published
one would hand the operator a secret they could never read.

## Dev notes

- The image runs as a uid Bloud cannot set, so the mounted config dir is
  world-writable (`0o777`), the same treatment as `apps/seerr`.
- `ARR_MCP_PORT` is pinned to 6060 in the container spec to match the catalog
  `port` with no translation layer.
- There is deliberately no opt-in dev switch: the one thing worth switching
  (plain-http access to a service) is not a constraint here, because the
  providers are reached on the container network.

## Validation strategy

`sso.strategy` is `none`: a harness authenticates to the MCP endpoint with a
bearer Bloud generates, so there is no browser journey to gate. The regression
gates are the conformance harness and the configurator tests.
