> Status: draft

# Plan: Integration edge revisions and invalidation tracking

## Problem

A convergence pass re-runs the config phases for every running node, every
time. `readyForConfigResync` (`services/host-agent/internal/engine/orchestrator/levels.go`)
returns `true` for every node already at `RUNNING`, except when a direct
dependency is in `ERROR`. `runResync`
(`services/host-agent/internal/engine/orchestrator/execution.go`) then runs
`PreStart` and `PostStart` again and recreates the container only when
`PreStart` reports `RestartNeeded`.

That is the diff against the outside world, and invariant 2 keeps it on
purpose: a configurator reads live state the engine never sees. The cost is one
`PreStart` and one `PostStart` per running app per pass. The resync cost watch
(`resync_cost.go`) exists because one of those no-op passes once cost 15.6
seconds, and the fix was to make the no-op a read, never to skip the diff.

The missing piece is the other half of that bargain: the engine cannot say
which edges are stale or why. It re-runs every edge because it does not know
which one moved. `docs/specs/spec.md` lists the gap under "Not yet
implemented" as "Durable desired-and-observed integration revisions with
invalidation tracking". This plan designs that piece.

The closest existing precedent is the address. `reconcileProvisionedAddress`
and `recordProvisionedAddress` (`pipeline_sso.go`) compare the address the
identity provider was last provisioned with against the current one, and record
the new one only after every node that holds it reports `RUNNING`. A failed
re-provision leaves the diff open. That is the durable desired-and-observed
shape this plan generalizes from one setting to every edge.

## The edge primitive

The four plans in this directory share one edge primitive. This plan owns the
invalidation half. It states the shape here so the other three compose.

An edge is one tuple of three strings:

```text
(consumer, contract, provider)
```

`consumer` is the consuming catalog id. `contract` is the contract name.
`provider` is the provider identity: the catalog id of a local app, the catalog
id of a remote app, the record id of a setting record, or the reserved
`setting` value for the bare instance. `ProviderRef.App`
(`pkg/bindings/bindings.go`) already carries that identity, and the existing
XOR rule makes it unique within each kind.

An edge carries a desired hash and an applied hash. The desired hash is a
SHA-256 of the resolved inputs the configurator reads for that edge. The
applied hash is the desired hash that last landed. The row is stale when the
two differ. The applied hash is the single source of "did this edge's desired
state actually land".

This plan decides invalidation: which edges are stale and why. It does not
detect drift in what the app already holds. The companion
`resync-verification.md` owns that read-back. Until that read-back exists, the
skip below stays off and only the record lands.

## Decision 1: edge identity is per provider instance

An edge is `(consumer, contract, provider)`, not `(consumer, contract)`.

Invariant 15 makes a contract a set of installed compatible providers, and each
provider gets its own binding and its own published secret. A rotation of
Sonarr's `pvr` key must invalidate the Sonarr edge and not the Radarr edge. A
`(consumer, contract)` key cannot say that. It would also delete both edges
when one provider is uninstalled.

What happens per event:

- A provider is installed. The resolved set gains one provider. The edge row
  already exists for a declared but not installed provider, so its desired hash
  changes from the `Installed: false` form to the `Installed: true` form with a
  published secret. The node becomes stale.
- A provider is uninstalled. The row stays until the pass reconciles the row
  set, then it is deleted. The consumer re-runs to prune the entry it wrote.
- A provider is updated. Its catalog metadata or published value changes. The
  desired hash changes. The node becomes stale.

`buildIntegrations` (`integrations.go`) binds declared providers even when they
are not installed, so a consumer can prune. The revision row set matches that:
one row per declared provider of every declared contract of every installed
consumer, whether or not the provider is installed.

## Decision 2: desired hash inputs and where it is computed

The desired hash is computed in the orchestrator, from the same resolution the
configurator receives. It is not a second resolution. The helper lives in a new
file `services/host-agent/internal/engine/orchestrator/revisions.go`, and it
reads the bindings `buildIntegrations` already produced.

The inputs for one edge are:

- the contract name;
- the consumer's declared `requires` list, sorted;
- the provider ref: `Kind`, `App`, `Installed`, `Node`, `Port`, `BaseURL`,
  `LocalURL`;
- the resolved payload for that contract: the published secret values (from
  `publishedSecret`) and the non-secret values (from `contractValue`), for the
  fields that contract actually carries.

