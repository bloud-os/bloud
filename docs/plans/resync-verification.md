> Status: draft

# Plan: Cheap no-op config resync and targeted read-back verification

## Problem

The orchestrator re-runs PreStart and PostStart for every node already at
`RUNNING`, on every convergence pass. The entry point is
`runConfigurator` in
`services/host-agent/internal/engine/orchestrator/execution.go`, which calls
`runResync` when `node.ActualStatus == node.TargetStatus == RUNNING`.
`readyForConfigResync` in
`services/host-agent/internal/engine/orchestrator/levels.go` queues every
`RUNNING` node, so the cost is one PreStart and one PostStart per node per
pass, on a 60s idle floor.

The contract that makes this affordable is invariant 2: a configurator is
idempotent, and a steady-state pass is a read-only diff. The engine already
measures the cost and the restarts. `resync_cost.go` times the whole resync
and raises `ResyncCostSignal` after three consecutive passes over
`DefaultResyncCostBudget` (5s). `resync_watchdog.go` counts resync restarts
and raises `ResyncRestartSignal` after five consecutive ones, without ever
withholding a restart.

What is not enforced is the half of the contract that says the no-op path is a
*read*. The conformance harness asserts a second PreStart pass asks for no
recreate (`AssertPreStartIdempotent` in `apps/configtest/configtest.go`), but
it does not assert the second pass writes nothing. A configurator that rewrites
a file every pass and reports `NoRestart` passes today. The cost watch would
catch it only if the write is slow, and a cheap unconditional write stays
silent.

The architecture review this answers proposed a generic per-app `Verify`
interface as the inverse of each configurator. The parent rejected that as too
expensive against the existing diff path. This plan designs the cheaper shape.

## Design

The no-op path already exists and already works for most of the catalog. The
change is to lock the property in, name the edges that still write without a
read, and add a read-back only where a file write cannot prove the running
process applied it.

### The no-op rule

A config resync that finds no difference must do four things:

1. read the current state;
2. compare it to the desired state;
3. write only when the content differs;
4. request no container restart and finish inside
   `DefaultResyncCostBudget`.

The rule is not new. `managedfile.Write` in `pkg/managedfile/write.go` reads
the file first and returns `changed=false` when the bytes already match.
`configurator.WriteConfig` in `pkg/configurator/write.go` wraps that and maps
`changed` to `RestartIf`. `AppSecretsProvider.SetAppSecret` is idempotent
(`services/host-agent/internal/secrets/manager.go`). What is new is that the
rule becomes checkable, and the check catches the file-write half the current
harness cannot see.

### Reject a generic Verify interface

A per-app `Verify(ctx, state) error` method is the inverse of each
configurator: a second parallel API every app author compiles against. It runs
after `PostStart`, so it can only add cost on top of the diff, never remove it.
A node that already reads first would pay a second read pass. A node that
writes unconditionally would still write unconditionally before `Verify` runs,
so `Verify` does not fix the thing it was invented to fix.

The Authentik history is the proof. The 15.6s no-op was fixed by making the
existing `PostStart` a read: read first, write on a mismatch, memoize the one
value that has no read endpoint. That work is recorded in
`apps/authentik/integration.md`. A `Verify` interface would have run after
those 15.6s of writes and added more reads on top. The cheap answer is one
phase made read-first, plus a read-back only where the app's own live state is
the only witness. See the shortlist below.

### How the rule is checked

Three checks, none of them a full VM run for the classification:

- **Harness.** Add `AssertPreStartLeavesTreeUnchanged` to
  `apps/configtest/configtest.go` and run it from `Run`. It runs PreStart once,
  records a manifest of the data directory (path, content hash, mode), runs it
  again, and asserts the manifest is equal. This catches an unconditional
  write even when `RestartNeeded` is false. It is offline and runs in the
  existing `TestConformance` table, so every one of the 36 user-app nodes in
  `apps/registry.go` `NodeNames` is held to it.
- **Budget.** The cost watch stays the runtime measure, because a no-op cost is
  a property of the live app and its provider, not of a test binary. The
  unit-level proxy is the harness assertion above plus the existing
  `TestResync_NoChangeLeavesContainerAlone` in
  `services/host-agent/internal/engine/orchestrator/resync_test.go`, which
  already asserts a no-change pass performs no `Ensure` and no `Remove`.
- **Classification.** The table below names each node's no-op mode. A later
  change can move that table into a generated doc or a per-app
  `INTEGRATION.md`, but the plan does not require a generated artifact now.

