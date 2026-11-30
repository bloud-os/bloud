# Matrix (Tuwunel) Integration

## Status: installed and converged on a live instance

Every homeserver fact here comes from `ghcr.io/matrix-construct/tuwunel:v1.9.4`
running under podman, or from the Tuwunel documentation linked at the end. Where the
image and its docs disagree, the image wins and the disagreement is named.

The app installed through the real API on a native dev instance, converged to RUNNING,
registered `@bloud-bot:<server_name>`, and published its token and bot ID. The allowlist
came back empty because no Bloud admin had signed in to Matrix yet, which is the
fail-closed path: Hermes wrote no gateway block.

Two claims that came from reading the docs were wrong, and each is recorded where it
landed: the config path is not an image default, and `brand` is required. A third came
from Bloud's own side: publishing no container port leaves the configurator unable to
reach the app it is configuring.

`apps/tuwunel/live_test.go` runs the real image and is the only check that the config
Bloud writes and the registration handshake Bloud sends agree with what the server
accepts. It is behind the `live` build tag because it needs podman and a pull.

## One container, and its database is inside it

Tuwunel keeps its store in RocksDB in one directory. There is no postgres and no
redis, so invariant 3 is satisfied by one node with two mounts:

| Host | Container | Holds |
| --- | --- | --- |
| `{{appDataDir}}/config` | `/etc/tuwunel` | `tuwunel.toml`, the signing key, the secret files |
| `{{appDataDir}}/data` | `/var/lib/tuwunel` | RocksDB, the media store |

Both are under `{{appDataDir}}`, so the backup and the uninstall reach everything the
server owns.

The image has no `USER` line, so the process runs as root inside its own namespace.
Under rootless podman that is the user running host-agent, which owns the directory
`ensureMountDirs` creates. So no `managedfile.EnsureWritable` call is needed here.
Check the `USER` line again before adding a writable mount.

## The binary does not look in `/etc/tuwunel`

The docs describe the config path as the image default. It is not. The entrypoint is
`tuwunel` with no command, and the binary reads `TUWUNEL_CONFIG` or `-c`. Bloud passes
`-c /etc/tuwunel/tuwunel.toml` in `command:`, and the health check passes the same
argument:

```yaml
healthCheck:
  test: ["tuwunel", "-c", "/etc/tuwunel/tuwunel.toml", "--health-check"]
```

`--health-check` reads the configuration, dials each listener, and requests
`/_tuwunel/server_version`. Because the probe shares the `-c` value with the server,
the two cannot disagree about which file they read.

The docs also state the image ships a `HEALTHCHECK`. It does not:
`podman image inspect --format '{{.Config.Healthcheck}}'` returns null for `v1.9.4`.
The image carries no shell, curl, or wget either, so the binary's own probe is the
only check available.

## The stop grace period is a Bloud gap the app depends on

Tuwunel's own docs warn that a `SIGKILL` part way through a database migration leaves
the store half migrated, and no admin command repairs that. Podman's default stop
grace is 10 seconds. The container declares `stopTimeout: 120`, which reaches podman's
`stop_timeout` on create. Without it every Bloud recreate of this app is a coin flip
during a migration.

## The identity provider block, and the key that stops the boot

`brand` is required for every `[[global.identity_provider]]` entry. Without it the
server exits at once:

```
Error: There was a problem with your configuration file: missing field `brand`
  for key "global.identity_provider.0" in etc/tuwunel/tuwunel.toml TOML file
```

Bloud writes `brand = "Authentik"`, because that is the provider it runs, and a known
brand gets Tuwunel's built-in defaults and workarounds. The display name is `Bloud`,
which is the name the operator recognises on a login page.

The client secret goes in its own file and the TOML names the path
(`client_secret_file`), which takes priority over the inline key. The same rule already
applies to the registration shared secret.

`userid_claims = ["preferred_username"]` with `unique_id_fallbacks = false` makes the
localpart the Authentik username and nothing else, and makes a missing claim an error
rather than a random name. A silent random localpart would mint an ID nobody can
predict, on a server where the IDs cannot be taken back. It is also what the allowlist
probe assumes.

## The container publishes its port, and the reason is a Go process

The plan said Bloud would route 8008 and publish nothing. That does not work: a
configurator reaches its own app at `http://localhost:<port>`, and the host-agent
process is not on the container network. With no `ports:` entry every PostStart call
fails with `connection refused`, and the node never leaves HealthCheck. So the container
publishes 8008, the same number the debug forward already uses.

What stays unpublished is 8448, the federation port. See "Federation is a separate
promise".

