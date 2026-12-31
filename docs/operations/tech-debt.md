> Status: accepted (in progress). The per-slice plan is
> [`docs/plans/tech-debt-repayment.md`](../plans/tech-debt-repayment.md).
> PRs 1-4 and 6-9 landed; PR 5 landed as a deletion rather than as a unification
> (see "Single Orchestrator Builder" below); PR 11 landed in part, and its
> degraded-payload and startup-gate scope is the open item 10.

**Status:** Active debt inventory  
**Last updated:** 2026-10-20, after the resource lifecycle review against
`main` at `3bb7e7ab`. That pass added eleven items, 53 to 63, and opened
the P1 line again: items 53 and 54 are open P1s. Items 10 and 38, the last of the
previous P1 line, both closed on 2026-10-19 and stay closed. The entries the
review did not touch are unchanged by it.

**The theme of the open P1 line.** Bloud creates and deletes containers, and it has
no garbage collector for anything else. Items 53 to 63 are one store each: the
image store, the app data tree, podman's anonymous volumes, the container log, the
secrets file, the asset cache, and the backup archive.

**How to read the dates.** Each dated note records what was true when it was
written, and every closed item names the change that closed it. The long record of
closed items is in [`archive/tech-debt-history.md`](archive/tech-debt-history.md);
revision chatter is not kept at all, because `git log` holds it.

