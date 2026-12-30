> Status: draft (Cases A-C designed; Case C shipped. Cases D-E designed 2026-11-04.)
>
> This plan is the single source of truth for catalog updates: delivery,
> selection, and application. `apt-repository.md` owns the engine `.deb`.
> `configurator-executables.md` owns the plugin boundary and artifact format.

# Plan: Catalog-update reconciliation (leaning on existing state)

**Last updated:** 2026-11-04

## Problem

Bloud reconciles *toward* the catalog for things that exist, but it never
derives "this node needs a full re-drive because the catalog changed" or "this
container/provider no longer exists." Three concrete failures follow.

1. **A new catalog removes a container from an app.** `syncAppContainers`
   iterates only the *current* `ContainerDefs()`, `populateGraphNodes` is
   add-only, and nothing else knows the container existed. The removed
   container keeps running forever under `io.bloud.managed`, its graph node
   stays RUNNING, and its mounts linger. A permanent orphan.
2. **A new catalog changes an app's SSO strategy (its outpost).** `ensureSSO`
   runs only inside `runFullLifecycle`, so a RUNNING node never sees the
   change. Even when it does, the `Ensure*` calls are create-or-verify with no
   delete path, so switching `forward-auth` → `native-oidc` (or `ldap` →
   anything) leaves the old provider and outpost behind and never provisions
   the new one.
3. **Any container-spec change (image, env, command, port, volume) on a
   RUNNING app is not applied.** `PodmanRuntime.Ensure` already detects spec
   changes via the `io.bloud.spec-revision` label, but `Ensure` is only reached
   from `runContainerPhases` → `runFullLifecycle`. The periodic pass only
   re-runs `PostStart` for RUNNING nodes, never `PreStart` or `Ensure`.

## Principle: the platform already records most of this

The fix should not add a new desired-state table. The existing state already
answers almost every question a catalog change raises:

- **What spec is a container running?** The container itself, in
  `io.bloud.spec-revision`: `PodmanRuntime.Ensure` hashes the rendered spec and
  stores it as a label, comparing on every create. It is a per-container
  desired-state record that already exists.
- **Who owns a container?** The `io.bloud.app` label (invariant 12). The podman
  client already has `ListContainers`; it just does not surface labels through
  the `container.Runtime` interface yet.
- **What is the lifecycle state?** The persisted graph nodes. Resetting a node
  to INITIALIZING is the existing, proven way to force a full re-drive, and it
  does not disturb the store status (`setupStatusSync` ignores
  non-RUNNING/non-ERROR transitions).
- **What ordering makes an SSO change safe?** Invariant 7: routes regenerate
  only after convergence, so a strategy change can provision the new provider
  and deprovision the old one inside the same full lifecycle before the routes
  flip.

So the only genuinely new durable fact is the SSO strategy the app last
converged to. Everything else already lives on the containers and in the graph.

## Delivery

Two artifacts, two channels, decided 2026-11-04.

- **The engine** ships as the `.deb` through the signed apt repository.
  `docs/plans/apt-repository.md` owns that mechanism.
- **The catalog and its configurators** ship apart from the engine, as the
  signed bundle `docs/plans/configurator-executables.md` describes, from the
  artifact host. The `.deb` carries a baseline catalog so a first install has
  apps; the bundle channel is the update path.

The decision and its reason: shipping the catalog inside the `.deb` couples
app updates to OS updates. Operators avoid OS updates and want app updates.
Lockstep was rejected.

`index.json` on the artifact host is the compatibility matrix: for every
bundle it carries the app version ranges and the core ranges. Selection reads
it (Cases D and E). The cache layout and its eviction rule live in the
executables plan.

```mermaid
flowchart LR
    E[engine release] --> DEB["signed .deb (apt repo)"]
    C[catalog + configurator release] --> BND["signed bundle + index.json (artifact host)"]
    DEB -->|apt upgrade| H[host-agent]
    BND -->|bundle channel| H
    H --> R[reconcileCatalogUpdates]
```

## Mechanism

One new step, `reconcileCatalogUpdates`, runs in `convergeFromStores` before
`populateGraphNodes`, on every pass. It is a diff against the live container
set and one stored column, not a persisted desired-state document.

### Case A: container spec changed