## A broken homeserver takes the agent down

Hermes declares `matrixBot` with `required: false`, and the graph edge exists anyway.
While the matrix node sat in ERROR, every Hermes pass logged `skipping PostStart
resync: a dependency is in ERROR`, and Hermes could not converge. An optional
integration is not an optional dependency.

That is the orchestrator's rule and this app does not change it. It does mean a bad
Tuwunel boot is not contained: the operator loses the agent as well as the chat server.

## Bloud owns the config file

`tuwunel.toml` is written whole on every pass with `managedfile`, and an operator edit
is overwritten on the next one. Tuwunel reads its one config file at boot and has no
reload, so a partial edit could not take effect anyway. A merged file would leave two
sources of truth on the one value that cannot be changed later.

No secret appears in that file. Tuwunel offers a `_file` variant for each one, so the
TOML is safe to read over a shoulder and the registration shared secret lives in its own
host-only file. The file is the most likely artifact to be pasted into a bug report.

`allow_registration = false` keeps the open form shut. An operator gets a Matrix
account by signing in through Bloud, not by registering one.

## `server_name` is permanent, and Bloud freezes it

A Matrix user ID is `@localpart:server_name`. The name is baked into every ID the
server has ever issued, including the bot's and every room's, and Tuwunel states the
only way back is a database wipe.

Bloud's public URL is the opposite: a setting the operator may change at any time
(invariant 9). So the two conflict by construction, and the resolution is a freeze:

1. The first pass computes the name from the live address and writes it to
   `{{appDataDir}}/state/server-name`.
2. Every later pass reads that file and never recomputes it.
3. A live address that no longer matches raises a WARN naming the consequence: the IDs
   already minted keep the old host and no longer resolve.

The consequence is harsher than the WARN suggests. An install made on the default
`http://localhost:8080` freezes `matrix.localhost`, and a later move to a real domain
does not move those IDs. The install surface should say the name is permanent before
the first install, and it does not yet.

The frozen name is the app's own routed host, `matrix.bloud.example.com`, not the
instance's apex host. That costs uglier IDs and buys the whole delegation problem: the
server name equals the host that serves `/_matrix`, so no `/.well-known/matrix`
routing is needed anywhere.

## The bot is Bloud's, and it is not a server admin

Bloud registers `@bloud-bot:<server_name>` through the registration shared secret and
publishes its token under the `matrixBot` contract. The consumer never asks an
operator to type anything, because Bloud administers this server.

The bot is registered with the admin flag off. Its token is the credential a consumer
holds, and a consumer here is an agent with the operator's tools. An account that can
enumerate users, deactivate them, and read the server's rooms must not be the one
handed to that agent. The cost is one extra probe in the allowlist path, recorded
below.

The bot's own Matrix ID is read back with `whoami` rather than computed. The localpart
is whatever the identity provider's claims produced, and Bloud does not author the
profile mapping that supplies the username.

### The registration handshake, from a live server

`POST /_synapse/admin/v1/register` takes a nonce, a username, a password, an admin
flag, and a `mac`. The MAC is HMAC-SHA1 over the four values joined by NUL, in that
order, with no trailing separator, keyed with the shared secret. Three details each
failed with no hint:

- the admin flag is the literal `admin` or `notadmin`, and `false` fails the check;
- the request field is `mac`, not `user_id`;
- a trailing NUL fails the check silently.

`TestRegistrationMAC` pins the digest against a value computed outside the package,
and `apps/tuwunel/live_test.go` proves the whole handshake against the real server.

## The allowlist is Bloud's decision, read through the `sso` contract

`allowedUsers` names the accounts allowed to drive a consumer's agent. The homeserver
does not own that answer. Which accounts exist is the server's business; which accounts
may operate an agent that holds the operator's tools is Bloud's. The contract is the
wire that carries the difference.

So the configurator reads Bloud's own grant live: the `sso` contract's API token, the
identity provider's admins group, and the accounts in it. That is the same grant the
operator sets once in Bloud. Three shipped configurators already enumerate the
provider this way, so nothing new is wired for it.

Each admin username becomes `@<username>:<server_name>`, and the server is asked
whether that account exists. The probe is `GET /_matrix/client/v3/profile/{id}`, which
answers 200 for an account and 404 for none, with no admin rights needed. The admin
user list (`/_synapse/admin/v2/users`) answers 403 to the bot's token, and the older
`/_matrix/client/v3/admin/users` is not served at all.

A Bloud admin gets her Matrix account the first time she signs in through Bloud. Until
then her name is reported as waiting and the pass runs again on its own. Nothing is
typed and nothing is retried by hand.