| Revised | What changed |
|---|---|
| 2026-12-29 | Item 64 opened and closed from the production Hermes incident: a catalog spec change now resets a node in terminal ERROR, so an update that fixes a blocked node lands without an operator retry. Item 65 opened from the same incident: the catalog cache stays stale after an update until a refresh or a restart. |
| 2026-12-23 | Item 61 closed: `backup.sh` defaults to keeping the 7 newest archives, prints the retained count on every run, and `scripts/backup-keep-check.sh` proves the default, the `--keep` override, and `--keep 0` keep-all with temporary files. |
| 2026-12-23 | Item 59 closed: the install path refuses an estimate that does not fit the free space minus a 1 GiB floor, and the storage read breaks down by store. |
| 2026-12-23 | Item 53 closed: a catalog-aware image GC owned by the orchestrator reclaims the tagged images no installed app declares any more, report first and enforce second. Item 63 is partly closed: the reclaim path it pointed at now exists; the documentation half is still open. |
| 2026-12-22 | Item 43 closed: an AI endpoint save that cannot store its credential answers an error and stores nothing, instead of reporting success. |
| 2026-10-20 | Items 53-63 opened from the resource lifecycle review: nothing in the product can remove a container image, and no surface can reclaim the data an uninstalled app leaves behind, so the P1 line is open. The rest are the runtime's other stores that only ever grow: podman anonymous volumes, container logs, app credentials, the asset cache, backup archives, and the disk surface that never reads them. Item 22 gained the measurement; item 16 gained the product half. |
| 2026-10-19 | Items 38-50 opened from the reliability review: silent drift on system containers, a stub shutdown, a torn `secrets.json`, two dead address knobs, and five write paths or ordering rules that fail quietly. Items 10 and 38 closed the same day: the health surface sees the container runtime and a failed boot no longer exits, and system containers are drift-repaired. Item 36 closed the same day: the LDAP outpost is promoted on its own connection, not on an open socket. Item 51 opened the same day: Authentik's resync went from 6s to 2.2s, and the remainder is its own latency. Item 52 closed the same day: a time zone save no longer recreates the system apps. |
| 2026-10-18 | Item 37 opened while `v0.5.0` was cut: `changelog collect` reflows the wrapped entries in every section it rewrites. |
| 2026-10-15 | Item 34 closed: `operations` is keyed `(app_name, node)`. Item 27 half-closed by the app-SDK extraction. Items 14, 16, 22, 23 re-scoped after a source re-read. |
| 2026-10-04 | Design-debt repayment began: items 26, 28, 29, 30, and 32 closed (issues #203-#206); item 31 deferred with a recorded reason. |
| 2026-10-03 | Design and complexity findings from the APoSD review folded in as items 26-34. |
| 2026-09-30 | Item 25 closed: the reconciler runs on a self-healing timer, so convergence no longer waits on somebody submitting an intent, and `retryable` on the operation row finally has a driver. |
| 2026-09-27 | Items 8 and 9 closed: drift is written into the graph node, not only into the store, and `Ensure` pulls before it destroys. |
| 2026-09-25 | Item 6 closed: the readiness and wait contract is honored, and the wait budget is single-sourced and harness-enforced. The configurator-conformance list closed in the same branch. |
| 2026-09-20 | PRs 6 and 7 landed: the engine's three silent-failure paths are closed, and the SQLite pragmas travel in the DSN. The configurator-layer conformance inventory was added. |
| 2026-09-19 | The P0 re-scoped: the loopback admin exemption is remotely forgeable, not merely a local-process concern. Item 5 re-observed on a post-PR-4 redeploy. Source: 9 parallel subsystem audits with high-severity findings re-verified at source, plus one live runtime observation. |

Three groups of findings from the 2026-09-19 review are **not** duplicated here: the frontend (SSE fallback poller, toast on first
observation, dead `sso_launch_path`), the CLI and validation layer (`--app`
inert, the `**` glob making "medium confidence" dead, `reset` wiping every
Podman container), and CI and hooks (no PR gate, post-commit timestamp
rewriting, `cli` tests absent from pre-commit). The former `check:app-http`
script moved into the `forbidigo` rule in `.golangci.yml` on 2026-09-20, so the
raw-HTTP guard runs in the `fast` tier and in CI instead of in pre-commit only.

## Open inventory (ranked)

Ranked by risk×cheapness. Severity is the review's where a dated review set it, and
this ledger's own judgement where it did not; an entry that this ledger re-scopes
says so and gives the reason.
Configurator-layer consistency items are collected in the conformance section
below (C1-C15) rather than ranked here.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 1 | ~~Auth bypass via spoofable forwarding header~~ **FIXED 2026-09-19** (see [the history](archive/tech-debt-history.md)) | **P0→closed** | `router.go:236,546-550`; `traefik.go:76-80`; `auth_module.go:99-124` |
| 2 | ~~`SyncContainerState` nil-deref → process death~~ **FIXED 2026-09-20 (PR 6)**: err/nil checked before the deref, catalog-miss regression tests pin the skip and the repair path | P1→closed | `orchestrator_containers.go:41-56` |
| 3 | ~~`MemoryCache` data race → unrecoverable fatal~~ **FIXED 2026-09-20 (PR 6)**: RWMutex guards all access; `Refresh` builds off-lock and swaps under the write lock; race test runs in the `fast` tier | P1→closed | `catalog/cache.go`; `catalog/cache_test.go`; `validation.yaml` (`go-host-agent-race`) |
| 4 | ~~Intent queue exits permanently on a stale token~~ **FIXED 2026-09-20 (PR 6)**: `WaitAndDrain` returns `([]Intent, bool)`; `Start` exits only on cancellation; empty live batches are skipped; liveness exposed via `Stopped()`/`LastConverged()` | P1→closed | `queue.go:77-125`; `orchestrator.go` `Start` loop + loop-liveness tests |
| 5 | ~~SQLite pragmas applied with a one-off `db.Exec` reached exactly one pooled connection; every other connection ran `foreign_keys=OFF` (cascades stop) and `busy_timeout=0` (writes fail `SQLITE_BUSY` immediately)~~ **FIXED 2026-09-20 (PR 7)**: the pragmas ride the DSN so the modernc driver applies them at every connection open; multi-connection tests pin the cascade and the busy-wait | P1→closed | `db/db.go` `pragmaQuery`/`dsn`; `db/pragmas_test.go` |
| 6 | ~~`appclient.Call.Timeout()` is a no-op: `timeoutOverride` is written and never read, so immich's and affine's declared 5-minute and 3-minute first-boot waits silently run on the 15 s client default plus `DefaultRetry`'s 30 s deadline and can land a cold-boot node in ERROR. `WaitPolicy` is documented as the ready-path default but is not wired as one~~ **FIXED 2026-09-25**: `Timeout()` is now a real per-request deadline (applied per attempt, and able to extend past the client default because the client-level `http.Client.Timeout` is gone); `Ready()` now actually defaults to `WaitPolicy`; and the total wait budget moved to a new `Within(d)`, which is what the apps' long first-boot waits were always trying to say. A per-request timeout is transient, never terminal, so one slow probe cannot end a wait. `DefaultPostStartBudget` was raised to `MaxWaitBudget` (150 s cut the declared 5-minute waits short anyway). Enforced by a harness rule: no declared `Within()` may exceed `MaxWaitBudget`, and an unevaluable budget fails the check rather than skipping it | P1→closed | `pkg/appclient/call.go` (`Timeout`, `Within`); `pkg/appclient/attempt.go` (`requestContext`); `pkg/appclient/waits.go` (`Ready`, `Wait`); `pkg/appclient/retry.go` (`MaxWaitBudget`); `apps/configtest/waitbudget_test.go`; `pkg/appclient/wait_budget_test.go` |
| 7 | ~~Home Assistant's asset `SkipIf` never matched (release tag `v1.2.1` vs the manifest's bare `1.2.1`) → re-download plus destructive container recreate on every pass~~ **FIXED 2026-09-25**: the constant is now the bare-semver manifest value, and the conformance harness caught the mismatch against the real manifest | P1→closed | `apps/homeassistant/configurator.go:51` |
| 8 | ~~Container drift is never repaired while the process is alive: `SyncContainerState` flips the store to `stopped` but leaves the in-memory node `RUNNING`, so `collectWorkForLevel` never re-drives it, and multi-container apps are skipped entirely (`len(defs) != 1`)~~ **FIXED 2026-09-27**: a node at `RUNNING` whose container is not running is reset to `INITIALIZING`, so `target != actual` and the normal path re-drives it in the same pass. The multi-container skip is gone; every declared container is inspected and each node is repaired independently. `ERROR` nodes are not touched by drift repair (the self-healing retry path owns them), and uninstalling apps are excluded so drift repair cannot resurrect an app being removed | P1→closed | `orchestrator_containers.go` `SyncContainerState` / `repairDriftedNode`; `orchestrator_containers_test.go` |
| 9 | ~~`Ensure` force-removes the running container *before* pulling: a registry outage or digest mismatch leaves the app with no container and no rollback, and the recreate path skips `Remove`'s `io.bloud.managed` ownership guard~~ **FIXED 2026-09-27**: the order is now `guard → pull → remove → create → start`, pinned by an explicit call-sequence assertion. The ownership check is extracted to one `isManaged` predicate that both destructive paths call, so no path can forget it | P1→closed | `internal/container/runtime.go` `Ensure` / `isManaged`; `runtime_test.go` |
| 10 | ~~The health surface was blind to the runtime: a dead loop is visible (`Stopped()`/`LastConverged()`, PR 6), but an unavailable Podman socket had no degraded signal, the startup path never probed the runtime, and a failed system-app convergence called `os.Exit(1)`.~~ **FIXED 2026-10-19**: `checkSystemHealth` pings the container runtime under a 2s budget, so `/api/health` answers 503 `{"status":"unhealthy"}` when the socket is gone (verified live by stopping `podman.socket`: 503, then 200 when it returned). A failed or timed-out first convergence is logged instead of ending the process: the API stays up, health reports the truth, and the self-healing pass retries (verified live by booting with the socket down: same PID before and after recovery). And `Server.RetryAuth` re-runs the OIDC bootstrap until the identity provider answers, so a late Authentik no longer leaves login disabled until a restart. What remains outside this item: health answers for the control plane, not for every app, and the window between a container dying and the next repair is bounded by `BLOUD_RECONCILE_INTERVAL` | P1→closed | `internal/api/server.go` `checkSystemHealth`, `RetryAuth`; `internal/api/router.go`; `cmd/host-agent/main.go` `waitForSystemConvergence`; `internal/api/server_health_test.go`; `internal/api/server_auth_retry_test.go` |
| 11 | ~~Two orchestrator wirings: the CLI `reconcile` path builds a different graph shape (per-`CatalogID`) and configures no store/runtime/catalog-graph, so it reports success while doing nothing~~ **FIXED 2026-09-25**: the CLI path was deleted for having no caller at all, and `internal/wire` is now the only place a `NewOrchestrator` call happens. Guarded by a config-completeness test. | P1→closed | `cli/distro.go` era `cmd/host-agent/configure.go` (deleted); `internal/wire/wire.go`; `internal/wire/completeness_test.go` |
| 12 | ~~Two `AppState` builders that disagree on SSO: the CLI path reads legacy `SSOBaseURL`, ignoring admin-set hosts~~ **FIXED 2026-09-25**: the second builder went with the CLI path. `orchestrator.buildAppState` is the only one, and it resolves SSO through the live host set. | P2→closed | `orchestrator.go` `buildAppState` / `resolveSSOURLs` |
| 13 | ~~An admin-selected **built-in** primary host is never persisted → primary silently reverts to `localhost` on restart, changing the OIDC issuer~~ **CLOSED 2026-09-26 by the model change**: there is no primary selection any more. The address is one URL stored at `settings['public_url']`, and whatever the operator typed is what gets persisted and read back, so there is no built-in-versus-stored case left to get wrong. | P2→closed | `store/settings.go`; `hostset.Resolver` reads `settings['public_url']` on every read |
| 14 | ~~System-app hiding keys off `category == "infrastructure"`, and no `metadata.yaml` sets it (traefik is `network`, authentik is `security`), so `GET /api/apps` lists both system apps and the dashboard hides them with its own filter: the API contract is enforced by the client that happens to ship with it~~ **CLOSED 2026-10-19**: `IsSystemApp` reads `App.IsSystem`, which is the only place the catalog says it. `SystemCategories` is deleted, `GetCatalog` serves `GetUserApps`, and the dashboard filter reads `isSystem` too, so the server enforces its own contract. Verified against the code, not against this row: the row still claimed the category test was live after the fix landed | P2→closed | `catalog/cache.go` `IsSystemApp`/`GetUserApps`; `api/apps_module.go` `GetCatalog`; `web/src/lib/clients/catalog.ts` `fetchCatalog` |
| 15 | ~~A module was wired with `nil` (graph, orchestrator) → `POST /api/sharing/invites` always 503~~ **CLOSED 2026-10-05 by removal**: the sharing subsystem never worked end to end and was deleted from the product rather than repaired. | P2→closed | `internal/sharing/` (deleted) |
| 16 | ~~`ClearAppDataIntent` is a dead intent: nothing submits it, and the drain switch still has no arm for it, so a submitter would get a `WARN` and no effect.~~ **CLOSED 2026-12-21**: the dead type is deleted from the sealed intent set, and a drain test proves no intent type falls through to the unhandled warning. Clear data reaches the engine as the `clearData` flag on `UninstallAppIntent`, which the single writer honours for container and container-less apps alike. The destructive half closed earlier: `appsModule.ClearData` removes `dirs.AppDataDir(dataDir, name)` (the writable tree under `BLOUD_DATA_DIR`), never `<appsDir>/<name>`, so it cannot delete a catalog directory. **See also item 54**, the product half of the same defect | P3→closed | `intent.go` (type deleted); `pipeline.go` `applyIntents`; `orchestrator/removal.go` `removeApp`/`removeMultiContainerApp`; `intent_name_test.go` `TestNoIntentTypeFallsToUnhandledWarning` |
| 17 | `sso.DeriveSecret` still contains a literal fallback secret (`return context + "-fallback-secret"` when the master secret is empty); unreachable behind current guards, so invariant 8 now survives only by caller discipline | P2 | `internal/sso/blueprint.go` `DeriveSecret` |
| 18 | Generated Traefik YAML is hand-assembled with app names unquoted and never parsed before the write; no strict YAML decode or metadata validation at load (port, image pin, container name, SSO strategy) | P2 | `traefikgen/generator.go:44-60,216-224`; `catalog/loader.go:110-130` |
| 19 | `PlanInstall` never sets `CanInstall=false`/`Blockers`, so the consumer's blocker guard is unreachable | P2 | `pipeline.go:76-80` |
| 20 | `primaryContainerNode` = the **last** container def: an order-dependent convention that decides inter-app edges and which node owns SSO provisioning. It is now written down in one app's metadata (`apps/radicale/metadata.yaml`: "the last container in this list is the app's primary node") and nowhere in the code, so it is documented by example rather than by contract. The consequence is live: Authentik's last def is the LDAP outpost, so every inter-app edge on `authentik` resolves to that node | P2 | `orchestrator/graph_build.go` `primaryContainerNode`; `apps/radicale/metadata.yaml` |
| 21 | `IconHandler` rejects `/` and `\` but not `..`, and never re-checks the joined path | P2 | `api/apps_module.go` `IconHandler` |
| 22 | App networks are never removed, and a container orphaned by a crash mid-uninstall is never swept. **Partly closed 2026-10-15**: `container.Runtime.ListContainers` now has production callers (`orchestrator/catalog_update.go` `reconcileCatalogUpdates`, which prunes a labeled container the catalog no longer declares and that once had a graph node, and `pruneContainer`), and the dev fast gate reads the podman client's list. **Network half closed 2026-12-21**: `container.Runtime.RemoveNetwork` exists, and uninstall removes the app's internal networks once its containers are gone, never `apps-net`, a network another catalog app declares, or a network with a remaining container; an inspect failure keeps the network and defers the uninstall. What remains: nothing sweeps a labeled container whose app row is gone rather than whose definition changed. The resource lifecycle review re-measured this on a live instance | P2 (network half closed) | `internal/container` `Runtime.RemoveNetwork`; `orchestrator/removal.go` `removeAppNetworks`; `orchestrator/catalog_update.go` `reconcileCatalogUpdates`/`pruneContainer` |
| 23 | ~~Health checks never reach Podman~~ **CLOSED 2026-10-15**: `runContainerHealthCheck` runs the declared test inside the container through `Runtime.Exec`, with the Docker-style `CMD`/`CMD-SHELL` forms translated, an interval, a per-attempt timeout, and a context deadline. The first probe is immediate (the sleep is guarded by `attempt > 0`), so the window is `(retries-1) x interval`. One residual stays open: the loop reads `retries` as *total* attempts, so a check declared `retries: 3` gets 3 tries where the OCI reading is 1 plus 3 retries. That is one attempt short of what the app author declared, and it is silent | P3 (was P2) | `orchestrator/container_health.go` `runContainerHealthCheck`, `convertHealthCheckTest`; `orchestrator/execution.go` HealthCheck phase |
| 24 | `appsModule.GetCatalog` mutates cached catalog entries: it writes `app.EstimatedSizeMB` on the `*catalog.App` structs `GetUserApps` returns, which are the same pointers the cache map holds. PR 6's RWMutex guards the map, not the pointed-to structs, so concurrent `GET /api/apps` requests race on that field (and the catalog is no longer purely disk-driven) | P2 | `catalog/cache.go` `GetAll`; `api/apps_module.go` `GetCatalog` |
| 25 | ~~Nothing re-runs convergence unless an intent is submitted, so an app that lands in `error` stays there indefinitely and the item 8 repair only fires when some other trigger happens to run a pass. `retryable: true` on the operation row was descriptive metadata with no driver: the row promised a retry was expected to help and no retry ever came~~ **CLOSED 2026-09-30**: a `ReconcileIntent` on an idle-based timer (~60s, `BLOUD_RECONCILE_INTERVAL`) submits through the same single-writer queue, and the pass it runs resets `ERROR` nodes whose operation row is retryable. The pass is proven free over a healthy stack: zero container creates, zero config writes, zero node transitions, and no Traefik file rewrite | P1→closed | `orchestrator/selfheal.go`; `orchestrator/selfheal_test.go`; `traefikgen/generator.go` `GenerateAll` |

**Design/complexity debt from the 2026-10-03 APoSD review**.
These are complexity findings (change amplification, obscurity, wide/shallow
interfaces), not runtime bugs; severity is the review's. They are design debt,
so "risk×cheapness" here means "how much do they slow the next change".

| # | Item | Sev | Evidence |
|---|---|---|---|
| 26 | ~~Two catalog models of the same `metadata.yaml`: `App` (`models.go`) and `AppDefinition` (`types.go`), loaded by two near-identical walkers (`LoadAll` → `map[string]*App`, `LoadGraph` → `[]*AppDefinition`). The planner reads one graph, the reconciler the other, so they can disagree by construction, and a new top-level metadata field must be added to both structs, both yaml tags, and both loaders~~ **FIXED 2026-10-04**: `AppGraph` now operates on `*App` (via `CatalogID`), `LoadGraph` is a thin wrapper over `LoadAll`, and `AppDefinition`/`loadAppDefinition` are deleted; `TestLoadGraphAndLoadAllAgree` pins the one-model invariant (#206) | P2→closed | `catalog/graph.go`; `catalog/loader.go`; `catalog/types.go` |
| 27 | ~~`OrchestratorConfig` is 29 fields~~ **half closed**: `OrchestratorConfig` is now six subsystem structs (`Tuning`, `Runtime`, `Stores`, `SSO`, `Hosts`, plus the planner), so `nil` disables a subsystem through its own zero value and no caller hand-copies 29 fields. `wire.Input` is still 24 flat fields copied one by one in `buildOrchestratorConfig`, and `wire.Output.Config` still exists only so the completeness test can assert every field was wired. The remaining move is the same one the closed half made: compose the subsystem structs in `wire.Input` instead of flattening them again | P2 | `orchestrator/subsystems.go`; `orchestrator/orchestrator.go` `OrchestratorConfig`; `wire/wire.go` `Input`/`buildOrchestratorConfig`; `wire/completeness_test.go` |
| 28 | ~~The sealed `Intent` set is enumerated in two parallel switches: `applyIntents` (the drain) and `intentTypeName` (logging). Adding a twelfth intent forgotten in one of the two compiles clean and fails only at runtime~~ **FIXED 2026-10-04**: `intentTypeName` is derived from the concrete type (`strings.TrimSuffix(reflect.TypeOf(...).Name(), "Intent")`), so the set is enumerated once; `TestIntentTypeName_AllTypes` pins every name (#204) | P3→closed | `orchestrator/pipeline.go` `intentTypeName` |
| 29 | ~~`AppStore`'s 20-column `SELECT … LEFT JOIN operations` appears verbatim in `GetAll` and `GetByCatalogID`, and `scanApp`/`scanAppRow` are near-identical ~55-line copies of the same `Scan` order and post-processing~~ **FIXED 2026-10-04**: `scanAppColumns(scan func(...any) error)` holds the Scan order and post-processing once; `TestAppStore_ScanPathsAgree` pins `GetAll`/`GetByCatalogID` agreement (#205). Residual (2026-10-15): the column `SELECT` list is still written twice, once per read path, and the old `LEFT JOIN operations` became `attachOperations` | P3→closed, with residual | `store/apps.go` `scanAppColumns` |
| 30 | ~~The invariant "a running app is never downgraded to `installing`" is enforced by two orchestrator callers, each with its own guard and comment, because `AppStore.Install` unconditionally sets `status='installing'` on conflict~~ **FIXED 2026-10-04**: `Install` preserves the running status via a `CASE` in the `ON CONFLICT`; `TestAppStore_Install_RunningAppNotDowngraded` pins it at the store (#205) | P2→closed | `store/apps.go` `Install` |
| 31 | `AppStoreInterface` is a 14-method single interface consumed by the orchestrator and the API layer, which use different subsets; method names leak table columns rather than caller intent. **DEFERRED 2026-10-04**: the interface is consumed by 7+ modules (orchestrator + apps/home/system/settings) with overlapping subsets, so a clean two-role split does not emerge; forcing one adds churn without a consumer benefit. Revisit only if it grows | P3 | `store/interfaces.go` `AppStoreInterface` |
| 32 | ~~Store statuses/phases are bare strings compared to literals throughout, while the graph layer already has a typed status; a typo in a status literal is a silent non-convergence~~ **FIXED 2026-10-04**: `apps.status` is now `store.AppStatus` with a closed set of five values (`store/status.go`); `TestAppStatusClosedSet` pins the set. Operation type/phase/status were already typed constants (#203) | P2→closed | `store/status.go`; `store/apps.go` `InstalledApp.Status`; `store/apps.go` `UpdateStatus` |
| 33 | ~~`appclient.Call` is one struct carrying three modes: plain request, declared-idempotency request, and readiness wait: with fields inert in the modes they do not serve (`ready`/`interval`/`stable`/`tolerateFailures`/`Within`) and invariants spanning modes (`retriesAllowed` reasons over `ready`/`noRetry`/`declaredContract`/verb at once)~~ **FIXED 2026-10-06**: wait mode is a `Wait` builder over a plain `Call` (`GET(p).Wait(pred).Interval(2s).Within(4m).Do(ctx)`). `Call` carries no wait-only field; the predicate is a required argument of `Call.Wait`, so the "wait with no predicate" runtime error is now a compile error. The idempotency contract (`OK`/`AlreadyDone`/`Ensure`) stays on `Call`, since both the plain and the wait path use it | P3→closed | `pkg/appclient/waits.go` |
| 34 | ~~The operation recorder keys its row on the owning app (`ownerApp(id)`), one row per app, while `processLevel` dispatches nodes concurrently: so N nodes of a multi-container app contend on one `UPDATE … WHERE app_name=?`. Item 5's `busy_timeout` fix made writes wait instead of fail, but the unit-of-work mismatch and the arbitrary-survivor ambiguity remain. Key per node and aggregate to the app at read time~~ **FIXED 2026-10-15** (#202): `operations` is keyed `(app_name, node)` (migration 13), so each concurrent node writes its own row. `OperationStore.Get` is a documented projection over those rows, not a surviving write: failed beats running beats complete, then most recently updated, then the lower node name. `TestOperationStore_ConcurrentNodesOfOneAppDoNotContend` pins the concurrency claim and `TestAppStore_OperationAggregatesNodeRows` pins the read side | P2→closed | `store/operations.go`; `schema/migrations.go` `keyOperationsByNode`; `orchestrator/operation_recorder.go` |
| 35 | The provider set still has one copy outside the shared helper: `cli/depgraph_edges.go` `drawnProviders` re-implements it for the README generator, because `cli` is a separate Go module that deliberately parses `metadata.yaml` itself and does not import host-agent. Inside host-agent the rule is now one function (`catalog.DeclaredProviders`, added for #233), read by the resolver, `computeAppDeps`, and the developer graph, with the defunct choice machinery deleted rather than patched. The CLI copy agrees today and is tested, but it is not the same code, so the #227 and #233 divergence can still happen in one and not the other. They also do not implement the same rule: the CLI draws only the default provider for a non-`multi` contract, while `DeclaredProviders` returns the whole declared set, so the two agree only while no app declares a non-`multi` contract with more than one compatible provider. **Re-verified 2026-10-15**, with that condition still true and still unchecked. Repaying it means either giving `cli` a shared catalog module or generating the README from a host-agent-produced `--json` snapshot instead of a second parser | P3 | `orchestrator/graph_build.go` `computeAppDeps`; `catalog/resolution.go`; `cli/depgraph_edges.go` |
| 36 | ~~**A restarted system app can be promoted to `RUNNING` before it can serve.** The Authentik LDAP outpost publishes its port before it can answer a user bind, and the graph promotes its dependents once the declared health check passes. That check was an in-container TCP probe on the LDAP port, so promotion meant "the socket accepts", not "the service answers". Radicale is the victim: its `ldap` backend raises on the failed bind and the server turns that into a 500, so a correct credential reads as a broken app inside that window.~~ **FIXED 2026-10-19**: the declared check is the outpost's own `authentik_outpost_connection` gauge, which is 1 only while the outpost holds its connection to the server and 0 otherwise. It belongs to the outpost process, so a restarted outpost starts at 0 and cannot be promoted on a connection it no longer has. Verified live by removing the container: the pass recreated it, the first probe failed, and the node was promoted about five seconds later when the connection came up. The general rule is now written down: a probe that gates promotion must show the service answering, not its port open | P2→closed | `apps/authentik/metadata.yaml`; `apps/authentik/integration.md`; [`docs/specs/app-spec.md`](../specs/app-spec.md) |

## Release-tooling debt (2026-10-18)

Found while cutting `v0.5.0`, the first release the changelog process produced.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 37 | `changelog collect` rewrites the whole `CHANGELOG.md`, and the renderer keeps one entry as one line. The parser joins an indented continuation line into the entry above it, and `changelogRelease.markdown` writes each entry as a single bullet, so one run reflows every hand-wrapped entry in every older section. The `v0.5.0` run reflowed the five wrapped bullets of the `v0.0.0` baseline, and the same diff returns on every later run. The document stays valid and `--check` passes, so the cost is review noise in a release commit, not a broken release. Repaying it means one of two: keep the source line breaks on an entry, or state in [`releases.md`](releases.md) that one line per entry is the canonical form and wrap nothing by hand | P3 | `cli/changelog_md.go` `continuation`, `changelogRelease.markdown`, `renderChangelog`; `cli/changelog.go` `runChangelogCollect` |

## Reliability review (2026-10-19)

Source: the 2026-10-19 reliability review.
The lens was whether a failure stays silent and whether a write that cannot be
applied is still reported as applied. Severity is the review's. The repayment
order is ranked by risk times cheapness.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 38 | ~~**A system container that dies is never brought back.** `SyncContainerState` skips every app with `IsSystem`, and that skip is the function `resetSpecChangedNode` names as the drift repair for a missing container. Traefik or Authentik can stop, the node stays `RUNNING`, the store row stays `running`, the resync only re-runs config phases, and `/api/health` answers 200.~~ **FIXED 2026-10-19**: the skip is gone, so system apps go through the same drift repair as every other app, and the delegation from the catalog diff is now true. `TestSyncContainerState_SystemContainerGoneIsRedriven` pins the reset and the store status for a stopped Traefik, and `TestSyncContainerState_MultiContainerDriftRepaired` now uses a real system-app row, so both tests fail if the skip returns. The window between a container dying and the next pass repairing it still reads healthy, which item 10's closure states as the health endpoint's boundary | P1→closed | `orchestrator/orchestrator_containers.go` `SyncContainerState`; `orchestrator/orchestrator_containers_test.go` |
| 39 | **An uninstalling app keeps a `RUNNING` target.** `convergeUninstalls` defers a removal when SSO deprovisioning fails and keeps the row, which is correct. `setGraphTargets` then sets the graph target to `RUNNING` without reading the row status, so a node the failed removal left below `RUNNING` is a work item and the full lifecycle recreates containers for an app the operator asked to remove. `SyncContainerState` has this exclusion and a test for it, the target setter has neither. Repair: skip the target update for `AppStatusUninstalling` | P2 | `orchestrator/pipeline.go:309-312`; `orchestrator/graph_build.go:85-96`; `orchestrator/orchestrator_containers_test.go:188` |
| 40 | **`Server.Shutdown` is a stub that logs a graceful stop.** It returns `nil` after one log line. The `http.Server` is a local variable in `Start`, so nothing can reach it. `main.go` then cancels the engine context without waiting and closes the database, so a pass can still be writing when the handle closes. `Orchestrator.Stop()` exists, waits, and has no production caller. Repair: keep the `*http.Server`, shut it down, call `orch.Stop()` inside the budget, close the database last | P2 | `api/server.go:173-198`; `cmd/host-agent/main.go:64,71,92` |
| 41 | **`secrets.json` is written in place.** One `os.WriteFile` carries the host secret every OAuth client secret derives from plus every published app credential, and `saveLocked` rewrites it whenever a configurator publishes a value. A torn write makes `Load` fail to parse, `config.Load` fail, and the process exit at every later boot. There is no backup and no recovery path. Traefik config generation and the schema migrations already do this correctly. Repair: temp file, `Sync`, rename, one `.bak`, and a `Load` that tries the backup | P2 | `secrets/manager.go:220-230`; `cmd/host-agent/main.go:219-224`; `traefikgen/generator.go:53-62` |
| 42 | **`BLOUD_BASE_DOMAIN` and `BLOUD_PUBLIC_SCHEME` are dead in production.** `config.Load` defaults `BLOUD_SSO_BASE_URL` to `http://localhost:8080`, and `hostset.Resolve` tests that field before it reads `BaseDomain` or `PublicScheme`. A non-empty default therefore wins over both documented knobs. Confirmed by probe: `BaseDomain=bloud.example.com` with `PublicScheme=https` resolves to `http://localhost:8080`. The scheme reaches the issuer, every redirect URI, every launch URL, and the outpost browser URL, so a TLS deployment configured this way is broken at the identity provider. First-run adoption hides it only for an operator who creates the admin account in a browser | P2 | `config/config.go:148`; `hostset/hostset.go:585-601`; AGENTS.md invariant 9 |
| 43 | ~~**The AI settings save reports success for a credential it did not store.** `persist` calls `storeAPIKey`, which logs the error and returns nothing, so `SetAIHandler` answers 200 with the upstream list and default model. The operator sees a saved key, the upstream has none, and the first request fails at the provider. The same file states the rule this violates for every other store the write touches~~ **FIXED 2026-12-22**: the credential write runs before the endpoint write in both handlers, and a refused key write answers 500 naming the credential: create stores nothing, edit keeps the endpoint at its previous values. An endpoint write that fails after a stored key undoes the key write, best effort. `TestCreateEndpointHandler_AKeyThatFailsToStoreIsAnError` and `TestUpdateEndpointHandler_AKeyThatFailsToStoreKeepsTheEndpoint` make the secrets store refuse the key and pin the status and the absence of a half state | P2→closed | `api/settings_ai.go` `CreateEndpointHandler`, `UpdateEndpointHandler`; `api/settings_ai_test.go` |
| 44 | **Session cookies have no `Secure` flag under an https deployment.** The state cookie and the session cookie carry `HttpOnly` and `SameSite=Lax` only. Invariant 9 allows a TLS terminator, and the derived URLs already carry the public scheme, so a session token travels on any plain-http request the browser makes to the same host. The auth module already holds the live host set, so the flag is one read away. Repair: set `Secure` when the public scheme is https | P2 | `api/auth_flow.go:35-42,225-231`; `api/auth_module.go:133-146` |
| 45 | **The primary container of an app is "the last one in metadata order".** `primaryContainerNode` returns `defs[len-1]`. Inter-app edges, `resetForSSOChange`, and the `reconcileSSOStrategy` gate all attach there, so appending a sidecar silently changes which node the instance treats as the app. The convention holds today by inspection, not by rule, and for Authentik it happens to land on the LDAP outpost. Repair: declare the primary node in metadata, or derive it from the container that owns the routed `port:`, and validate it in the loader | P3 | `orchestrator/graph_build.go:102-116`; `orchestrator/catalog_update.go:158-199` |
| 46 | **A rejected dependency edge is discarded.** `wireInAppEdges` and `wireInterAppEdges` drop the result of `AddEdge`, which fails on a missing node and on a cycle. A lost edge means `blockingDependency` finds nothing and the consumer is promoted in the same level as the provider it needs, for example a login screen that appears before the identity provider answers. Repair: log both node names and the reason, and count it as a convergence warning | P3 | `orchestrator/graph_build.go:66,79`; `engine/graph/graph.go:91-110` |
| 47 | **The address resolver silently degrades to localhost.** A settings read failure or an unparseable stored value falls back to the built-in default. Every consumer then reads a real address change: the spec revision moves, `Ensure` recreates each native-oidc container with a localhost issuer, and `reconcileProvisionedAddress` resets the SSO nodes. One transient read error buys two bursts of container recreates. Repair: let the resolver report "unknown" for one read and defer the node work for that pass | P3 | `hostset/hostset.go:688-710`; `orchestrator/pipeline_sso.go:42-70` |
| 48 | **Two write paths accept work they cannot apply.** `rotateHandler` stores the new credential and then submits the intents only when an orchestrator is wired, so a degraded instance answers 200 with a value no configurator will read. Every settings handler refuses the write with 503 in the same state. `appsModule.Uninstall` accepts any name and answers 202, and the drain then logs "failed to mark app as uninstalling". Repair: move the orchestrator check above the rotate write, and answer 404 for an app that is not installed | P3 | `api/client_credentials_module.go:320-345`; `api/settings_public_url.go:79-82`; `api/apps_module.go:243-251`; `orchestrator/pipeline.go:156-160` |
| 49 | **Each node re-reads the whole apps table plus every operation row.** `buildAppState` runs per node per pass and calls `GetAll`, whose `attachOperations` is an unfiltered `SELECT` over `operations`. `buildIntegrations` reads the external registry, another `GetAll`. One node that declares an integration therefore costs two reads of every installed row plus a scan of every operation row, tens of times per pass and in front of every install queued behind it. It is the cost the resync watch will eventually name. Repair: build one pass snapshot in `convergeFromStores` and pass it down, which also makes every node agree about the installed set | P3 | `orchestrator/integrations.go:20-70`; `store/apps.go:406-424`; `orchestrator/pipeline.go:221-285` |
| 50 | **The catalog ID is not validated against the disk layout.** The loader checks `name` for non-emptiness only, and that value becomes `dirs.AppDataDir`, a `{{appDataDir}}` render, and a container label. A metadata file naming an app `../..` resolves outside the apps tree, and "clear data" removes the resolved path. The catalog is trusted input, so this is defense in depth. The pattern already exists twice in the tree. Repair: move `^[a-z0-9][a-z0-9-]*$` to one helper, use it for `CatalogID` in the loader, and guard `dirs.AppDataDir` with it | P3 | `catalog/loader.go:156-158`; `dirs/dirs.go:64-66`; `api/app_loading.go:38`; `container/runtime.go` `validContainerName` |

