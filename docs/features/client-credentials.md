# Client credentials

Some credentials are for machines and some are for people. Until now Bloud only
had the machine kind: an app declares what it provides, another app declares what
it consumes, and the orchestrator wires them. Nobody ever sees the value, and
that is correct for a PVR handing an API key to a companion.

A different case keeps coming up. A native phone app, a desktop sync tool, a
device with no browser: something that cannot join the identity provider and
needs a credential typed or pasted into it by a person. That needs a reveal
step, a rotation control, and an honest sentence about what the credential
opens. None of that exists in a machine-only contract.

**Client credentials are the pattern for that second audience.** A provider
declares that one of its published credentials may be handed to a client a human
holds, and Bloud mints it, delivers it, shows it, and lets the operator rotate
it.

## Declaring one

```yaml
# apps/<name>/metadata.yaml
provides:
  clientPassword:
    secrets:
      - password
    clientAccess:
      secret: password
      reveal: once
      rotate: bloud
      label: "Mobile client password"
      reaches: "this web UI as one shared account, with the same access as any signed-in user"
      snippet: url-and-password
```

| Field | Values | Meaning |
|---|---|---|
| `secret` | a name from `secrets:` | Which published credential the block describes. Required when the offer publishes more than one. |
| `reveal` | `never` (default) / `once` / `always` | How long the credential may be read back. |
| `rotate` | `bloud` / `provider` / `none` | Who can produce a new value. |
| `label` | free text | The short name shown where more than one credential is listed. |
| `reaches` | free text | What holding this credential grants. Required whenever `reveal` is not `never`. |
| `snippet` | `url-and-password` / `url-and-key` / `config-block` | The copy-ready form the reveal renders. |

An absent `clientAccess` block means no client access, which is what every
contract written before this field gets.

## What the loader refuses

`clientAccess` is held to a stricter bar than the rest of an offer. A
machine-only credential that is misconfigured shows up as a broken integration
and gets fixed. A human-facing one that is misconfigured shows up as a secret on
a screen with no truthful sentence about it, and the person holding it has no
way to find that out. So the load fails on:

- a block on an offer that publishes no secrets, which would reveal an empty string
- an ambiguous block when several secrets are published and none is named
- a `secret` the offer does not publish
- any unknown enum value, so a typo never silently reads as the safe default
- a revealable credential with no `reaches` disclosure

## Reveal

`GET /api/apps/{name}/client-credentials` returns descriptors. **It has no
value field at all**, at any reveal policy including `always`. That is the
structural guarantee behind reveal-once: the dashboard polls this endpoint, and
if the value could come back on it, "once" would be a policy about the modal
rather than about the API. The modal is not the security boundary.

`POST /api/apps/{name}/client-credentials/{secret}/reveal` returns the value
and the rendered snippet, and writes an audit record before the value goes out.

Under `reveal: once` the counter is bound to a SHA-256 fingerprint of the
value, not to the slot. That distinction is what makes the recovery path work:
rotate produces a value that has not been shown, so a lost password is
recoverable. A counter keyed on the slot would make a rotated credential
permanently unshowable.

## Rotate and revoke are different operations

This is the part most likely to be gotten wrong, and the reason they are two
controls even though rotation also ends sessions.

**Rotate** changes what authenticates future sign-ins. It mints a new value,
stores it, and submits a revoke intent followed by a reconcile intent; the
resync clears the session store before `PreStart` renders the new config file,
reports `RestartNeeded`, and recreates the container once. The API never
naturally touches a container, so the orchestrator stays the single writer of
side effects.

**Rotate also ends live sessions, where the app can end them.** A session is
signed under the app's own persisted key and its stored record carries no
reference to the credential that created it, so there is no way to revoke a
rotated credential against only the sessions that used it. Clearing the whole
store is the only mechanism, and a rotate that left sessions alive would be a
rotate that did not revoke. The response carries `endsAllSessions` so a caller can
report what happened, and the descriptor carries the same answer as
`revokesSessions` so the UI can render the confirmation before the call.

**An app that cannot revoke says so.** The lockout is a session-store clear
through the configurator's `SessionRevoker`, so the surface reads that capability
from the app instead of promising it everywhere. `GET` returns `revokesSessions`
with each credential, the rotate response reports `endsAllSessions` from the same
answer, and `POST .../revoke` answers 409 for an app that has none. Hindsight is
the case that forced this: its Control Plane keeps its sessions inside the
container, its configurator implements no `SessionRevoker`, and the surface used
to claim a lockout that only logged a warning. Its credential still rotates,
because the new value reaches the app through the env file the resync rewrites.
The capability is read from the registry and not from a metadata flag, so the
claim and the code cannot disagree, including for an app that gains the method
later.

