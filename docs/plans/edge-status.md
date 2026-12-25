> Status: draft

# Plan: Per-edge status with age

## Problem

The API and the dashboard report integration edges as bare arrows. The only
state an edge has is its label. An operator can see that Jellyfin consumes an
`sso` contract from Authentik, but not whether that wiring works, whether it is
behind a pending change, or how long ago Bloud last confirmed it.

All the state Bloud holds today is container-level. Two shapes exist:

- The app row carries `AppStatus` (`services/host-agent/internal/store/status.go`):
  exactly `installing`, `uninstalling`, `running`, `error`, `stopped`.
- Each graph node carries a lifecycle phase
  (`services/host-agent/internal/engine/orchestrator/status.go`, `phaseForStatus`):
  `queued`, `configuring`, `starting`, `finalizing`, `running`, `failed`.

Neither answers the question an edge asks. An app can be `running` while one of
its integration edges is wrong. The resync path shows why
(`services/host-agent/internal/engine/orchestrator/execution.go`, `runResyncPostStart`):
a failed PostStart on an already-running node records a failed operation but
leaves the node `running`. The container still serves. The wiring is stale, and
nothing surfaces it.

The architecture review asked for two things the current model does not provide:

1. A per-edge status with a timestamp.
2. An honest `unknown` state instead of a claim of verification.

## Edge primitive

An edge is one tuple: `(consumer, contract, provider-instance)`. The consumer is
a catalog app. The contract is the label under `integrations:` in the consumer's
metadata. The provider-instance is the thing that fills the contract: a local
app, a remote app record, or a setting record.

This plan assumes a companion plan, `docs/plans/edge-revisions.md`, designs a
durable revision row for that tuple. The assumption is stated here so the two
plans compose. The row must carry at least:

- `desired_revision`: a content hash of the binding the resolver computed.
- `applied_revision`: the hash the configurator last wrote successfully.
- `applied_at`: when the apply succeeded.
- `verified_at`: when a read-back last confirmed the applied value. Empty when
  no verification path exists for this edge.
- `last_error`: the error from the last apply or verification, empty on success.

The orchestrator is the only writer of that row, per invariant 1.

This plan does not design that row. It designs a read model over it. The read
model writes nothing. Status is a pure function of the row and the current time,
so no status-specific store exists and no status-specific write is added.

## State vocabulary

The read model reports one of five states. The set is small on purpose: each word
answers one operator question.

| State | Meaning |
|---|---|
| `verified` | The applied revision equals the desired revision, and a read-back confirmed it within the cutoff. |
| `stale` | The desired revision differs from the applied revision. A change is pending. |
| `drifted` | The applied revision equals the desired revision, but a read-back reported a mismatch. |
| `failed` | The last apply or verification attempt for this edge errored. |
| `unknown` | No successful apply exists, or the last confirmation is older than the cutoff. |

The computation is a fixed priority order, worst first:

1. `failed`: `last_error` is set.
2. `drifted`: the verification reported a mismatch.
3. `stale`: `desired_revision != applied_revision`.
4. `unknown`: no `applied_at`, or `verified_at` is absent and the apply is past
   the cutoff.
5. `verified`: everything else, and `verified_at` is within the cutoff.

### Why no `current` state

The brief considered `current` as the good state. This plan rejects it. `current`
says "the desired config is written", which is a claim of correctness with no
read-back behind it. The review asked for exactly the opposite: an honest
`unknown` rather than a claim of verification.

The useful fact "applied but not read back" is carried by the two timestamps,
not by a sixth word. `unknown` with an `applied_at` reads "applied 3 minutes
ago, not verified". That is the honest sentence, and it needs no extra state.

### Why `failed` is kept

A `failed` edge is not the same as a `failed` node. A node can be `running`
while one edge's PostStart apply failed (the resync path above). The node status
answers "is the container up". The edge status answers "is this wiring right".
Both can disagree, so `failed` is a per-edge fact and stays.

### Verification

`verified` is only reported when a read-back happened and succeeded within the
cutoff. The code must never report `verified` when nothing was read back. An
edge with no configurator and no verification path has no `verified_at` and can
never be `verified` or `drifted`. It stays `unknown`, with `applied_at` showing
what is known.