### The Authentik resync after the second pass (2026-10-19)

Not a defect. A record of what is left, so nobody measures it again.

`apps-authentik-server` re-verifies about 20 facts on every convergence pass,
because the resync contract is a diff and not a cache. That pass cost 5.9s to
6.2s on an idle instance and tripped the cost watch. A second pass took it to
2.18s to 2.30s:

- one provider read answers existence, modes, bind flow and application link,
  because the list serializer carries every field the detail endpoint does;
- the bind flow UUID is memoized and validated against the provider's own
  reference on every pass;
- the independent steps run concurrently in one `errgroup`.

The measurement and the reasoning are in
[`apps/authentik/integration.md`](../../apps/authentik/integration.md), "Resync
cost". This entry covers the remainder.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 51 | **The remaining 2.2s is three password hashes and one flow read.** Each `POST /core/users/{id}/set_password/` costs about 0.66s of server-side hashing and cannot be diffed, because Authentik exposes no endpoint that answers "does this account already hold that password". Two of the three now overlap, so one hash stays on the critical path. The login title check costs 0.75s because Authentik's flow endpoint is ten times the cost of any other read used here. Repaying the hash needs a witness: store the hash of the value Bloud last wrote next to the account, read `password_change_date` from the user list the pass already fetches, and write only when the value changed or the date moved past the witness. That detects a hand change and a rotation, costs no extra request, and removes about 0.7s. It is not done because it adds a persisted witness for a fact the code currently re-asserts, and the pass is already inside the 5s budget | P3 | `pkg/authentik/users.go` `setUserPassword`; `pkg/authentik/ldap.go`; `pkg/authentik/bootstrap.go` `EnsureLoginConfiguration`; `apps/authentik/integration.md` |