For every RUNNING container node, render the spec the current catalog produces
(the existing `ContainerSpecFromDef` plus `applyIssuerExtraHost`, extracted
into a pure helper) and compare its revision against the container's stored
`io.bloud.spec-revision`. A mismatch resets that node to INITIALIZING, so the
normal full lifecycle re-runs `PreStart` (config file rewrite, `RestartNeeded`)
then `Ensure` (which recreates on the revision change). Unchanged siblings are
never touched.

**Revised 2026-12-29:** the reset also applies to a node in terminal ERROR. The
original design left ERROR nodes to `resetErroredNodes` and `retryErroredNodes`,
but a retry re-runs PreStart against the old container, so a fix that lives in
the container spec (a new env var, say) can never land: the recreate that would
apply it is gated on a PreStart write the old container blocks. This was
observed on production as the Hermes update deadlock (see
[`apps/hermes/INTEGRATION.md`](../../apps/hermes/INTEGRATION.md) and item 64 in
the [tech-debt ledger](../operations/tech-debt.md)). A catalog change is
authored intent, so it resets ERROR the way an install intent does; every other
non-RUNNING status is still left to the in-flight drive.

This needs only a surface change to the runtime, not new logic: expose the
revision computation and the label. `podman.Container` gains a `Labels` field
(the list API already returns it), `container.Runtime` gains
`ListContainers`, and the existing `specRevision` becomes callable (for
example `Spec.Revision()`).

### Case B: container removed

One `ListContainers` call returns every managed container with its
`io.bloud.app` label. For each installed app, any container whose name is not
in the current `ContainerDefs()` is an orphan: run its `configurator.Remover`
when registered, `Containers.Remove`, and `graph.DeleteNode` (the
`graph_edges` foreign keys cascade, so edges go too). This is
`removeMultiContainerApp` for a subset. **Do not delete data**: the app still
exists and a dropped sidecar may share `apps/<app>/`.

The `io.bloud.app` label is shared by auxiliaries (the Authentik proxy outpost), so
the diff requires a second signal: the container must also be a
graph node, which only `containers:`-declared containers ever were. A failed
`Containers.Remove` keeps the node, so the next pass retries rather than
leaking the container.

The container set is its own record: no table can go stale the way a stored
snapshot can, because the diff is always against what is actually running.

### Case C: SSO strategy changed

Add one column, `apps.sso_strategy`, recording the strategy the app last
converged to. On each pass, compare it to the current catalog. When they
differ:

1. reset the primary node to INITIALIZING;
2. in the full lifecycle, after `ensureSSO` provisions the *new* strategy,
   deprovision the *old* one (read from the column), then write the new
   strategy back.

The deprovision reuses `pkg/authentik/deletion.go`'s `DeleteAppSSO` (which has
no callers today) for `native-oidc` and `forward-auth`, plus a new
`DeleteLDAPInfrastructure` for `ldap`. `DeleteAppSSO` treats "not found" as
success, so the delete is idempotent. Deprovision runs with the store's current
`display_name`; the pre-existing rename-vs-provider-name gap is unchanged and
out of scope.

Provision-new-then-delete-old, inside one full lifecycle, is what makes the
ordering safe: the new provider exists before the old one goes, and both happen
before routes regenerate, so there is no window with no provider and no
fail-open route.

### Case D: the app's upstream version crosses a definition boundary

Case C generalizes. A configurator is only valid for a range of the upstream
app: Immich's v1 API surface and its v2 API surface need different
config-file shapes and different PostStart calls. One mutable
`metadata.yaml` per app makes "add v2 support" and "keep v1 installs working"
fight over the same file; the review norm "don't break old installs" is the
only thing preventing a lazy edit from doing exactly that. The fix is
structural: freeze each validity range into its own catalog directory.

**Layout.** `apps/<app>/<version>/` holds one complete definition
(`metadata.yaml` + configurator). The dir version is the *lower bound* of the
upstream range the definition covers; the next-higher dir is the implicit upper
bound. Format, decided 2026-11-04: the dir name is the upstream release string
with a `v` prefix, so `apps/immich/v1.1/` covers `[1.1, 1.9)` and
`apps/immich/v1.9/` covers `[1.9, ∞)`. Selection parses both sides and
compares segment-wise numerically, modeled on Debian's dpkg version
comparison; `ls` order is never load-bearing. The convention is to place
boundaries at upstream majors where possible, because that is where
transitions are real and testable. The comparator is load-bearing correctness:
a wrong comparison picks the wrong configurator and migrates config with the
wrong recipe, so it earns a mutation-tested unit suite.