A read-back that reports a mismatch is `drifted`, not `failed`. The apply
succeeded; the outside world then disagreed. The two are different failures and
different fixes.

## Age

Two timestamps measure two different things:

- `applied_at` measures apply freshness. It is when the configurator last wrote
  the desired revision successfully (PreStart and PostStart both succeeded).
- `verified_at` measures verification freshness. It is when a read-back last
  confirmed the applied value.

Both live on the revision row. They are not duplicated in any other table, so
there is one source of truth and no second copy to drift.

The UI can then say "applied 3 minutes ago, last verified 2 days ago". This
distinction is worth the extra field. `verified` alone cannot tell an operator
"applied long ago, never checked" from "applied and checked long ago". The age
stamp is the whole point of the change, and the two stamps are what make it
honest.

### Cutoff

One cutoff governs `unknown`: `DefaultVerificationCutoff`. An edge whose
`verified_at` is older than the cutoff reads `unknown`, not `verified`. The
default is five times `BLOUD_RECONCILE_INTERVAL` (default 300 seconds). A
healthy instance re-verifies within a few passes, so it never ages out. A dead
loop or a failed verification ages to `unknown` quickly.

An edge with no verification path has no `verified_at`, so it reads `unknown`
the whole time. That is correct: it was never confirmed.

## Where it is exposed

Three surfaces, all derived from the same read:

### The graph API

`GET /api/system/developer` returns `developerGraph` with `graphEdge` values
(`services/host-agent/internal/api/system_developer.go`). Each `graphEdge` today
carries `source`, `target`, and `label`. This plan adds three optional fields:

- `state`: one of the five words above.
- `appliedAt`: the apply timestamp.
- `verifiedAt`: the verification timestamp, empty when none.

The backend computes the state where it builds the edge. `buildGraphEdges`
already holds the consumer and the contract for each edge; the provider node is
the edge target (or source, for a reversed `proxy` edge). The state is computed
from the revision row before the `proxy` edge is reversed, so the reversal never
changes which edge the state names.

### The developer status snapshot

`OrchestratorStatus`
(`services/host-agent/internal/engine/orchestrator/orchestrator.go`) stays about
the reconciler, not about edges. No per-edge list is added there. A rolled-up
count of `stale` and `failed` edges may come later if the dashboard needs a
summary; phase 1 does not add it.

### The UI wording

The developer page draws edges through
`services/host-agent/web/src/lib/timeline/graphRows.ts` (`buildEdges`) and the
generated `graphEdge` type. The state and age render beside the contract label
where one is shown. The wording per state:

- `verified` with `verifiedAt`: "verified 2 days ago".
- `unknown` with `appliedAt`: "applied 3 minutes ago, not verified".
- `unknown` without `appliedAt`: "not confirmed".
- `stale`: "change pending", with `appliedAt`.
- `drifted`: "does not match", with `verifiedAt`.
- `failed`: "failed", with the `last_error` reason.

`proxy` and empty (within-app `dependsOn`) edges draw no label today
(`services/host-agent/web/src/lib/graph/edgeKinds.ts`, `showsLabel`), so they
draw no state either. The state renders only where a contract name renders.

## Seams

- **State computation.** A new pure function in
  `services/host-agent/internal/engine/orchestrator/` (for example
  `edge_status.go`): `computeEdgeState(desired, applied string, appliedAt,
  verifiedAt time.Time, verifyMismatch bool, lastErr string, now time.Time,
  cutoff time.Duration) EdgeState`. It is pure and unit-tested alone. It needs
  no orchestrator, no store, and no network.
- **Revision store read.** The `systemModule`
  (`services/host-agent/internal/api/system_developer.go`) gains a reference to
  the revision store the companion plan adds, behind a narrow interface
  (`EdgeRevisionStoreInterface`). `buildGraphEdges` reads one row per edge and
  calls `computeEdgeState`.
- **Schema.** No migration belongs to this plan. The revision row is
  `integration_revisions` in migration 18 (`docs/plans/edge-revisions.md`).
  This plan reads its `desired`, `applied`, `applied_at`, `verified_at`,
  `verify_mismatch`, and `last_error` columns. This plan adds no table and no
  column.