The edge hash is a SHA-256 of a canonical serialization of those inputs. The
serialization uses fixed field order and sorted map keys, so the same inputs
always hash the same. Secret values enter the hash, never the row: the hash is
a one-way commitment, and the plain secret never leaves the secrets manager.

The `inference` contract is special. `resolveInference` returns one binding, so
the inference edge key is the identity of the winning provider (gateway app,
setting record, or promoted `modelSource`). A change of winner changes the
provider key, so the old row is deleted and a new one is written.

Non-edge inputs are folded into a node bootstrap hash, stored per node:

- the SSO output the app receives (`LDAP` or `OIDC`);
- the effective app config (`loadAppConfig` and `BuildAppConfig` in
  `app_config.go`);
- the current public URL (`hosts.Get().PrimaryBaseURL()`).

The bootstrap hash catches a config change or a public URL change without
adding a new intent. A public URL change is already handled for SSO nodes by
`reconcileProvisionedAddress`; the bootstrap hash is the general form for every
node.

## Decision 3: observed state

The persisted row stores:

- `desired`, the hex SHA-256 of the current inputs;
- `applied`, the hex SHA-256 last applied, empty when never applied;
- `applied_at`, the timestamp of the last successful apply;
- `verified_at`, the timestamp of the last read-back that confirmed the edge,
  empty when no read-back confirmed it;
- `verify_mismatch`, 1 when the last read-back found a value that differs from
  the applied revision;
- `last_error`, the last apply or read-back error for this edge, empty when
  none;
- `reason`, why `desired` differs from `applied`;
- `updated_at`.

A failed `PreStart` or `PostStart` writes nothing to the row. The desired hash
stays at the new value and the applied hash stays at the old one, so the row
stays stale and the next pass retries. This is the same rule as
`recordProvisionedAddress`: record only after success. The operation row
(`store/operations.go`) keeps the failure cause and retryability. The revision
row is the "what still owes" signal; the operation row is the "why it failed"
signal.

The three verification columns serve `docs/plans/edge-status.md`, which computes
the edge state from them. A successful apply clears `verify_mismatch` and
`last_error`. A read-back mismatch sets `verify_mismatch`, and the edge
drives again on the next pass. It does not clear `applied`: `applied` equal to
`desired` with a failed read-back is `drifted`, not `stale`. `verified_at` is
written only when a read-back confirmed the value. The companion
`resync-verification.md` designs the reporting path.

## Decision 4: invalidation is computed, not written

Every invalidation trigger is already a row the pass reads. The desired hash is
a pure function of those rows, so a change to any of them changes the hash.
There is no explicit invalidation write and no new intent type.

Computed from rows each pass:

- secret rotation: the published value from the secrets manager changes;
- provider install, uninstall, or update: the installed set or catalog metadata
  changes;
- public URL change: the settings row changes;
- inference, transcription, embeddings, or tts settings: the external app rows
  and capability selections change;
- catalog refresh: the in-memory `catalog.App` metadata changes;
- consumer install: new edge rows are created with an empty applied hash;
- contract metadata change: a provider's `values`, `secrets`, or the consumer's
  `requires` changes.

Nothing needs an explicit invalidation write. A settings save still writes the
row and submits an empty `ReconcileIntent`, and the pass reads the row, exactly
as invariant 1 states. A "dirty flag" table or a new `InvalidateIntegrationIntent`
is rejected: it would be a second source that can drift from the rows it is
meant to watch.

## Decision 5: where the gate lives

The gate is `readyForConfigResync` (`levels.go`). It keeps its first rule and
adds a second:

1. Return false when a direct dependency is in `ERROR` (unchanged).
2. Otherwise, compute the node's desired config revision: a hash of the node
   bootstrap hash and every edge desired hash, in a stable order. Compare it to
   the node's applied config revision. Return false when they are equal.

The node config revision lives in a second small table keyed by node. When the
gate returns false, `collectNodeWork` queues nothing, so `runResync` does not
run for that node.

What still runs every pass, never skipped:

- `SyncContainerState` (container up/down drift);
- `reconcileCatalogUpdates` (rendered container spec revision, prune, SSO
  change), which already diffs the spec against the running container's
  `SpecRevisionLabel`;
- the route sync;
- the gate's own read and hash.

What is skipped when the node is clean: the configurator's `PreStart` and
`PostStart` for that node.