```mermaid
flowchart LR
    subgraph ranges["apps/immich/ : one dir per validity range"]
        direction LR
        V1["v1.1/ covers 1.1 .. 1.8"] --> V2["v1.9/ covers 1.9 and later"]
    end
    U["installed upstream 1.7"] -->|highest lower bound at or below| V1
    U2["installed upstream 2.0"] -->|highest lower bound at or below| V2
```

**Selection.** The loader picks, per app, the definition with the highest lower
bound ≤ the installed upstream version. A flat `apps/<app>/` dir (every app
today) means "valid for any version", so all current definitions keep working
untouched. `LoadAll` currently keys the map by `CatalogID`
(`loader.go:LoadAll`), so versioned dirs collide until selection lands;
`deriveApps` (`cli/inference.go`), `apps/registry.go`, and the README/ports
generators glob `apps/*/metadata.yaml` and need the same awareness.

**The installed upstream version must become a first-class fact.**
`apps.version` holds the catalog version, not the running upstream
(`store/apps.go:Install`). The only record of the upstream version today is
the image tag inside `containers[].image` (`ghcr.io/immich-app/immich-server:v3.3.3`).
Converge must parse and persist the upstream version, and selection reads it.

**Version-aware factory resolution.** `MustRegisterFactory` keys one factory
per node name (`pkg/configurator/factory.go`), so two immich definitions both
registering `apps-immich-server` collide at init. Either the registry resolves
by (node, upstream version) or the loader selects the definition first and
tells the registry which variant to instantiate.

**The upgrade is a re-drive, not new machinery.** The target definition owns
the transition: fetch the new image, run the target's `PreStart`, boot, run the
target's `PostStart`. That is exactly `runFullLifecycle`
(`execution.go:runFullLifecycle`): PreStart runs before the new container
exists, so the v2 configurator migrates the v1 config file on disk and the v2
container boots against migrated config; PostStart then talks to the v2 API.
Record the converged definition in a new `apps.definition_version` column after
the drive fully succeeds, the same write-back pattern `apps.sso_strategy`
(migration 10) uses for Case C. Converged ≠ selected resets the node to
INITIALIZING; the spec-revision diff (Case A) stays the cheap path for changes
*within* a range. `apps.sso_strategy` may collapse into `definition_version`
once both exist: a strategy change is a definition change.

```mermaid
sequenceDiagram
    participant RC as reconcileCatalogUpdates
    participant LC as runFullLifecycle
    participant CFG as target configurator
    participant POD as podman
    RC->>LC: selected != converged: reset node to INITIALIZING
    LC->>CFG: PreStart (migrate v1 config on disk)
    LC->>POD: pull new image, recreate (spec-revision changed)
    LC->>CFG: PostStart (drive the v2 API)
    LC->>RC: drive succeeded: write apps.definition_version
```

**Failure semantics: retry-forward, no rollback.** If the target's drive fails,
the container already runs the new image with migrated config; nothing puts
the old version back. The broken definition stays broken until the next catalog
release fixes it, which means range boundaries must be places the transition is
actually tested, not speculative fences. The full answer is a pre-upgrade
backup so a failed upgrade can revert app data alongside the definition; that
depends on the backup surface (`docs/operations/backup-restore.md`) and is
deferred, tracked here so the upgrade design does not pretend revert exists.

### Case E: the definition needs a newer core

Case D's selection has a second axis. A definition is compiled against the app
SDK and the host RPC contract, and both change: `apps/go.mod` links `pkg` by a
`replace` directive today, so SDK skew is impossible by construction and
"SDK version" is a meaningless string. The Delivery decision makes the catalog
ship apart from the engine, which turns compatibility into a runtime question
instead of a publish-time one.

The mechanism is designed in `docs/plans/configurator-executables.md`: signed
configurator executables over a versioned RPC contract, with the host
supporting several protocol versions at once. Its Selection section already
carries this filter. What that plan does not settle is what the host does when
**nothing** matches, which is the TrueNAS case: the app update is available but
Bloud OS is too old to run it.

**Two filters, one selection.** Per app, pick the definition with the highest
lower bound ≤ the installed upstream version (Case D) *and* whose declared
core/protocol range contains the installed core. The declared range lives in
`index.json`, one reviewed compatibility file, not in 24 `metadata.yaml` files.

