# Forgejo Integration

## Status: implemented

[Forgejo](https://forgejo.org/) is a git forge: repositories, issues, pull
requests, a package registry, and CI actions. Bloud installs it as one container
with no database sidecar, and makes the Bloud identity provider a Forgejo sign-in
option.

- Image: `codeberg.org/forgejo/forgejo:17.0.1-rootless` (pinned).
- SSO strategy: `native-oidc` (callback `/user/oauth2/bloud/callback`).
- Public URL: `http://forgejo.localhost:8080`. Debug port: `localhost:9418`.
- Database: Forgejo's own SQLite at `/var/lib/gitea/data/gitea.db`, inside the
  one mounted volume. No PostgreSQL, no Redis, no sidecars.

## Why one container and SQLite

Forgejo supports MySQL, PostgreSQL, and SQLite, and SQLite is compiled into the
image and is its default. A home install holds one writer, so the second database
server would cost a container, a password, and a backup path to buy nothing.
Bloud sets no `FORGEJO__database__*` key at all and lets the image default stand.

The rootless image is the one that fits Bloud: it runs as uid 1000, keeps its
whole state under `/var/lib/gitea`, and starts no sshd. The rootful variant runs
as root and wants a different data path.

## What Bloud wires

### Static settings, through the environment

The image merges every `FORGEJO__section__KEY` variable into its own `app.ini`
before it starts. The settings that are the same on every install are declared in
`metadata.yaml`:

| Key | Why |
|-----|-----|
| `security.INSTALL_LOCK` | There is no install wizard to walk through during an install |
| `service.DISABLE_REGISTRATION` | Accounts come from the identity provider |
| `service.ENABLE_INTERNAL_SIGNIN` | Off. The password form asks for a login no account in this install can satisfy |
| `service.REQUIRE_SIGNIN_VIEW` | A home forge is not a public one. Without it an anonymous visitor reads every repository on the explore pages. The home page stays a landing page either way |
| `oauth2_client.ENABLE_AUTO_REGISTRATION` | The first Bloud sign-in creates the Forgejo account |
| `oauth2_client.USERNAME` | The Forgejo username is `preferred_username` from the provider |
| `server.DISABLE_SSH` | See [What Bloud leaves alone](#what-bloud-leaves-alone) |

### The address, through a generated env file

`FORGEJO__server__ROOT_URL` is the one setting that differs per install, so
`PreStart` writes it to `<appDataDir>/config/env`. The runtime reads that file on
the host and passes the values in when it creates the container; the file is not
mounted.

ROOT_URL is not cosmetic. Forgejo builds the OIDC callback URL it sends from it,
and Authentik matches the registered redirect URI strictly, so a container left
pointing at an address Bloud no longer uses cannot complete a sign-in. A change to
the file asks for a recreate, because only a container start re-runs the image's
config merge.

### The sign-in, through the app's own CLI

Forgejo has no config-file or environment form for an OpenID Connect provider. It
keeps each one in its database as an authentication source, and the only
non-browser way to write one is the admin CLI
([issue 8770](https://codeberg.org/forgejo/forgejo/issues/8770) tracks the
missing config form). So `PostStart` runs `forgejo admin auth add-oauth`, or
`update-oauth` once the source exists, inside the container.

The source Bloud creates:

| Setting | Value | Why |
|---------|-------|-----|
| name | `bloud` | Also the callback path segment, so it matches `sso.callbackPath` |
| provider | `openidConnect` | Forgejo does OIDC discovery rather than four hand-written endpoints |
| key / secret | the client Bloud provisions | Deterministic per host, so a reinstall gets the same client |
| auto-discover-url | `<issuer>.well-known/openid-configuration` | The per-app issuer Authentik creates for Forgejo |
| scopes | `openid profile email` | The profile fields Forgejo reads |
| group-claim-name / admin-group | `bloud_role` / `admin` | A Bloud admin is a Forgejo admin; see below |

`add-oauth` fetches the discovery document before it writes, so the issuer must be
reachable from inside the container at that moment. Bloud's native-oidc wiring
adds the `sso.localhost:host-gateway` host entry for exactly that, and the
orchestrator runs `PostStart` only after the identity provider is up.

**Admin mapping.** The provider puts `bloud_role` in every ID token: `admin` for a
member of `authentik Admins`, `user` for everyone else. Forgejo reads the claim
named by `--group-claim-name` and compares it to `--admin-group`, and it accepts a
plain string there, not only a list. The operator grants admin once, in Bloud.

**Every pass writes.** `forgejo admin auth list` prints the id, name, type, and
enabled flag of each source and nothing else; the configuration itself lives in a
column the CLI never prints. There is no way to read the source back and diff it, so
`PostStart` re-applies the settings on every pass. That costs two CLI calls
(a list, then an add or update) per reconciliation, and the update is a database
write the running server reads on the next request rather than a restart, so no
session is disturbed.

**Credentials stay out of argv.** A failing `podman exec` reports the command it
ran, and that report reaches the host-agent log. The client id, the client secret,
and the source id therefore travel in the exec environment, and the command line
carries only `$VAR` references for the container's shell to expand.

### What Bloud leaves alone

- **Git over SSH.** It needs a second published port that Traefik cannot route, and
  the clone URL it advertises would not follow the public address.
  `server.DISABLE_SSH` is on, so the SSH port is not bound. HTTPS clone with a
  Forgejo access token works.
- **Actions.** Workflows need a `forgejo-runner` container of their own. Bloud does
  not install one; the forge runs without CI until it does.
- **The admin account.** Bloud creates no Forgejo user by hand. The first account
  to sign in through the provider whose `bloud_role` is `admin` becomes a Forgejo
  site admin, which is the same person who administers Bloud.

## Icon

`icon.png` is `forgejo.png` from [selfh.st/icons](https://selfh.st/icons/),
fetched from the jsDelivr mirror and committed unchanged.

## Validation strategy

- `apps/forgejo/configurator_test.go`: the env file (trailing slash, quoting), the
  recreate signal on first write and on a moved address, no recreate once the file
  matches, the data directory mode, and the two no-provider shapes.
- `apps/forgejo/authsource_test.go`: the `auth list` parser against log noise, the
  create-versus-update choice, the discovery URL, and that no credential reaches
  the command line.
- `apps/conformance_test.go` runs the shared harness: PreStart offline, PreStart
  idempotent, empty deps safe, honest teardown, port agrees with metadata.
- `services/host-agent/internal/e2e` installs Forgejo through the real API on the
  validation runtime and asserts the SQLite database appears and the sign-in
  source exists.
- `e2e/tests/forgejo.spec.ts` signs in through the provider in a real browser. It
  asserts on the page rather than on `/api/v1/user`: Forgejo 17 authenticates its
  API with a token and answers 403 to a browser session, so the app's own chrome
  is the surface that can show a signed-in account.

## Verification

`./bloud e2e app` with `BLOUD_E2E_APP=forgejo` on a fresh native runtime: the app
converges, an anonymous visitor to `/explore/repos` is sent to the sign-in page,
that page offers one provider and no password form, and the provider sign-in lands
the browser on the forge as `e2etest`.

Read off the same running container:

- `forgejo admin user list` shows `e2etest` with `IsAdmin true`, so the
  `bloud_role` claim reached Forgejo and the admin group matched.
- `forgejo admin auth list` shows `bloud`, type OAuth2, enabled.
- `/var/lib/gitea/data/gitea.db` exists and holds the SQLite database.
- `podman ps --filter label=io.bloud.app=forgejo` lists one container.

The claims above about the image's behaviour (SQLite default, `environment-to-ini`
merge, `add-oauth` discovery check, the `auth list` columns, and the string group
claim) were read from the `forgejo:17.0.1-rootless` image and its source at
`codeberg.org/forgejo/forgejo` tag `v17.0.1`, and exercised in a throwaway
container.