### Read-back shortlist

Read-back verification is justified only where a file write cannot prove the
running process applied it. The four apps below already do it. The plan names
them as the model and locks them in; it does not add a read-back to every node.

| App | Edge | Read-back | Expected cost |
|---|---|---|---|
| qBittorrent | `queueing_enabled` | `readQueueingEnabled` reads, `applyQueueingEnabled` writes on mismatch, then reads again | two GETs, sub-second |
| Authentik | blueprint apply | compare the sha512 Authentik records as applied against the file, restart the worker on a stale mount, wait for the apply | one hash compare plus a restart only on change |
| Home Assistant | reverse-proxy trust | `ensureReverseProxy` patches on disk only on change, then `waitForProxyTrust` probes the running process | one patch on change plus one probe |
| Paperless-ngx | OIDC sign-in | `waitProviderAdvertised` and `probeProviderLogin` prove the sign-in page advertises the provider | two reads |

Two more are read-first without a read-back and are already correct:

- **Servarr** (`radarr`, `sonarr`, `lidarr`, `prowlarr`): `EnsureExternalAuth`
  in `pkg/servarr/config.go` compares values, not bytes, and writes only on a
  mismatch; `PostStart` then reads the app's own API to confirm the app loaded
  external auth.
- **Navidrome** user sync: lists both user sets and creates only the missing
  accounts.

File diff is sufficient for the env-file and config-file apps, where the file
is read at boot and the recreate on change is the verification:
Vaultwarden, Affine, Coder, Forgejo, Penpot, Tuwunel, Hermes and
`hermes-webui`, and the MCP wrappers (`arr-mcp`, `immich-mcp`, `ha-mcp`,
`navidrome-mcp`, `dav-mcp`). Radicale's config and `sharing.csv` are read only
at startup, so the restart is the verification. Immich's config file replaces
the app's own config and closes its write API, so there is no cheap API read;
the recreate is the verification.

The one genuine write-without-read left is Authentik's three service-account
passwords (`ensureServiceAccounts` in `apps/authentik/server_configurator.go`).
Authentik exposes no endpoint that answers "does this account already hold that
password", so the diff is a write and each one costs a server-side hash. That
is ledger item 51 and phase 3 below.

### Node no-op classification

Each node has one no-op mode:

- **read-first**: the configurator reads the app or a saved witness, and it
  writes only when the value differs.
- **file-diff-sufficient**: the configurator writes a boot-read config file
  through `managedfile`, and the recreate is the verification.
- **write-without-read**: the configurator writes an app-side value with no
  read before the write.

| Node | Mode | What the no-op pass reads |
|---|---|---|
| `apps-affine` | file-diff-sufficient | compares `config.json` bytes |
| `apps-affine-mcp` | file-diff-sufficient | compares config file bytes through `mcpwrapper` |
| `apps-arr-mcp` | file-diff-sufficient | compares rendered config bytes |
| `apps-cinny` | file-diff-sufficient | compares `config.json` bytes |
| `apps-coder` | file-diff-sufficient | compares env file bytes |
| `apps-dav-mcp` | file-diff-sufficient | compares env file bytes through `mcpwrapper` |
| `apps-forgejo` | file-diff-sufficient | compares rendered config bytes |
| `apps-ha-mcp` | file-diff-sufficient | compares env file bytes |
| `apps-ha-mcp-gate` | file-diff-sufficient | compares nginx config bytes through `mcpwrapper` |
| `apps-hermes` | file-diff-sufficient | compares config file bytes |
| `apps-hermes-webui` | file-diff-sufficient | compares env file bytes |
| `apps-hindsight` | file-diff-sufficient | compares env file bytes |
| `apps-hindsight-gate` | file-diff-sufficient | compares nginx config bytes |
| `apps-homeassistant` | read-first | patches proxy trust on change and probes the running process |
| `apps-immich-mcp` | file-diff-sufficient | compares env file bytes |
| `apps-immich-mcp-gate` | file-diff-sufficient | compares nginx config bytes |
| `apps-immich-server` | file-diff-sufficient | compares config file bytes; the recreate is the verification |
| `apps-jellyfin` | read-first | compares `network.xml`, library lists, and LDAP config before a write |
| `apps-lidarr` | read-first | compares external auth values and reads back the app API |
| `apps-tuwunel` | file-diff-sufficient | compares config file bytes |
| `apps-navidrome` | read-first | lists users and creates only missing accounts |
| `apps-navidrome-mcp` | file-diff-sufficient | compares env file bytes through `mcpwrapper` |
| `apps-paperless-ngx` | read-first | compares config file bytes and verifies OIDC sign-in through the app |
| `apps-penpot-backend` | file-diff-sufficient | compares env file bytes |
| `apps-penpot-frontend` | file-diff-sufficient | compares env file bytes |
| `apps-podly` | read-first | compares env file bytes and reads digest witnesses before an API write |
| `apps-prowlarr` | read-first | compares external auth values and reads back the app API |
| `apps-qbittorrent` | read-first | compares conf keys and reads `queueing_enabled` through the API |
| `apps-radarr` | read-first | compares external auth values and reads back the app API |
| `apps-radicale` | file-diff-sufficient | compares config and `sharing.csv` bytes; the restart is the verification |
| `apps-radicale-pimsync` | file-diff-sufficient | compares config bytes; the restart is the verification |
| `apps-seerr` | read-first | reads API initialization state and existing DVR entries before a write |
| `apps-sonarr` | read-first | compares external auth values and reads back the app API |
| `apps-terminus` | file-diff-sufficient | compares env file bytes and the env stamp |
| `apps-terminus-worker` | file-diff-sufficient | compares env file bytes and the env stamp |
| `apps-vaultwarden` | file-diff-sufficient | compares env file bytes |

