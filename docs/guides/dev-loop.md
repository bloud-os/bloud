# The dev loop

> Moved from [`../../AGENTS.md`](../../AGENTS.md). [`../guides/validation.md`](validation.md) covers what to run after a change, and [`browser-harness.md`](browser-harness.md) covers looking at the result.

Opt-in development switches are environment variables named `BLOUD_DEV_<APP>_...`;
the CLI forwards the ones listed in `devPassthroughEnv` (`cli/devenv.go`) to the
host-agent on every backend, and each is off unless set. Today there is one:
`BLOUD_DEV_VAULTWARDEN_ALLOW_HTTP=1 ./bloud dev` lets the Vaultwarden web vault
work over Bloud's plain HTTP (it refuses any non-`https://` server otherwise;
localhost names only, see `apps/vaultwarden/INTEGRATION.md`).

`./bloud dev` is the hot-reload loop on the native backend: it builds host-agent
(`CGO_ENABLED=0 GOOS=linux`), starts a vite dev server for the dashboard, and
restarts only the host-agent process when a watched file changes. Containers are
never touched by a reload, so the next reconciliation simply runs against the
new binary. The frontend hot-reloads through vite; the browser stays on the
Traefik origin, which is what keeps the OIDC round trip real.

The HMR WebSocket is the one part of the dashboard that does not go through the
host-agent proxy. Vite's client reloads the page whenever its HMR socket drops,
so a socket that rides that proxy reloads the page on every backend reload and
discards the store the frontend kernel works to keep alive across a hot swap.
Instead vite puts the socket on its own path (`server.hmr.path`, `bloud-hmr`),
and the loop writes `dev-vite.yml` into Traefik's dynamic directory
(`cli/dev_vite_route.go`): a `PathPrefix` router with `passHostHeader: false`
that sends that path to `127.0.0.1:5173`. Traefik runs on the host network and
outlives the host-agent restarts, so the socket survives one and the open page
keeps its state. The browser needs no port beyond the public one. Module requests
still ride the host-agent proxy, so the origin and the OIDC round trip do not
change, and a restart costs at most one failed fetch that the next save repeats.
The file is dev-only, it is its own file in that directory, and the loop deletes
it on exit; `apps-routes.yml` stays the only product routing artifact.

Killing the dev loop takes the dev servers with it. Each child (vite and
host-agent) starts in its own process group and the loop signals the group, not
just the direct child: `npm run dev` runs a shell that runs vite, and npm
exits on `SIGTERM` without forwarding it, so a signal sent only to the child
leaked the `node` process holding 5173 and the next run could not bind it. A second
`Ctrl-C` (or a second `SIGTERM`) forces both groups down with `SIGKILL`
instead of waiting out the grace period. Containers are still left alone:
stopping the dev loop never stops an app.

Watched: `services/host-agent/**/*.go` (except `_test.go`) and
`apps/**/{*.go,metadata.yaml}`. A failed build leaves the running host-agent
alone, so a typo never takes the dashboard down.

Two dev-only switches make the reload fast, both set by `./bloud dev` and both
documented at their definition:

- `BLOUD_DEV_VITE_URL` (host-agent) proxies the dashboard to vite instead of
  the static build. See `internal/api/dev_vite_proxy.go`.
- `BLOUD_DEV_FAST_GATE` (host-agent) opens the API as soon as the system
  containers are already running, with the first convergence pass finishing in
  the background. This is a deliberate, opt-in relaxation of invariant 5 for
  the reload case only. See `cmd/host-agent/dev_gate.go`.

`BLOUD_DEV_VITE_POLLING=1` is a third, and it reaches vite rather than
host-agent. It turns on chokidar polling for a filesystem where inotify does not
report writes, for example a mounted directory in a VM. It is off by default
because polling costs about half a second per frontend edit, and the hot-reload
loop only runs on the native backend, where the checkout is a local directory.

Measured on a warm native stack: a backend reload is about 3s to a live API
(1-2s incremental build plus a process restart), against ~160s for a cold
start. The frontend reload is vite's own HMR: about 40ms from a save to the
update on a local filesystem, and about 500ms with polling on.

`--no-watch` runs the old one-shot loop: build, deploy, run in the foreground.
Hot reload is wired for the native backend only; on Lima and QEMU `./bloud dev`
says so and falls back to the one-shot loop, because the same loop over SSH
needs remote process supervision and a file copy per reload.

A cold start still takes a minute or more: the host-agent brings every installed
app up (first convergence pass) before it reports ready. Port 3000 is open from
the start but serves a loading page (and `503 {"error":"starting","code":"starting"}` for `/api`,
also through Traefik on :8080) until that pass ends (invariant 5). `./bloud dev`
shows a quiet console (see "Dev console output") and the terminal then stays in
the foreground by design.

## Dev console output

`./bloud dev` streams four producers into one terminal: the CLI's own
orchestration, the Go build, the dashboard's vite dev server, and the
host-agent's structured log (300+ call sites, one JSON object per line).
Piping all of it through unreadable is the whole problem, so the console
carries decisions and the log file carries evidence (`cli/dev_output.go`):

- Bring-up is one aligned line per step with its duration, then the ready
  line with the UI URL.
- A reload is **one line**: trigger, build time, and the fact that no
  container was disturbed. A failed build prints its compiler output as an
  indented tail and leaves the running host-agent up.
- Every raw byte from every subprocess is mirrored to
  `.bloud/logs/dev.log` (rotated to a single `.1` past 5 MB), whose path is
  printed once at bring-up.
- The quiet console still surfaces the host-agent's `WARN`/`ERROR` records,
  vite's error lines, and the cause of any full page reload vite reports, all
  reformatted as `HH:MM:SS  LEVEL  msg  k=v`. A reload is on that list because
  it is the failure a developer feels as lost dashboard state, and vite prints
  the trigger on a line of its own.
- `--verbose` / `-v` / `BLOUD_DEV_VERBOSE=1` streams the raw output too.
- Colors are off when stdout is not a TTY (`NO_COLOR` and `TERM=dumb`
  respected), so a redirected console stays plain text.

While the CLI is *deliberately* stopping the host-agent, its stream is muted
on the console (`devConsole.SuppressAgentLog`). Tearing the process down out
from under its own orchestrator produces a burst of "database is closed"
warnings on every reload; they stay in the log. Warnings from a host-agent
that is actually running, including one that fails to come back up, still
show.

VM data lives in `/var/tmp/bloud-dev-runtime` (Lima), `/var/tmp/bloud-qemu-runtime`
(QEMU), or `/var/tmp/bloud-native-runtime` (native): `<dir>/host-agent` (binary +
`web/build`), `<dir>/data` (BLOUD_DATA_DIR: SQLite `bloud.db`, `secrets.json`,
and `apps/<app>/` holding every app's private tree). The catalog is a different
directory that happens to share the name: the apps dir points at the repo's