- **API shape.** `graphEdge` gains `state`, `appliedAt`, and `verifiedAt`. The
  generated frontend type (`services/host-agent/web/src/lib/clients/generated/types.ts`)
  follows the OpenAPI manifest (`services/host-agent/internal/api/manifest.go`).
- **Resolver.** No change. `buildIntegrations`
  (`services/host-agent/internal/engine/orchestrator/integrations.go`) already
  computes the binding every pass. The revision row records its hash. This plan
  reads the hash; it does not recompute the binding.

## Phases

Each phase lands on its own and is validated before the next.

### Phase 1: the pure state function

Add `edge_status.go` with `computeEdgeState` and the `EdgeState` string type
with the five closed values, like `store.AppStatus`
(`services/host-agent/internal/store/status.go`). No wiring. No behavior change.

**Tests.** A table test over every priority transition: each state, each edge
case (no `applied_at`, past cutoff, mismatch with and without `last_error`).
A closed-set test that fails on a sixth word, mirroring
`TestAppStatusClosedSet` (`services/host-agent/internal/store/status_test.go`).

**Observable.** `go test` on the orchestrator package passes.

### Phase 2: expose the state on the graph API

Add the revision store read to `systemModule`, and emit `state`, `appliedAt`,
and `verifiedAt` on `graphEdge`. This phase depends on the revision row and
store from the companion plan. Until then it returns `unknown` for every edge,
which is the honest answer when no row exists.

**Tests.** A handler test (`system_developer_test.go`) asserts an edge with a
seeded revision row decodes with the right `state` and timestamps. A test
asserts an edge with no row reads `unknown`, never `verified`.

**Observable.** `curl /api/system/developer` shows the three fields per edge.

### Phase 3: render the wording

Update `buildEdges` and the generated type so a shown contract label also shows
its state and age. Reuse the existing label style. Add no new palette color; a
state word reuses the failure styling already on `ContainerNode.svelte`.

**Tests.** A unit test on the wording function (word plus age to a sentence).
A browser harness check asserts one installed app's edge renders "verified" or
"not verified" with an age, both color schemes.

**Observable.** `node harness/bin/browser.mjs run <check>` over the developer
page.

## Non-goals

- **No alerting.** An old or stale edge renders in the graph. Nothing pages.
- **No history timeline.** The age stamp is a point-in-time read, not a series.
  A history of edge transitions is deferred.
- **No rewrite of container or node status.** `AppStatus` and the node phases
  stay as they are. The edge state is a new, separate read.
- **No per-edge store or write.** Status is derived, so nothing persists it.

## Open decisions for the maintainer

1. **The verification cutoff value.** This plan recommends
   `DefaultVerificationCutoff = 5 * BLOUD_RECONCILE_INTERVAL` (default 300
   seconds). The exact value depends on how often the resync-verification
   companion plan runs read-backs. Recommend accepting 300 seconds and tuning
   after that plan lands.
2. **Whether `drifted` is worth its own word.** This plan keeps it, because a
   mismatch after a successful apply is a different failure from a pending
   change. Recommend keeping it.
3. **Whether the rolled-up edge count belongs on `OrchestratorStatus`.** This
   plan leaves it out in phase 1. Recommend adding it only if a dashboard view
   asks for a summary.

## What was not verified

- The revision row shape was reconciled with `docs/plans/edge-revisions.md`
  after this plan was written. The columns are `desired`, `applied`,
  `applied_at`, `verified_at`, `verify_mismatch`, and `last_error`.
- The read-back signal a configurator reports. `PreStartResult`
  (`pkg/configurator/interface.go`) carries `RestartNeeded` and `Reason`, not a
  verification result. `docs/plans/resync-verification.md` designs the
  reporting path (a `ReadBacks` capability interface that the orchestrator
  reads after a successful PostStart). Until that path lands, `verified_at`
  stays empty and every edge reads `unknown`.
- The rendered wording in a browser. This is a design document, not a running
  change, so no browser check was run.