The tension with invariant 2 is real. Invariant 2 says the config phases are
the diff against the outside world, and the desired hash cannot see a user added
directly in a provider's own UI or a credential rotated by hand inside an app.
This plan resolves it by making the skip conditional: the skip is disabled until
the companion read-back verification exists, and the gate records but does not
skip. When the skip is enabled, drift is the companion's responsibility, and
invariant 2 is amended to say the config phases run when the engine-visible
inputs changed or the read-back found drift.

The applied write happens on the success paths of `runResync` and
`runFullLifecycle`, on the same goroutine as the pass. A failed phase leaves the
row stale. The write is the only durable change, and only the orchestrator
writes it, so the single-writer rule holds.

## Decision 6: storage shape

Migration number `19`. `services/host-agent/internal/schema/migrations.go`
(`LatestVersion` is `18`) gains entry 19, and `schema.sql` gains the DDL.

Table `integration_revisions`:

```sql
CREATE TABLE IF NOT EXISTS integration_revisions (
    consumer        TEXT NOT NULL,
    contract        TEXT NOT NULL,
    provider        TEXT NOT NULL,
    desired         TEXT NOT NULL,
    applied         TEXT NOT NULL DEFAULT '',
    reason          TEXT NOT NULL DEFAULT '',
    applied_at      TEXT NOT NULL DEFAULT '',
    verified_at     TEXT NOT NULL DEFAULT '',
    verify_mismatch INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    updated_at      TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (consumer, contract, provider)
);
```

Table `node_config_revisions`:

```sql
CREATE TABLE IF NOT EXISTS node_config_revisions (
    node       TEXT PRIMARY KEY,
    desired    TEXT NOT NULL,
    applied    TEXT NOT NULL DEFAULT '',
    reason     TEXT NOT NULL DEFAULT '',
    applied_at TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);
```

The primary keys serve the two reads: every edge of one consumer, and every
stale edge of one consumer. The tables are tiny, so no extra index is needed.
The stale list is computed in memory by comparing `desired` and `applied`.

`reason` is written when the pass finds `desired` differs from `applied`, by
comparing the parts: a changed provider set writes "provider installed" or
"provider uninstalled"; a changed secret value writes "provider credential
changed"; a changed address writes "provider address changed"; a changed public
URL writes "public URL changed"; otherwise "catalog metadata changed". That is
the answer to "why is this edge stale" without probing a provider port.

## Decision 7: cost and constraints

- Single writer: only the orchestrator writes the two tables, through a new
  `RevisionStore` in `services/host-agent/internal/store/`. No API handler
  writes.
- No new goroutines: the hash and the gate run inside the existing pass. The
  applied write runs on the pass goroutine.
- No cache layer: the desired hash is recomputed each pass from the rows, the
  in-memory catalog, and the secrets manager. The pass makes one small table
  read, the same pattern as `attachOperations` in `store/apps.go`.
- No port probing: the hash comes from resolved bindings and stored values.
  Invariant 15 is respected.
- The cost is one SHA-256 per edge per pass and one small read. That is below
  the resync cost budget, and it is the price of skipping the expensive config
  phases.

## Seams

- `services/host-agent/internal/engine/orchestrator/levels.go`:
  `readyForConfigResync` gains the gate.
- `services/host-agent/internal/engine/orchestrator/execution.go`:
  `runResync` and `runFullLifecycle` write the applied hashes on success.
- `services/host-agent/internal/engine/orchestrator/revisions.go` (new):
  `desiredEdgeHash`, `nodeConfigHash`, the stale-and-reason computation, and the
  row-set reconcile.
- `services/host-agent/internal/engine/orchestrator/integrations.go`:
  the revision builder reads `buildIntegrations`, `publishedSecret`, and
  `contractValue`; no change to those functions.
- `services/host-agent/internal/engine/orchestrator/subsystems.go`:
  `StoresConfig` gains `Revisions store.RevisionStoreInterface`.
- `services/host-agent/internal/engine/orchestrator/orchestrator.go`: the
  `Orchestrator` struct and `NewOrchestrator` wire the field.
- `services/host-agent/internal/engine/orchestrator/pipeline.go`: the pass
  reconciles the row set after `populateGraphNodes` (delete rows whose consumer
  is gone or whose provider left the resolved set).
- `services/host-agent/internal/store/revisions.go` (new) and
  `services/host-agent/internal/store/interfaces.go`: the `RevisionStore` and its
  interface.