## Settings churn (2026-10-19)

Found on a live instance, not by a review. A save that only changed the clock
recreated the whole stack.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 52 | ~~A time zone save recreated every container, Traefik and all five Authentik containers included, so saving the clock took routing and every login offline for the length of a recreate. The setting is written into each container's spec, and the spec revision is what decides a recreate, so the save moved every revision.~~ **FIXED 2026-10-19**: `applyTimezone` skips system apps, so the clock reaches user apps only and a system app keeps the default its image ships with. `TestComputeContainerSpec_SystemAppKeepsItsOwnClock` pins the environment, and `TestComputeContainerSpec_ZoneSaveLeavesSystemRevisionAlone` fails if a save moves a system app's revision. The first pass after the change recreates the system containers once, because their spec loses the `TZ` entry they were created with. A system app that ever needs the clock needs a metadata field, not an exception in the reconciler | P2→closed | `orchestrator/execution.go` `applyTimezone`; `orchestrator/timezone_test.go`; [`docs/features/timezone.md`](../features/timezone.md) |

## Resource lifecycle review (2026-10-20)

Source: the 2026-10-20 resource lifecycle review.
The lens was one question per finding: something is created on disk, and then what.
Severity is the review's. The repayment order is ranked by risk times cheapness.
Every size in these entries was measured on a live native-backend runtime on
2026-10-20.

