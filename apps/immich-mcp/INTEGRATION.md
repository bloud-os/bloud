# Immich MCP Integration

## Status: working, live-verified on the dev stack 2026-12-11

The catalog ID is `immich-mcp`, named after the upstream project it runs:
[`drolosoft/immich-photo-manager`](https://github.com/drolosoft/immich-photo-manager),
image `ghcr.io/drolosoft/immich-photo-manager:2.0.14`, pinned by tag and by
index digest.

It exposes the Immich photo library to an MCP harness as a tool namespace:
search (metadata, smart, OCR), albums, assets and metadata repair, people and
faces, tags, shared links, activities, duplicates, timeline, PDF export, and
trash. Hermes registers it as one namespace, the same way it registers
`ha-mcp`, `dav-mcp`, and `navidrome-mcp`.

The app is two containers:

| Node | Image | Publishes | Owns |
|---|---|---|---|
| `apps-immich-mcp` | `ghcr.io/drolosoft/immich-photo-manager:2.0.14` | nothing | the MCP server |
| `apps-immich-mcp-gate` | `docker.io/library/nginx:1.31-alpine` | 8626 | the bearer check, and the only door |

Each node has its own configurator, the way the `ha-mcp` and `hindsight` gates
do: a node's config is written by the pass that owns the container reading it.

## Why a wrapper at all

Immich ships no MCP server of its own. A maintainer was asked and said the
project has no plans to implement one directly, pointing at community projects
working against the public API
([discussion #22116](https://github.com/immich-app/immich/discussions/22116)).
`immich-photo-manager` is the community server with the strongest fit for
Bloud: it talks to the Immich public API with an API key, needs no plugin and
no restart of Immich, ships a multi-arch image, and its publisher live-tests
every release against real Immich 2.7.5 and 3.1.0 over all 94 tools. The
closest alternative, `barryw/ImmichMCP`, has a comparable star count but an
amd64-only image and no commits since October 2026; this one has both the
multi-arch image and a monthly release cadence.

Upstream was chosen on stars and development pace, per issue #25: 71 stars and
11 forks against 68 and 19, a release in the last month against none, and 3
open issues against 1.

## The credential: an API key Immich minted

The server needs `IMMICH_BASE_URL` and `IMMICH_API_KEY`. Both come from
Immich's own `appApi` offer, and the credential is an API key, not the admin
password. It is a credential Immich issued and Immich validates, and it is
revocable inside Immich: Account Settings, API Keys, the key named "Bloud
immich-mcp". The mint, the reuse rule, and the revocation path are documented
in [`../immich/INTEGRATION.md`](../immich/INTEGRATION.md#the-companion-api-key).

The binding arrives through the `appApi` contract with `requires: [password]`.
The wrapper dials `binding.BaseURL` and asks nothing else about where the
provider lives: for an Immich Bloud booted that field is the container address
(`http://apps-immich-server:2283`), because this is a server-side call and the
container address is what `apps-net` DNS answers.

The wrapper never holds the admin password, and the mint happens in the Immich
app, not here: a companion that needs a credential asks its target to mint one,
the way `ha-mcp` does.

## The gate, and why the bearer has to be real

The image has no notion of a bearer. Its security model is a DNS-rebinding
check on the Host header: only loopback, plus the hosts in
`MCP_ALLOWED_HOSTS`, are accepted, and anything else gets a 421. That is a
coherent posture for a tool that sits behind an operator's proxy, and it is
not what Bloud promises. The `mcp` contract requires a provider to publish
`httpToken`, and Hermes sends `Authorization: Bearer <token>` on every call,
so the promise has to be kept somewhere, and the image is not that somewhere.

The gate is where the promise is kept. It is the same nginx shape as `ha-mcp`,
with one difference: the image serves its MCP endpoint on a fixed path
(`/mcp`), so there is no internal secret path to map onto. The gate compares
one header and proxies `/mcp` to `/mcp`:

- `location = /mcp` compares `$http_authorization` against the published
  bearer and answers 401 to anything else. The comparison is exact and
  includes the `Bearer ` prefix.
- `proxy_set_header Host apps-immich-mcp:8626` replaces whatever Host a client
  sent, so the server sees one canonical value, and the server container's
  `MCP_ALLOWED_HOSTS` allows exactly that one. Without this the image would
  answer 421 to every request, including Hermes'.
- A variable upstream plus a `resolver` makes nginx re-resolve the server's
  address every few seconds, so a recreate of the server container does not
  leave the gate answering 502 until it is restarted too.
- `proxy_buffering off` because a streamable-HTTP response is a held-open
  server-sent-events stream.
- Everything else is 404: the gate proxies no path this app did not declare.
  The image's `/health` liveness route and its upload endpoints are therefore
  not reachable from outside the app network.

Before the bearer exists the gate renders a locked shape: `location = /mcp`
answers 401 and there is no proxy at all. Rendering the comparison with an
empty bearer would match nothing and serve everything, which is the one
configuration worse than refusing.

The server container publishes no port, so nothing can reach it around the
gate. The app's debug port forward (8626) and the Traefik route both land on
the gate, and both meet the bearer check.

## The `/data` mount

The image writes two kinds of file: the exports its tools produce
(`export_pdf`, `download_archive`) land in `/data`, which is the image's
working directory, and a runtime credential cache (`update_credentials`) lives
under `/data/.immich-config`. Bloud mounts the app data directory there. The
image runs as its own `server` uid, which Bloud cannot set on a bind mount, so
the directory is created world-writable on every pass.

Bloud configures the connection through the environment instead of
`update_credentials`, so the cache path stays empty on a healthy install; the
mount exists so a tool call that writes a file has somewhere to put it that
survives a recreate.

## What the app does not get

- **No per-user identity.** One published credential means one principal: every
  tool call acts as the internal admin account, in Immich's own audit terms.
  This is the stated limit of the `mcp` contract, not an oversight of this app.
- **The upload endpoints are not exposed.** The image serves an `/upload` route
  for out-of-band uploads; the gate does not proxy it, because the `mcp`
  contract declares one path and the gate proxies declared paths only. Upload
  through the MCP tool surface (`upload_asset`) still works.
- **Body size is capped at 20 MB at the gate**, the same cap `ha-mcp` uses. An
  `upload_asset` call carrying a larger base64 payload is refused by the gate
  with 413 rather than by the server.

## Verified constants

| Fact | Where it was read |
|---|---|
| The image serves MCP on `/mcp` over streamable HTTP, port 8626 | `Dockerfile` and `README.md` in the upstream repo |
| `/health` answers without credentials and without touching Immich | `Dockerfile` HEALTHCHECK and `README.md` |
| The DNS-rebinding check accepts loopback plus `MCP_ALLOWED_HOSTS` | `src/immich_mcp_server/app.py` in the upstream repo |
| `IMMICH_BASE_URL` and `IMMICH_API_KEY` configure the connection; a container without them serves and every tool reports missing credentials | `README.md` and `app.py` |
| The image runs as a non-root `server` uid and uses `/data` for exports | `Dockerfile` |
| The multi-arch index digest of 2.0.14 | ghcr.io manifest, 2026-12-11 |

## Troubleshooting

```bash
# Is the gate up, and is its config the rendered one?
podman exec apps-immich-mcp-gate nginx -t
podman logs apps-immich-mcp-gate 2>&1 | tail

# Does the server answer, without the gate in the way?
podman exec apps-immich-mcp python3 -c \
  "import urllib.request;print(urllib.request.urlopen('http://127.0.0.1:8626/health').read())"

# Does the gate accept the bearer? (The token is in the app's secrets store.)
curl -s -o /dev/null -w "%{http_code}\n" \
  -H "Authorization: Bearer $(token)" http://localhost:8626/mcp

# Is the API key the server holds still valid in Immich?
podman exec apps-immich-server curl -sf \
  -H "x-api-key: $(key)" http://localhost:2283/api-keys/me
```

A 401 from the gate means the bearer a client presented is not the published
one. A 421 from the server means the Host header did not survive the gate, or
`MCP_ALLOWED_HOSTS` stopped matching it. A tool call that answers "No Immich
credentials configured" means the env file was written before the `appApi`
binding resolved; the next reconciliation pass rewrites it.