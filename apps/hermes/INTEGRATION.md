# Hermes: Bloud integration notes

Upstream: [NousResearch/hermes-agent](https://github.com/NousResearch/hermes-agent)
(MIT). Bloud ships the official image `nousresearch/hermes-agent`, pinned to a
release tag. Hermes is a self-improving AI agent; the web dashboard is the
Bloud-facing surface.

## What Hermes is, in Bloud terms

Hermes is a single-container app whose image is an **s6-overlay stack**, not a
single process. The pieces that matter for the integration:

- The **web dashboard** (`hermes dashboard`) is the user-facing app. It runs as
  a supervised s6 service when `HERMES_DASHBOARD=1` and listens on
  `HERMES_DASHBOARD_PORT` (default 9119). Dashboard chat runs **in-process**:
  it reads `$HERMES_HOME` (config, memory, skills) directly and does not need a
  separate gateway server running.
- **Messaging gateways** connect the agent to a chat platform. The container's
  main program is `gateway run`, so any platform the operator configures actually
  connects. Bloud configures exactly one: Matrix, from a `matrixBot` provider the
  homeserver app publishes. See "The Matrix bot contract" below. Every other platform
  stays the user's to register inside the app.
- The container's **main program** (Docker CMD) is the interactive TUI when no
  arguments are given. Headless that TUI exits immediately. Bloud parks it with
  `command: ["sleep", "infinity"]` and lets the s6-supervised dashboard be the
  actual service. The orchestrator's `restartPolicy: always` keeps the whole
  stack up; s6 supervises the dashboard inside it.

## State / volume

`HERMES_HOME=/opt/data`, mounted from `{{appDataDir}}/data`. Hermes seeds its
own `config.yaml`, memory, skills, and SQLite session store there on first boot.
Bloud writes **only** the SSO keys into that `config.yaml` (see below); every
other key belongs to the user and is preserved untouched.

### The attachment inbox

`{{dataDir}}/shared-trees/hermes/inbox` mounts at `/bloud-hermes/inbox` in this
container **and** in `apps-hermes-webui`. Hermes only reads it; hermes-webui
writes uploads there.

The reason it has to be the same path on both sides is that hermes-webui's
attachment protocol passes a path, not bytes. It writes the file, then puts the
literal absolute path into the user message (`static/messages.js` builds
`[Attached files: <abs path>]`), and the agent opens it with `read_file`,
`vision_analyze`, or a shell command. Images are the exception: for a
vision-capable model the web UI base64-embeds the bytes as an `image_url` part
(`api/streaming.py:_build_native_multimodal_message`), so no path crosses the
boundary and those worked before this mount existed. Everything else was ENOENT,
because the path the agent was handed existed only inside the web UI's mount
namespace.

Upstream agrees this is the deployment's job. nesquena/hermes-webui#2850, closed
2026-07-19: "Split-container deployments still need the attachment directory
mounted at a path visible to the Agent, but that is a deployment-filesystem
contract rather than a virtual-path bug in the upload payload."

`PreStart` also creates the directory at `1777`. The orchestrator creates mount
sources `0755` owned by the host agent, and the web UI's runtime uid is neither
that owner nor a group member, so without the world-write bit every upload is
`EACCES` inside a mount that looks perfectly healthy.

The sticky bit is the part that is easy to skip and hard to notice. A world-writable
directory lets any uid in either container unlink or rename a file it does not own,
and both sides can reach it: the agent has shell access, and the tree sits inside
the web UI's own file API, which serves delete, rename and move to every signed-in
user. Sticky leaves the owner's own delete working and takes everyone else's away.

It has to be a plain `os.Chmod`, not `managedfile.EnsureWritable`: that helper
compares only `.Perm()`, so it returns early on a directory that is already `0777`
and never adds the bit, which would leave fresh installs sticky and upgraded
installs not. And it is `os.FileMode(0o777)|os.ModeSticky`, not
`os.FileMode(0o1777)`, because `FileMode`'s sticky flag is its own high bit and the
octal literal silently means a plain `0777`.

### The shared workspace

`{{dataDir}}/shared-trees/hermes/workspace` mounts at `/workspace` in this
container **and** in `apps-hermes-webui`. Both containers read and write it.

The mount destination matters twice.

- It is under `HERMES_WRITE_SAFE_ROOT`, which the image sets to `/opt/data`
  alone. The environment in `metadata.yaml` widens it to
  `/opt/data:/workspace`, and that widening is what lets the agent's `write_file`
  and `patch` tools write their own working directory. Without it the pin below
  would leave the agent able to read its workspace and not write it.
- It is the web UI's own workspace convention. The app trusts a path under its
  boot default and already stores `/workspace` as its last workspace, so an
  existing install keeps working. Mounted elsewhere, every new chat fails to
  start with `Path is outside the user home directory, not in the saved
  workspace list`.

`TERMINAL_CWD=/workspace` pins the agent to it. Without the pin the agent's
working directory is `$HERMES_HOME` (`/opt/data`), a private tree the web UI must
not mount, while the web UI browses `/workspace`. The agent then writes an
artifact into one directory and the web UI looks in another. The pin is an
environment value rather than a `terminal.cwd` config key because Hermes'
`config.yaml` carries only what an operator set, and the config bridge runs last,
so an operator's own `terminal.cwd` still wins.

`PreStart` creates the tree at `0777`, with no sticky bit. The world bits are
what reach across the rootless podman uid boundary. The sticky bit is absent
because the agent and the web UI edit the same files, so each must be able to
rename and remove what the other created.

### The shared media cache

`{{dataDir}}/shared-trees/hermes/cache` mounts at `/opt/data/cache` in this
container **read-write**, and in `apps-hermes-webui` **read-only**.

`/opt/data/cache` is where the built-in tools write deliverable media: the MCP
image cache, the browser screenshot cache, TTS output, and documents. Each of
those is delivered as a `MEDIA:<absolute path>` tag. The web UI snapshots and
serves such a tag only when the bytes exist in its own container at the same
path, so the tree has to be mounted at the agent's own cache path rather than at
a Bloud-chosen one.

The read-only flag is the ownership statement. Hermes writes the cache; the web
UI reads it. The web UI ships `/api/file/delete`, `rename`, and `move`, and the
flag keeps those APIs away from files the agent owns.

`PreStart` creates the tree at `0777`. The cache subdirectories (`images`,
`screenshots`, `audio`, `videos`, `documents`) are created by the app on demand.

Pre-creating the directory is necessary and not sufficient. The web UI runs as
uid 1024 and Hermes as uid 10000 with no shared group, so the screenshot *file*
must be other-readable as well. Hermes writes it with its own umask (0022), so it
lands `0644` and the web UI reads it. A tool that ran with a tighter umask would
produce a file the web UI could not read, and the directory mode would not help.

The browser tools' scratch directory also points here. `BH_TMP_DIR` and
`AGENT_BROWSER_SCREENSHOT_DIR` name `/opt/data/cache/browser-harness`, so the
default screenshot from a browser session lands in a tree the web UI serves. That
widens the share past deliverable media: every signed-in web UI user can also
enumerate a session's browser screenshots and the daemon log. The rest of the
harness state, its auth and profiles, stays under `$HOME/.config/browser-harness`,
outside this tree.

The mount shadows `{{appDataDir}}/data/cache`, the path the cache had before this
tree. The old directory stays on disk and in every backup archive, and the mount
makes it unreachable, so an upgrade does not free that space. It is cache, and an
operator may remove the old directory by hand.

The cache is the agent's private state, so the share is narrow: this subtree,
read-only, and nothing else. The rest of `$HERMES_HOME` is not mounted into the
web UI.

What this does **not** fix, in case a later reader is chasing one of them:

- A tool that writes a deliverable outside the shared trees is unreachable. The
  trees carry `/workspace` and `$HERMES_HOME/cache`, which cover the file tools,
  the built-in `browser_vision` screenshot, and the MCP image cache. A skill that
  writes its own scratch directory under `$HOME`, for example
  `~/.config/browser-harness/tmp/shot.png`, is not covered, and `/api/media`
  answers 403 for it.
- The web UI cannot `import agent` (upstream installs it from a shared
  `hermes-agent-src` volume), so its `get_config()` reads a nonexistent
  `/root/.hermes/config.yaml` and every config-derived default falls back.
- Images sent to a model without vision still fail silently: every rejection in
  `_build_native_multimodal_message` is a bare `continue`, so the turn degrades
  to text with no error anywhere.

## The data-directory ownership contract (issue #136)

The host agent adds Bloud's managed keys to `config.yaml` on reconciliation
passes, and the app reclaims both the file and its directory on every boot.
The directory belongs to the container's uid mapped into the rootless podman
subuid range, so the host agent is neither owner nor group member. POSIX
permits `chmod` only by the owner, so nothing on the host side can repair a
mode or an owner the container sets. There are two layers to this problem:
the directory and the file.

### Layer 1: the directory (`HERMES_CONTAINER`, and no `HERMES_HOME_MODE`)

Hermes secures `$HERMES_HOME` itself, and its container probe misses podman:

```python
def _is_container():
    if os.environ.get("HERMES_CONTAINER") or os.environ.get("HERMES_SKIP_CHMOD") or os.path.exists("/.dockerenv"):
        return True
    # ... else: the cgroup markers "docker", "lxc", "kubepods"
```

Podman appears in none of those markers, so without the declaration Hermes
hardens the bind-mounted directory as if the install were bare metal.
`HERMES_CONTAINER=1` in `metadata.yaml` states what the probe cannot detect.

The image has two directory-permission policies, and they disagree:

- `hermes_constants.apply_secure_dir_policy` (the home initialisation path)
  honours an explicit `HERMES_HOME_MODE`.
- `hermes_constants.secure_parent_dir` chmods the parent directory to `0700`
  unconditionally. Every credential write reaches it through
  `_save_private_json` (`hermes_cli/auth.py`), and the gateway rewrites
  `auth.json` on every start.

Measured on v0.23.6 under rootless podman with host uid 1000: with
`HERMES_HOME_MODE=0777` the directory starts at `0777`, and it flips to `0700`
in the same second as the `auth.json` write, about 20 seconds into the boot.
A mode declaration is therefore true only for the first seconds of a boot, so
`metadata.yaml` does not declare `HERMES_HOME_MODE` at all. What the container
owns, the container writes. The host agent does not depend on the directory
mode: it reads and writes through the running container.

| Env | `$HERMES_HOME` after boot | host agent |
|---|---|---|
| neither | `0700`, owner `109999` | read and write both `EACCES` |
| `HERMES_CONTAINER=1` | `0755` until the credential write, then `0700` | reads, then cannot write |
| `HERMES_CONTAINER=1`, `HERMES_HOME_MODE=0777` | `0777` until the credential write, then `0700` | reads and writes until the credential write, then `EACCES` |

This is the class the LSIO apps in this catalog were solved with
(`apps/radarr`, `apps/sonarr`, `apps/qbittorrent`: config, media and
download dirs opened to `0777` because the container writes them as a host
subuid). The difference is that those apps never tighten the directory, so
`managedfile.EnsureWritable` from the host suffices. Hermes tightens it after
every boot, so the mode is not a contract this app can hold.

### Layer 2: the file (`stage2-hook.sh` chmods it to 0640)

The image's own init, `/opt/hermes/docker/stage2-hook.sh`, runs on every
container start:

```sh
if [ -f "$HERMES_HOME/config.yaml" ]; then
    chown hermes:hermes "$HERMES_HOME/config.yaml" 2>/dev/null || true
    chmod 640 "$HERMES_HOME/config.yaml" 2>/dev/null || true
fi
```

Under rootless podman `hermes:hermes` is host `109999:109999`, and `0640`
grants nothing to a host agent at uid/gid 1000. The file Bloud wrote becomes
unreadable by the thing that wrote it.

| step | result |
|---|---|
| container boots | `0640`, owner `109999:109999` |
| host agent reads it | `EACCES` |
| host agent writes it through the container | ok |

It is the shell hook that sets the mode, not Hermes' Python. `save_config`
→ `atomic_yaml_write` → `_mode_for_write` *preserves* the existing mode, so a
Python save cannot turn a `0644` file into `0640`. Confirmed with a
`sitecustomize.py` audit hook wrapping `os.chmod` and `os.fchmod`: at the
first Python process of the boot the file is already `0640 uid=10000`,
before any `save_config` runs.

### The fix: read and write through the container

The host agent tries the direct host path first, so a first install, where
the directory is still host-owned, stays a plain file write. When the host
is refused, the access goes through the running container, which owns the
directory and the file:

- `readFileThroughContainer` reads `config.yaml`, the memory provider's
  config and a plugin's install record. It runs `base64 <in-container path>`
  and decodes the answer. The bytes come back base64-encoded on purpose:
  `Deps.Exec` is a combined stdout+stderr channel, so a podman warning would
  otherwise land inside the YAML. Encoded, contamination fails the decode
  instead of being merged and written back over the operator's real config.
- An optional file (a plugin record that may not exist) uses a small shell
  script that prints `PRESENT` or `ABSENT`, because the host cannot even stat
  the directory to tell `ENOENT` from `EACCES`.
- `writeFile` runs the same atomic temp-file-plus-rename inside the
  container: a `sh -c` script decodes the base64 payload from argv chunks
  (Linux caps one argv string at 128 KiB), writes a temp file in the target
  directory, sets the mode, chowns to `hermes` best-effort, and renames it
  into place.
- Change detection is unchanged: the merge is compared with the document
  read through the container before any write, so a steady state writes
  nothing and reports no restart.
- The memory provider's config and the plugin install check use the same
  read and write helpers. A plugin directory the container owns is not
  readable from the host, and the install check would otherwise read every
  plugin as "not ours" and reinstall it on every pass.

`Deps.Exec` is already in the configurator contract (`pkg/configurator`),
wired to `podman.Client.ExecWithEnv`, so this adds no new host capability.

The container is reachable because the app runs with `restartPolicy: always`,
so podman brings it up at boot ahead of the host agent's first pass. When the
container is stopped, the pass keeps the file on disk and says so: the cold
start after a reboot is not a permissions fault, and the next pass with the
container up writes the merge. Where there is nothing to read through (no
runtime wired and an unreadable host file) the pass fails and names the cause.

Verified on the native dev stack with the data directory at `0700` owned by
`109999:109999`: the pass writes `config.yaml` through the container, the
recreate applies the new config, and the node reconciles to `running` with
the SSO and inference blocks merged and the operator's own keys intact.

### Directions that do not work

**The uid mapping.** `--userns=keep-id` is the obvious candidate, and
it was measured rather than assumed:

| userns mode | container uid | host uid |
|---|---|---|
| default | 0 | 1000 (the host agent) |
| default | 10000 (hermes) | 109999 |
| `keep-id` | 1000 | 1000 |
| `keep-id:uid=10000` | 10000 | 1000 |

`keep-id:uid=10000` would work from the CLI and is not expressible through
the libpod HTTP create API the host agent uses: `userns.nsmode` accepts
`keep-id` but rejects the `:uid=` suffix, and `idmappings` is accepted and
then ignored. The `idmappings` result was re-checked with both field spellings
(`host_id`/`container_id` and `hostID`/`containerID`) and with `nsmode:
keep-id` alongside it: the create call returns an id, and a file chowned to
container uid 10000 still lands on host `109999`, with `UsernsMode` empty.
Plain `keep-id` plus `HERMES_UID=1000` is worse than the status quo: keep-id
injects the host user into the container's `/etc/passwd` at uid 1000, so
Hermes' own remap fails with `usermod: UID '1000' already exists`, hermes
stays at 10000, and the boot cannot even create `$HERMES_HOME/logs`.

**A shared group.** The file's group is the container's mapped subgid.
Making the host agent a member of it needs root, plus a group number derived
from the subgid range start, which differs per install. `HERMES_GID` cannot
reach it either: the mapping that would put the file's group at host gid 1000
only exists under `keep-id`, where the injected `daniel` group collides with
Hermes' `groupmod`.

**A symlink.** `refuse_symlinked_path` does make the hook skip the chown and
the chmod, but Hermes' `atomic_replace` is symlink-*preserving*, so the next
save replaces the symlink with a real `0640` file.

**Re-chmod from the host.** `EPERM`: you cannot chmod a file you do not own.
Replacing it works, and the next container start tightens it again.

**A read that cannot fall back stays a hard error.** When the host read is
refused and there is no container to read through, the pass fails rather than
carrying on with the last-known config: a Hermes running on a stale SSO block
looks healthy while the integration silently stops being updated. Both
failure messages name the mechanism and this file, because a bare
`permission denied` on a file the agent itself wrote reads like a Bloud bug
rather than the consequence of the app reclaiming its config at boot.

### The shared trees get taken over the same way

The three trees Hermes shares with hermes-webui (`inbox`, `workspace`, `cache`) are
created at `0777` so two containers with unrelated mapped uids can both write them.
The container does not always let Bloud set that mode.

After a reboot podman's restart policy brings the container up before the first pass
runs, and whatever the image creates inside those trees belongs to the container's own
runtime uid. Rootless podman maps that uid onto a subordinate host uid, so the host
agent is neither the owner nor a group member, and POSIX permits `chmod` only by the
owner or by `CAP_FOWNER`. The refusal is permanent, not transient. The operator reads:

> `hermes: prepare shared browser scratch: chmod …/shared-trees/hermes/cache/browser-harness: operation not permitted`

`prepareSharedDirs` runs before the config write, so that one scratch directory failed
`PreStart` and left `config.yaml` unwritten. `ensureDirMode` now reports a foreign owner
instead of returning its `EPERM`, and `widenShared` logs a WARN with the path, the mode
it wanted, the mode it found, and the owning uid. The pass continues.

The warning is not decoration. A tree the container left at `0750` is a tree the
sibling container cannot read, which is the failure the `0777` exists to prevent, and
the uid in the log is what names which app reclaimed it.

`managedfile.EnsureWritable` carries the same tolerance and is not used here: it
compares only `.Perm()`, so it returns early on a directory already at `0777` and never
adds the sticky bit the inbox needs.

### The update deadlock, and the reset that closes it (2026-12-29)

An update that changes the container specification only takes effect at
container creation, so it has to recreate the running container. That
recreate is gated on PreStart succeeding. The failure mode it produced on
production on 2026-12-29:

```
old container running (created before the fix, no env)
  → update lands the fixed metadata.yaml on disk
  → resync PreStart tries to write config.yaml
  → EACCES: the directory is 0700, owned by the mapped subuid
  → the node parks in terminal ERROR, and ERROR is skipped on every pass
  → the recreate that would inject the env never happens → deadlock
```

The orchestrator diffs each running container's `io.bloud.spec-revision`
against the catalog and re-drives a node whose spec changed
(`catalog_update.go`, Case A). The gap was its status gate: it reset only
RUNNING nodes, so a node that had already parked in ERROR never saw the fix.
`resetSpecChangedNode` now resets an ERROR node too. A catalog change is
authored intent, and it is the only reset that can apply a fix that lives in
the container spec: an operator retry re-runs PreStart against the old
container and fails the same way. Every other status is left to the in-flight
drive, and a matched revision still never resets. Recorded as ledger item 64
(closed) in [`docs/operations/tech-debt.md`](../../docs/operations/tech-debt.md).

Two things stayed open from the incident, and both are closed:

- **The catalog cache was loaded at process start and refreshed only by
  `POST /api/apps/refresh-catalog` or a restart.** On the box the binary was
  replaced ten seconds before the updated `metadata.yaml` landed, so the
  running host-agent never loaded the fix even with the reset in place.
  `MemoryCache.RefreshIfStale` compares the newest metadata modification
  time on disk with the load time, and every convergence pass asks it, so an
  update reaches the running agent on the next pass. Ledger item 65.
- **An app should not need a manual chmod to survive its own update.** The
  configurator writes through the container, so PreStart succeeds against the
  old container and the orchestrator recreates with the new spec. The unblock
  recipe below stays in this file for a box that already failed on a build
  without these fixes.

#### The unblock recipe for a box that is already stuck

For an app in this class (the container tightens a shared directory and the
host cannot fix it) on a build without the ERROR reset:

1. **Chmod from inside the container**, where the mapped uid owns the directory:
   `podman exec <container> chmod 0777 <mount>`. Do not chmod from the host:
   it is `EPERM` against a subuid-owned directory, and even as root it does not
   survive the next container start.
2. **Reset the node's ERROR state** with a retry from the dashboard, or let the
   self-heal retry a retryable failure.
3. **Let the orchestrator drive the node again.** The pass writes the config
   and reports the change, and the recreate starts the container on the
   config on disk.
4. **Verify** the directory mode and the node status:
   `sudo stat -c '%A' <data dir>` and the node in the dashboard.

The full incident record, including the measurements behind the dead ends and
the host-specific commands, is kept out of the repository; the transferable
parts are the layers above and this recipe.

## The SSO contract (`sso: strategy: native-oidc`, `clientType: public`)

Hermes enforces its **own** auth gate on any non-loopback bind, and the gate
**fails closed**: a non-loopback dashboard refuses to start unless an auth
provider is registered. The upstream [self-hosted OIDC
provider](https://github.com/NousResearch/hermes-agent/blob/main/website/docs/user-guide/features/web-dashboard.md#self-hosted-oidc-provider)
authenticates the dashboard against any OIDC-compliant issuer via standard
authorization-code + PKCE, which is exactly what Bloud provisions in Authentik.
So Hermes joins the identity provider as a `native-oidc` app.

The provider is a **public PKCE client** (`sso.clientType: public`). This is a
Hermes constraint, not a Bloud choice: the self-hosted plugin supports only a
public client and rejects a `client_secret`. Bloud's OIDC provisioning defaults
to a confidential client for every app; the `clientType: public` field makes the
blueprint generator register a public, secret-less Authentik provider for this
app only.

### Why the issuer is the host loopback (`sso.loopbackIssuer`), and only on plain http

The self-hosted provider accepts an `https` issuer anywhere, but a plain `http`
issuer **only on a literal loopback hostname** (`localhost`, `127.0.0.1`,
`::1`). It validates the issuer at provider construction and every discovered
endpoint URL the same way, so Bloud's shared issuer host (`sso.localhost`) is
rejected: the provider never registers, and the dashboard then fails closed at
startup with `Refusing to bind dashboard to 0.0.0.0 ... but no auth providers
are registered`. That is exactly the failure the first CI run of this app's e2e
leg hit.

On a plain-http deployment Bloud therefore hands Hermes the **loopback issuer**,
set by the app's `sso.loopbackIssuer: true` (see
`internal/hostset.LoopbackIssuerBaseURL` and
`internal/engine/orchestrator.oidcInputsForApp`):

| Hermes `config.yaml` key | Value |
|---|---|
| `dashboard.oauth.provider` | `self-hosted` |
| `dashboard.oauth.self_hosted.issuer` | `http://localhost:8080/application/o/hermes/` |
| `dashboard.oauth.self_hosted.client_id` | `hermes-client` |
| `dashboard.oauth.self_hosted.scopes` | `openid profile email` |
| `dashboard.public_url` | the dashboard's public URL (`http://hermes.<host>:8080`) |

Reaching `localhost:8080` **inside** the container is what makes this work, and
that is why the container runs with `network: host`: only in the host network
namespace is `localhost` the machine running Traefik. In exchange:

- The dashboard binds the host loopback (`HERMES_DASHBOARD_HOST=127.0.0.1`), so
  it is reachable only through Traefik. It is never exposed on a network
  interface, and host networking cannot publish ports, so the app declares none.
- Traefik routes to `http://localhost:9119` (the generated app route uses the
  app port), which that loopback bind satisfies.
- The browser is sent to the issuer on `http://localhost:8080`. That is the same
  reach the `*.localhost` issuer host has: both resolve to the local machine, so
  Hermes SSO works from a browser on the Bloud machine, and from nowhere else.
  That is the price of the loopback issuer, and it is only payable while the
  deployment itself is plain http, where no accepted issuer a remote browser
  could reach exists.

**Under a https public URL the override is skipped** and Hermes gets the shared
issuer, which is the public origin: `https://<public host>/application/o/hermes/`.
Two things make that the right answer there. The provider accepts an https issuer
anywhere, so nothing in its validation forces the loopback. And the issuer string
is not only dialed by the container: it is also where an unauthenticated browser
is redirected, and for a remote visitor `localhost` is the visitor's own machine.
Handing out the loopback issuer on a proxied deployment produced exactly that
failure: `https://hermes.<host>/` bounced to
`http://localhost:8080/application/o/authorize?...`, a port on the visitor's
laptop, and the sign-in could never complete. `HostSet.LoopbackIssuerBaseURL`
returns `""` for a https public scheme, and `oidcInputsForApp` then leaves the
shared issuer in place. The switch is self-healing: the next reconciliation pass
sees a different issuer in the managed keys, rewrites `config.yaml`, and
recreates the container.

`public_url` does double duty. It makes the OIDC callback deterministic
(`<public_url>/auth/callback`, matching the `callbackPath: /auth/callback` the
host-agent registers with Authentik), and it is the **exact** non-loopback
`Host` header the dashboard's DNS-rebinding guard accepts. Setting a
non-loopback `public_url` also engages the auth gate even on a loopback bind,
which is what we want: the gate is satisfied by the self-hosted provider, so
every proxied request is authenticated.

The merge is **whole-document and semantically compared**: Hermes' unrelated
settings survive, and when the SSO keys already match on disk the configurator
reports `changed=false` so reconciliation never churns the file or needlessly
recreates the container. When SSO is turned off (Authentik removed), the managed
keys are **stripped** so a stale provider can't gate the dashboard on a dead
issuer.

> **Note:** `HERMES_DASHBOARD_INSECURE` does **not** disable the gate (removed
> upstream in a June 2026 hardening pass: unauthenticated public dashboards were
> an attack vector). It is accepted and ignored. Bloud never sets it; the gate
> stays on and is satisfied by the self-hosted OIDC provider.

### The refresh token is the session (`sso.scopes: [offline_access]`)

The dashboard session lifetime tracks the OIDC **access token's** `exp`
(`hermes_cli/dashboard_auth/request_utils.py:access_token_max_age`), and the
session cookie's `Max-Age` follows it. So the question "how long until I have
to sign in again?" is answered by the access token lifetime, unless a refresh
token exists to rotate the session silently.

Bloud shipped neither half of that. `managedScopes` was `"openid profile
email"` with no `offline_access`, so Authentik never issued a refresh token,
and the native-oidc provider default was `access_token_validity: minutes=5`. At
every five-minute boundary the middleware reached its refresh path with an
empty refresh token (`middleware.py:_attempt_refresh` begins `if not
refresh_token: return None`) and fell through to a fresh SSO round trip. The
audit trail is the signature:

```
{"event":"session_verify_failure","reason":"no_provider_recognises"}
{"event":"login_start","provider":"self-hosted","reason":"auto_sso"}
```

In a browser the auto-SSO bounce is a redirect nobody notices. In the macOS
Desktop app it is a login prompt, on a five-minute cadence. Upstream carries
the same report against Authentik as
[#90000](https://github.com/NousResearch/hermes-agent/issues/90000) ("The
failure occurs exactly 5 minutes after login, matching the Authentik access
token lifetime"), and the same missing-scope class against Google as #83294
and #100147.

**Both halves are required, and they are pinned together by a test.**

| Half | Where | What it does |
|---|---|---|
| Provider side | `metadata.yaml` `sso.scopes: [offline_access]` | Flows through `OIDCInputs.ExtraScopes` into `authentik.OIDCTuning.ExtraScopes`, which adds Authentik's `offline_access` scope mapping to the provider's `property_mappings`. `extraScopeMappings` fails the pass loudly if the mapping does not exist, so a typo cannot silently drop the scope. |
| Request side | `configurator.go` `managedScopes` | The scope string written into `dashboard.oauth.self_hosted.scopes`, which is what Hermes actually sends in the authorize request. |

A scope the app requests but the provider does not carry is dropped by the IdP
in silence and the refresh token never arrives. A scope the provider carries
that the app never asks for does nothing. `TestMetadata_ScopeSetAndLifetimeMatchTheConfigurator`
fails on either.

`accessTokenMinutes: 129600` (90 days) is the other half of the symptom. The
session tracks the access token, so this is how long a sign-in lasts before
anything has to be rotated at all. With `offline_access` in place the refresh
token can extend a session past it too; the long lifetime is what makes the
number the user experiences be 90 days rather than the provider default of 5
minutes.

An existing install picks both up on the next reconciliation pass without a
reinstall: `ensureProviderTuning` adds the scope mapping and patches
`access_token_validity` on the already-created provider, and the configurator
rewrites `config.yaml`. The one thing that does not retroactively fix is a
session already signed with the old short token; that client re-authenticates
once and gets the new lifetime.

### When the issuer cannot vouch for the session: 503, and why it must not be masked

Hermes verifies its dashboard session against the issuer's JWKS on every
request. When that verification *cannot be completed*, as opposed to completing
with a bad answer, the dashboard answers `503 {"detail":"Auth provider
'self-hosted' unreachable"}` and deliberately keeps the session cookie, so a
brief identity-provider outage does not log every signed-in user out.

The case that reaches a real installation is a signing key the provider has
rotated away. The token in the cookie was signed with a `kid` the JWKS no longer
publishes, so the lookup fails with `Unable to find a signing key that matches`
forever, which is indistinguishable from an outage as far as Hermes can tell.
The cookie surviving is what makes it permanent: every request from that
browser 503s the same way until the session itself changes. The recovery is a
`POST /auth/logout`, which clears the session cookies unconditionally (no
session required, and it is POST-only, so a plain navigation to it does nothing)
and redirects to `/login`. Clearing the cookies by hand works too.

Bloud must let that 503 through. The waiting-page middleware used to cover
`502-504`, and covering 503 meant Traefik replaced Hermes' own answer with
"Hermes is re-loading", which reloads onto the same 503 forever: the tab sat
there over an install whose gateway was demonstrably running, and the one line
that named the fault, `Auth provider 'self-hosted' unreachable`, was thrown away
before anyone could read it. The middleware now covers 502 and 504 only, the
two statuses a proxy produces when the upstream is not there. See
`docs/architecture/overview.md` and the e2e rung in `e2e/tests/hermes.spec.ts`,
which reproduces it with an RS256 JWT signed locally with a throwaway key,
naming a `kid` the issuer has never heard of. The signature lookup happens
before any claim is read, so the token's issuer and audience do not matter to
the outcome.

## The inference provider contract (`providers.bloud` + `model.provider: custom:bloud`)

Bloud registers its inference endpoint as a named entry in Hermes' v12
`providers:` map and then has to *select* it. The selection is the part that
is easy to get wrong, and getting it wrong fails at agent init, not at config
write time, so nothing looks broken until a chat is opened:

> `agent init failed: No LLM provider configured. Run `hermes model` to select
> a provider, or run `hermes setup` for first-time configuration.`

**A named provider is addressed as `custom:<config key>`.** Bare `custom` is
not "whatever named provider is configured": it reads `OPENAI_BASE_URL` and
`OPENAI_API_KEY` from the environment and never consults `providers:` at all.
Measured against the live config with `resolve_runtime_provider`:

| `model.provider` | `model.model` | resolved `base_url` | key | `source` |
|---|---|---|---|---|
| `custom` | `bloud/qwen3.8-flash-next` | `https://openrouter.ai/api/v1` | empty | `env/config` |
| `custom:bloud` | `qwen3.8-flash-next` | `https://inference.example.com` | set | `pool:custom:bloud` |

The first row is the bug: the request would have gone to OpenRouter with no
credential, and because nothing resolved, `agent_init` fell through to the
"No LLM provider configured" raise. The slug is derived from the **config
key**, not the display name (`custom_provider_slug` in
`hermes_cli/providers.py`), so renaming the display name does not break the
selection. The model slug carries no provider prefix.

**Never write `api:` into a `providers.<name>` entry.** It is a known key, but
the named-custom runtime resolver reads it as the endpoint URL. With
`api: openai-completions` present alongside a correct `base_url`, the
resolver returns `base_url = "openai-completions"`, the literal transport
string. The wire protocol belongs in `api_mode`, which is what Bloud writes
(`chat_completions`).

The entry Bloud writes, verified end to end by feeding the generated file
back through `resolve_runtime_provider`:

```yaml
providers:
  bloud:
    name: Bloud
    api_mode: chat_completions
    base_url: https://inference.example.com
    api_key: <from the resolved inference binding>
    default_model: <binding default>
    discover_models: true
model:
  provider: custom:bloud
  model: <binding default>
```

`adoptDefaultModel` only writes the selection when Hermes has none of its
own, so an operator who picked a different provider keeps it. `discover_models`
keeps the model list live from the endpoint rather than a snapshot.

## The voice chat contract (`stt:` + `tts:`)

Hermes runs a voice conversation as a chain of three endpoints, and the mode is
the default (`voice.voice_chat_mode: chained`): an STT endpoint turns the
inbound clip into text, the inference model answers it, and a TTS endpoint
speaks the reply. Bloud supplies all three. `applyInference` writes the middle
one; `applyAudio` writes the two ends.

Each end is its own contract, and each lands in its own Hermes section:

```yaml
stt:
  provider: openai
  openai:
    base_url: <transcription binding Endpoint>
    api_key: <transcription binding apiKey, omitted when unpublished>
    model: <transcription binding model, omitted when empty>
tts:
  provider: openai
  openai:
    base_url: <tts binding Endpoint>
    api_key: <tts binding apiKey, omitted when unpublished>
    model: <tts binding model, omitted when empty>
```

**The `provider:` line is the part that makes it work, not decoration.** Hermes
seeds `tts.provider: edge` and leaves STT on a ladder that tries a local Whisper
first, so an address written into the sub-map without the selection is never
dialed. `adoptAudioProvider` writes it only where the section has none, so an
operator who picked ElevenLabs or a local engine in Hermes keeps that choice and
Bloud's endpoint stays registered beside it.

**A public endpoint needs a non-empty key, and Bloud will not invent one.** Hermes
accepts a keyless OpenAI-compatible server only on a loopback, RFC-1918, `.local`,
`.lan`, or `.internal` address (`_is_local_or_private_url`; there
`_direct_openai_credentials` sends a placeholder so the SDK still builds). On any
other host it raises rather than guessing:

> `stt is configured to use openai (set via hermes tools), but neither
> stt.openai.api_key in config nor VOICE_TOOLS_OPENAI_KEY/OPENAI_API_KEY is set.`

So an AI endpoint with no key fills the Bloud row and leaves Hermes refusing the
turn. An operator who runs a gateway that ignores auth still has to type
something into the key field. Bloud omits `api_key` when the row carries none,
because a blank bearer is a request the server rejects and a fabricated secret is
worse than a missing one.

**Who consumes it.** The Desktop client calls both endpoints itself: with
`voice.client_direct` on (the default) it fetches `GET /api/audio/voice-config`
at session start and dials the two routes directly. The messaging gateways use
the same two sections server-side: inbound voice notes are transcribed
(`stt_enabled`, on by default), and a reply is spoken when the chat has auto-TTS
(`voice.auto_tts`, off by default, or `/voice on` per chat). The web dashboard
Bloud routes has no microphone, and hermes-webui's composer mic is the browser's
own Web Speech API, so neither is the surface this wiring serves.

Measured on the running image (`v2026.9.24`) by filling the two rows in Settings
→ AI and then calling Hermes' own resolvers inside the container:
`transcription_tools._get_provider` returned `openai`, and
`voice_client_config` returned `mode: direct` with Bloud's address and model for
each half. Clearing the rows took both sections back out on the next pass, and
`_get_provider` went back to `none`. Bloud writes no other voice key: not
`stt.enabled`, not `voice.*`, not a voice name for either provider.

## The tool-disclosure pin (`tools.tool_search`)

Every installed MCP provider lands in `mcp_servers`, and the tool schemas are
large. Each provider's own notes record what its server publishes:

| Provider | `tools/list` |
|---|---|
| `affine-mcp` | 106 tools |
| `ha-mcp` | 77 tools |
| `dav-mcp` | 27 tools |

Those three are 210 schemas. `arr-mcp`, `navidrome-mcp`, and `penpot` add more,
and no count for them is recorded anywhere in this repo. The model receives the
tools array on every turn, so an eager list is a per-turn cost that does not
depend on what the operator asked for.

**Tool Search is Hermes' progressive-disclosure layer for that cost.** When it is
active, Hermes leaves the MCP tools out of the model-facing array and offers three
bridge tools instead: `tool_search`, `tool_describe`, and `tool_call`. The model
loads one schema when it needs one. Hermes defers every tool whose registry
toolset begins with `mcp-`, and `tools/mcp_tool_registration.py` registers each
server in `mcp_servers` as `mcp-<server>`, so the deferral covers exactly what
Bloud wires.

**Bloud writes the pin anyway.** The upstream default is `enabled: auto`, and the
documentation says `auto` is an alias of `on` today and is reserved for a future
budget-gated mode. It tells an integrator to pin `on` or `off` to keep today's
behavior across an upgrade. Bloud wires the namespaces, so Bloud states the policy
it depends on instead of inheriting one. The pin also puts both halves of the
decision in the file an operator reads: `mcp_servers` names the namespaces, and
`tools.tool_search` says how they reach the model.

**The bearer in each entry is delivered to the agent by the harness, not by
Bloud.** Bloud publishes the bearer into this integration's config file and
does not expose an API for reading binding secrets back. The harness that
launches the agent must pass the credential through its own non-redacted
channel, such as an environment variable, a secret file, or its credential
store. See [How the harness delivers the bearer to its
agent](../../docs/features/mcp.md#how-the-harness-delivers-the-bearer-to-its-agent).
A 401 on a request from inside the agent is a harness delivery problem.

**The pin is adopt-once, the same rule `adoptDefaultModel` follows.** An operator
who set `tools.tool_search.enabled` keeps that value, including `off`. Bloud adds
the namespaces; the operator decides how many of them the model pays for. The rule
holds on removal too: when the last provider goes, Bloud deletes only the value it
wrote, so an uninstall cannot re-enable a policy the operator turned off. A section
written in the legacy boolean shape (`tools: {tool_search: true}`) is also an
operator statement, so `writableSection` leaves it alone rather than rewriting it
into a map.

**Only `enabled` is written.** The other keys trade discovery quality against
context, and Bloud has no measurement that beats the upstream defaults for a model
Bloud does not choose:

| Key | Default | Why Bloud leaves it alone |
|---|---|---|
| `threshold_pct` | `5` | The listing budget as a share of the model's context. The model is the operator's choice. |
| `listing_max_tokens` | `4000` | The listing is what keeps a deferred tool discoverable at all. Upstream benchmarking found listing mode matched eager task success at lower cost, so an override needs a number Bloud cannot produce. |
| `listing` | `auto` | Degradation is per server: one oversized namespace collapses to a summary line while the small ones keep their per-tool listings. |
| `defer` | curated list | An explicit list replaces the curated set wholesale, so writing it would drop cold built-in tools Bloud knows nothing about. |

**What the pin does not buy.** The bridge is not free. It costs three tool schemas
plus the catalog listing on every turn, and a cold tool costs one or two extra
model calls before it runs. A loaded schema enters the conversation history, so it
never benefits from the system-prompt cache prefix. Retrieval can also miss: the
numbers the upstream documentation cites are 49 percent task success without tool
search and 74 percent with it, and it counts the remaining 26 points as retrieval
failure. The listing keeps that gap small, because a model that sees the exact tool
name can skip `tool_search` and call `tool_describe` directly.

**The alternative Bloud did not take: Hermes' managed scope.** Hermes reads an
IT-pushed overlay from `/etc/hermes`, or `$HERMES_MANAGED_DIR`, that wins at the
leaf and a user cannot shadow (`hermes_cli/managed_scope.py`). It would make the
pin impossible to remove. Bloud rejected it. This is a home server, the operator
owns the box, and a policy nobody can turn off is a claim Bloud cannot make on
someone else's machine.

Sources: [Tool Search](https://hermes-agent.nousresearch.com/docs/user-guide/features/tool-search),
and `tools/tool_search.py`, `tools/mcp_tool_registration.py`, and
`hermes_cli/config_defaults.py` in the pinned image.

## The Bloud environment hint

Tool Search keeps the Bloud MCP tools out of the model-facing array. Without a
name for them in the prompt, a plain request such as "Install Home Assistant"
can send the model into its own container, where it tries to run docker. So
Bloud writes `agent.environment_hint` while the `bloud` namespace is wired:

> This server runs Bloud. Use the bloud MCP tools to inspect the server, install
> or remove apps, and change settings. Call tool_describe for a bloud MCP tool
> before you call it.

The hint is adopt-once, the same rule `tools.tool_search` follows: an operator
hint stays, and removing the `bloud` namespace removes only the text Bloud
wrote. A pass with no `bloud` provider clears the hint, so an empty section never
stays behind.

## The memory provider contract (`integrations.memory`)

Hermes can keep long-term memory. It does so through a **memory provider plugin**,
which is a different mechanism from an MCP tool namespace, and the difference is
who does the remembering.

| | Tool namespace (`integrations.mcp`) | Memory provider (this contract) |
|---|---|---|
| Who writes a fact | the model, when it calls `retain` | the harness, on every turn |
| Who reads one back | the model, when it calls `recall` | the harness, before the next answer |
| Reaches the model as | a tool schema, deferred behind Tool Search | injected context, plus `retain`/`recall`/`reflect` tools |
| How many are active | as many as the instance provides | exactly one |

Hindsight used to sit on the `mcp` list, and both halves of that were a mistake
once this contract existed. The model chose which surface to write to, and the two
banks drifted apart. Hermes now gets one memory server, one way in.

The provider declares four facts and Bloud writes none of them into Go: the plugin
name, the commit to pin, where the plugin keeps its config, and the bearer its API
checks. A second memory provider is metadata, not code here.

### What Bloud writes

Two things, and they are separate files with separate rules.

`memory.provider` in `config.yaml` selects the plugin. It is adopt-once, the rule
`tools.tool_search` and the inference model already follow: Bloud writes it only
when the operator has not, and removes it only when it names a provider the
catalog declares. `memory.provider: mem0` is the operator's statement and survives
every pass, including the pass that removes Hindsight.

`$HERMES_HOME/pluginConfigPath` (the provider's own declaration, checked for
traversal) holds the connection. Measured on the pinned plugin:

```json
{
  "mode": "local_external",
  "api_url": "http://localhost:9999",
  "api_key": "<the bearer the provider published>",
  "bank_id": "hermes",
  "memory_mode": "hybrid"
}
```

`mode`, `api_url`, and `api_key` are Bloud's and are rewritten on every pass: they
name the server Bloud runs, and a rotated bearer or a moved address has to land.
`bank_id` and `memory_mode` are adopt-once, because they say where the agent's
memory lives and how much of it is injected, and an operator who changed either
means it.

The address is the **host loopback**, for the same reason the MCP entries use it:
Hermes runs in the host network namespace, so a container name does not resolve,
and the gate publishes the app port on the host.

The file is the carrier rather than `$HERMES_HOME/.env` (which Hermes owns and
mints its own agent key into) and rather than a container environment variable
(the bearer is a resolved binding, not a static template value). The plugin reads
process environment only when no config file exists, and it reads the config file
first when one does.

### The install is pinned

`hermes plugins install <name> --ref <commit> --enable`, run inside the container.
The commit comes from the provider's metadata, and it is there for the reason the
container image tags are there: a catalog name installs whatever the vendor's
catalog pins today, and that pin moves without this repository reviewing it.

Measured on the pinned image: the plugin lands in `$HERMES_HOME/plugins/<name>/`,
its Python dependencies land in `$HERMES_HOME/lazy-packages/`, and Hermes
activates that durable target on `sys.path` at process start. Both are on the
app's data mount, so **an installed plugin outlives the container that installed
it**, and a recreate does not reinstall it.

Three details make this idempotent:

- The check is the record Hermes writes inside the plugin
  (`.hermes-catalog.json`, holding the installed commit), not the directory's
existence. A directory at the wrong commit is replaced, which is how a pin bump
lands; a directory with no record at all is replaced too, and the log line says
so.
- `hermes plugins install` refuses an existing plugin, so a commit change uses the
  reinstall form (`--force`). Measured: the reinstall is also what repairs a plugin
  whose dependencies were dropped.
- The success check re-reads the record rather than trusting the exit status.

### The restart, and why it is bounded

The vendor's own install message is "Restart the gateway for the plugin to take
effect", and Bloud does exactly that: `Deps.Runtime.RestartContainer` from
PostStart. Measured: the gateway does **not** install the plugin by itself, and it
does not load a plugin that appeared after it started.

The restart is bounded to the one pass that installed something. Every later pass
finds the pinned commit in place, runs no command, and leaves the running agent
alone.

### Known limits, recorded rather than hidden

- **A Python ABI change wipes the plugin's dependencies.** The ABI stamp on
  `lazy-packages` makes Hermes discard the whole store when the interpreter's
  minor version or ABI tag changes, which an image bump can do. The plugin
  directory survives, so the record still matches and the pin check stays quiet,
  while the plugin's client import fails at runtime. The repair is
  `hermes plugins install <name> --ref <commit> --force`, which is a manual step
  until Bloud has a signal for it. This is the one memory failure that is silent.
- **The reinstall removes before it clones.** `--force` deletes the plugin and
  then fetches it again, so a network failure in that window leaves the previous
  install gone. The next pass reinstalls it, and the pass logs a WARN, but memory
  is down in between.
- **A failed install does not fail the node.** Memory is an enhancement: a clone
  that fails on a slow network would otherwise park a working dashboard, gateway,
  and every MCP namespace in ERROR. The pass logs a WARN and retries.
- **The token is readable inside the app's data tree.** The plugin reads its
  config as the container's own user, which is a subordinate uid under rootless
  podman, so the file is world-readable (`0644`) like `config.yaml`. The app data
  root above it is `0700` and owned by the agent.

## The agent API contract (`provides: agentApi`, served on `extraPorts.gateway`)

Hermes' gateway exposes an **OpenAI-compatible API server** (`gateway/platforms/api_server.py`),
and that is the surface other Bloud apps connect to. It is a different thing
from the dashboard, on a different port, and it is offered under its own
contract rather than folded into `inference`. See
[`docs/features/agent-api.md`](../../docs/features/agent-api.md) for the
platform-side reasoning; this section records the Hermes-specific facts.

### The gateway has to actually run

The API server is a **gateway platform adapter**. The dashboard does not start
it, so nothing answers on 8642 while the container runs a parked `sleep`. The
container's main program is now `gateway run`, which the image's entrypoint
dispatch passes through as `hermes gateway run`:

```yaml
command: ["gateway", "run"]
```

The image is an s6-overlay stack whose two static services are `dashboard` and
a no-op `main-hermes`; the gateway is not one of them. It runs as the
container's main program, which is the upstream pattern for "the container exits
when the program exits". The practical consequence inside one container is that
the dashboard and the gateway share a PID namespace, which is exactly what the
dashboard's gateway-liveness check needs. Splitting them into two containers
breaks that check (upstream [#73796](https://github.com/NousResearch/hermes-agent/issues/73796),
reported as the dashboard showing the gateway "stopped"), so Bloud does not
split them.

Bringing the gateway up also means any messaging platform the operator
configures now actually connects. That was never happening under `sleep
infinity`. It is the point of the app rather than a side effect, but it is a
behavior change worth naming: installs that had a dashboard-only container now
run a live gateway.

### The key is the enable switch, and Hermes owns it

There is no `API_SERVER_ENABLED` flag. The adapter starts when
`API_SERVER_KEY` is **usable**, which the image defines as at least 16
characters (`gateway/config.py::_has_usable_api_server_key`, mirroring
`has_usable_secret(min_length=16)`). A short key is not a weak credential here,
it is a missing one: the adapter silently does not start.

Bloud does not write that key. Hermes generates one into `$HERMES_HOME/.env` on
first boot when none is present, then guards the file `0600` owned by the
container's mapped uid and **re-tightens it on every start**. A host-side write
is `EPERM` after the first boot, so writing would fight the app forever. The
configurator reads the key back through the container (the same channel
`config.yaml` uses for the same reason) and publishes it under the contract:

```go
c.secrets.SetAppSecret("hermes", "apiKey", key)
```

That keeps Hermes the authority over its own credential and makes Bloud a
relay. It also means rotation is Hermes' action, and the next resync picks the
new value up. A missing key is not fatal: the gateway simply has no API server,
consumers get no binding, and they treat that as "not ready". Failing the node
over it would take the dashboard down for an integration nobody is using yet.

### Why the port is an `extraPort` and not a published port

This is the security-relevant part of the shape. The agent behind this endpoint
has tools, memory, and terminal access. Publishing 8642 to the host would put
it on the LAN guarded by one bearer token, which is the same failure class that
got `HERMES_DASHBOARD_INSECURE` removed upstream.

So the port is declared as a named extra port and is **never published**:

```yaml
extraPorts:
  - name: gateway
    port: 8642
    pathPrefix: /v1
```

`API_SERVER_PORT` is set and the bind stays at the image default of
`127.0.0.1` (`DEFAULT_HOST` in `gateway/platforms/api_server.py`). Traefik
shares the host network namespace, so it reaches that loopback bind; nothing
outside the box can.

| Surface | Port | Bind | Reachable from |
|---|---|---|---|
| Dashboard (UI) | 9119 | `127.0.0.1` | Traefik, routed at `hermes.<host>` |
| Agent API | 8642 | `127.0.0.1` | Traefik, routed at `hermes.<host>/v1` |

A consumer dials `http://hermes.<host>:8080/v1` with the bearer. Its
container gets `hermes.<host>:host-gateway` in `extra_hosts` so that name
resolves under plain http, which is the same pin `IssuerExtraHost` adds for the
OIDC issuer. Under a https public URL no pin is added and the name resolves to
the real terminator.

### Why Hermes stays on `network: host`

Unchanged by this work, and load-bearing for two independent reasons now:

1. The dashboard's OIDC issuer is the host loopback (`sso.loopbackIssuer`),
   and only inside the host network namespace does `localhost:8080` reach
   Traefik. Podman will not let a bridge container override `localhost` in
   `/etc/hosts` (verified: `--add-host localhost:...` is ignored, the default
   entries stay), so there is no bridge-network form of this.
2. Traefik reaches both of Hermes' ports on the loopback of the namespace it
   shares with Hermes. On a bridge network Traefik could not reach either one
   without a published port.

### What a consumer sees

`integrations.agentApi` resolves to an `AgentAPIBinding`:

| Field | Value |
|---|---|
| `Endpoint` | `http://hermes.<host>:8080/v1` |
| `APIKey` | the bearer Hermes minted |
| `ModelName` | empty unless the provider publishes one |

`Endpoint` is composed by the resolver rather than left for the consumer to
assemble. `ProviderRef.BaseURL` is a container-DNS address (`http://apps-hermes:8642`)
and that is the one address a consumer **cannot** dial, because Hermes is not on
the app network. Handing over a base and a path and letting the consumer compose
would have it build the wrong thing by default.

## The Matrix bot contract (`integrations.matrixBot`)

Bloud writes three keys into Hermes' config so the agent can reach a person:

```yaml
platforms:
  matrix:
    enabled: true
    token: <matrixBot accessToken>
    homeserver: <matrixBot ProviderRef.BaseURL>
matrix:
  allowed_users:
    - <each entry of matrixBot allowedUsers>
```

### Why the platform block and not the `matrix:` section

The obvious place does not work. Hermes' `config.yaml` has a `matrix:` section,
and its bridge table (`_YAML_BRIDGE` in `plugins/platforms/matrix/adapter.py`)
carries only the behavioural keys: `require_mention`, `allowed_users`,
`allowed_rooms`, `session_scope`, `dm_mention_threads`, and a few more. Homeserver
and token are not in it, so a homeserver URL written under `matrix:` is never read
by anything.

The platform block is read instead. `PlatformConfig.from_dict` in
`gateway/config.py` consumes typed `enabled` and `token` keys, and promotes every
other key in the block into `extra`, which the adapter reads before the
environment: `config.extra.get("homeserver", "") or
_get_scoped_secret("MATRIX_HOMESERVER", "")`.

Bloud writes no `home_channel`. Hermes chooses its delivery target inside Matrix,
where `/set-home` sets it and a direct message bypasses the room allowlist, so a
value Bloud wrote there could only silently move a target the operator picked.

The carrier is the config file rather than `$HERMES_HOME/.env` for the same reason
the memory provider's config is: Hermes owns `.env` and mints its own agent key
into it, and a resolved binding is not a container template value.

### What Bloud claims, and what it leaves alone

Bloud writes `enabled`, `token`, and `homeserver` on the platform, and replaces
`matrix.allowed_users`. Everything else in both sections is the operator's: a
`require_mention` or a `dm_mention_threads` typed by hand survives every pass.

The allowlist is replaced rather than appended, and that is the opposite of what
Bloud does with an operator's own keys. The homeserver app is the authority on which
accounts exist, so an entry it stops publishing is an account that lost the right to
drive the agent, and appending would keep that right alive forever.

An empty allowlist is never written. Hermes reads an absent `allowed_users` as open
access, and an authorized sender holds the agent's full tool access, so a binding
whose `allowedUsers` parses to nothing is rejected before it reaches the config.

When the provider goes away the three platform keys are deleted, so a bearer the
operator revoked stops being read. `matrix.allowed_users` keeps its entries: with no
provider there is no authority to replace it from, and clearing it would take the
gateway down rather than restore it.

### Why the gateway is the consumer, not a Bloud sender

Bloud does not post to Matrix itself. The pinned image already ships the plugin and
its crypto stack: `mautrix 0.21.1`, the `olm` Python module, and `libolm.so.3`, all
checked inside `docker.io/nousresearch/hermes-agent:v2026.9.24`. A sender written
here would duplicate a working one, and would be a second implementation of the
same protocol to keep current.

The gateway is also bidirectional in a way a sender is not: the operator can talk
back. And it carries E2EE, so an encrypted room is not a Bloud problem. Bloud does
not configure encryption, the recovery key, or device trust.

## Health check

`GET /api/health` on `:9119`, loopback. Upstream declares this path a **public
liveness route** (exempt from the auth gate so external uptime probes work), so
the health check never trips the gate: it proves the dashboard process is up
without needing a session.

## Pinning

The image is pinned to a `vYYYY.M.D` release tag (see `metadata.yaml`), and the
memory provider's plugin is pinned to a commit that Hindsight's metadata declares
(see "The install is pinned" above). Hermes
tags roughly weekly. Before bumping, re-read
`website/docs/user-guide/features/web-dashboard.md`
(`#self-hosted-oidc-provider`) and the `plugins/dashboard_auth/self_hosted`
plugin in the target tag, and confirm three things that this integration depends
on:

1. The issuer rule is still "https, or http only on a literal loopback
   hostname". A change here decides whether `sso.loopbackIssuer` is still
   needed.
2. The `dashboard.oauth.self_hosted.*` config keys, the `/auth/callback` path,
   and the `auth_providers` field of `/api/status` are unchanged.
3. The refresh path still rotates a session with the provider's refresh token.
   This is what keeps a sign-in lasting 90 days instead of one access-token
   lifetime, and upstream's handling of it is the origin of the constant
   re-authentication this integration works around. If a bump changes
   `access_token_max_age`, `_attempt_refresh`, or how `refresh_token_from`
   treats a rotated token, re-verify against a live install past the old
   boundary and watch for `session_verify_failure reason=no_provider_recognises`.

## Testing

Unit tests in `apps/hermes/configurator_test.go` cover the config-merge
contract: SSO on writes the self-hosted provider keys (issuer, client_id,
scopes) plus `public_url`; a second pass over an unchanged file reports
`changed=false` (no churn); the user's own keys survive the merge; SSO off
strips the managed keys and creates nothing when there is nothing to strip; a
corrupt existing file errors rather than being clobbered.
`TestMetadata_ScopeSetAndLifetimeMatchTheConfigurator` pins the two halves of
the refresh contract together: every scope in `metadata.yaml`'s `sso.scopes`
is one `managedScopes` requests, every non-default scope in `managedScopes` is
one the provider was told to carry, and `accessTokenMinutes` is well past the
5 minute Bloud default. PostStart is covered
against a fake dashboard: it passes when `/api/status` reports the gate on with
the `self-hosted` provider, fails when the provider is absent (e.g. only
`basic`), and skips the provider check when SSO is off.

The issuer choice itself is covered in the orchestrator:
`oidc_loopback_issuer_test.go` asserts a `sso.loopbackIssuer` app is handed
`http://localhost:8080/application/o/<app>/` on a plain-http deployment while a
normal native-oidc app keeps `sso.localhost`, that the loopback-issuer app gets
no `sso.localhost:host-gateway` extra host, and that under a https public URL
both apps get the public origin as their issuer and neither gets an extra host.

`e2e/tests/hermes.spec.ts` runs the user-visible contract against a real
install: the gate is on (an unauthenticated visitor is handed to a sign-in
surface: the dashboard's own chooser or, with a single registered provider, the
shared Authentik flow), and completing the Authentik login on the loopback
issuer origin returns the user to the authenticated dashboard. Not covered here:
the live OIDC round-trip's own PKCE exchange, which is upstream's surface, not
Bloud's.

`memory_test.go` covers the memory provider: the two files a first pass writes,
the adopt-once key and the adopt-once config keys, the strip rule that removes only
a name the catalog declares, every "not ready" binding shape, the traversal check
on the declared config path, the install command and its pin, the reinstall that
moves a pin, the restart that follows an install, and the no-op steady state.
`TestRetiredMCPServersGuardAgainstNothing` reads Hindsight's metadata and fails if
the provider offers the retired `mcp` namespace again, and
`TestPruneRetiredMCPServers` covers the upgrade path that removes the entry Bloud
wrote before this contract existed.