| # | Item | Sev | Evidence |
|---|---|---|---|
| 53 | ~~**Nothing in the product can remove a container image.** `internal/podman` has `PullImage` and `ImageSize` and no delete, prune, or list, and neither `Runtime` nor `podmanClient` offers one, so no path anywhere can free an image. `replaceContainer` pulls the new image and removes the old container, and the old image stays: Bloud pins a specific version of every image (`npm run check:image-pins`), so a bump leaves a *tagged* previous version, and only an untagged image is dangling. The store therefore grows on every catalog bump with no operator action and no reclaim path. Measured: 25 images, 22.13 GB, the ten largest at 780 MB to 2.8 GB. Repair: a catalog-aware GC owned by the orchestrator, which is the only component that knows the image set every installed app declares. Report first, enforce second~~ **FIXED 2026-12-23 (Issue #127)**: the orchestrator runs a catalog-aware image GC at the end of every convergence drive (`orchestrator/image_gc.go`). The wanted set is every image reference an installed app declares, system apps included, matched by tag and by digest. Ownership is by catalog reference: the state file tracks every reference a catalog pass declared, and the collector removes only those tracked tags, so an image whose tags no catalog version ever declared is the operator's and a tag the operator added to a tracked image stays. An image tag is removed only when no installed app declares it, no live container references it, and it has been a candidate past a grace period (`BLOUD_IMAGE_GC_GRACE`, default 72h, `off` disables). Images orphaned before the tracked state existed are not reclaimed until a later catalog pass declares one of their tags again. Report first: a WARN line names every new candidate tag and its size before anything is removed, and nothing is removed on its first observation. Podman's own refusal of an image a container uses is the backstop, and the pass is best effort under a wall-clock budget. Pinned by `TestImageGCKeepsDeclaredAndRemovesOldCatalogOwned` and the rest of `image_gc_test.go`; live check: the image count drops after a pin bump and a reconcile pass | P1→closed | `internal/engine/orchestrator/image_gc.go`; `internal/podman/images.go`; `internal/container/runtime.go` `ImageStore` |
| 54 | **No surface can reclaim the data an uninstalled app leaves behind.** **Partly closed 2026-12-21**: the dashboard uninstall dialog now offers a delete-data / keep-data choice, the client sends the choice, and the orchestrator removes `dirs.AppDataDir` for container and container-less apps alike when the operator picks delete-data; a failed removal defers the uninstall instead of deleting the row and orphaning the data. What remains: the choice does not name the size of the directory it keeps, and data a keep-data uninstall leaves behind still has no reclaim surface (`appsModule.ClearData` has no route, and `TestAPI_ClearData_NotFound` still passes vacuously because the route it posts to does not exist). Item 16 (the dead-intent half) is closed. [tech-debt-repayment.md PR 10 item 2](../plans/tech-debt-repayment.md) orders the remaining deletion | **P1** (partly closed) | `web/src/lib/components/UninstallConfirm.svelte`; `web/src/lib/clients/appClient.ts`; `orchestrator/removal.go`; `api/apps_module.go:269-300`; `api/api_test.go:837-841` |
| 55 | ~~**Container removal never removes the anonymous volumes it created.** `PodmanRuntime.Remove` calls `RemoveContainer(ctx, name, true)`, and `RemoveContainer` sets only `force=true` on the DELETE. Per [`podman-rm(1)`](https://docs.podman.io/en/latest/markdown/podman-rm.1.html), `-v, --volumes` is what removes anonymous volumes and it is opt-in. Every recreate therefore orphans one. Measured on a young instance: 22 local volumes, 6 attached to a running container, 16 attached to nothing. Repair: pass the volumes parameter, scoped to anonymous volumes, and keep the `isManaged` ownership gate~~ **FIXED 2026-12-22 (Issue #132)**: `RemoveContainer` takes a `volumes` option and `stopThenRemove` passes `volumes=true` on both the graceful and the forced remove, so every managed removal and every recreate reclaims its anonymous volumes. Named volumes and bind mounts are outside the flag, and the `isManaged` gate is unchanged. Pinned by `TestClient_RemoveContainer` and `TestPodmanRuntimeRemoveRemovesAnonymousVolumes` | P2→closed | `internal/container/runtime.go` `stopThenRemove`; `internal/podman/client.go` `RemoveContainer` |
| 56 | **An image-declared `VOLUME` that metadata does not mount becomes an anonymous volume outside the backup.** Every `volumes:` entry in every `apps/*/metadata.yaml` is a bind mount, and `toPodmanConfig` emits `type: "bind"` for all of them, which is right. It also hides the case where the image declares a `VOLUME` Bloud never declares: podman creates an anonymous volume for it, and `backup.sh` excludes `./.local/share/containers`, so the bytes are invisible to `backup.sh` and to `restore.sh`. Measured: four redis `dump.rdb` files, Immich's `/data`, and Radicale's `/var/lib/radicale` live there. A recreate gets a fresh empty volume, so redis persistence resets silently on every spec change. **Escalation condition:** if any installed app's user-visible state lands there, this is a backup-coverage P1, and the check is one `podman inspect` per app. Repair: a fast-tier lint that compares each catalog image's `VOLUME` paths with the mounts its metadata declares, with a waiver table in the shape of `EXCEPTIONS` in `scripts/pinned-images.mjs` | P2 | `internal/container/runtime.go:393-400`; `backup.sh:297`; `apps/immich/metadata.yaml`; `apps/radicale/metadata.yaml` |
| 57 | ~~**No container carries a log limit.** `toPodmanConfig` sets name, image, env, hosts, labels, networks, entrypoint, command, restart policy, and shm size, and no log configuration. Every managed container inherits the host's `containers.conf` default. On the measured instance that is journald and the journal holds 3.6 GB, bounded by systemd's retention and not by Bloud, and removing a container does not remove its entries. The dev VM is worse: `dev/lima.yaml` writes `log_driver = "k8s-file"`, a plain file with no rotation, and nothing passes `--log-opt max-size`. Repair: a log limit in the container spec with a per-container metadata override, and the same limit in `dev/lima.yaml` so dev and production agree~~ **FIXED 2026-12-23 (Issue #131)**: `container.Spec` carries `LogSize`, and `computeContainerSpec` gives every managed container `container.DefaultLogSize` (10 MiB), the same way it gives every container the instance clock, so the spec revision carries the cap and a container created before it is recreated once to pick it up. `buildContainerSpec` sends `log_configuration.size` in bytes, the key a live podman 5.4.2 records in `HostConfig.LogConfig.Size`; podman decodes the create body with unknown fields allowed, so a wrong key would be silent and the test pins the real one. `dev/lima.yaml` sets the same cap as `log_size_max` in the guest `containers.conf`, so dev and production agree. Podman enforces the cap by truncating the log file on the k8s-file and json-file drivers; on a journald host the journal stays under systemd's own retention, which Bloud neither sets nor reads. Pinned by `TestBuildContainerSpec_LogSize`, `TestPodmanRuntimeEnsureCarriesLogSize`, `TestLogSizeMovesTheSpecRevision`, and `TestComputeContainerSpec_SetsDefaultLogSize` | P2→closed | `internal/container/runtime.go:363-402`; `dev/lima.yaml:91-96` |
| 58 | **Closed 2026-12-21.** Uninstall now calls `DeleteAppSecrets` after the containers are gone, under the same flag as `clearData`, so a delete-data uninstall reclaims the app's secret scope and a keep-data uninstall keeps it for the preserved data. | P2 (closed) | `orchestrator/removal.go` |
| 59 | ~~**No install checks the disk, and the field that would say how much is unused.** `catalog.Resources` declares `MinRam`, `MinDisk`, and `GPU`; no `metadata.yaml` sets any of them and no Go code reads them. The install path has a size estimate and the catalog card shows it, and nothing compares it with free space, so a 5 GB app can be installed onto a full disk and the failure lands as a container that will not start. The only disk surface is `GET /api/system/storage`, which reports `/` and nothing else: not the image store, not `apps/`, not the journal.~~ **FIXED 2026-12-23 (Issue #130)**: the install path compares the size estimate with the free space on the data directory filesystem and refuses with a 400 that names the estimate, the free space, and the 1 GiB safety floor when the estimate does not fit. `GET /api/system/storage` now adds a row per store: the data directory and the local podman image store, each with its directory footprint, and the Storage widget shows the breakdown. `catalog.Resources` stays unread by design: the estimate path covers what the install check needs. Pinned by `TestAppsModule_Install_InsufficientSpaceRejected` and `TestGetStorageStats_BreakdownByStore`. The journal is still not a store row. | P2→closed | `api/apps_module.go` `Install`, `estimateSizeMB`; `api/apps_blockers.go` `insufficientSpaceError`; `system/monitor.go` `GetStorageStats`, `ImageStoreDir`; `web/src/lib/widgets/Storage.svelte` |
| 60 | **The asset cache has no eviction.** `pkg/appasset` keeps a content-addressed cache at `<data>/asset-cache`, keyed by the payload's SHA-256, so a new pinned version is a new file and the old one stays. The only delete is `deleteCache` on a checksum mismatch. It is small, it buys a real thing, and it is invisible: nothing reports it, and it sits inside the tree `backup.sh` archives, so every archive carries a copy. Repair: drop entries no installed configurator's `Asset.SHA256` names, which is item 53's rule applied to a directory | P3 | `pkg/appasset/cache.go:12-48`; `pkg/appasset/install.go:57`; `internal/appconfig/register.go:127` |
| 61 | ~~**`backup.sh` keeps every archive by default.** `keep=0` means keep all, and `prune_archives` returns immediately at zero. Each archive is a gzip of the whole data directory, and `update.sh` forwards `--keep` only when given one. A scheduled backup with no `--keep` fills the disk it protects. Repair: default `--keep` to a small number, print the retained count on every run, and say so in [`backup-restore.md`](backup-restore.md)~~ **FIXED 2026-12-23 (Issue #129)**: `backup.sh` defaults `--keep` to 7, one week of restore points for a daily schedule, and prints `retained N archive(s)` at the end of every run. `--keep 0` still keeps all, and `update.sh` forwards `--keep` only when the caller passes one, so its backups inherit the default. Pinned by `scripts/backup-keep-check.sh`, a fast-tier check that runs the real script against a fake data directory | P3→closed | `backup.sh` keep default and retained-count line; `scripts/backup-keep-check.sh`; [`backup-restore.md`](backup-restore.md) |
| 62 | **The orphan sweep under `apps/` that the doc describes does not exist.** `internal/dirs` states that uninstall reaches `AppDataDir(<app>)` and the orphan sweep under `apps/`. There is no such sweep: the only mechanisms are the `clearData` branch and the unreachable `ClearData` of item 54. A directory under `apps/` whose app is gone, because a uninstall died halfway, because the app left the catalog, or because it was copied in by hand, outlives everything. The code is honest and the comment is not. Repair: write the sweep or correct the comment to name the two paths that exist | P3 | `internal/dirs/dirs.go:36-40`; `orchestrator/removal.go:120-126`; `api/apps_module.go:269-300` |
| 63 | **`reset`'s prune does not reach the images that grew, and no doc says so.** `./bloud reset` runs `podman rm -f` over every container and `podman system prune -f`, and per [`podman-system-prune(1)`](https://docs.podman.io/en/latest/markdown/podman-system-prune.1.html) that removes stopped containers, unused networks, and dangling images. A Bloud image left by a pin bump is tagged, so it survives. The one command in the repository that reads like a garbage collector reclaims none of item 53's growth, and it never runs on a real instance. Neither [`backup-restore.md`](backup-restore.md) nor [`packaging.md`](packaging.md) mentions disk at all. Repair: document the precise command, then replace it with item 53. **Partly closed 2026-12-23 (Issue #127)**: item 53 is closed, so the product now has the reclaim path this item pointed at: the orchestrator's image GC removes the tagged images `podman system prune` cannot reach, with no operator action. `reset` stays a dev tool whose prune removes only dangling images. What remains open is the documentation half: neither backup-restore.md nor packaging.md mentions the disk surface | P3 (partly closed) | `cli/dev_reset.go:96-106`; [`docs/operations/backup-restore.md`](backup-restore.md); [`docs/operations/packaging.md`](packaging.md) |
| 64 | ~~**A catalog spec change never resets a node in terminal ERROR, so an update that fixes a blocked node can never land.** Observed on production 2026-12-29: an update delivered the Hermes permission fix as new env vars (`HERMES_CONTAINER`, `HERMES_HOME_MODE`), the old container kept running without them, PreStart failed on `EACCES`, the node parked in ERROR, and `resetSpecChangedNode` skipped every node that was not RUNNING. The recreate that would apply the fix was gated on a PreStart write the fix's absence blocks, so the node stayed failed with the fix already on disk.~~ **FIXED 2026-12-29**: `resetSpecChangedNode` now resets an ERROR node too. A catalog change is authored intent, and an ERROR node is skipped on every later pass, so the revision diff is the only reset that can apply a fix that lives in the container spec. Every other status is left to the in-flight drive, and a matched revision still never resets. Pinned by `TestReconcileCatalogUpdates_ResetsErroredNodeOnSpecChange` and `TestReconcileCatalogUpdates_MatchedRevisionLeavesErroredNode`. The incident record, including the host-side unblock recipe, is in [`apps/hermes/INTEGRATION.md`](../../apps/hermes/INTEGRATION.md) | P2→closed | `orchestrator/catalog_update.go` `resetSpecChangedNode`; `orchestrator/catalog_update_test.go` |
| 65 | ~~**The catalog cache can be stale after an update, and the ERROR reset cannot see a fix it never loaded.** The catalog loads at process start and refreshes only on `POST /api/apps/refresh-catalog` or a restart. On the 2026-12-29 box the binary was replaced at 14:32:39 and the updated `metadata.yaml` landed at 14:32:49, so the running host-agent never saw the new env vars even with item 64 closed.~~ **FIXED 2026-12-30**: `MemoryCache.RefreshIfStale` compares the newest metadata modification time on disk with the catalog load time, and the convergence pass asks it before the planner graph syncs; an update that changes a metadata.yaml therefore reaches the running agent on the next pass, and the explicit refresh-catalog route still forces a reload. The Hermes data-directory side also moved off the directory mode: the configurator now reads and writes through the running container, so a re-tightened directory no longer blocks PreStart. Pinned by `TestMemoryCache_RefreshIfStaleReloadsNewerMetadata`, `TestBuild_WiresTheStaleCatalogRefresh` and `TestConverge_RefreshesAStaleCatalog`. The incident record is in [`apps/hermes/INTEGRATION.md`](../../apps/hermes/INTEGRATION.md) | P2→closed | `internal/catalog/cache.go` `RefreshIfStale`; `internal/catalog/loader.go` `NewestModTime`; `orchestrator/orchestrator.go` `refreshCatalogIfStale`; `internal/wire/wire.go` `catalogRefreshFunc` |

## Configurator-layer conformance debt (2026-09-20)

The app configurator surface is thirteen user apps under `apps/` plus the
system apps under `internal/appconfig/`. It follows a strong shared contract;
the items below are where implementations drifted from it. As of 2026-09-25
the contract is enforced by a conformance harness rather than by convention,
so the drift listed here is closed and a new app cannot reintroduce it.
The severity labels here are assigned by this note (P2 = hides behavior or
breaks a stated invariant; P3 = consistency and duplication), not taken from a
dated review.

**Closed 2026-09-20:** C1, C2, C4 (except its `templateVars` side channel,
now C15), C8 and C13. **Closed 2026-09-25:** C3, C5, C6, C7, C10, C11, C14,
C15. Still open: C9. See "Closed 2026-09-25" below.

### The surface

Twenty-two user apps and two system apps, and the number moves every time an app
lands. This section does not list them. `apps/*/metadata.yaml` is the only place
an app is written down, the conformance harness (`apps/conformance_test.go`)
enumerates the registry rather than a copy of it, and the README's
[one login](../../README.md#one-login) table is generated from the same metadata
by `./bloud catalogdoc`. A hand-copied table here could only be a stale
photograph, and it was one.

What is stable enough to record is the shape:

- Every app implements `NodeLifecycle` for one graph node, including every
  headless app. Headless means only that the dashboard grid leaves the app out,
  because it has no page to open: the app is still installed, reconciled, and
  routed. The MCP wrappers are the headless set today.
- SSO strategy is one of the four values in invariant 6, and the generated README
  table groups the apps by it. `none` is not an empty group: it holds the apps
  that cannot delegate authentication, and the wrapper endpoints Bloud guards with
  a token it mints.
- Two apps are system apps (`isSystem: true`): Traefik and Authentik. Traefik has
  no configurator of its own; `internal/appconfig` builds its config and
  `apps/traefik/` is metadata plus an icon.

### Conventions the surface follows

- Declarative and imperative split: `metadata.yaml` owns containers, volumes,
  ports, health checks, the `dependsOn` DAG, and `sso.strategy`/`callbackPath`;
  the configurator owns only what cannot be static
  (`pkg/configurator/interface.go`).
- A single node contract: `NodeLifecycle` = `Name`/`PreStart`/`PostStart`, all
  idempotent. Teardown is the optional `Remover` interface. `PreStart` returns
  `changed`, and the orchestrator removes and recreates the container when it is
  true (`orchestrator.go:1070`).
- Self-registration: each app's `registration.go` `init()` calls
  `MustRegisterFactory`; `apps/registry.go` holds the import list and
  `NodeNames()`, guarded by `TestRegisterAll`. System apps (Traefik, Authentik)
  register as lazy factories from `internal/appconfig/register.go`.
- A typed `api.go` per app over `pkg/appclient`; no raw HTTP in a configurator.
- Host services injected through `Deps` (secrets, `PrimaryBaseURL` as a
  function, `TraefikPort`, `RestartContainer`, `HTTP`, `Assets`), never global
  state.
- Config-file generation as render, compare bytes, write on change, return
  `changed`; deterministic rendering so an unchanged config does not rewrite
  itself on every reconciliation pass.
- An internal bootstrap account whose password comes from
  `Secrets.GenerateAppAdminPassword`, with a login fast path before a first-run
  create.
- Declared idempotency (`AlreadyDone`, `AlreadyDoneFunc`, `Ensure`) and
  declared readiness (`Wait(pred).WithRetry(...).Do(ctx)`).
- SSO knowledge split at the provider and consumer boundary: `internal/sso`
  derives the client credentials and redirect URIs and provisions Authentik;
  the configurator only consumes the typed `LDAPOutput`/`OIDCOutput` in
  `AppState`.

### Gaps

| # | Item | Sev | Evidence |
|---|---|---|---|
| C1 | ~~No shared config-file helper; four apps hand-rolled `os.ReadFile` + `bytes.Equal` + `os.WriteFile`~~ **FIXED 2026-09-20**: affine, immich, paperless and authentik now use `managedfile.Write`, the existing atomic write-if-changed helper. | P3→closed | `apps/affine/configurator.go`; `apps/immich/configurator.go`; `apps/paperless-ngx/configurator.go`; `apps/authentik/server_configurator.go` |
| C2 | ~~`appExternalURL` duplicated between affine and paperless~~ **FIXED 2026-09-20**: both call `configurator.AppExternalURL`. | P3→closed | `services/host-agent/pkg/configurator/urls.go` |
| C3 | ~~`Remove` a no-op in all six user apps; `BaseNodeLifecycle` and the deprecated aliases had zero callers~~ **FIXED 2026-09-20**: teardown is the optional `configurator.Remover`; the six no-op `Remove` methods are deleted with `base.go`, and the orchestrator type-asserts before calling it. | P3→closed | `services/host-agent/pkg/configurator/interface.go`; `orchestrator.go:614,635` |
| C4 | ~~authentik's `ServerConfigurator` bypassed the container runtime and the `Deps` injection~~ **FIXED 2026-09-20**: built from `Deps` (logger, `HTTP`, `Exec`), runs `ak shell` through `Deps.Exec` with no hardcoded podman, and registered as a lazy factory. The `templateVars` side channel remains as its own item (C15). | P2→closed | `apps/authentik/server_configurator.go`; `services/host-agent/internal/appconfig/register.go` |
| C5 | ~~Phase boundaries leak. Home Assistant runs a live network probe and can force a container recreate from `PreStart` (`staleForce`), and patches a disk file plus restarts the container from `PostStart`.~~ **FIXED 2026-09-25**: the probe stays in `PreStart` on purpose. A `PostStart` probe cannot tell "not installed" from "restarting", and moving it would delay the self-heal by a full cycle. What changed is the channel: the recreate request is now a typed signal with a reason instead of a bare bool leaking out of a config-diff. | P2→closed | `apps/homeassistant/configurator.go`; `services/host-agent/pkg/configurator/interface.go` |
| C6 | ~~The `changed` return conflates "a mounted file changed" with "recreate the container".~~ **FIXED 2026-09-25**: `PreStart` returns `PreStartResult{RestartNeeded, Reason}`. The field is named for the orchestrator's side effect, so a self-heal signal and a config diff can no longer be mistaken for each other, and every recreate is traceable to the reason that caused it. Deliberately no `ConfigWritten` field: writing a file is not what the orchestrator acts on. | P3→closed | `services/host-agent/pkg/configurator/interface.go`; `orchestrator.go` |
| C7 | ~~Bootstrap-account logic is copy-pasted with divergent names and failure semantics.~~ **FIXED 2026-09-25**: `pkg/bootstrap` owns the login-fast-path / create / verify sequence and one policy: an unverifiable admin is a reported condition (`Outcome`), never a terminal error, because SSO users do not depend on the internal account. Navidrome, Immich and Paperless-ngx map their APIs onto two callbacks and carry no policy of their own. The account names stay as shipped: renaming would orphan the credential in every existing install. | P3→closed | `services/host-agent/pkg/bootstrap/bootstrap.go`; `apps/navidrome/configurator.go`; `apps/immich/configurator.go`; `apps/paperless-ngx/configurator.go` |
| C8 | ~~Transient-versus-terminal `PostStart` error handling inconsistent and undocumented~~ **FIXED 2026-09-20**: the contract is stated on `NodeLifecycle.PostStart` (resolve transients inside; an error puts the node in ERROR and is recorded as retryable, so the self-healing pass re-drives it). jellyfin's initial-user wait is now best-effort instead of returning a transient error, and affine's unreachable `return ""` is a real error return. | P2→closed | `services/host-agent/pkg/configurator/interface.go`; `apps/jellyfin/api.go`; `apps/affine/configurator.go` |
| C9 | Test depth is uneven for the same contract. The "none for authentik or traefik" half is **closed**: the Authentik server configurator has 12 KB of tests and Traefik's config builder has 11 KB in `internal/appconfig`. The gap that remains is between the apps with a large API surface and the ones without one: Hermes (64 KB), AFFiNE (62 KB), Home Assistant (50 KB), Jellyfin (36 KB), and Paperless-ngx (29 KB) against Immich (3.9 KB) and Navidrome (2.1 KB). The conformance harness covers the floor for every app; it does not exercise an app's own API, so an app whose API is thin needs fewer tests by design | P3 | app package listings |
| C10 | ~~Cross-file constants are enforced only by comment: the constructor's port default must equal `metadata.yaml`'s `port`, and nothing pinned any of them.~~ **FIXED 2026-09-25**: the conformance harness reads each `metadata.yaml` and asserts the configurator's default port matches, alongside name, idempotency, offline-`PreStart`, empty-`Deps` and honest-teardown checks. It caught two wrong port guesses (Hermes 9119, qBittorrent 8081) and one live version bug on its first run. | P3→closed | `apps/configtest/configtest.go`; `apps/conformance_test.go` |
| C11 | ~~Registration style drifts: Home Assistant registers `NewConfigurator(8123, deps)` while every other app passes `0`.~~ **FIXED 2026-09-25**: every app declares one `nodeName` constant used by both `Name()` and `registration.go`, passes `0` for the port, and keeps its default as a named constant the harness checks against metadata. | P3→closed | `apps/*/registration.go`; `apps/configtest/configtest.go` |
| C12 | ~~Cross-app coupling through a file path: navidrome's user sync reads `<dataDir>/authentik/api-token`, written by authentik's server configurator, and the two agree only because `ownerApp("apps-authentik-server")` is `authentik`.~~ **FIXED 2026-09-21**: authentik declares `provides.sso.secrets: [apiToken]` and publishes the token through `SetAppSecret`; navidrome reads it from its `sso` integration binding, so no app path name crosses a boundary. The same change removed the Servarr sibling reads (`pkg/servarr.SiblingConfigPath`, deleted) and the consumer-side provider port constants. See invariant 15. | P3→closed | `apps/navidrome/configurator.go` (`authentikToken`); `apps/authentik/server_configurator.go`; `services/host-agent/pkg/configurator/interface.go` |
| C13 | ~~Comment residue in `apps/jellyfin/network_config.go`: duplicated doc comments and an orphaned `Remove` comment~~ **FIXED 2026-09-20**. | P3→closed | `apps/jellyfin/network_config.go` |
| C14 | ~~File modes are ad hoc with per-app rationale and no policy for a new app to follow.~~ **FIXED 2026-09-25**: `managedfile.ModeHostOnly` (0600) and `managedfile.ModeSharedConfig` (0644), named by who has to read the file under rootless Podman rather than by a magic number. Every call site uses a named mode. | P3→closed | `services/host-agent/pkg/managedfile/write.go` |
| C15 | ~~The LDAP outpost token reaches the orchestrator through a shared mutable `templateVars` map.~~ **FIXED 2026-09-25**: `configurator.TemplateVars` is a typed store. Static values are copied at construction, the token is written through a named `SetLDAPOutpostToken`, an `RWMutex` guards it, and `Snapshot()` hands the renderer a private copy. Tested for copy semantics, snapshot isolation, nil-store safety and concurrent write/snapshot. | P3→closed | `services/host-agent/pkg/configurator/templatevars.go` |

### Highest-value consolidations (shipped 2026-09-20)

All four landed in one change:

1. `managedfile.Write` (already the atomic write-if-changed helper) now backs
   affine, immich, paperless and authentik, and `configurator.AppExternalURL`
   replaces the duplicated host-URL derivation in affine and paperless (C1, C2).
2. `Remove` left the app contract: it is the optional `configurator.Remover`,
   the six no-op implementations and `pkg/configurator/base.go` are deleted, and
   the orchestrator type-asserts before calling it (C3).
3. authentik's `ServerConfigurator` is built from `Deps` (logger, `HTTP`,
   `Exec`), runs `ak shell` through the host runtime instead of a hardcoded
   `podman exec`, and registers as a lazy factory (C4; the `templateVars` side
   channel is C15).
4. The `PostStart` error contract is stated once on the interface, jellyfin's
   initial-user wait tolerates a transient not-ready, and affine's unreachable
   branch returns a real error (C8).

### Closed 2026-09-25

The whole configurator-conformance list (C3, C5, C6, C7, C10, C11, C14, C15)
closed in one branch, with the enforcement built before the fixes so the fix
list was a verified inventory rather than a recollection.

**The harness came first.** `apps/configtest` runs six assertions per
registered app, table-driven over the registry, so a new app is covered the
moment it registers: `Name()` matches the registered node; `PreStart` makes
no network call; `PreStart` converges so a second pass asks for no recreate;
a configurator survives empty `Deps`; a `Remover` implementation must
actually own teardown; and the constructor's default port equals the port
`metadata.yaml` publishes. 78 subtests, one per app per assertion.

It paid for itself immediately. Home Assistant compared the `hass-oidc-auth`
manifest against `"v1.2.1"` while the shipped manifest reports `"1.2.1"`, so
the skip never matched and **every reconciliation pass re-downloaded the
component and requested a container recreate**. The existing unit test carried
the same wrong version as the code, which is why the test passed and the bug
did not. The harness used the real manifest and caught it.

**What landed:**

- `PreStartResult{RestartNeeded, Reason}` replaces the bare bool (C5, C6).
  The field is named for the orchestrator's side effect, so a self-heal
  signal and a config diff cannot be mistaken for each other.
- The seven no-op `Remove` methods are deleted. A method that returns `nil`
  while the orchestrator already owns teardown is a lie about who owns
  teardown, and the harness now refuses the lie (C3).
- One registration shape: a single `nodeName` constant feeds both `Name()`
  and `registration.go`, every app passes `0` for the port, and the default
  is a named constant checked against metadata (C10, C11).
- `configurator.TemplateVars` replaces the shared mutable map: static values
  copied at construction, the LDAP outpost token behind a named setter, an
  `RWMutex` guarding it, `Snapshot()` returning a private copy (C15).
- `managedfile.ModeHostOnly` and `ModeSharedConfig` replace magic modes,
  named by who has to read the file under rootless Podman (C14).
- `pkg/servarr.PVRConfigurator` is one lifecycle parameterised by `PVRApp`.
  Sonarr and Radarr were 394 lines each and byte-identical apart from nine
  values; they are now 45 lines each over one shared implementation.
- `pkg/bootstrap` owns the admin-account sequence and one failure policy:
  an unverifiable admin is reported, never terminal (C7).

**What deliberately did not change.** The Home Assistant stale-trust probe
stays in `PreStart`. Moving it to `PostStart` would put a probe on the far
side of the container start, where it cannot separate "not installed" from
"restarting", and would delay the self-heal by a full cycle. Only its
reporting channel changed. The bootstrap account names stay as shipped: a
rename would orphan the credential in every existing install for no gain the
code could collect.

Still open: C9 (test coverage is uneven per app). The harness closes the
floor on that, since every app now gets six checks it did not choose, but
the depth gap between, say, Immich and Jellyfin remains.

### Closed 2026-09-20

One change consolidated the configurator surface as described above, and added
the enforcement the surface previously lacked: a `forbidigo` rule in
`.golangci.yml` fails any `os.WriteFile`/`os.Create`/`os.CreateTemp`/
`os.OpenFile`/`ioutil.*`, `exec.Command(Context)`, or raw `net/http` in
`apps/**/*.go` (excluding tests), pointing at `pkg/managedfile.Write`,
`Deps.Exec` and `pkg/appclient`. It replaces `scripts/no-adhoc-http.mjs`, so the
raw-HTTP guard now runs under `lint:go` (in the `fast` tier and CI) instead of
pre-commit only. `apps/authentik` writes its token through `managedfile.Write`;
`apps/immich`'s marker that is written only when absent carries one
`//nolint:forbidigo // reason`. New tests:
`pkg/configurator/urls_test.go`, `apps/authentik/server_configurator_test.go`,
and the orchestrator case proving a configurator with no `Remover` still has
its node deleted on removal. Verified with `go test ./...` in all three Go
modules, `npm run lint:go` (0 issues) and gofmt.

## Recently paid

The newest repayment, and the one the 2026-10-12 review is graded against.
Every earlier closing, with its reasoning and its measurements, is in
[`archive/tech-debt-history.md`](archive/tech-debt-history.md).

### The app-SDK became a module (2026-10-14, the 2026-10-12 review's findings 3.1-3.6)

The goal the 2026-10-12 review measured everything against: *adding an app, and
updating an app later, should be a change scoped to `apps/<name>/`*. Four changes
closed the structural half of that finding list.

- **`Deps` is grouped, not flat** (#335). The eleven-field bag is four leaf fields
  plus three subsystem values, so an app author reads the four they can use and
  the rest is namespaced. This is the same move ledger item 27 asked the
  orchestrator config to make, and `pkg/configurator/deps.go` is now smaller than
  the `interface.go` it came out of.
- **One `Secret` type states the unpublished-credential rule once** (#333). The
  rule "a credential field is empty until the provider publishes it" was prose,
  repeated per binding type. It is now a type, so a configurator cannot read an
  unpublished credential by forgetting a comment.
- **Contract binders are a table with a completeness test** (#325). `bindContract`
  was an eleven-arm string switch whose `default:` arm only logged. Now
  `contractBinders` maps a contract name to its binder, and
  `contract_binders_test.go` fails a binder that names no declared contract and a
  payload-bearing contract with no binder. The one contract outside the table,
  `inference`, is an allowlist entry with its reason, and an allowlist entry that
  guards nothing is itself a failure. A forgotten binding is a build failure
  instead of a consumer that silently receives nothing.
- **The SDK is a module** (#341). Everything under `services/host-agent/pkg/` moved
  to a top-level `pkg/` module (`github.com/bloud-os/bloud/pkg`), and
  `apps/go.mod` now requires that instead of the runtime, with `replace => ../pkg`.
  The author contract and the contract vocabulary are separate packages
  (`pkg/configurator`, `pkg/bindings`), and `Deps.HTTP`/`Deps.Assets` are inverted
  so the SDK does not reach into the host. `pkg/configurator/interface.go` went
  from 576 lines to 249. Invariant 14 is what made this cheap: the shared packages
  never imported host internals, so the move was a move rather than a surgery.

Two facts about the result are worth keeping, because both were the argument
against doing it. The move is nine packages, not the seven the review listed:
`apps/` also imported `authentik` and `bootstrap`, and leaving either behind keeps
a `require` on the runtime module. And the `bindings` split is roughly 40 files of
mechanical churn, which is why it came last and not first: the plan that ordered
it measured the call sites before it scheduled the move.

*Still open from that review.* Three things, and the review named each of them as
the expensive half:

- The contract vocabulary is still catalog code under `internal/`, so a genuinely
  new contract is still a runtime edit (finding 3.3's "later" half).
- The host plumbing (`Deps`, `AppSecretsProvider`, `Registry`) still lives in the
  same package as the author contract, and `appclient` and `appasset` types are
  still in every configurator's compile closure (findings 3.1 and 3.2).
- The declarative-only path is still not what the author guide leads with
  (finding 3.7). Every one of the 22 user apps registers a configurator, and
  `docs/guides/contributing-apps.md` opens with "A configurator (Go code)" rather
  than with the question of whether the reader needs one.

## Revised Repayment Plan

Ranked by risk times cheapness, not by architectural ambition. The execution
plan with per-slice acceptance criteria is
[`docs/plans/tech-debt-repayment.md`](../plans/tech-debt-repayment.md) (PRs 1-3
landed; PR 4 revised, PRs 6-11 added 2026-09-19).

### 1. Close the auth bypass (P0): DONE 2026-09-19

Shipped as described in [the history](archive/tech-debt-history.md), with the router-level table test
and live verification. Two deviations from the original sketch: host-agent is
**not** bound to loopback (QEMU's slirp presents forwarded connections from
`10.0.2.2`, so a loopback-only bind breaks the qemu dev loop and the CLI/e2e API
path: the credential is the control, the bind address is not); and a
per-invocation token read replaced the proposed `ReadRuntimeFile` seam, because
the CLI's curl runs host-side while the token file lives in the guest, so
`./bloud token` reads it through the existing executor instead.

### 2. Stop the silent failures (P1, items 2-4, 10): DONE 2026-09-20 (PR 6)

Nil-guarded the catalog lookup; `MemoryCache` is lock-protected with an
off-lock build + swap-on-refresh; `WaitAndDrain` distinguishes "empty"
from "canceled" and `Start` exits only on cancellation. The health
surface can now see a dead orchestrator (`Stopped()` + `LastConverged()`
feed `CheckSystemHealth`); the rest of PR 11's degraded-payload /
startup-gate scope is still open.

### 3. Make declared intent real (P1, items 6-7): DONE 2026-09-25

Both halves are closed. The Home Assistant half landed first:
`oidcComponentVersion` now carries the bare-semver manifest value (`1.2.1`),
so `SkipIf` matches and the per-pass re-download plus destructive container
recreate are gone (the conformance harness caught the mismatch against the
real manifest).

The appclient half closed the same day. `Call.Timeout` is honored as a
per-request deadline, the readiness wait defaults to `WaitPolicy` as its own
doc always claimed, and the total wait budget is a distinct `Within(d)`. The
choice between "honor it" and "delete it and fail loudly" turned out not to
be binary: honoring `Timeout` needed a second method anyway, because
"how long one probe may take" and "how long the whole wait may take" are
different numbers and the old single method was being used to mean the
second one.

The failure this was preventing is not a slow boot, it is an app that fails
into ERROR when its first boot is simply slow: a wait that gives up at 30 s
returns an error from `PostStart`, the node goes to `ERROR`, and
`collectWorkForLevel` skips it until the self-healing pass re-drives the full
lifecycle. Immich, AFFiNE and Hermes all declared a five-minute budget that did
nothing about it. The ceiling is now single-sourced (`configurator.PhaseBudget`
== the orchestrator's `DefaultAppPhaseBudget`, 5m per configurator phase) and the
harness refuses a declared wait that could not run inside it. `MaxWaitBudget`
(10m) remains the library ceiling on any single `Wait.Within()` wait.

### 4. Durability substrate (P1, item 5): DONE 2026-09-20 (PR 7)

Pragmas moved into the DSN; the `Exec` loop deleted. Tests open the
real `InitDB` path with 2+ connections and assert the cascade fires
and the contended write waits. See the history file.

### 5. Make reality match intent (P1, items 8-9): DONE 2026-09-27

Both halves landed. The reconciler now writes drift into the record the
engine actually reads, and the container runtime no longer destroys a
working container before it has the bytes to replace it.

The framing that unlocked 9a is the invariant: `target != actual` is the
only signal `collectWorkForLevel` consumes, so an observation stored
anywhere else is an observation the system cannot act on. The old code
noticed the drift and filed the notice in the database, which is the record
the user reads and not the record the engine acts on.

### 6. Single Orchestrator Builder (P1, items 11-12): DONE 2026-09-25

One builder owns the orchestrator wiring: `internal/wire`. `main.go` is the
composition root; it builds the shared stores, the auth ref, and the
orchestrator, starts the intent loop under its own cancellable context, and
hands the result to the API. The API cannot construct an orchestrator at all.

**The profiled approach in the original plan was replaced by deletion, and
the reason is worth keeping.** The plan said `configure.go` and `router.go`
should both call one builder with an explicit profile. That framing is
accurate about the code and wrong about the action, because it never asked
whether the second site was reachable. It was not: a repo-wide search for
`bloud-agent` found only the deleted file's own usage strings, and the path
looked configurators up by catalog ID while the registry keys on graph node
names, so it configured nothing even if invoked. You cannot unify two copies
of nothing. Before unifying anything with a profile, ask who calls the second
branch.

Three guards keep it from forking again:

- a completeness test reflects over the orchestrator config after a build and
  fails on any field that is neither populated nor allowlisted with a reason,
  and fails an allowlist entry that guards nothing
- a node-shape test asserts every node the catalog planner creates for a
  non-system app has a registered configurator, and that the registry's
  declared list has no extras
- the API has no construction path: no implicit fallback, no opt-out flag

The duplicate `AppState` builder went with the CLI path, so the orchestrator's
own builder is the only answer to "what is this app's OIDC client", and it
resolves through the live host set rather than the legacy single-host string.

### 7. Persist Only Externally Issued Artifacts (item 17, as corrected)

Integration credentials are derived, not stored: `DeriveSecret`
(HKDF-SHA256 from the host secret) and `OIDCInputsForApp` compute client
credentials, redirect URIs, and issuer/launch URLs as a pure function of
host secret and host set. Persisting derived state creates a second source of
truth and every disagreement becomes a reconciliation bug, so delete the
`oauthClientSecret` write (and the literal fallback in `DeriveSecret`). What is
genuinely worth persisting is state we do not derive because something else
issued it: an upstream provider's own credential, a certificate the CA
returned, a version pin chosen at install.

### 8. Honest surfaces and dead code (items 13-16, 18-23): partly done 2026-10-15

The plan said: filter system apps by `IsSystem`; delete `ClearAppDataIntent`,
`appsModule.ClearData` and its vacuous 404 test, and `NewAuthRouter`; stop
trusting `category` as a system marker.

Closed since the plan was written: `appsModule.ClearData` is reachable and removes
the app's data directory rather than its catalog directory (item 16's destructive
half), health checks reach Podman (item 23), and `ListContainers` has a
production caller (item 22's second half).

What is left, cheapest first:

1. Delete `ClearAppDataIntent`, or give the drain an arm for it (item 16).
2. Delete `NewAuthRouter`. The production router builds its own auth routes, and
   only tests call the exported helper.
3. `sso.DeriveSecret`'s literal fallback (item 17), the hand-built Traefik YAML
   with unquoted app names and no parse before the write (item 18), `PlanInstall`
   never setting `CanInstall: false` so the consumer's blocker guard cannot fire
   (item 19), `primaryContainerNode`'s undocumented "last def wins" convention
   (item 20), and `IconHandler` accepting `..` (item 21).

## Non-Goals

- Do not persist derived state (secrets, OIDC inputs) that can be recomputed
  from the host secret. The derivation is the source of truth.
- Do not extend trust-by-network-position, and do not add a new
  client-controlled input to an authorization decision. The P0 record in
  [the history](archive/tech-debt-history.md) is what that path costs.
- Do not let a subsystem fail silently: a component that can stop working must
  either be visible in the health surface or be impossible to stop.
- Do not split files just to reduce line count.
- Do not add a generic workflow engine. The operation row is a ledger, not a
  scheduler.
- Do not introduce speculative provider abstractions before a concrete
  consumer needs them.
- Do not block small product fixes, but avoid adding new lifecycle side
  effects to route generation or API handlers. (Route generation is now a
  pure config step; keep it that way: see the `route_sync_test.go` contract.)

## Validation Bar

Each repayment slice should leave behind:

- a lower-level contract test for the new boundary
- a crash/retry or partial-failure test where applicable
- no new app-specific branch in shared orchestration
- a clear deletion path for replaced code

Additions from the 2026-09-19 review, because the existing suite could not see
any of the P0/P1 items:

- an auth-classification table test over the **real** router tree with a
  non-loopback `RemoteAddr` (the current helper forces `127.0.0.1`, which
  auto-authenticates as admin and hides every middleware regression)
- at least one test that exercises production wiring (`NewServer` /
  `initOrchestratorHelper`), not a hand-assembled fake wiring
- multi-connection coverage for anything applied per-connection (SQLite pragmas)
- `-race` widened beyond `internal/engine/orchestrator` (the catalog cache race
  in [the history](archive/tech-debt-history.md) is invisible to the current
  selection)

Current baseline as of this note:

```sh
cd services/host-agent && go test ./...   # pass
cd apps && go test ./...                  # pass
cd cli && go test ./...                   # pass
```

The CLI suite used to read `red on darwin` here, on a test named
`TestResolveBackendPrecedence`. That test is gone, and the resolution-order cases
it left behind call `precedenceRelease` (`cli/preferences_test.go`) to pin a host
where every backend is available. They therefore exercise the resolution order
instead of the machine's own backend list, and the suite passes on Linux and on a
single-backend host. It is also in the `fast` tier, so a regression cannot hide
behind a hook that skipped `cli`.