```mermaid
flowchart TD
    A["installed upstream version + installed core version"] --> B["candidates: definitions with lower bound <= upstream version"]
    B -->|"non-empty"| C{"core inside declared range?"}
    C -->|yes| D["select highest lower bound"]
    C -->|"declared incompatible"| X["surface: update Bloud first"]
    B -->|"empty (unknown format)"| F["keep last-known-good definition, log warning"]
```

**Unknown and incompatible are different conditions.**

- *Unknown*: the catalog is newer than the host can parse, or a definition
  declares no range. Keep the last-known-good definition, log a warning, and
  converge normally. This is the lenient rule from the executables plan, and it
  is right: a matrix gap must not take a working app offline.
- *Declared incompatible*: a definition explicitly needs core ≥ X and the
  installed core is below X. Do not select it, and surface the reason: "update
  Bloud first." Same shape as the `catalogMissing` rule above, surface and stop
  acting.

Never auto-upgrade the engine to unblock an app update. That converts a blocked
app update into a broken host, and it removes the operator consent that makes
the app update safe in the first place.

**The catalog itself needs a floor.** A catalog release can declare a minimum
core version, so the host refuses a catalog it cannot parse rather than loading
a format it half-understands. `configurator-executables.md` names the
prerequisite and it is now load-bearing: the host-agent has no version at all
(no `ldflags`, no version package), and `pkg/configurator` has no format
constant. Both must exist before any of this is checkable.

### Trigger

`reconcileCatalogUpdates` runs on every pass, so the 60s periodic
`ReconcileIntent` catches changes with no operator action. For promptness,
`RefreshCatalogHandler` also `Submit`s a `ReconcileIntent` after the cache
reload (the apps module already holds `orch orchestratorCaller`).

### Removed app from catalog (surface, don't act)

Keep the row and containers exactly as today, and surface the condition.
`GetInstalled` (api/apps_module.go) already enriches each row from the catalog;
add a `catalogMissing: true` field when `catalog.Get(id)` fails, so the
dashboard can badge it. "Don't act" also means "stop acting": exclude
catalog-missing apps from the desired-state diff, from resets, and from the
PostStart resync (guard `runConfigurator` or `readyForPostStartResync` on
catalog presence), so the only thing left running is their container.

## What this deliberately does not do

- **Provider-identity propagation to `PreStart` consumers.** ~~Not done.~~
  **Done, by a different route than the one sketched here.** Hermes bakes
  `inference` and `mcp` into `config.yaml` in `PreStart`, so a provider change
  (an MCP app installed later, an MCP path, a rotated bearer) needs a full
  re-drive that the old PostStart-only resync did not give it. Rather than
  digesting resolved bindings per app, the resync now runs `PreStart` as well
  as `PostStart` for every node at `RUNNING` on every pass
  (`execution.go:runResync`), and recreates the container only when `PreStart`
  reports `RestartNeeded`. That covers the provider-change case, the
  drift-between-binding-and-config case, and the instance-inference case in one
  mechanism. `resetInferenceConsumers` stays: it is the prompt path for a
  settings save, and the resync is the floor that catches what no intent raised.
- **Parameter-only SSO changes** (scopes, access-token lifetime, bypass paths):
  these are reconciled by the idempotent `Ensure*` on the next full lifecycle,
  and a scope tweak on a RUNNING app is low-stakes. A strategy change is the
  case that flips which outpost/provider exists, and that is what the column
  catches.
- **`dependsOn` and `healthCheck` changes**: the former is an edge concern
  (not part of the container spec, so the revision does not cover it); the
  latter only matters during a lifecycle drive, so it applies on the next
  re-drive whatever the cause.
- **Edge reconciliation beyond `DeleteNode`'s cascade.** Provider uninstall
  already cascades edges; a `dependsOn` or `compatible`-list change is rare
  and deferred.

## Rejected alternatives

- **A persisted desired-state document per app** (a new table holding the full
  catalog-derived snapshot, diffed each pass). This was the first design. It is
  more machinery than the platform needs: the container already holds its own
  spec revision, and its own owner label, so a stored snapshot can only go
  stale relative to those. The one fact neither carries (the old SSO strategy)
  is a single column, not a table.
- **Call `Ensure` from the RUNNING-node resync path** so the spec-revision
  compare recreates changed containers without a full re-drive. Rejected: it
  skips `PreStart`, which is where a configurator writes config files and
  signals `RestartNeeded`. A catalog change is exactly the case that must
  re-run `PreStart`, so the trigger has to be a reset to INITIALIZING, not a
  bare `Ensure`.