- `services/host-agent/internal/schema/migrations.go` and `schema.sql`:
  migration 19 and the DDL.
- API surface: `Orchestrator.Status()` (`status.go`) gains
  `StaleIntegrations []StaleEdge` on `OrchestratorStatus`, so the developer
  status can name stale edges and their reasons. No new route.

## Phases

### Phase 1: durable rows, no behavior change

Add migration 19, `RevisionStore`, the interface, and the wiring. Add a
reconcile step that writes the desired hash and the applied hash, but never
skips anything. The gate returns true as it does today.

Lands with: the schema migration test and the store unit tests. Every existing
test passes because the gate does not change.

### Phase 2: desired hash and stale determination

Add `revisions.go` with `desiredEdgeHash` and `nodeConfigHash`. Compute the
desired hash each pass, write `reason`, and surface `StaleIntegrations`. The
gate still returns true.

Lands with: unit tests for determinism and for each input changing the hash.

### Phase 3: the skip, behind read-back verification

Turn on the gate's skip only when the companion `resync-verification.md`
read-back exists. Until then the gate records and runs everything. Update
invariant 2 and `docs/specs/spec.md` in the same change that flips the skip.

Lands with: the resync skip test below, plus the companion's drift test.

## Tests and observables

- Schema: migration 19 creates both tables and is idempotent, following
  `migrations_test.go` and `schema_shape_test.go`.
- Store: `RevisionStore` upsert, get-by-consumer, and reconcile-delete, with the
  fake store patterns in `store/apps_test.go`.
- Hash: `desiredEdgeHash` is deterministic under key reorder, and changes when
  each input changes: secret, address, `requires`, values, `Installed`.
- Resync skip: a node with a clean edge does not run `PreStart` or `PostStart`
  on the next pass; a rotated secret makes the edge stale and re-runs them.
  The harness `resyncHarness` has no `RevisionStore`, so the gate is a no-op and
  the existing `resync_test.go`, `resync_cost_test.go`, and
  `resync_watchdog_test.go` still pass unchanged.
- Provenance: `Orchestrator.Status()` reports the stale edge with its reason,
  so a secret rotation names "provider credential changed" and not a bare hash.
- Invariant: a settings save writes the row and submits an empty
  `ReconcileIntent`; the pass reads the row and updates the hash. No new intent
  type appears in `intent.go` or the drain in `pipeline.go`.

## Non-goals

- Detecting drift in what the app already holds. That is the companion
  read-back verification.
- A per-contract configurator API for declaring "I have no live reads". The gate
  is one switch, not a per-app contract.
- Replacing `reconcileProvisionedAddress` or `reconcileCatalogUpdates`. Both
  stay; the revision rows are the general record beside them.
- A UI for reading or editing revisions. The developer status read is enough.

## Open decisions for the maintainer

1. **Amend invariant 2.** The skip removes the guarantee that `PreStart` and
   `PostStart` run every pass for a clean node. My recommendation: accept the
   amendment, but only with the read-back verification in place, and keep the
   skip off until it is. The invariant must state the new rule: the config
   phases run when the engine-visible inputs changed or the read-back found
   drift.
2. **Two tables or one.** `integration_revisions` and `node_config_revisions`
   are two tables. My recommendation: keep two. Folding the node bootstrap into
   the edge table with a sentinel contract mixes two keys and makes the reason
   vocabulary muddy.
3. **Hash secret values into `desired`.** The hash is a one-way commitment of
   the secret, stored in SQLite. My recommendation: accept it. The alternative,
   a rotation counter per secret, needs a write to bump it, which breaks
   decision 4. The hash reveals nothing practical about the secret.
4. **Enable the skip only behind the companion plan.** My recommendation: yes.
   Turning on the skip before drift verification would silently drop the
   outside-world diff that invariant 2 exists for.

## What was not verified

- The exact byte shape of a canonical serialization for every one of the
  twenty-two contracts. The plan fixes the inputs and the hash; the per-edge
  canonicalizer must be written and unit-tested against the real binding structs.
- The companion `resync-verification.md` design. This plan states the
  assumption it was written against (the applied hash is the source of
  "landed", and a read-back mismatch sets `verify_mismatch` and drives the edge
  again). The parent reconciled this with the companion plans after they were
  written.
- No code was run. All claims about files and functions come from reading the
  source.