**Revoke** ends every live session without changing the credential.
`POST .../revoke` submits a `RevokeClientSessionsIntent`; the orchestrator calls
the configurator's `RevokeSessions` and forces a recreate, because a store the
app has already loaded is not something a host-side change can reach. What
`RevokeSessions` does is the app's own business: hermes-webui deletes its session
file through the container exec channel, and Podly rotates the key its session
cookies are signed under, which is the only way to end a session in an app that
keeps no list of them. The response is 202: the request is not the effect.

| | Rotate | Revoke |
|---|---|---|
| New sign-ins with the old value | Rejected | Unchanged |
| Sessions already running | **End**, where the app can clear them | **End** |
| Use it when | You want a new value and a clean slate | A device must be locked out now, keep the password |

## Why `reveal: once` is survivable

It is survivable because the recovery path is rotate, not reveal. Lose the
password and rotate: you get a new value you can show, and every device signs
in again with it. That is the price of a one-time reveal, and it is the reason
rotate says it will log everyone out before it does.

## `reveal: always` is a long-lived plaintext read

`always` means every reveal returns the value, for as long as the credential
exists. The forgeable admin position that once made this unacceptable closed on
2026-09-19: `RealIP` is gone, admin requires a bearer token and a trusted
position, and an empty configured token disables the position path entirely. So a
provider may declare it. It is still a credential readable at any time by anyone
holding the admin token, so `once` stays the policy to reach for, and rotate is
the recovery path when a value is lost.

## The pilot

hermes-webui is the first app built on this pattern: a browser signs in
with OIDC and a phone signs in with a Bloud-minted password.

## The second app: the credential as the only login

[apps/podly/INTEGRATION.md](../../apps/podly/INTEGRATION.md) is the second app on
the pattern, and it exercises the parts the pilot left soft. Podly cannot join a
provider at all, so the client password is not one path next to SSO: it is the
sign-in, for the browser and for every feed.

It is also the first app where `rotate: bloud` has to do real work. In the pilot a
rotation reaches the app through its config file, because the app re-reads that
file at boot. Podly reads its admin password from the environment only while its
user table is empty, so the rotated value can only arrive as an API call, and the
configurator makes it: it signs in with a second, non-revealed service account
and sets the human account's password through the app's own user API. A `rotate`
policy that could not do that would be a label.

## The third case: a machine credential a person still has to copy

The pattern started with sign-ins, because that is where a missing credential is
most obviously felt. It is not limited to them. A harness that runs outside Bloud
cannot be wired by the orchestrator at all: pi on a laptop receives no binding, so
the operator copies the provider's API key into that client's configuration by
hand.

[apps/hindsight](../../apps/hindsight/metadata.yaml) declares this on its `memory`
offer. The offer publishes `httpToken` for the harness Bloud installs, and the
same secret carries a `clientAccess` block so a person can reveal it once and set
it in a client of their own. The disclosure says what the key opens (every bank on
the server, as one instance-wide key), and the surface reports
`revokesSessions: false`, because rotating an API key ends no sessions: the app
has none that Bloud can clear.

What makes it fit the pattern is the shape, not the audience. The value is
stored by Bloud, shown once, rotatable, and described in a sentence a person
reads before copying it. See [memory.md](memory.md#a-client-outside-bloud).

## The fourth case: a headless app whose surface is the chat page

bloud-mcp serves the read-only MCP endpoint that Bloud itself hosts. It is
headless: the dashboard draws no tile for it. Its bearer is the one credential
a human needs to copy, because an agent that is not on the Bloud machine must
hold it to connect. The app declares `clientAccess` on its `mcp` offer, and
the chat page hosts the reveal panel under "Connect an agent" in its header
menu.

The loader used to refuse a revealable credential on a headless app, because
the only reveal control was the tile's context menu. Surfaces are no longer
only tiles, so the refusal is gone and the invariant moved to review: a
revealable `clientAccess` on a headless app must name a surface that renders
it. Here that surface is the chat page.

## API summary

| Method | Path | Returns |
|---|---|---|
| GET | `/api/apps/{name}/client-credentials` | Descriptors only, never a value. Each carries `revokesSessions` |
| POST | `/api/apps/{name}/client-credentials/{secret}/reveal` | Value and snippet, admin only |
| POST | `/api/apps/{name}/client-credentials/{secret}/rotate` | New value, 200 with `endsAllSessions` |
| POST | `/api/apps/{name}/client-credentials/{secret}/revoke` | 202 with `endsAllSessions`, or 409 for an app that cannot end sessions |
