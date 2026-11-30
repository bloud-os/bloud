# Bloud: reliability and robustness review (2026-10-19)

**Reviewer:** full code review of the runtime, the API, and the settings write
path.
**Scope:** `services/host-agent` (orchestrator, container runtime, stores, API,
`hostset`, `timezone`, `secrets`), the catalog loader and contracts, and the
dashboard store that drives the write path. The CLI, the harness, and the app
configurators were read for context.
**Code under review:** `4dc1bab` ("refactor(settings): write settings directly
and reconcile (#379)"), `main`.
**Lens:** three questions per finding. Does a failure stay silent? Does a saved
value reach the thing it describes? Does a surface tell the truth about what it
did?

**Relationship to prior work.** The previous reviews
([2026-09-17](2026-09-17.md), [2026-09-19](2026-09-19.md),
[2026-10-03](2026-10-03-aposd.md), [2026-10-12](2026-10-12-aposd-appsurface.md))
reviewed the security boundary, the design shapes, and the app surface. This one
asks a narrower question: which failure modes are still silent, and which write
paths still report success for work that did not happen. Where a finding
overlaps the ledger ([`../operations/tech-debt.md`](../operations/tech-debt.md)),
the ledger is the source of truth and this review references it rather than
duplicating it.

**Result.** Thirteen findings, filed as ledger items 38 to 50. One is P1 (a
system container that dies is never brought back). Six are P2 (a removal that can
be undone, a stub shutdown, a torn secret file, two dead configuration knobs, an
AI key save that reports success, and a session cookie without `Secure`). Six are
P3 (hardening, ordering, and cost). Each entry names the line that carries the
defect and the smallest change that removes it. A fourteenth entry, item 51, was
opened the same day from a live measurement of the Authentik resync (section 1.6).

**Status since publication.** Finding 1.1 (item 38) closed on 2026-10-19: the
`IsSystem` skip is gone, and a test fails if it returns. Everything else below is
open as written.

**Method note.** Every finding was read at the source named in its evidence
column. One finding (`#42`) was confirmed with a throwaway probe against
`hostset.Resolve` that used the production input shape. The probe is not
committed.

---

## 1. The lifecycle engine

### 1.1 A system container that dies is never brought back (P1, item 38)

Two comments claim a division of labor that does not exist.

- `orchestrator/catalog_update.go:118-120` states that a missing container "is
  left to SyncContainerState's drift repair or the in-flight drive".
- `orchestrator/orchestrator_containers.go:43-46` skips system apps before it
  calls that repair:

```go
for _, app := range apps {
    if app.IsSystem {
        continue
    }
    o.syncAppContainers(ctx, app)
}
```

So the delegation points at a function that refuses the two most important apps
on the box. The consequence chain is short and quiet:

1. The Traefik or Authentik container stops. Podman has no obligation to bring
   it back, for example after `podman rm`, an out-of-memory kill at the end of a
   restart policy, or a sandbox restart that lost the container.
2. `SyncContainerState` skips the app, so the node stays `RUNNING` and the store
   row stays `running`.
3. `collectWorkForLevel` sees target equal to actual and queues the config
   resync. The resync runs `PreStart` and `PostStart` and never touches the
   container, because only `Ensure` creates one and only a `RestartNeeded`
   result reaches it.
4. `PostStart` fails, and `runResyncPreStart` records a retryable failure while
   it leaves the node at `RUNNING`, by design.
5. `GET /api/health` answers 200. `checkSystemHealth` reads the intent loop and
   the database. Both are fine. The instance serves nothing.

The failure mode is total for Traefik and near-total for Authentik, and the
system reports itself healthy while it lasts. This is the exact class of silent
failure that the self-healing timer exists to remove, and the `IsSystem` skip
reintroduces it for the two containers every other app depends on.

**Repair.** Remove the skip. Keep the uninstalling and `ERROR` exclusions, which
are the two the function actually needs. Add the regression test that
`orchestrator_containers_test.go` does not have: a system app whose container is
gone must have its node reset to `INITIALIZING`.

**Closed 2026-10-19.** The skip is gone.
`TestSyncContainerState_SystemContainerGoneIsRedriven` pins the reset and the
store status for a stopped Traefik, and the multi-container test now uses a real
system-app row. Both fail if the skip returns. The health window between a
container dying and the next pass is item 10's question, not this one.

### 1.2 An uninstalling app keeps a `RUNNING` target (P2, item 39)

`convergeUninstalls` defers a removal when SSO deprovisioning fails, and it keeps
the app row for a retry on the next pass
(`orchestrator/pipeline.go:309-312`). That is the right decision for the
identity-provider objects.

The next step in the same pass then undoes the intent for the containers.
`populateGraphNodes` rebuilds nodes for every row in the map, and
`setGraphTargets` (`orchestrator/graph_build.go:85-96`) sets target `RUNNING`
without looking at the row status. A node that the failed removal left below
`RUNNING` is therefore a work item, and the full lifecycle recreates containers
for an app the operator asked to remove. The app flaps until the deprovision
succeeds.

`SyncContainerState` has this exclusion and a test for it
(`TestSyncContainerState_UninstallingAppIsNotRedriven`). The target setter does
not.

**Repair.** Skip the target update for a row at `AppStatusUninstalling`, and
leave the node alone so the removal owns it. One test, next to the existing one.

### 1.3 The primary container of an app is "the last one in metadata order" (P3, item 45)

`primaryContainerNode` (`orchestrator/graph_build.go:102-116`) returns
`defs[len(defs)-1]`, and one comment calls that "the main service container".
Inter-app dependency edges attach there, `resetForSSOChange` re-drives there, and
`reconcileSSOStrategy` gates on it.

The convention holds in today's catalog by inspection, not by rule. An app that
adds a sidecar after its main service, which is the natural place to append, or
that reorders containers for any other reason, silently changes which node the
whole instance treats as the app. For a provider such as Authentik, whose last
container is the LDAP outpost, the convention happens to give the right answer
for LDAP consumers. That is luck, not design.

**Repair.** Declare the primary node, either as a metadata field on the
`containers[]` entry or as the container that owns the routed `port:`, and
validate it in the loader for every app that provides a contract. The loader
already rejects a provider that names an undeclared extra port, so the refusal
path exists.

### 1.4 A rejected dependency edge is discarded (P3, item 46)

`wireInAppEdges` and `wireInterAppEdges` discard the result of `AddEdge`
(`orchestrator/graph_build.go:66,79`). `AddEdge` fails when a node is missing and
when the edge would close a cycle. A discarded error means the consumer has no
edge to its provider, `blockingDependency` finds nothing, and the consumer is
promoted in the same level as the provider it needs.

The planner rejects declared cycles at install time, so the reachable case is a
missing node, for example a provider whose catalog entry was renamed while its
row stayed installed. The result is a login screen that appears before the
identity provider is ready, with no log line that says why.

**Repair.** Log every rejected edge with both node names and the reason, and
count it as a convergence warning. The edge set is load-bearing. It must not
fail in silence.

### 1.5 Each node re-reads the whole apps table, plus every operation row (P3, item 49)

`buildAppState` runs once per node per pass, and it calls `appStore.GetAll`
(`orchestrator/integrations.go:20-70`). `GetAll` then runs `attachOperations`, a
`SELECT` over the whole `operations` table with no filter
(`store/apps.go:406-424`). `buildIntegrations` reads the external registry, which
is another `GetAll`.

One node that declares an integration therefore costs two table reads of every
installed row plus a scan of every operation row, and a stock instance has
enough such nodes that the pass does this tens of times, in front of every
install queued behind them. The resync cost watch
(`orchestrator/resync_cost.go`) measures the result and will eventually name it,
but the cost is structural.

**Repair.** Build one immutable pass snapshot (the app map, the installed set,
the external registry) at the top of `convergeFromStores`, and pass it down. The
pass already reads those values in `convergeFromStores`. This removes a repeated
read and, more usefully, makes every node in one pass agree about the installed
set.

### 1.6 The Authentik resync cost, measured (P3, item 51)

The resync cost watch was firing on a real instance, so the review measured it
instead of reasoning about it. On an idle native stack `apps-authentik-server`
took 5.9s to 6.2s per pass against a 5s budget. Timing each request against the
live identity provider explained all of it: 23 sequential API calls and three
password writes.

| Step | Measured | Note |
|---|---|---|
| `GET flows/instances/{slug}/`, two calls | 0.75s each | Ten times any other read here. One is the login title check, one resolved the LDAP bind flow |
| `GET core/applications/ldap/` | 0.85s | Existence check for the application |
| `set_password`, three accounts | 0.66s each | A server-side hash, and the one step Authentik cannot answer with a read |
| 18 other reads | under 0.3s each | Token, user, group, provider, outpost |

The sum is 5.84s, which is the observed pass. The cost was structural rather
than a leaked cache: the steps are correct and sequential, and each one pays a
latency that belongs to Authentik.

**Repaid in this branch.** The provider list serializer already carries the flow
UUID, the bind modes and the application link, so one read now answers four
questions. The bind flow UUID is memoized and validated against the provider's
own reference on every pass, which makes the memo a cache with a witness rather
than a claim. The four independent groups of steps now run in one `errgroup`,
after the credential and blueprint steps that really do order them. Measured
after the change: 2.18s to 2.30s for the node, 2.65s to 2.73s for the pass, and
no cost signal. The reasoning is in
[`apps/authentik/integration.md`](../../apps/authentik/integration.md), "Resync
cost".

**Left open as item 51.** What remains is one password hash on the critical path
and the 0.75s flow read. The ledger states the witness that would remove the
hash and why it is not worth a persisted fact today.

---

## 2. Shutdown and durability

### 2.1 `Server.Shutdown` is a stub (P2, item 40)

`api/server.go:196` logs "shutting down HTTP server" and returns `nil`. The
`http.Server` is a local variable in `Start` (`api/server.go:173-193`), so
nothing can reach it. No listener closes, no in-flight request drains, and no
event stream ends.

`main.go:92` calls it, prints "server stopped gracefully", and then unwinds two
`defer`s: `stopOrchestrator` (`main.go:71`) cancels the engine context without
waiting, and `main.go:64` closes the database. `Orchestrator.Stop()` exists, waits
for the loop, and is never called outside tests.

So the process reports a graceful stop it did not perform, and it closes the
database underneath a convergence pass that may still be running. The next boot
repairs most of that, which is why it is not user-visible today. It is still a
surface that lies about what it did, and the one shutdown-time write that matters
(the store row of an app mid-removal) is exactly the write that lands in the
window.

**Repair.** Keep the `*http.Server` on `Server`, call `Shutdown(ctx)` on it, call
`orch.Stop()` inside the shutdown budget, and close the database last. Then the
log line is true.

### 2.2 `secrets.json` is written in place (P2, item 41)

`secrets/manager.go:220` writes the whole secret file with a single
`os.WriteFile` and the same call again for `host-agent-api-token`. The file holds
the host secret every OAuth client secret derives from, plus every published app
credential, and `saveLocked` rewrites it whenever a configurator publishes a new
value.

A crash or a power loss inside that write leaves a truncated file. `Load` then
fails to parse it and returns an error, and `main.go:219-224` exits. Every later
boot exits the same way. There is no backup file and no recovery path, so a
one-millisecond window at the wrong moment is unrecoverable.

The Traefik generator already writes atomically (temp file, then rename), and the
migrations already run in one transaction. This file, the most sensitive one in
the tree, is the exception.

**Repair.** Write to `path.tmp` with mode 0600, `Sync`, then `Rename`. Do the same
for the token file. Keep one `.bak` after a successful rename, and let `Load` try
it before it gives up.

---

## 3. Configuration truth

### 3.1 `BLOUD_BASE_DOMAIN` and `BLOUD_PUBLIC_SCHEME` are dead in production (P2, item 42)

AGENTS.md invariant 9 states the precedence: the stored public URL, then
`BLOUD_SSO_BASE_URL`, then `BLOUD_BASE_DOMAIN`, then the default. It also states
that `BLOUD_PUBLIC_SCHEME` fills in a scheme for the sources that carry none.

`config/config.go:148` gives `BLOUD_SSO_BASE_URL` a default of
`http://localhost:8080`. `hostset.Resolve` tests `in.SSOBaseURL != ""` before it
ever looks at `BaseDomain` or `PublicScheme`. A non-empty default therefore wins
over both, on every fresh install and on every deployment that configures the
address from the environment.

Confirmed with the production input shape:

```text
Input{BaseDomain: "bloud.example.com", SSOBaseURL: "http://localhost:8080",
      PublicScheme: "https", ServedPort: 80}
resolved=http://localhost:8080 issuer=http://sso.localhost:8080
```

The operator sets the documented pair of knobs, and neither has any effect. The
scheme reaches the OIDC issuer, every registered redirect URI, every launch URL,
and the outpost browser URL, so a TLS deployment configured this way is broken at
the identity provider rather than at the browser, which is the hardest place to
diagnose it.

First-run adoption hides the bug for an operator who creates the admin account in
a browser on the public address, because adoption writes `public_url`. A
deployment provisioned from the environment never reaches that step.

**Repair.** Stop defaulting `SSOBaseURL` in `config.Load`. An unset knob must stay
empty, so the next source in the documented order can win. The resolver already
supplies `DefaultPublicURL` when every source is empty, which is the behavior the
default was standing in for. Add a table test for the three env-only shapes.

### 3.2 The address resolver silently degrades to localhost (P3, item 47)

`hostset.Resolver.Get` (`hostset/hostset.go:688-710`) warns and falls back to the
built-in default when the settings read fails or the stored value does not parse.
The choice keeps the instance reachable, which is why it exists.

Every consumer then treats that fallback as a real address change. The container
spec revision moves, so `Ensure` recreates each native-oidc container with a
localhost issuer. `reconcileProvisionedAddress` sees a diff and resets the SSO
nodes. One transient read error therefore buys a burst of container recreates and
a second burst when the next pass reads the row correctly again.

**Repair.** Give the resolver a way to say "unknown" for one read, and let the
orchestrator defer the node work for that pass instead of acting on a value it
knows is a guess. The alternative, one cached last-known-good value, trades this
flap for a staleness bug, so the defer is the smaller change.

---

## 4. Write paths that report success

### 4.1 The AI settings save swallows a credential failure (P2, item 43)

`api/settings_ai.go:159-168` calls `storeAPIKey` and returns `nil` regardless.
`storeAPIKey` (`api/settings_ai.go:215-230`) logs the error and returns nothing.

The handler then answers 200 with the upstream list and the default model. The
operator sees a saved key. The upstream has none, and the first inference request
fails with an authentication error that points at the provider rather than at
Bloud.

The same file states the rule this violates: every store the write touches has to
be wired, "or a default model saved without its upstreams is a setting the
operator cannot see and cannot fix". A key that was not stored is the same class
of setting.

**Repair.** Return the error from `storeAPIKey`, and fail the request before the
success response. The upstream rows and the default model stay written, which is
acceptable because the operator sees the failure and can retry the key alone.

### 4.2 A rotate can store a credential that nothing applies (P3, item 48)

`api/client_credentials_module.go:340` submits the intents only when an
orchestrator is present:

```go
if m.orch != nil {
    ...
}
```

The new value is already written by then, and the response is 200 with the value.
Every settings handler refuses the write with 503 when `m.orch == nil`
(`api/settings_public_url.go:79-82`, `api/settings_timezone.go:67-70`). Rotate
does not, so a degraded instance hands out a credential no configurator will
read.

The same shape appears in `appsModule.Uninstall`: it accepts any name and answers
202, with no check that the app exists. `applyUninstallIntent` then logs "failed to
mark app as uninstalling" and the request has already been accepted.

**Repair.** Move the orchestrator check above the write in the rotate handler, and
answer 404 for an uninstall of an app that is not installed. The rule is one
sentence and it now has three call sites: a write whose effect cannot be applied
is refused, not accepted.

### 4.3 The catalog ID is not validated against the disk layout (P3, item 50)

`catalog/loader.go:156-158` checks that `name` is non-empty. That value becomes
`dirs.AppDataDir(dataDir, name)`, a `{{appDataDir}}` render, and a container
label. A metadata file that names an app `../..` therefore resolves outside the
apps tree, and "clear data" removes the resolved path.

The catalog is trusted input, so this is defense in depth rather than a live
hole. The correction is already written down twice in the tree:
`api/app_loading.go:38` validates a name against `^[a-z0-9][a-z0-9-]*$` before it
touches a path, and `container.validContainerName` does the same for containers.

**Repair.** Move that pattern to one exported helper, use it in the loader for
`CatalogID`, and reuse it in `dirs.AppDataDir` as a guard.

---

## 5. Security hardening

### 5.1 Session cookies have no `Secure` flag (P2, item 44)

`api/auth_flow.go:35-42` and `api/auth_flow.go:225-231` set the state cookie and
the session cookie with `HttpOnly` and `SameSite=Lax`, and no `Secure`.

Invariant 9 allows a TLS terminator in front of Bloud, and the derived URLs
already carry the https scheme from the public address. The cookies do not follow
it. On such a deployment the session token travels on any plain-http request the
browser makes to the same host, which is the downgrade the flag exists to stop.
An operator who reaches the box by IP or by `localhost` keeps working either way,
because those are plain http by design.

**Repair.** Read the scheme from the live host set, the same way the redirect
base URL is derived, and set `Secure` when the public scheme is https. The
`AuthModule` already holds the resolver (`auth_module.go:133-146`).

---

## 6. What the review found in good shape

A review that lists only defects is not calibrated. These areas were read closely
and held up:

- **The settings write path**, as landed in `4dc1bab`. A save stores the row and
  submits an empty `ReconcileIntent`. No value travels in the intent, so nothing
  can be lost between the write and the pass. The 200 response echoes the
  canonical stored value.
- **The resync watches.** Restart counting and cost counting both observe and
  never withhold, and both state why a cap is unsound. The reasoning is recorded
  where the next reader will find it.
- **The dependency graph guards.** `wire/completeness_test.go`, the node-shape
  test, and the contract-binder table turn three classes of forgotten wiring into
  build failures.
- **The event bus and the dashboard transport.** `Publish` never blocks, a slow
  subscriber is marked for resync, and the frontend connection machine is a total
  transition table with real tests. This is the part of the tree where a silent
  failure was most likely and is now least likely.
- **Migrations and route generation.** One transaction per migration, and an
  atomic write with a byte comparison before it, so a no-op pass writes nothing.

---

## 7. Repayment order

Ranked by risk times cheapness. Item numbers are ledger entries.

| Order | Item | Finding | Why first |
|---|---|---|---|
| 1 | 38 | System drift repair (P1) | Silent, total, and one deleted `if`. |
| 2 | 41 | Atomic `secrets.json` (P2) | Smallest change with the worst tail risk. |
| 3 | 42 | Dead env knobs (P2) | A documented path that does nothing, with a test to prove it. |
| 4 | 39 | Uninstalling target (P2) | The removal path can resurrect an app. |
| 5 | 43 | AI key write (P2) | Three lines and one error return. |
| 6 | 44 | Cookie `Secure` (P2) | The scheme is already available at the call site. |
| 7 | 40 | Real shutdown (P2) | Needs one field on `Server` and one call in `main.go`. |
| 8 | 45, 46 | Primary container and edge errors (P3) | Do them together. Both are about the dependency edge set. |
| 9 | 48, 50 | Write-path honesty, path guard (P3) | Small, and they share one rule. |
| 10 | 47 | Resolver fallback (P3) | Needs an "unknown" return, so it touches every caller. |
| 11 | 49 | Pass snapshot (P3) | Cost only, and it is easier after 47. |