No node in `NodeNames()` uses `write-without-read`. The one write-without-read
edge is Authentik's service-account passwords, a system node outside
`NodeNames()`, as phase 3 describes.

### Reporting a read-back

A configurator that reads the live app back declares the contracts its
PostStart confirms. The declaration is an optional interface in
`pkg/configurator`:

```go
type ReadBacks interface {
	ReadBacks() []string
}
```

It returns contract names, for example `sso` for Paperless-ngx. It is a
declaration, not a second phase: it runs no code and adds no call. The
orchestrator reads it after a successful PostStart, writes `verified_at`, and
clears `verify_mismatch` on the matching `integration_revisions` rows (migration
19, `docs/plans/edge-revisions.md`). A PostStart error writes `last_error` and
leaves `verified_at` alone. A node that does not implement the interface never
sets `verified_at`, so its edges read `unknown` in
`docs/plans/edge-status.md`. That is the honest answer: nothing read them back.

### Drift semantics

The resync detects three kinds of drift today:

- managed-file drift: bytes differ from the rendered desired file, so the
  configurator rewrites and reports a recreate;
- binding drift: a provider installed, removed, or rotated since the last pass,
  which PreStart re-renders from a fresh `AppState`;
- app-side drift the configurator chooses to read: Servarr external auth,
  qBittorrent `queueing_enabled`, Home Assistant proxy trust, Paperless OIDC.

It cannot see app state no configurator reads, such as a setting changed in an
app UI that Bloud does not own, or Authentik's password state, which has no
read endpoint. The watchers already publish the two failure modes the resync
path can create: `ResyncRestartSignals` for a recreate loop and
`ResyncCostSignals` for a slow no-op.

A no-op resync still must restart a container when PreStart reports a change
the running container cannot pick up. That is invariant 2, and the cases are
the startup-only reads: Radicale `sharing.csv`, Servarr `config.xml`, and the
env files read at boot. The restart watchdog stays intact because it observes
and never withholds, and a converged pass still clears it (`runResync` calls
`clearResyncWatch` before `runResyncPostStart`).

### New observable

Phase 1 adds no new status field or event. The existing `ResyncCostSignal` and
`ResyncRestartSignal` already surface on the developer status and already carry
the node identity. If a later phase wants to surface the classification, it
must reuse the same `graph.Node.ID` key that `ResyncCostSignal.Node` already
carries.

The companion plans key an edge on `(consumer, contract, provider)`. The node
ID this plan records names the consumer's node. The reporting interface above
supplies the contract name, and the orchestrator joins the two to find the
revision row. Nothing here adds a second identity.

## Seams

- `services/host-agent/internal/engine/orchestrator/execution.go`:
  `runResync`, `runResyncPreStart`, `runResyncRestart`, `runResyncPostStart`.
  This is the path the rule governs.
- `services/host-agent/internal/engine/orchestrator/levels.go`:
  `readyForConfigResync`. It queues every `RUNNING` node and holds the cost
  argument.
