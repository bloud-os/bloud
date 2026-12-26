# AGENTS.md: Bloud

Operating instructions for AI coding agents (and humans) working in this repository.
Everything here is verified against the code: if it contradicts a doc, the code wins;
fix the doc in the same change.

## Start here: the working loop

Every change follows one loop, and its last step is not a test command.

```bash
./bloud setup                       # once: pick the `native` backend on Linux
./bloud dev                         # the real stack, on http://localhost:8080
node harness/bin/browser.mjs review bloud         # look at the page you changed
node harness/bin/browser.mjs shot settings        # photograph one screen
node harness/bin/browser.mjs run signin-theme     # a built-in check, both color schemes
./bloud validate --tier changed                   # the checks this change triggers
```

Use the **`native`** backend. `./bloud setup` stores the choice in `.bloud/preferences.yaml`, and
`BLOUD_BACKEND=native` overrides it for one command. macOS has no native backend and picks Lima
automatically.

`native` is the normal state of a developer machine. It is not a special mode and it is not an
escalation. It brings up Traefik, Authentik, the dashboard, and every installed app on the origin
a user gets, and it needs a running user-level podman socket (`systemctl --user enable --now
podman.socket`) and linger. A warm backend reload is about 3s, the frontend hot-reloads, and no
container is disturbed, so the stack stays up for the day. The first harness run needs
`npm --prefix harness ci`.

**A change a person can see is not done until you have looked at it in that browser.** Unit
tests, `svelte-check`, and the validation tiers cannot see a page. They all passed on a sign-in
page that served the light palette to a visitor whose system asked for dark.

The browser harness is how you look. It is not only for the e2e suite: `shot`, `review`,
`verify`, and `run <check>` drive a live instance with the same selectors the gate suite uses.
Read [docs/guides/browser-harness.md](docs/guides/browser-harness.md).

**Stop or reset the dev loop freely.** It is a dev tool, and a running `./bloud dev` is not a
reason to ask first. `./bloud validate --tier integration` and `./bloud e2e app` take port 3000
from whatever holds it, so a running loop is the thing in the way of the gate, not a stakeholder
to consult. Restart it afterwards.

Three shortcuts this rules out:

- A screenshot from a stub server you wrote. It proves your stub renders. It says nothing about
  Authentik, Traefik, or the identity provider.
- "Needs eyes on a live install" as the last line of a handover. The live install is the command
  above. Run it, or name what stops you.
- A visual conclusion drawn from the CSS source. Read the computed value off the running page.

## Keep this file honest

This file is the map an agent starts from, and a gap in it costs every agent who arrives after
the gap. When a missing fact costs you time, close it here in the same change that found it, and
say so in the pull request. A thing you had to discover by asking, or by being told, is a missing
line in this file.

## Every line is a line someone must approve

Write every line as if the maintainer will read it and decide whether to accept it. They may
not. The line stays, and the next contributor owns it, so the standard does not change.

Do not add a layer, a config key, or a test the change did not earn. A test that fails only when
someone edits a value asserts the author's choice, not a property of the code. It spends review
attention the change has not paid for.