- **Other dir-version formats** for Case D (considered 2026-11-04).
  Major-only (`immich/1/`) is the simplest and matches where breakage usually
  lives, but it cannot express a mid-major boundary when one bites.
  Zero-padded fixed width (`immich/01.01/`) makes `ls` sort correctly, but
  selection never uses `ls` and the pad width is a time bomb. Explicit ranges
  (`immich/1.1-1.8/`) are self-documenting but can overlap or gap and need a
  validator, while the implicit upper bound is gap-free by construction.

## Interactions with existing resets

This composes with, and does not replace, the two existing reset paths:

- `resetSSONodes` (host address change) resets SSO-dependent nodes. A host
  change and a catalog change both landing in one pass simply both reset
  nodes; idempotency absorbs the overlap.
- `resetErroredNodes` / `retryErroredNodes` (install retry, self-heal) reset
  ERROR nodes. The strategy diff never touches ERROR nodes. The spec-revision
  diff resets ERROR too, as revised 2026-12-29: a fix that lives in the
  container spec can only land through a recreate, and a retry re-runs the
  same failing PreStart. They decide *whether* a full re-drive is wanted, and
  node status owns the rest of the retry.

## Phases

1. **Runtime surface.** Add `Labels` to `podman.Container`, expose
   `ListContainers` through `container.Runtime`, and make the spec revision
   callable. Unit: list returns labels; revision is stable for an unchanged
   spec.
2. **Spec-change detection (Case A).** Extract the spec build from
   `ensureContainerFromDef`; compare revision vs the label for RUNNING nodes
   and reset on mismatch. Orchestrator test: an image bump resets only that
   node; unchanged siblings untouched; identical passes reset nothing.
3. **Prune (Case B).** Diff `ListContainers` against `ContainerDefs` and prune
   orphans. Orchestrator test with a fake runtime: container removed, node
   deleted, data untouched, siblings not reset.
4. **SSO strategy change (Case C).** Add `apps.sso_strategy` (migration 10).
   Wire `SSOProvisioner.Deprovision` → `DeleteAppSSO`; deprovision after
   `ensureSSO` in the full lifecycle. Integration-tier assertion that flipping
   an installed app's strategy deletes the old provider via the Authentik API.
   LDAP teardown is a separate slice with a live re-verify.
5. **Trigger + removed-app surface.** `RefreshCatalogHandler` submits a
   `ReconcileIntent`; `GetInstalled` reports `catalogMissing`; catalog-missing
   apps are excluded from the diff and resync.
6. **Definition version ranges (Case D).** Persist the installed upstream
   version at converge; add `apps.definition_version`; teach the loader
   versioned dirs with flat-dir fallback; make factory resolution
   version-aware. The diff converged-vs-selected resets the node, reusing
   everything Phase 4 built. A pre-upgrade backup before the definition flips
   is a follow-up that depends on the backup surface, not a gate for this
   phase.

## Validation

Two layers, matching the repo's split between the fast tier and the VM
behavioral tier. The new test primitive in both is the mutation itself: change
the catalog, then assert the system converged.

### Fast tier (unit, `-race`)

The orchestrator fake runtime (`fakes_test.go`) gains `ListContainers` (canned
names plus labels) and a spec revision it can compare. `catalog_update_test.go`
pins each case:

- `TestResetsOnlyChangedNodes`: one of two container revisions changes; exactly
  that node resets, the sibling is untouched.
- `TestNoDiffIsStable`: several passes against an unchanged catalog perform
  zero resets and zero removals. This is the flap-loop guard: a reconciler
  that churns every pass is the failure a single green run cannot see.
- `TestPrunesRemovedContainer`: the runtime lists an orphan under
  `io.bloud.app` that is not in `ContainerDefs`; `Remove` and `DeleteNode` run,
  siblings are untouched, and the app data dir is not deleted.
- `TestPruneIsIdempotent`: an already-gone container is a no-op, not an error.
- `TestSSOChange_DeprovisionsOldAfterProvision`: a recording `SSOProvisioner`
  asserts `EnsureNativeOIDC` fires before `Deprovision("forward-auth")`.
- `TestSSOChangeToNone_DeprovisionsOnly`.
- `TestCatalogMissing_ExcludedFromResync`: an installed app missing from the
  catalog is not reset, not resynced, and flagged `catalogMissing`.