Two rules keep the boundary honest:

- An empty allowlist is published as empty, and a consumer reads empty as "do not
  enable the platform". Hermes treats an absent allowlist as open access, and an
  authorized sender holds the agent's full tool access.
- An identity provider that cannot be read leaves the last published value in place.
  An outage is not a reason to lock every admin out of the agent, and the next pass
  retries.

## Sign-in, and what the provider block cannot do

Strategy: `native-oidc`. Tuwunel uses the OAuth client id as the provider id and
requires the callback path to carry it, so `sso.callbackPath` is
`/_matrix/client/unstable/login/sso/callback/matrix-client`. Bloud's generated client
id for this app is `matrix-client`, which is a pure function of the catalog id.

Tuwunel stores one `callback_url`, so every round trip lands on the primary app origin
even when the visitor opened a LAN address. Bloud's per-host redirect list is wider
than the server can use. Nothing breaks.

`trusted = true` is set because Bloud runs the provider, so a claim names an existing
account rather than only minting a new one. Without it an operator who signs in twice
gets a second identity.

What is left out on purpose:

- **No greeting.** Bloud creates no room, not even a direct message. A room is
  permanent and federated, and the strongest thing a homeserver can do with an unwanted
  one is tombstone it, which still burns the ID. The operator finds the bot and
  messages it, and the bot's ID is what the contract publishes.
- **No encryption setup.** Hermes carries the crypto stack, and the operator handles
  verification inside the client. A bot Bloud provisioned shows as unverified until
  then.
- **No admin promotion of a person.** The bot is not an admin, and Bloud does not
  promote anyone. Nothing in the product path needs a server admin.

## Federation is a separate promise

Federation needs a public DNS name, a CA-issued certificate, and a reachable
federation port. Bloud serves plain HTTP by default and serves no certificate at the
gateway (invariant 10).

| Deployment | Local chat | Federation |
| --- | --- | --- |
| `http://localhost:8080` (dev, default) | works | impossible |
| `http://bloud.lan` | works | impossible |
| `https://bloud.example.com` behind a TLS terminator | works | works, if the app subdomain resolves and the terminator forwards `/_matrix/federation/*` |

Port 8448 is not published. Under a https public URL, federation traffic arrives at the
public entrypoint on the app's own subdomain, which Traefik already routes. Publishing
8448 would open a second door to the LAN for no gain.

Tuwunel can terminate TLS itself with `[global.tls]`. Bloud does not use that: Traefik
holds the certificate story, and two TLS layers would mean two certificate lifetimes to
keep in step.

`ip_source` stays unset. Setting `rightmost_x_forwarded_for` is the right answer for a
proxy in general, but Traefik shares the container network with every app, so any app
container could post a forged header straight at 8008. This is the same trade-off
invariant 10 accepts for `BLOUD_TRUSTED_PROXY_NETS`.

## Icon

`icon.png` is the Matrix glyph from the selfh.st set:

```
https://cdn.jsdelivr.net/gh/selfhst/icons@main/png/matrix.png
```

The set carries no Tuwunel entry, and the app is named for the protocol it serves. The
upstream favicon was rejected: it is a dark slab on transparency, it is 196 px, and it
disappears on a dark theme.

## Testing

- `apps/tuwunel/config_test.go`: the freeze, the shared secret, the rendered shape, and
  that a second `PreStart` changes nothing.
- `apps/tuwunel/api_test.go`: the registration MAC, pinned against a value computed
  outside the package.
- `apps/tuwunel/allowlist_test.go`: the allowlist against a stub identity provider and a
  stub homeserver, including the two failure paths that must not rewrite a published
  value.
- `apps/tuwunel/live_test.go` (build tag `live`): boots the real image on the config
  Bloud renders, registers the bot, reads its ID back, and proves the profile probe
  answers 200 for a real account and 404 for one that does not exist.

## Sources

- [Tuwunel documentation](https://matrix-construct.github.io/tuwunel/), read 2026-10-28,
  for the config keys, the identity provider table, the health check, the stop grace
  period, and the Synapse admin API subset.
- The published image `ghcr.io/matrix-construct/tuwunel:v1.9.4`, read 2026-10-28, for
  the missing `HEALTHCHECK`, the missing `USER`, the exposed ports, and the entrypoint.
- A live `v1.9.4` container, run 2026-10-28, for the registration MAC, the admin user
  list answering 403 to a non-admin token, the profile probe answering 200 and 404, and
  the lowercased localpart.