Say what a change did not verify, and only after you tried. For anything a person can see,
verification means the running stack and a real browser: see
[Start here: the working loop](#start-here-the-working-loop). If something cannot be verified,
say what stops you. One honest line costs less than a wrong claim costs in trust. Code a change
made unnecessary is that change's cleanup, not a follow-up.

## When you hand a task to the maintainer

State the precise reason you cannot do it yourself, in the same message as the request. If you
cannot state it, the task is yours. "It takes a while" and "it might fail" are not reasons. They
are costs to name and then pay. A reason is a credential only the maintainer holds, a physical
action, a decision that belongs to them, or a permission the agent's account does not have.

## What Bloud is

Bloud is an open-source home server: you add an app and the reverse proxy, SSL, SSO,
and databases get set up for you. Apps declare what they **provide** and **consume**
in a declarative `metadata.yaml`; a small Go service (**host-agent**) runs an
intent-driven orchestrator that continuously makes reality match intent, on install
and after every crash/reboot. Status: alpha. License: AGPL-3.0.

The differentiator is not container installation: it's that Bloud holds the
integration knowledge (API keys, OIDC clients, LDAP wiring) and keeps those
relationships working.

## Repo map

| Path | What it is |
|---|---|
| `cli/` | Go module (`.../bloud/cli`): the `./bloud` dev/validation CLI. Builds to repo root `./bloud` (gitignored). |
| `services/host-agent/` | Go module. The runtime: API server (:3000), orchestrator, catalog, stores, container management. |
| `services/host-agent/web/` | SvelteKit 2 + Svelte 5 frontend (npm workspace `@bloud/host-agent-web`), static build served by host-agent. |
| `apps/` | Go module: the app catalog. One dir per app: `metadata.yaml` + `configurator.go` (+ assets). |
| `pkg/` | Go module: the app SDK every configurator compiles against (`appasset`, `appclient`, `authentik`, `bindings`, `bootstrap`, `configurator`, `managedfile`, `mcp`, `mcpwrapper`, `servarr`, `slug`, `xmlutil`). No host-agent internals (invariant 14). |
| `e2e/` | Playwright (TS) browser tests of the user-visible lifecycle. |
| `harness/` | Standalone npm package (`@bloud/browser-harness`): the browser code the e2e suite and ad-hoc agent recipes share. An agent writes a targeted validation as one plain JavaScript file and runs it with `node harness/bin/browser.mjs run <check>`; `harness/checks/` holds the built-ins. See [docs/guides/browser-harness.md](docs/guides/browser-harness.md). |
| `dev/` | VM configs (`lima.yaml`, `qemu.yaml`). |
| `validation.yaml` | Manifest for `./bloud validate`: tier commands + path→command inference. The app registry is derived from `apps/*/metadata.yaml`, not hand-edited. |
| `docs/` | All documentation. Index and "read for..." table: [`docs/README.md`](docs/README.md). Contains `specs/` (release plan, reconciler spec, app spec, dated review), `architecture/`, `guides/`, `features/`, `operations/` (tech-debt ledger), `plans/`. |
| root `package.json` | npm workspaces + turbo; husky `pre-commit` runs staged-file hygiene, `pre-push` runs lint + tests (see "Validation & testing"). |

Go modules are linked by `replace` directives (host-agent ↔ apps, host-agent ↔ pkg, apps ↔ pkg). CI: GitHub Actions
(`.github/`), Go 1.25 / Node 22. The gate runs in CI; `./bloud validate --tier pr` reproduces it locally.
Releases are cut on GitHub too: the **Cut release** workflow cuts a
release section onto a branch, and merging the pull request for it tags and publishes
the release, because a ruleset will not let a workflow commit to `main` any other
way (see
[docs/operations/releases.md](docs/operations/releases.md)). The repository lives at
[`github.com/bloud-os/bloud`](https://github.com/bloud-os/bloud).

**The published `.deb` is `linux/amd64`, whatever machine runs the publish.**
`install.sh` resolves the newest release, or the one `--version` pins, and
selects the `.deb` that matches the host Debian architecture. It refuses the
install when the release has no `.deb` for that architecture. Published
releases carry `amd64` only, so one build serves every machine, and a home
server is x86_64. The release command defaults to `amd64` and refuses any
other architecture; `--arch` is for a local `./bloud package`, never for a
publish. See
[docs/operations/releases.md](docs/operations/releases.md#the-package-architecture-is-amd64).

## Toolchain & first-time setup

- Go 1.25 (host-agent, apps), Go 1.24 (cli), Node ≥18 (CI uses 22), npm 10.
- Host tools: `go`, `node`, `limactl`, `podman` (plus `qemu-system-x86_64` for the QEMU backend).
  `./bloud setup` (or `npm run setup`) selects the runtime backend (stored in
  gitignored `.bloud/preferences.yaml`), checks prerequisites, and rebuilds `./bloud`.
- Build the CLI: `cd cli && go build -o ../bloud .`
- host-agent links the Podman Go bindings. Every build and test of the module
  passes `-tags containers_image_openpgp,exclude_graphdriver_btrfs`: the first
  keeps containers/image free of cgo and the system gpgme library, and the
  second drops the btrfs graphdriver that needs a system header on Linux. A
  direct `go build` or `go test` under `services/host-agent` must pass both
  tags too.

On Linux, development runs **directly on the machine** you invoked it from. That is the
`native` backend, it is the default choice, and it is what a developer uses every day: no VM, a
warm reload in about 3s, and the same `http://localhost:8080` origin a user gets. It needs
podman and user-level systemd (`NativeBackend.Create` enables `podman.socket` and linger as
needed). macOS has no native backend and uses Lima. QEMU is the Linux alternative for a host
that must not run containers directly.

The backend preference is picked by `./bloud setup` and stored in gitignored
`.bloud/preferences.yaml`; `BLOUD_BACKEND` overrides it for one command.

```bash
# Lima (macOS, default)
limactl create --name=bloud-dev dev/lima.yaml
limactl start bloud-dev

# QEMU (Linux, self-provisioning)
./bloud dev                           # creates .bloud/qemu/bloud-qemu (gitignored)
# manual SSH: ssh -p 2222 -i .bloud/qemu/bloud-qemu/id_ed25519 bloud@127.0.0.1

# Native (the default on a developer Linux box):
# no VM; runtime in /var/tmp/bloud-native-runtime
BLOUD_BACKEND=native ./bloud dev
```

On Lima the Podman socket is a systemd user unit, so the containers it creates live in
the `user@<uid>.service` cgroup tree. `./bloud dev` starts host-agent as a plain SSH
process in a session scope, and a `podman exec` from that scope cannot write the
container's `cgroup.procs`. Every app health check then fails with `crun: ... cgroup.procs:
Permission denied`, the stack never converges, and the console only says `Authentik not
available`. Confirm it with `limactl shell bloud-dev -- podman exec apps-traefik true`.
When it happens, start host-agent from `/var/tmp/bloud-dev-runtime/host-agent` under a
systemd user unit instead of the foreground loop.

`./bloud dev` is the hot-reload loop on the native backend: it builds host-agent,
starts a vite dev server for the dashboard, and restarts only the host-agent process
when a watched file changes. A warm reload is about 3s, and a reload never touches a
container, so the next reconciliation simply runs against the new binary. A cold
start takes a minute or more, because the first convergence pass brings every
installed app up before the API reports ready (invariant 5).

Watched: `services/host-agent/**/*.go` (except `_test.go`) and
`apps/**/{*.go,metadata.yaml}`. A failed build leaves the running host-agent alone,
so a typo never takes the dashboard down.

[`docs/guides/dev-loop.md`](docs/guides/dev-loop.md) covers the rest: the
`BLOUD_DEV_*` switches, what the quiet console prints and why, where the runtime
data lives, and how a reload reaches the browser without losing dashboard state.

### Ports (forwarded to host localhost)

Two ports carry the instance itself. Traefik's canonical entrypoint is `:80` inside the
runtime, and the dev VMs forward guest `:80` to host `8080`, so browser and e2e journeys
stay on `http://localhost:8080` (`jellyfin.localhost:8080`, `immich.localhost:8080`, …). A
real deployment serves `:80` directly. Port 3000 is the host-agent internal API
(install, uninstall, status; session auth with a loopback and trusted-net bypass), which is
the operator and automation surface rather than the user surface.

Every other row is a debug port, and the table is generated from `apps/*/metadata.yaml` by
`./bloud ports --write`. An app gets its debug forward the same moment it gets a
`metadata.yaml`, because the catalog is the only place the number is written down.

<!-- BEGIN GENERATED DEBUG PORTS -->
<!-- Generated by `./bloud ports --write` from `apps/*/metadata.yaml`. Do not edit by hand. -->
| Port | What | Audience |
| --- | --- | --- |
| 3000 | host-agent API | ops |
| 80 on host 8080 | Traefik: the user-facing port | end users |
| 2283 | Immich | debugging |
| 2300 | Terminus | debugging |
| 3010 | AFFiNE | debugging |
| 3389 | Authentik (ldap) | debugging |
| 4533 | Navidrome | debugging |
| 4534 | Navidrome MCP | debugging |
| 5001 | Podly | debugging |
| 5055 | Seerr | debugging |
| 5232 | Radicale | debugging |
| 6060 | Arr MCP | debugging |
| 6636 | Authentik (ldap) | debugging |
| 6881 | qBittorrent | debugging |
| 7080 | Coder | debugging |
| 7878 | Radarr | debugging |
| 8000 | Paperless-ngx | debugging |
| 8008 | Matrix (Tuwunel) | debugging |
| 8081 | qBittorrent | debugging |
| 8086 | Home Assistant MCP | debugging |
| 8096 | Jellyfin | debugging |
| 8123 | Home Assistant | debugging |
| 8222 | Vaultwarden | debugging |
| 8282 | Cinny | debugging |
| 8626 | Immich MCP | debugging |
| 8686 | Lidarr | debugging |
| 8787 | Hermes Web UI | debugging |
| 8989 | Sonarr | debugging |
| 9001 | Authentik | debugging |
| 9002 | Penpot | debugging |
| 9119 | Hermes | debugging |
| 9222 | AFFiNE MCP | debugging |
| 9333 | DAV MCP | debugging |
| 9418 | Forgejo | debugging |
| 9696 | Prowlarr | debugging |
| 9999 | Hindsight | debugging |
Not forwarded: 6881 (qbittorrent: host port 6881 already forwards qBittorrent); 8080 (traefik: host port 8080 already forwards Traefik: the user-facing port)
<!-- END GENERATED DEBUG PORTS -->

Inside the runtime Traefik also binds `:8080` (the `web-local` entrypoint), for
two reasons: app containers resolve `sso.localhost` to the guest and reach the
OIDC issuer there, and the native backend (which runs unprivileged and cannot
bind `:80`) sets `BLOUD_TRAEFIK_PORT=8080` and serves on that entrypoint alone.

An existing dev VM keeps its old port forwards and guest sysctls (both are
provisioning-time settings), so recreate it once after a port list changes:
`./bloud destroy && ./bloud dev`.

QEMU note: slirp NAT presents host-forwarded connections from the gateway
(10.0.2.2), so `./bloud dev` sets `BLOUD_TRUSTED_LOCAL_NETS=10.0.2.0/24` for the
host-agent; Lima forwards to loopback and needs none.

## Daily dev loop

```bash
./bloud dev               # build + deploy + run host-agent (Ctrl-C to stop)
./bloud status            # VM + host-agent health (GET :3000/api/health)
./bloud services          # app container status (systemd units apps-*)
./bloud logs              # stream host-agent logs (journalctl)
./bloud install <app>     # POST :3000/api/apps/<app>/install (needs running agent)
./bloud uninstall <app>   # POST :3000/api/apps/<app>/uninstall
./bloud attach            # shell on the VM
./bloud shell <cmd>       # run a command on the VM
./bloud stop              # stop host-agent
./bloud reset             # wipe all data in the VM, keep the VM
./bloud destroy           # delete the VM
npm run screenshots       # refresh screenshots/ at every breakpoint (needs a running agent)
```

## Write prose in Simplified Technical English

Write prose in ASD-STE100 Simplified Technical English (STE). That covers every
tracked document (`docs/`, `README.md`, this file), the `description` text in
`apps/*/metadata.yaml`, the comments in source files, the commit message, and the
pull request title and description. The reader is often not a native English
speaker, and there is no author to ask.

The five rules that change the most writing: active voice with the actor named;
simple tenses only; one main point per sentence (20 words in an instruction, 25 in a
description); one word per idea, with no rotation for variety; and the plainest
common verb (`use`, `start`, `check`, `stop`, not `utilize`, `commence`, `terminate`).
Fixed modality: `must` is required, `should` is recommended, `may` is allowed. No
idiom, no marketing adjective, and no em dash anywhere.

[`docs/guides/writing.md`](docs/guides/writing.md) carries the full rule table, the
four limits on it, and what Vale and the standalone checks enforce. STE governs
prose, not code: an identifier, a command, a config key, a file path, or a quoted
error stays verbatim, because a rewrite of an exact string is a lie.

## Opening a pull request

Open the pull request on the forge that holds this repository; `origin` is that
repository, and it is the only push remote.

```bash
git switch -c feat/<short-name>            # branch off main; the prefix names the area
git push -u origin feat/<short-name>
```

Branch prefixes follow the commit convention: `feat/`, `fix/`, `docs/`, `chore/`.
The title names the area, then the change, in the imperative:
`fix(web): confirm an uninstall inside the dialog that offers it`.

**A commit names the person who stands behind it.** Do not credit a coding agent
in a commit, with a `Co-Authored-By` trailer or with a signature block in the
body. The trailer hands a share of the blame to an account that cannot answer a
review, fix the bug, or be asked why, and it writes a vendor's name into every
clone of the repository. `npm run check:no-harness-attribution` refuses it in the
fast tier, and the `commit-msg` hook refuses it before the commit exists. A human
co-author stays allowed.

**A pull request body must carry a `## Changelog` section.** The template at
`.github/PULL_REQUEST_TEMPLATE.md` asks for it, and `./bloud changelog --check-pr
<file>` checks a body against it. Check the body before you open the pull request,
because the merge commit that lands on `main` carries an empty body and a missing section
loses the entry from the release notes. Use one bullet per user-visible change, and
start each one with a category from `Added`, `Changed`, `Deprecated`, `Removed`,
`Fixed`, or `Security` followed by a colon. The text after the colon is a sentence:
it appears in the release notes under that category. Write `n/a` on its own line
when nothing is user-visible.

**The changelog is customer-facing.** Release notes are the only text about a change
that a user ever reads, and the reader is a person running Bloud at home, not a
contributor. Write what the person can now do, or what no longer breaks. Do not name
an internal component, a Go package, a file path, a config key, a refactor, or a test.
If a reader who never saw the code cannot tell what they get, rewrite it or drop it
and write `n/a`.

| Write this | Not this |
|---|---|
| `- Fixed: Removing an app now asks for confirmation before it deletes anything.` | `- Fixed: Uninstall routes through appActions.uninstall with a confirmation modal.` |
| `- Added: The app list stays on screen while you scroll a long catalog.` | `- Changed: Made .catalog-header sticky inside .modal-content.` |
| `- Fixed: The developer graph is readable on a phone.` | `- Fixed: fitView now clamps to minZoom 0.85 under 640px.` |

```markdown
## Changelog

- Added: A searchable time zone picker under Settings.
- Fixed: The waiting page no longer hides an app's own 503.
```

The body also carries a `## How this was verified` section: name the command you
ran, or say which check covers the change. `./bloud changelog --check`, which the
fast tier runs, is a different check: it confirms a release can be published from
`CHANGELOG.md`, not that a pull request body has an entry.

## Cutting a release

Run the **Cut release** workflow: `gh workflow run cut-release.yml -f bump=minor`.
It gathers its notes from the merged pull requests, commits `release: vX.Y.Z` on a
`release/vX.Y.Z` branch, pushes it, and prints the command that opens the pull
request. GitHub refuses to let Actions open one, and that setting stays off on
purpose: with `required_approving_review_count` at 0, a workflow that could open a
pull request could also merge one. Merging that pull request is the approval.
`release-publish.yml` then tags the commit
that wrote the section and uploads the release by running `./bloud release publish`
with the `linux/amd64` `.deb`. Tag and publish stay in that one workflow on purpose:
a tag pushed by a workflow starts no workflow, because GitHub fires nothing for an
event created with `GITHUB_TOKEN`.

**A release cannot be committed to `main` directly.** A repository ruleset requires
every change to `main` to arrive as a pull request and names no bypass actor, so a
`GITHUB_TOKEN` push to `main` is refused with GH013. Tags sit outside that ruleset,
which is why the tag push is a separate workflow and not a step in the first one.

[`docs/operations/releases.md`](docs/operations/releases.md) is the process and
each step's failure. Two of them cost a first attempt: one merged pull request with
no usable `## Changelog` section stops `changelog collect` and names each one, and
once you hand-write a section you must name the version
(`./bloud release publish vX.Y.Z --yes`) or the auto-bump cuts a second one. Run
`./bloud release check vX.Y.Z` first: the same gate, no writes.

## Validation & testing

[`validation.yaml`](validation.yaml) is the single source of truth for what to run,
and [`docs/guides/validation.md`](docs/guides/validation.md) is the full guide:
each tier, how to run one suite directly, the ratchets (file length, comment
length, and unit coverage), the license-header rule, and the chmod tolerance.

| Tier | Command | What it is |
|---|---|---|
| `fast` (~30s) | `./bloud validate --tier fast` | Every whole-tree check: Go tests and lint, web and harness unit tests, coverage floors, `svelte-check`, prose, links, pins, ratchets, guards |
| `changed` (default) | `./bloud validate` | The subset the `git diff` triggers, inferred from `inference.paths` globs. The `pr` tier runs this one with the merge base as the diff base |
| `integration` | `./bloud validate --tier integration` | Builds and deploys to the runtime, then installs apps through the real API |
| `pr` (the gate) | `./bloud validate --tier pr` | fast + integration + the e2e legs the change selects + the lifecycle journey. About 90 minutes for a change that selects every leg |

**Run the `fast` tier locally for quick feedback. CI runs the integration, e2e,
and full `pr` legs, each on a throwaway runner with a fresh runtime, and the app
groups run in parallel, so it is faster and cleaner than a local reproduction.**
The `pr` tier (`./bloud validate --tier pr`) reproduces the whole gate in one
local command, but a full run takes about 90 minutes, so run it only when you
need a local full-gate reproduction. Automated deliveries run the `fast` tier
locally and let CI run integration and e2e.
The husky hooks are a hygiene layer, not the gate: `pre-commit` checks
staged files (1-2s) and `pre-push` checks the pushed range (5-25s). A hook nobody
can bypass is a hook people disable globally, so `--no-verify` costs you seconds of
feedback, not correctness.

### Playwright e2e (`e2e/`)

[`docs/guides/e2e.md`](docs/guides/e2e.md) covers the suite: how a spec gets
selected, the harness package, `./bloud e2e lifecycle|app|affected`, and every
`BLOUD_E2E_*` switch. Three rules that are easy to break from a pull request:

- `e2e/` is not a root workspace. Install it with `npm --prefix e2e ci`.
- Browser tests go through Traefik on `BLOUD_URL` (default
  `http://localhost:8080`); API helpers go to `BLOUD_API_URL` (default
  `http://localhost:3000`).
- A spec's title must contain its app name, or `TestEveryE2ESpecIsSelected` in
  `cli` fails the build.

## `./bloud` CLI reference

[`docs/guides/cli.md`](docs/guides/cli.md) is the full list of subcommands and
flags. The ones you use every day: `./bloud dev`, `status`, `services`, `logs`,
`install <app>`, `uninstall <app>`, `validate`, `e2e`, and `reset`. Run
`./bloud <command> --help` for the flags of any of them.

## Architecture invariants (do not break)

1. **Orchestrator is the single writer of lifecycle state.** Operations flow through
   the typed intent queue (`internal/engine/orchestrator/intent.go`); the orchestrator
   is the only author of lifecycle status and the only executor of side effects. API
   handlers submit intents (202 accepted) and return current state; they must not
   advance app status.

   **Settings are the exception, and they are inputs, not operations.** An operator
   authors a setting, so an API module validates it and writes the settings row
   directly, then answers 200 with the stored value. The handler submits
   `ReconcileIntent`, which starts a convergence pass and carries nothing: no value,
   no app name, no instruction. The pass reads the row and applies the change, so
   there is one path from a saved setting to a running container and it is the same
   path the idle timer takes. A save that changes nothing costs one no-op pass.
   `SetPublicURLIntent`, `SetTimezoneIntent`, `SetInferenceIntent`,
   `SetTranscriptionIntent`, and `SetEmbeddingsIntent` are gone, and a new setting
   must not add one back. See
   [`docs/architecture/work-colors.md`](docs/architecture/work-colors.md) for why the
   nudge stays empty, and `internal/api/settings_write.go` for the one call that
   submits it.
2. **Configurators are idempotent.** `PreStart` and `PostStart` run on *every*
   pass that touches the node, including every pass for a node already at
   `RUNNING`: the config resync (`orchestrator/levels.go:readyForConfigResync`
   → `orchestrator/execution.go:runResync`). A configurator that can't run
   twice is a bug. The resync is what makes the periodic self-healing pass
   (~60s, see invariant 8) a real diff against the outside world instead of a
   no-op, because the outside world moves without raising an intent: a user
   created in Settings after the install, a credential rotated by hand, a
   provider's address changed, a provider app installed after this one. The
   revision rows record each node's desired config hash and each edge's
   desired and applied hash, so a provider install, uninstall, or update, a
   rotated credential, a settings change, or a public URL change shows as
   stale and in developer status. The revision gate does not skip the config
   phases yet: read-back verification runs inside `PostStart`, so a skipped
   node would stop detecting drift. Enable the skip only when drift detection
   runs independently of the skipped phases. `PreStart` is part of the resync
   because it is the only phase that writes the files an app reads at boot, so
   it is the only way a later-resolved binding can reach them (an MCP server
   installed after its harness reaches Hermes' `mcp_servers` this way, and
   nothing else). The container is recreated only when `PreStart` reports
   `RestartNeeded`: it reports that rather than restarting on its own, and
   `managedfile.Write` reports `changed=false` when the bytes already match,
   so a steady-state resync is a read-only diff that touches no container and
   no node status. Both configurator phases run under the framework's
   `AppPhaseBudget` (`configurator.PhaseBudget`, default 5m each), because the
   orchestrator is the single writer: a wedged `PreStart` -- a hung `podman
   exec`, a black-holed app API -- would otherwise hold every install,
   uninstall, and address change queued behind it with nothing to cut it off.
   An app's declared `appclient` `Wait.Within` budget must fit inside that
   budget with room to spare, and `apps/configtest/waitbudget_test.go` fails
   the build if it does not. The resync is withheld when a direct dependency is
   in `ERROR`. Because the resync can restart a container it is watched, never
   suppressed: a node that crosses
   `DefaultResyncRestartWarnAt` (5) consecutive resync restarts raises a WARN,
   an activity event, and an entry on the developer status snapshot
   (`OrchestratorStatus.ResyncRestartSignals`), and the boundary repeats every
   threshold after so a runaway loop keeps announcing itself. A pass that
   converges, or a full lifecycle drive, clears the accounting. **Do not turn
   this back into a cap.** Consecutive resync restarts are also exactly what a
   sequence of legitimate changes looks like, and the engine cannot tell them
   apart because a configurator's inputs include live reads the engine never
   sees. A cap of two once denied the third of three real changes to Radicale's
   `sharing.csv` -- which Radicale reads only at startup, verified by hand --
   and left the container serving a tree that disagreed with the file on disk
   until the next install. See `resync_watchdog.go`. A resync that never restarts
   anything can still be wrong, and the restart watch cannot see that one: a node
   whose no-op pass costs seconds is not failing, it is just expensive, and it
   sits in front of every install queued behind it. `resync_cost.go` is the second
   watch, same shape and same rule (observe, never withhold): a node whose resync
   keeps exceeding `DefaultResyncCostBudget` (5s) raises a WARN and an entry on
   `OrchestratorStatus.ResyncCostSignals`. The case it caught was Authentik
   spending 15.6s of every pass re-provisioning itself; the fix was to make the
   no-op path a read. A second pass on 2026-10-19 took the remaining 6s to about
   2.2s, by making one provider read answer four questions and running the
   independent steps concurrently. The revision rows record the stale edges,
   and the cost watch stays the measure for every node's config phases. What is
   left is Authentik's own password hashing and flow lookup, recorded in the
   same document. See
   `apps/authentik/integration.md`.
3. **Apps own their infrastructure.** Apps that need databases declare their own
   postgres/redis containers in `containers:` (e.g. Immich: pgvector postgres +
   redis + server + ML). There is no shared per-app database in the product path.
4. **The graph sees nodes, not apps.** Each `containers:` entry is one graph node;
   `dependsOn` builds the DAG; the reconciler converges topological levels
   (`INITIALIZING → PRESTART → STARTING → POSTSTART → RUNNING`) concurrently
   within a level. No "app grouping" concept in the orchestrator.
5. **Catalog is disk-driven.** Apps are discovered from `apps/*/metadata.yaml`
   into an in-memory cache; `POST /api/apps/refresh-catalog` or restart to pick
   up changes. System apps set `isSystem: true` (hidden from the user catalog).
   A `headless: true` app is a different cut: it stays in the catalog and on
   every API read, and only the dashboard grid leaves it out, because there is
   no page for its tile to open. The flag reaches the browser on the installed
   app payload (`installedAppResponse` and the home snapshot); `gridApps`
   skips it by the same `isGridApp` rule, so the optimistic record an install
   adds never flashes a tile for it.
   Bootstrap (system infra: Traefik + deps) converges **before the API is
   usable**: the listener opens at process start but serves a static loading
   page (and 503 for `/api` and `/health`) until the orchestrator reports
   ready, so a browser hitting Traefik during bootstrap sees the page instead
   of a 502. The
   orchestrator manages user apps only. That page covers Bloud's own catch-all
   and nothing else: an app domain has its own router, so every routable app
   also gets a Traefik `errors` middleware over 502 and 504 pointing at
   `GET /bloud-loading/{name}` (`internal/api/app_loading.go`), which shows
   that app's icon and name and reloads once the app serves again. A 500 and a
   503 are deliberately outside the range: those are the app answering, not an
   app that is coming back. Hermes proved the 503 half of that, and the wrong
   way round: its dashboard answers 503 whenever its identity provider cannot
   vouch for the session and keeps the cookie on purpose, so covering 503 left
   a browser sitting on "re-loading" over a healthy install while the app's own
   diagnosis was thrown away. See `apps/hermes/INTEGRATION.md`.
6. **SSO strategies** are exactly: `native-oidc`, `ldap`, `forward-auth`, `none`.
   Which app sits in which group is catalog data, and the README's
   [one login](README.md#one-login) table is generated from `apps/*/metadata.yaml`
   by `./bloud catalogdoc`, so this file does not copy the list. `none` means the
   app does not join the identity provider and carries its own credential
   end-to-end, whether that credential is a machine token Bloud mints or a sign-in
   password Bloud generates once and shows once.
   Native-oidc apps use Bloud's verified-email scope mapping (Authentik's
   managed one reports `email_verified: false`, which apps like AFFiNE
   reject). Every native-oidc provider also carries Bloud's `bloud_role` claim:
   `admin` for a member of `authentik Admins`, `user` for every other account.
   An app whose own admin flag comes from a claim points that setting at
   `bloud_role`, so the operator grants admin once, in Bloud. Immich sets
   `oauth.roleClaim` to it in its config file. An app that maps group
   membership instead already receives `groups` from the managed `profile`
   scope, and an admin is in `authentik Admins` there. Native-oidc clients are
   confidential by default; a `sso.clientType:
   public` app is registered as a public PKCE client with no `client_secret`
   (the Hermes dashboard rejects a confidential client). Bloud registers
   `sso.callbackPath` on every base URL, and the provider matches that list
   strictly. An app whose own clients use another path or a custom scheme must
   declare it: `sso.extraCallbackPaths` adds app paths per base URL, and
   `sso.extraRedirectURIs` adds absolute URIs. Immich's mobile app signs in on
   `app.immich:///oauth-callback`. A `sso.loopbackIssuer:
   true` app is served its issuer from the host loopback
   (`http://localhost:8080`) instead of `sso.localhost` **only while the
   deployment is plain http**, and runs with the host network namespace: its
   OIDC client accepts a plain http issuer only on a literal loopback
   hostname (the Hermes dashboard), so the container needs `localhost` to be
   Traefik. Under a **https** public URL it gets the public issuer like every
   other native-oidc app: the provider accepts https anywhere, and the issuer
   string is where the browser is redirected, so `localhost` there would be
   the visitor's own machine. See
   `apps/hermes/INTEGRATION.md` and `apps/affine/INTEGRATION.md`.
7. **Routing is regenerated after convergence.** The orchestrator rewrites the
   Traefik dynamic config (`BLOUD_TRAEFIK_DYNAMIC_DIR/apps-routes.yml`) before
   promoting nodes to RUNNING. (Route generation must not accumulate runtime
   side effects; see tech debt.)
8. **Config precedence**: env var > `secrets.json` (auto-generated on first boot,
   or by `host-agent init-secrets`) > **error**: there is no hardcoded fallback. Key env:
   `BLOUD_DATA_DIR`, `BLOUD_APPS_DIR`, `BLOUD_TRAEFIK_DYNAMIC_DIR`,
   `BLOUD_PODMAN_SOCKET`, `BLOUD_PORT` (3000), `BLOUD_BASE_DOMAIN`,
   `BLOUD_TRAEFIK_PORT` (80; the dev VMs expose it on the host as 8080, and
   `native` sets 8080),
   `BLOUD_SSO_BASE_URL` / `BLOUD_SSO_AUTHENTIK_URL` / `BLOUD_SSO_ISSUER_URL`,
   `BLOUD_TRUSTED_LOCAL_NETS` (host-agent admin position),
   `BLOUD_TRUSTED_PROXY_NETS` (Traefik forwarded headers, see invariant 10),
   `BLOUD_PUBLIC_SCHEME` (deployment-wide `http`|`https` for derived URLs; it
   only fills a scheme the address itself did not state), and
   `BLOUD_RECONCILE_INTERVAL` (how long the instance may go without a
   convergence pass before the self-healing timer submits one; Go duration
   syntax, default 60s, `off` disables. The timer is idle-based: any pass
   resets it, so the value is a floor on the gap between passes rather than a
   cadence. See `services/host-agent/internal/engine/orchestrator/selfheal.go`).
9. **The address is a first-class setting, and it is one URL.** The instance
   has exactly one configured address, the **public URL**, typed as a bare
   origin in Settings → Host (`GET/PUT /api/settings/public-url`):
   `https://bloud.example.com:8443`. The scheme, the host, and the port all
   live in that string, and the port belongs to the proxy: it is the port the
   public entrypoint is dialed on from outside, not anything Bloud binds
   internally. There is no host list, no primary selection, and no per-host
   scheme; `MaxHosts`, `SetHostsIntent`, and the `hosts` table are gone
   (schema migration 9 collapses the old primary row into
   `settings['public_url']`).

   The built-ins `localhost` and `bloud.local` are **not** configurable and
   are not a second knob. They stay reachable because Traefik routes are
   domain-agnostic (`HostRegexp`), they render on a fixed plain-http mapping
   (`http://localhost:8080` by the dev/e2e convention, `http://bloud.local`
   on 80), and they appear in the derived redirect-URI list so local access
   survives a public domain. The UI shows them read-only under "Also
   reachable"; nothing there is editable.

   Resolution precedence (`hostset.Resolve`), most specific first: the stored
   public URL > `BLOUD_SSO_BASE_URL` > `BLOUD_BASE_DOMAIN` >
   `DefaultPublicURL` (`http://localhost:8080`). `BLOUD_PUBLIC_SCHEME` fills
   in a scheme **only** when the winning source did not state one, so it
   applies to a bare `BLOUD_BASE_DOMAIN` and never rewrites a stored origin
   or a full `BLOUD_SSO_BASE_URL`. It is rejected outright for an IP literal:
   no CA issues a certificate for a bare address, so `https://<ip>` is an
   origin nothing can complete a handshake against. `ParsePublicURL` is the
   single gate on what may become the address: it rejects a path, a query, a
   fragment, credentials, an unknown scheme, and an out-of-range port, because
   a URL that is only partly understood registers a redirect URI that never matches what
   the browser sends.

   **An address is not a name.** `ValidHostname` accepts a dotted quad (a run
   of valid RFC 1123 labels), so an IP literal can enter through first-run
   adoption or Settings, and `hostset.IsAddress` is what tells the two
   families apart. A **name** gets its port from its scheme, because DNS is
   what makes the origin: `https://<host>` means 443 and something answers
   there. An **address** has no such contract and no certificate story, so the
   detected LAN entries in `AllBaseURLs()` are always plain http on the
   **served port** (`BLOUD_TRAEFIK_PORT`, carried as `Input.ServedPort`;
   `0`/`80` render as the http default). The public URL itself is different
   again: it carries the operator's own port verbatim, which is why adopting
   the origin an install was created from keeps `:8443` instead of collapsing
   to 80. The served port is part of every read: `hostset.Resolver` carries it from
   the config into each `Resolve`, so a rebuild of the set cannot drop it and leave
   the LAN URLs back on port 80. Pinned by `internal/hostset/resolve_test.go`,
   `TestAuthModule_LANIPLoginStaysPlainHTTPUnderAnHTTPSPublicScheme`, and
   `TestAuthModule_AddressPrimaryHostKeepsTheEntrypointPort`.

   **The agent's own port is never a public address.** First-run adoption
   reads the request's `Host` so a browser on `:8443` gets a redirect URI for
   `:8443`, but a first admin created through the loopback API arrives as
   `Host: localhost:3000`, which says nothing about public reachability.
   Adopting it stores an origin that every later OAuth redirect is refused on,
   because login on the agent bind port is exactly what
   `isDirectAgentRequest` rejects, so the install cannot log itself in. The
   adoption guard compares the observed port to the agent's own and keeps the
   existing address when they match. Pinned by
   `TestCreateFirstUser_NeverAdoptsTheAgentPort`.

   Issuer: `http://sso.localhost:8080` for a localhost public URL
   (containers resolve `sso.localhost` via `extraHosts`), otherwise the
   public URL itself. Under a **https** issuer the orchestrator emits **no**
   `extraHosts` pin: the container resolves the issuer by real DNS and reaches
   the TLS terminator that serves it, because Bloud serves no certificate at
   the gateway and a pinned TLS dial lands on a port nothing answers. The pin
   stays for plain-http issuers. `HostSet.ProxyConsistency` /
   `Deployability` report the layers that disagree at startup. An app with
   `sso.loopbackIssuer` instead takes `http://localhost:<compat port>` and gets
   no `extraHosts` entry: it shares the host network namespace, where localhost
   is already the host. That substitution is gated on the deployment being plain
   http (`HostSet.LoopbackIssuerBaseURL` returns "" under a https public URL),
   because the issuer is also the browser's redirect target and a loopback
   issuer would strand every visitor who is not on the Bloud machine. A save writes
   `settings['public_url']` and asks for a pass; the address is then derived from that
   row on read (`hostset.Resolver`), so there is no live copy to keep in step. The pass
   does the rest: `reconcileProvisionedAddress` compares the address with
   `settings['sso_provisioned_url']`, the address the identity provider was last
   provisioned with, and resets the SSO-dependent nodes plus the dashboard OAuth app
   when the two differ. `recordProvisionedAddress` writes the new value only once every
   one of those nodes reports RUNNING, so a failed re-provision stays open and the next
   pass retries it. The stored origin is re-rendered from the parsed value at the API
   boundary, so a save that only changed capitalization, a trailing slash, or an
   explicit default port is the same string and triggers no reset. The PUT response
   returns that canonical `url` so the UI can poll for convergence without
   duplicating the parser.
10. **Traefik owns port 80; reach-by-name services stay deferred.** Traefik's
    canonical entrypoint is `:80` (a real deployment serves it directly), so
    custom domains with real DNS reach the instance at `http://<host>`. The dev
    VMs map guest `:80` to host `:8080` (dev/e2e parity), and Traefik also binds
    a `:8080` convenience entrypoint (`web-local`) that app containers use to
    resolve `sso.localhost` for OIDC discovery, and that the unprivileged native
    backend runs on alone. `hostset`'s `http://<host>` (port 80) mapping for
    non-localhost hosts is therefore real, not aspirational. Bloud still ships
    no `.local` mDNS announcer (`internal/mdns`) or root front proxy
    (`front-proxy` subcommand + `bloud-front.service`): both were removed
    because the announcer couldn't cross the dev VM, fought the host's own
    responder, and served only http/LAN. A TLS story (real-domain Let's Encrypt
    on Traefik, and/or Tailscale Serve) remains the planned follow-up. When a
    TLS terminator sits in front of Traefik, `BLOUD_TRUSTED_PROXY_NETS` names
    that proxy's address (IP or CIDR, as Traefik sees it) so Traefik accepts
    its `X-Forwarded-*` and the original scheme reaches Authentik; without it
    Traefik rewrites `X-Forwarded-Proto` to `http` and the Authentik login flow
    stalls on mixed content. **An empty list is not "trust nobody": it selects
    the private-range default** (`127.0.0.0/8`, `10.0.0.0/8`, `172.16.0.0/12`,
    `192.168.0.0/16`, `100.64.0.0/10`), because a home server's terminator is
    on the LAN and naming it must not be a prerequisite for https. An explicit
    list replaces the default rather than widening it, so naming one terminator
    trusts exactly that one. The cost of the default: on a flat LAN the client is
    also an internal address, so a device in those ranges can assert
    `X-Forwarded-Proto`, `Host`, and `X-Forwarded-For` for requests it sends
    itself. Accepted for a home deployment, but it means an Authentik IP-based
    access policy is forgeable from inside those ranges, so do not write one that
    matters. Trust is still scoped to the source address: the generated config
    never emits `forwardedHeaders.insecure: true`.
    Measured on the real proxied install: before the default, 55 of 55 requests
    from the terminator arrived at Authentik as `scheme: "http"`; after, the
    same request arrives as `scheme: "https"`.
11. **Frontend is a static build** served by host-agent from
    `<host-agent-dir>/web/build` (embedded `dev_dashboard.html` is only the
    missing-build fallback). Rebuild the frontend before deploying.
12. **Managed containers are labeled** `io.bloud.managed=true` and
    `io.bloud.app=<name>`; container names follow `apps-<name>` /
    `apps-<name>-<component>`. e2e assertions rely on these labels.
13. **A new `services/<name>` requires shipping to a machine where host-agent
    does not run.** Deploy location (not code concern) is what earns a
    directory under `services/`. SSO, orchestrator, API, and store run on the
    same box as host-agent → they stay packages under `internal/` or
    subcommands of the host-agent binary. A service that runs on a different
    machine earns its own `services/<name>/` module when it gets built.
14. **The app-SDK module stays free of host-agent internals.** Everything an app
    author compiles against lives in the top-level `pkg/` module
    (`github.com/bloud-os/bloud/pkg`): `appasset`, `appclient`, `authentik`,
    `bindings`, `bootstrap`, `configurator`, `managedfile`, `servarr`, `slug`,
    and `xmlutil`. Both `apps/` and `services/host-agent/` depend on it, and
    nothing in it may import `store`/`config`/host-agent-internal machinery: a
    token format, protocol constant, or envelope type that reaches for the store
    cannot be read by an app author without the whole runtime. `pkg/` importing
    only `pkg/` (and stdlib) is the rule, and it holds today: `pkg/appclient`,
    `pkg/managedfile`, and `pkg/slug` pull in nothing from `internal/`. This is
    the boundary the module made real in 2026-10-14; before it, `apps/go.mod`
    required the runtime module and "build the apps" meant "build against all of
    host-agent".
15. **Cross-app wiring goes through typed integration contracts.** A contract
    (`internal/catalog/contracts.go`) is the one place the vocabulary lives: the
    label a consumer declares under `integrations:`, the secret names a provider
    must publish for it, and the values it must declare. Providers offer a
    contract in their metadata (`provides: <contract>: {secrets, values}`) and
    the catalog loader rejects a declaration that does not match it. A consumer
    declares what it reads with `integrations.<contract>.requires` (a list of
    secret names, validated against the contract), and **only those are
    resolved**: declaring a contract gets an app the provider's address, never a
    credential by default. The orchestrator resolves each declared contract into
    `AppState.Integrations`, **one typed slice per contract**; the field list
    lives in `bindings.Integrations` and is the only place it is written down,
    each binding embedding `ProviderRef` (`App`, `Installed`, `Node`, `Port`,
    `BaseURL`, `LocalURL` where `BaseURL` is what the app stores and
    `LocalURL` what the configurator calls) plus that contract's payload.
    Credentials come from the
    host store (`AppSecretsProvider.SetAppSecret`); values are static metadata.
    Never add a field to a shared binding struct: a new capability is a contract
    entry, a payload type in `pkg/bindings`, and one entry in the orchestrator's
    `contractBinders` table. That table is keyed by contract name and a
    completeness test fails a payload-bearing contract with no binder and a binder
    that names no declared contract, so a forgotten wiring is a build failure and
    not a consumer that silently receives nothing. An app **never** reads or writes another app's files: not
    that app's data directory (`dataDir/<app>`), not a config file, whatever its
    format. The shared trees Bloud owns for the whole stack (`media/`,
    `downloads/`) are declared as volumes in metadata; they are not an app's
    private state. `shared-trees/<name>/` is the same mechanism for one
    directory two named apps must address by the same path (the Hermes agent's
    attachment inbox: hermes-webui writes it, the agent opens it); unlike the
    media library that tree is app state and belongs in a backup. It also
    **never** probes a provider's port to decide whether
    it is installed: `Installed` is that answer, and it is the same condition as
    the graph edge. A probe cannot separate "not installed" from "restarting",
    so keying a prune off it deletes wiring that is still wanted. The bindings
    for a contract mirror `computeAppDeps`, so they never describe a provider
    the graph does not order.

    **A contract can be served by a setting instead of an app.** `inference` and
    `transcription` accept `compatible: [{source: setting}]`: the provider is a
    row the operator fills in under Settings, with no container, no node, and no
    graph edge. `Installed` then means "the operator filled the role", and
    `ProviderRef.App` carries the record id rather than a catalog id. The edge's
    job is done by the pass: a save writes the row and submits `ReconcileIntent`,
    the pass re-runs each consumer's `PreStart` (invariant 2), and `PreStart` reads
    the binding fresh, which is what makes a credential rotation reach an app
    instead of sitting in a table. A consumer must treat "no
    binding" as "write nothing", never as "clear what the app holds": an
    operator who configured the app directly before Bloud had an opinion keeps
    it. See [`docs/features/transcription.md`](docs/features/transcription.md).

    **A contract is served on a named port, not always the UI port.** `port:` in
    metadata is the UI: the dashboard opens it and Traefik routes the app's root
    to it. An app that exposes a second surface declares it under `extraPorts:`
    (`{name, port, pathPrefix}`) and binds the offer with `provides: <contract>:
    port: <name>`. The loader rejects an offer naming a port the app does not
    declare rather than falling back to the UI port, because a fallback hands the
    consumer an address that connects, speaks the wrong protocol, and points at
    an app that did nothing wrong. An extra port is **not** a container `ports:`
    entry: that publishes to the host and therefore to the LAN. An extra port is
    reached through the routed `<prefix>` on the app's own subdomain, so it gains
    no reach it was not declared to have. `traefikgen` emits the second router
    for it (priority above the UI catch-all), and a consumer container gets the
    `host-gateway` extraHosts pin for that hostname under plain http, the same
    mechanism `IssuerExtraHost` uses, because the routed name is not a container
    name and has no DNS record of its own.

    **Dependencies are a set, not a menu.** An app declares every provider
    that can satisfy a contract under `compatible:`, Bloud wires every one of
    them that is installed (and the instance, when declared), and it never
    picks one. `required` only says whether installing the consumer also
    installs the provider's declared default; it never trims the set. There is
    no choice system and never was: the recorded `integration_config` value is
    write-only provenance, never a resolution input (the resolver, the
    dependency edges, and the developer graph all read `catalog.DeclaredProviders`).
16. **Derived installs follow configured state.** Two metadata fields mark a
    derived app: `agentRuntime: true` for Hermes, and `agentToolsFor: [catalog
    ids]` for an MCP wrapper. Each convergence pass computes the desired derived
    set from the catalog, the installed rows, and the inference condition. A
    missing app becomes a normal install intent with the derived flag. When the
    condition becomes false, the pass submits a keep-data uninstall intent. The
    install and uninstall API routes, the CLI, and the MCP tools refuse a
    derived app. The catalog hides derived apps, the installed list shows them
    in an "Automatic" group, and the developer graph still shows them.
17. **MCP writes need capability and consent.** The `pkg/mcp` tool table gives
    every `bloud-mcp` tool one tier: `read`, `change`, or `destructive`. The
    table sets the MCP annotations, the Hermes `approvals.tools` ask rules, and
    the chat approval card text. `mcp_write_enabled` is the capability; the
    Hermes approval is the consent. When `mcp_write_enabled` is off, the chat
    proxy answers `deny` for a `bloud-mcp` change or destructive tool. Hermes
    keeps full trust for `bloud-mcp`, and every other MCP server entry is
    `trust: untrusted`. No tool takes a `confirm` argument.

## host-agent HTTP API

[`docs/architecture/api.md`](docs/architecture/api.md) lists the routes, the auth
rules, and what a 200 from `GET /api/health` does and does not mean. The short
version: the API listens on port 3000, answers 503 `{"error":"starting","code":"starting"}` until the
first convergence pass ends (invariant 5), and treats loopback and
`BLOUD_TRUSTED_LOCAL_NETS` as an operator position. The same doc states the
client rule: every surface is an adapter over the same internal services, and
no client touches a raw infrastructure client.

## Adding an app

[`docs/guides/contributing-apps.md`](docs/guides/contributing-apps.md) is the
guide, and it is longer than this section on purpose. The short version:

1. `apps/<name>/metadata.yaml`. Every field is documented in
   `services/host-agent/internal/catalog/models.go`, which is the source of truth.
   Pin every image to a specific version; a rolling tag fails
   `npm run check:image-pins`.
2. `apps/<name>/icon.png`, taken from [selfh.st/icons](https://selfh.st/icons/)
   through the jsDelivr mirror and committed unchanged.
3. `apps/<name>/configurator.go`, only for what a declaration cannot say. The
   orchestrator drives a node with no configurator: it creates the declared
   containers, generates the route, and promotes the node to `RUNNING`.
4. Tests: unit tests in the app package, behavioral assertions in
   `services/host-agent/internal/e2e/` (build tag `integration`), and a user-journey
   spec in `e2e/tests/`. Test what the app's own API reports, not your config values.
5. A `metadata.yaml` alone earns a debug port forward, a validation registry entry,
   and a README row: all three are generated from the catalog. Run
   `./bloud ports --write` and `./bloud catalogdoc --write`.

Reference patterns, one per hard case: `apps/jellyfin` (LDAP, setup wizard),
`apps/authentik` (multi-container, LDAP infra), `apps/immich` (own postgres and
redis, native-oidc), `apps/paperless-ngx` (four sidecars, generated dotenv config),
`apps/vaultwarden` (built-in OIDC over a generated dotenv file), `apps/arr-mcp`
(multi-contract MCP wrapper). Each app directory carries an `INTEGRATION.md` that
records what its integration actually needs.

## Integration validation runs the real dependency-graph path

The integration tier (`./bloud validate --tier integration`) and the Go tests
in `services/host-agent/internal/e2e/` provision their runtime the same way a
real install works: deploy host-agent + catalog into the VM as a systemd user
service, install an app through the real host-agent API, let the orchestrator
converge, then run the behavioral tests inside the VM. CI runs one matrix leg
per app group (see `.github/workflows/integration.yml`), each with its own
runner and runtime, so the wall clock is the slowest group rather than the sum
of every app's install/reconcile journey.

The old `dev/compose.yml` static stack (shared postgres/redis/authentik/jellyfin)
was retired in 2026-08: it bypassed the catalog planner, the orchestrator
intent queue, and the `io.bloud.managed` container labels, so integration
tests could pass while the real install/reconcile flow was broken, and fail
for reasons the product path never hits (shared postgres vs per-app
postgres, compose service naming, no graph ordering).

`./bloud e2e lifecycle` is the full user-visible version of the same path
(install → browser journeys → service restart → reinstall → uninstall and
cleanup assertions). The Playwright suite (`e2e/tests/*.spec.ts`) remains the
mandatory regression gate for changes to install/reconcile behavior.

## Known debt

[`docs/operations/tech-debt.md`](docs/operations/tech-debt.md) is the ledger, and
[`docs/plans/tech-debt-repayment.md`](docs/plans/tech-debt-repayment.md) is the
per-slice plan for it. Closed items move to
[`docs/operations/archive/tech-debt-history.md`](docs/operations/archive/tech-debt-history.md).

The image half of the resource-lifecycle review's P1 line is closed: a
catalog-aware GC owned by the orchestrator reclaims the tagged images no
installed app declares any more (ledger item 53). The data half still has no
reclaim surface for the data a keep-data uninstall leaves behind: the uninstall
dialog offers a delete-data choice that the orchestrator honours for container
and container-less apps alike (ledger item 54 is partly closed). Read the
ledger before you add a third.

## Environment conventions (by design)

- `dev/lima.yaml` hardcodes the repo mount at `~/Projects/bloud` (Lima reads
  the yaml verbatim); adjust if the checkout lives elsewhere. The QEMU backend
  auto-detects the checkout dir; `dev/qemu.yaml` documents the spec only.
- The CLI loads a gitignored root `.env` before dispatching commands (existing
  env vars win).

## Docs map

[`docs/README.md`](docs/README.md) is the index: a "read for..." table over every
document, and the rule each section follows. [`docs/ROADMAP.md`](docs/ROADMAP.md)
indexes the designs under `docs/plans/`.
