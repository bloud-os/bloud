# Bloopfeed Integration

`bloopfeed` removes advertisements from podcasts and serves the clean audio as
RSS feeds. It is the Rust rewrite of Podly Pure Podcasts, with the same job and
a native OpenID Connect client.

- Image: `ghcr.io/d-buckner/bloopfeed:sha-8d9249f@sha256:792d89d79e872c68482087b8ec42ef745dbf0dcc45aed08e8ac6d7cf6c99fdaf` (pinned). The bloopfeed repository
  builds and publishes the image to GitHub Container Registry from its own
  workflow.
- SSO strategy: `native-oidc` (callback `/api/auth/oidc/callback`).
- Public URL: `http://bloopfeed.localhost:8080`. Debug port: `localhost:8484`.
- State: `{{appDataDir}}/data` mounted at `/data`. It holds the SQLite database
  and downloaded and processed audio.
- Config: `{{appDataDir}}/config/env`, declared as the container's `envFile`.
- Integrations: `transcription` and `inference`, both optional, served by
  Settings rather than by an app.
- MCP: the app serves a streamable HTTP MCP endpoint at `/mcp` on its own
  listener. Bloud mints `httpToken`, writes it as `BLOOPFEED_MCP_TOKEN`, and
  publishes the `mcp` contract so a harness (Hermes) includes the `bloopfeed`
  namespace. The endpoint refuses requests without the bearer.

## What Bloud wires

Bloopfeed reads its configuration from process environment variables. These
variables override the stored config patch in SQLite. PreStart writes the env
file and asks for a container recreate when its bytes change.

| Key | Value |
| --- | --- |
| `BLOOPFEED_BASE_URL` | The app's public URL. RSS links and the OIDC redirect URI build from it |
| `BLOOPFEED_BIND` | `0.0.0.0:8080` |
| `BLOOPFEED_DATA_DIR` | `/data` |
| `BLOOPFEED_WEB_DIR` | `/app/web/build` |
| `BLOOPFEED_REQUIRE_AUTH` | `true` with an OIDC client, `false` without one |
| `BLOOPFEED_LOCAL_LOGIN_ENABLED` | `false` with an OIDC client, `true` without one |
| `BLOOPFEED_SSO_ENABLED` | `true` with an OIDC client, `false` without one |
| `BLOOPFEED_SSO_ISSUER_URL` | The per-app issuer URL `/application/o/bloopfeed/` |
| `BLOOPFEED_SSO_CLIENT_ID` | The client ID Bloud derives for the app |
| `BLOOPFEED_SSO_CLIENT_SECRET` | The client secret Bloud derives for the app |
| `BLOOPFEED_TRANSCRIBE_BASE_URL` | The declared transcription endpoint, when one is installed |
| `BLOOPFEED_TRANSCRIBE_API_KEY` | The transcription credential, when the endpoint needs one |
| `BLOOPFEED_TRANSCRIBE_MODEL` | The declared transcription model, when set |
| `BLOOPFEED_LLM_BASE_URL` | The declared inference endpoint, when one is installed |
| `BLOOPFEED_LLM_API_KEY` | The inference credential, when the endpoint needs one |
| `BLOOPFEED_LLM_MODEL` | The declared inference model, when set |
| `BLOOPFEED_MCP_TOKEN` | The bearer the `/mcp` endpoint requires |

## The sign-in

Bloopfeed discovers the provider, uses the authorization code flow with PKCE,
validates the ID token, and creates its own session cookie. When an OIDC client
is present, SSO is the only sign-in path: local password login is off and no
local admin account is bootstrapped. Without an OIDC provider the app runs open
so it stays usable before Authentik is installed.

The app does not require a refresh token and does not request scopes beyond
`openid`, `profile`, and `email`.

A podcast player cannot follow an SSO redirect. With `BLOOPFEED_REQUIRE_AUTH=true`
the feed and audio routes accept the app's own feed tokens. A player that needs
a public feed must still present the token the app shows for that feed.

## Transcription and inference

The two endpoints are independent. Transcription calls
`/v1/audio/transcriptions` and inference calls `/v1/chat/completions`. Bloopfeed
falls back to its own defaults when a binding is absent.

## Health check

The container uses `curl -sf http://localhost:8080/`, which serves the built UI
index without a session.
