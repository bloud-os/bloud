# host-agent HTTP API

> Moved from [`../../AGENTS.md`](../../AGENTS.md). The handler source is [`../../services/host-agent/internal/api/`](../../services/host-agent/internal/api/).

The machine-readable contract is [`../api/openapi.json`](../api/openapi.json). The route
manifest and the Go payload types generate it. Run `./bloud openapi --write` to refresh the
document, and `./bloud openapi --check` to find drift. The document excludes `/mcp`.

The web typed client under `services/host-agent/web/src/lib/clients/generated/` is generated
from that document. Run `npm run clients:write` to refresh it, and `npm run check:api-clients`
to find drift.


- Public: `GET /health`, `GET /auth/login`, `GET /auth/callback`,
  `POST /auth/logout`, `GET /api/health`, `GET /api/setup/status`,
  `POST /api/setup/create-user`, `GET /api/auth/me`, `GET /bloud-loading/{name}`
  (the per-app waiting page Traefik's error middleware serves while an app is
  down), and nothing else: the system info routes
  (`/api/system/status`, `/api/system/storage`, `/api/system/developer`)
  report the host and its container topology and sit behind the session.
- Until the first convergence pass finishes, `/api/*` and the root `/health`
  probe answer 503 `{"error":"starting","code":"starting"}` (`bootstrapGate`,
  `internal/api/loading.go`); `/fonts/`, `/favicon.*`, and `/bloud-loading/`
  pass through so the waiting pages render in the brand. A 200 from
  `GET /api/health` means the
  gate is open, **not** that SSO came up: `close(o.ready)` fires when the first
  convergence pass *returns*, and `converge` reports no error. Confirm with
  `GET /api/setup/status`, whose `authentikReady` is a live probe of the
  identity provider.
- Once the gate is open, health answers on its own merits. `checkSystemHealth`
  (`internal/api/server.go`) is the single implementation behind both
  `Server.CheckSystemHealth` and the HTTP handler: database reachable, the
  container runtime answering a ping, and the orchestrator intent loop alive.
  Each is a way the process can be up and unable to do its job, and the runtime
  one is the reason a missing Podman socket no longer reads as an idle instance.
  Failure is 503 `{"status":"unhealthy","code":"unavailable"}`, with the reason logged and never put
  on the wire (the endpoint is public). That body is how a client tells "up and
  broken" apart from the gate's "starting". The endpoint answers for the control
  plane, not for every app: whether an app is up is per-app state, and the
  window between a container dying and the next pass repairing it is bounded by
  `BLOUD_RECONCILE_INTERVAL`.
- Authenticated (session cookie, or loopback/`BLOUD_TRUSTED_LOCAL_NETS` bypass):
  `GET /api/apps` (catalog), `GET /api/apps/installed`,
  `GET /api/apps/{name}/metadata`, `POST /api/apps/{name}/install`,
  `POST /api/apps/{name}/uninstall`, `PATCH /api/apps/{name}/rename`,
  home router, `GET /api/system/status` (host CPU, memory, disk),
  `GET /api/system/storage` (host storage stats),
  `GET /api/system/developer` (container names, topology, lifecycle phases),
  and `GET /api/system/diagnostics` (host vs. container
  DNS resolution of the configured public host, so a podman sandbox that
  captured stale resolver upstreams at boot is a system warning rather than
  only an app that cannot resolve its OIDC issuer).
- The MCP endpoint (`/mcp`) is direct-only on the agent port: the base
  Traefik config excludes it from the public catch-all, and it answers on
  host-agent's own listener behind the bearer the `bloud-mcp` app publishes.
- Admin: `POST /api/apps/refresh-catalog`, `GET /api/system/rebuild/stream`,
  settings (incl. `GET/PUT /api/settings/public-url`: the address setting, and
  `GET/PUT /api/settings/timezone`: the instance clock every user-app container
  gets as `TZ`), `GET/PUT /api/settings/mcp-write-enabled`: the row that opens
  the MCP write tools, and the user-management router.
- A settings `PUT` answers **200 with the stored value**, not 202 with an intent id
  (invariant 1). The write is done when the response lands; applying it is the pass's
  job, and the response echoes the canonical value so the caller can compare without
  a second parser. A `PUT` that cannot store the value answers 400 with what is wrong
  with it, and writes nothing.

## The dashboard OIDC client

The dashboard signs in with the authorization code flow, PKCE (S256), and a nonce.
`/auth/login` sends `code_challenge` and `nonce`, and holds the verifier and the nonce
under the state for one callback. The callback validates the ID token claims (`iss`,
`aud`, `exp`, `iat`, `nonce`, and `azp` when the provider sends it) before it reads the
userinfo and opens a session. A replayed state finds no pending entry and is refused.

The token endpoint authenticates the dashboard client with `client_secret_basic`:
the credentials travel in the `Authorization` header, and the form body carries none.
This is the method RFC 9700 prefers, and Authentik accepts it. A public client, an app
that declares `sso.clientType: public`, is provisioned without a secret and identifies
itself with `client_id` in the body.

The session and state cookies carry `Secure` only when the configured address is https,
and every clear repeats the attributes of the set. The cookie names carry no `__Host-`
prefix: a plain-http instance must keep signing visitors in, and a browser drops a
`__Host-` cookie on plain http.

## Clients are adapters

The surfaces that talk to the instance are clients of the same internal
services: this HTTP API, the MCP endpoint, the chat proxy, and the app
terminal handler. Each client calls an internal service. A client never
calls a raw infrastructure client such as `podman.Client`, and it never
reaches into another module's internals. The service owns the operation.
The module that presents it keeps its own guards: the terminal module
enforces the session cap and records start and end events, and the MCP
module enforces the write gate, publishes tool annotations, and records tool calls.
The chat proxy forwards the browser to Hermes and keeps no agent loop.

Container logs and exec use one internal service,
`internal/containersvc`. The MCP log and exec tools, the app terminal
handler, and the orchestrator health check call it. The image-size reader
in the API router still takes a `podman.Client` for image sizes.

A service is extracted when a second consumer appears, not before. Stores
already serve state. Do not add a layer a change did not earn.

The shared path does not flatten auth or presentation. Each client keeps
its own credential model: this API sits on a session or on an API token
from a trusted position, the MCP endpoint on a bearer, and the app
terminal handler on a session or token plus the admin position. One path
means one path for the operation, not one flat interface for every client.