- `TestDefinitionVersionCompare`: the Case D comparator is segment-wise
  numeric, so upstream `1.10` selects `v1.10` and not `v1.9`. A lexicographic
  comparator picks the wrong one, which is the mutation this test exists to
  catch.

### Integration tier (VM)

The e2e binary already runs inside the VM next to host-agent and drives every
mutation through the API. It gains write access to the deployed catalog dir
(`BLOUD_APPS_DIR`) so it can change what the loader reads, then
`POST /api/apps/refresh-catalog`.

A configurator-less fixture app makes the structural cases cheap: the lifecycle
skips a nil configurator's phases and still `Ensure`s the container, so two
tiny `testdata/` catalogs stand in for product apps:

- `structural/`: three `alpine` containers, no SSO; `v2` drops one and bumps
  another's image.
- `sso/`: `forward-auth` in `v1`, `native-oidc` in `v2`.

Three scenarios, asserted behaviorally:

1. Install `structural/v1`, converge, overwrite with `v2`, refresh: the
   dropped container's `podman inspect` fails, the other two stay RUNNING, and
   the app's data dir survives.
2. Overwrite with a bumped image, refresh: the running container reports the
   new image tag.
3. Install `sso/v1`, assert the Authentik proxy provider exists; overwrite
   `sso/v2`, refresh: the proxy provider is deleted and an OAuth2 provider
   exists, via the Authentik API.

## Acceptance criteria

- `./bloud validate --tier fast` green at every phase.
- Dropping a container from an installed app's `metadata.yaml`, then
  `refresh-catalog`, removes exactly that container and its node within one
  pass; the app's other containers and data are untouched.
- Bumping an image tag for a RUNNING app recreates only that container and
  re-runs its `PreStart`/`PostStart`.
- Flipping an app's `sso.strategy` re-provisions the new provider and deletes
  the old one, with the old provider gone only after the new one is live.
- A catalog-removed app stays installed and running, and
  `GET /api/apps/installed` reports `catalogMissing: true`.

## Risks and open questions

- **SSO deprovision ordering.** Provision-new-then-delete-old is chosen so a
  strategy change never has a no-provider window; the two providers coexist
  briefly. A missed cleanup (crash between provision and delete) is re-detected
  on the next pass because the stored strategy has not been updated.
- **LDAP teardown is net-new.** Deleting the outpost that Jellyfin/Radicale
  bind against deserves its own slice and live re-verification, separate from
  the OIDC/proxy delete.
- **A strategy change toward `forward-auth` (or `none`) has a bounded
  fail-open window.** The app disables its own auth when the container is
  recreated, and the forward-auth middleware is added only when routes
  regenerate at the end of the pass. The window is one convergence pass on an
  app the operator is actively reconfiguring, but it is real and worth a
  follow-up if strategy changes become routine.
- **The revision comparison covers the rendered container spec, not
  `dependsOn` or `healthCheck`.** Both are lifecycle concerns, not container
  config, and both apply on the next re-drive whatever the cause.
- **Rename vs. provider names.** Provider names embed `displayName`; the
  existing `RenameAppIntent` already leaves the SSO provider name stale. This
  plan deprovisions with the store's current name and does not fix that
  pre-existing gap.
- **A failed definition-boundary upgrade cannot revert.** The retry-forward
  rule leaves the app on the new image with migrated config. The designed
  answer is a pre-upgrade backup, which depends on the backup surface and is
  not built; until it exists, a bad range boundary is fixed forward by the
  next catalog release.

## References

- `docs/plans/apt-repository.md` (the delivery half: ships the new catalog via
  `apt upgrade`)
- `docs/specs/reconciler-spec.md` (invariants 1, 2, 5, 7, 9, 12, 15)
- `services/host-agent/internal/engine/orchestrator/pipeline.go`,
  `graph_build.go`, `execution.go`, `sso_resolve.go`, `status.go`,
  `orchestrator_containers.go`, `inference.go`, `config.go`
- `services/host-agent/internal/container/runtime.go` (`spec-revision` label,
  `Ensure` compare)
- `services/host-agent/internal/podman/client.go` (`ListContainers`)
- `services/host-agent/pkg/authentik/deletion.go` (`DeleteAppSSO`, no callers)
- `services/host-agent/internal/schema/migrations.go` (ledger at version 10:
  `apps.sso_strategy` shipped with Case C)
