# Coder Integration

## Status: control plane implemented, workspace builds open

[Coder](https://coder.com/) is a self-hosted platform for remote development
environments: templates define a workspace, and Coder builds and serves it on
demand. Bloud installs the control plane as two containers and makes the Bloud
identity provider its sign-in.

- Image: `ghcr.io/coder/coder:v2.39.6` (pinned).
- SSO strategy: `native-oidc` (callback `/api/v2/users/oidc/callback`).
- Public URL: `http://coder.localhost:8080`. Debug port: `localhost:7080`.
- Database: its own `postgres:18` sidecar on the `coder-internal` network.

## Why a database sidecar

Coder needs PostgreSQL 13 or higher. Without `CODER_PG_CONNECTION_URL` it
downloads a built-in PostgreSQL 13 from Maven at boot and keeps its data in the
config root: an unpinned download on every start, state outside
`BLOUD_DATA_DIR`, and a version floor Bloud does not control. The sidecar is
the same `postgres:18` the other multi-container apps use, on a network only
the two Coder containers join.

## What Bloud wires

### Static settings, through the environment

| Key | Why |
|-----|-----|
| `CODER_HTTP_ADDRESS` | The image default binds `127.0.0.1:3000`, which Traefik cannot reach. The container listens on `0.0.0.0:3000` |
| `CODER_PG_CONNECTION_URL` | Points at the sidecar with the per-app `{{postgresPassword}}` |
| `CODER_TELEMETRY_ENABLE` | `false`. Telemetry is on by default upstream; a home server does not report home unless the operator asks. An operator who wants it flips this one line |

### The address and the OIDC client, through a generated env file

Two settings differ per install, so `PreStart` writes them to
`<appDataDir>/config/env`. The runtime reads that file on the host and passes
the values in when it creates the container; the file is not mounted.

- `CODER_ACCESS_URL` is the app's public URL. Coder builds its sign-in routes,
  its OIDC redirect URI, and its workspace URLs from it, so a container left
  pointing at an address Bloud no longer uses cannot complete a sign-in. An
  address change in Settings rewrites the file and asks for a recreate.
- `CODER_OIDC_ISSUER_URL`, `CODER_OIDC_CLIENT_ID`, and
  `CODER_OIDC_CLIENT_SECRET` carry the identity provider's client for this
  install. They appear on the pass that sees a provisioned client, which can
  be a pass after the first start: Authentik may be installed after Coder.
  The same recreate rule applies, because the server reads these variables at
  startup.

The image has no config file and its entrypoint is `coder server`, so a
running container never re-reads anything: the recreate is the only delivery
mechanism there is.

### The sign-in

Coder requires the `email_verified` claim and takes the username from
`preferred_username`. Bloud's native-oidc scope mapping publishes both, so no
`CODER_OIDC_IGNORE_EMAIL_VERIFIED` or field override is declared. The default
scopes (`openid,profile,email`) are what Coder sends, and they are enough.

Coder's first-run wizard intercepts the login page while no account exists, and
it offers only the built-in GitHub provider and the email form. It never shows
the OpenID Connect button; the button appears on the login page only after the
first account exists. On a fresh install, the operator reaches the SSO sign-in
by opening `GET /api/v2/users/oidc/callback` directly, which starts the OIDC
flow.

**The first account to sign in becomes the deployment's Owner.** On a fresh
install, the operator should sign in first: an account that signs in later is a
Member, and only an Owner can administer templates and users. Password sign-up
and sign-ups stay at their upstream defaults (both on), so a household member
can join without an invitation; `CODER_OIDC_ALLOW_SIGNUPS=false` and
`CODER_DISABLE_PASSWORD_AUTH=true` are the knobs for an OIDC-only deployment.
`coder server create-admin-user` exists as a break-glass account creator if
the first sign-in goes to the wrong person.

One exposure comes with the defaults and belongs on the record: on a fresh
install, anyone who can reach the origin can sign up, and the first of them
owns the deployment. The instance is a home server, so the answer is the
network the instance is reachable from, not a Bloud switch.

## The port

The container listens on 3000, the image's own port, and the host publishes
7080, because 3000 is the host-agent API. Traefik dials the published port on
the host. Coder's own compose example uses 7080 for the same reason its author
had: the app's port is the image's choice, the host side is not.

## What is open: workspace builds

A workspace is a container Coder creates through the host's container runtime,
and reaching that runtime from inside a container means mounting the podman
socket. No app in the catalog has a socket mount today, the volume templates
have no variable that resolves to the socket path, and a container that holds
the socket holds root-equivalent control of the host. That is a runtime
decision for the maintainer, not a line an app contribution can settle, so the
control plane ships without it: templates can be defined and users sign in,
but building a workspace fails until the socket question is answered.

The shape of an answer, for whoever picks it up: a template variable that
resolves to the configured podman socket path, mounted read-write into the
coder container, with the uid the container runs as matched to the socket's
owner. The image runs as uid 1000, which is the first user on most installs
but is not guaranteed to be.