- `services/host-agent/internal/engine/orchestrator/resync_cost.go` and
  `resync_watchdog.go`: the two watches. Neither changes in phase 1.
- `pkg/managedfile/write.go` and `pkg/configurator/write.go`: the read-first
  primitives every PreStart should use.
- `apps/configtest/configtest.go`: the conformance harness that gains the new
  assertion.
- `apps/authentik/server_configurator.go`: the one write-without-read edge
  (phase 3).

## Phases

### Phase 1: harness assertion for the no-op file path

Add `AssertPreStartLeavesTreeUnchanged` to `apps/configtest/configtest.go` and
call it from `Run`. It runs PreStart twice against the same data directory and
asserts the directory manifest is unchanged after the second pass.

Validation: `go test ./...` under `apps/` runs `TestConformance` over all 36
nodes. The new assertion passes for the current catalog because every PreStart
already routes file writes through `managedfile`. The one exception, Immich's
`ensureMountMarkers`, uses `os.WriteFile` guarded by `os.Stat`, so its second
pass writes nothing and the assertion still passes.

### Phase 2: classification record

The classification table above records the no-op mode of each node in
`NodeNames()`: read-first, file-diff-sufficient, or write-without-read. The
classification is the artifact, not a new test. `TestConformanceTableIsComplete`
already guarantees every node is covered.

### Phase 3: a witness for the one write-without-read

Authentik's service-account passwords have no read endpoint. Add a witness:
store a hash of the last-written password and skip the `set_password` when the
witness matches. This is the read-back substitute for the missing endpoint and
removes the three server-side hashes from the steady-state pass. It closes
ledger item 51.

Validation: a unit test on `ensureServiceAccounts` that a second pass with a
matching witness makes no `set_password` call.

### Phase 4: budget regression on the test runtime

Add an orchestrator test that a second resync pass over a read-first
configurator performs no `Ensure`, no `Remove`, and no restart, and stays
inside a tight budget. `TestResync_NoChangeLeavesContainerAlone` already
covers the first three; add the budget assertion so a regression that makes the
no-op expensive fails the unit tier instead of waiting for the runtime watch.

## Tests and observables

- `apps/configtest/configtest.go`: `AssertPreStartLeavesTreeUnchanged`
  (new). It proves the classification without a VM run.
- `apps/conformance_test.go`: `TestConformance` runs the new assertion over
  all 36 nodes (existing table, no new rows needed).
- `apps/configtest/waitbudget_test.go`: unchanged; it already pins declared
  waits under `configurator.PhaseBudget`.
- `services/host-agent/internal/engine/orchestrator/resync_test.go`:
  `TestResync_NoChangeLeavesContainerAlone` (existing) and the new budget
  regression in phase 4.
- Runtime observables: `ResyncCostSignals` and `ResyncRestartSignals` stay the
  signal a slow no-op or a recreate loop raises. The cost watch is the proof
  the no-op path is cheap on a live instance.

## Non-goals

- No new per-app `Verify` interface.
- No polling outside the convergence pass.
- No change to the reconcile timer or `BLOUD_RECONCILE_INTERVAL`.
- No read-back added to every app; only the shortlist above.

## Open decisions for the maintainer

1. **Should the classification table become a generated artifact?**
   Recommendation: keep it in this plan for now. A generated table costs a
   `./bloud` subcommand and a registry entry. The table is small and changes
   only when an app is added.
2. **Should `AssertPreStartLeavesTreeUnchanged` also assert no `SetAppSecret`
   store write on the second pass?**
   Recommendation: no. `SetAppSecret` is idempotent and already tested
   (`services/host-agent/internal/secrets/published_test.go`). A store write of
   an unchanged value costs less than a file write and is not the drift this
   plan targets.
3. **Is the Authentik witness (phase 3) worth the hash file?**
   Recommendation: yes, but only if the measured remaining cost still crosses
   the budget on a busy box. The current 2.18s to 2.30s sits under the 5s
   budget, so phase 3 is a cost reduction, not a correctness fix. It can land
   separately.

## What was not verified

- The line numbers in this plan cite functions and files; I did not pin every
  one to a line because the tree may move after this is written.
- The exact wall clock of each read-back edge on a live instance. The costs in
  the shortlist are estimates from the read pattern, not measurements.
- Whether any configurator not in `NodeNames` (system apps beyond Authentik)
  writes a file unconditionally. Traefik has no configurator; Authentik is the
  one system configurator this plan inspects.
