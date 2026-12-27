> Status: draft

# Plan: Contract conformance, golden snapshots, and versioning

## Problem

Bloud holds the integration knowledge between apps: which API key, which OIDC
client, which LDAP wiring. A **contract** is the unit of that knowledge
(`services/host-agent/internal/catalog/contracts.go:12`). Two machines must
agree about every contract, and nothing today proves that they agree:

1. **A configurator's emitted bytes are not pinned.** The conformance harness
   (`apps/configtest/configtest.go:225`) asserts behavior only: PreStart is
   offline, PreStart is idempotent, nil deps do not panic, teardown is honest,
   and the port matches metadata. It never asserts what bytes PreStart writes.
   A configurator can change a generated config file and every test stays green,
   while a consumer that parses the file breaks.

2. **PostStart is not exercised at all.** `configtest.Run` calls no PostStart
   assertion. A configurator can make PostStart non-idempotent or dial the wrong
   endpoint and nothing in the fast tier sees it.

3. **Coverage is registry-driven, not catalog-driven.** The completeness test
   (`apps/conformance_test.go:116`) pins the table against `NodeNames()`
   (`apps/registry.go:66`), which is a hand-maintained list. A new app directory
   with a `metadata.yaml` and a `registration.go` that forgets a `NodeNames()`
   entry is caught by `TestRegisterAll` (`apps/registry_test.go`), but a new app
   whose SSO or contract variant is not exercised is caught by nothing: each
   table row runs one variant, not both.

4. **A contract change has no reviewed diff.** The contract table
   (`contracts.go:49`) is plain Go. `TestContractBindersComplete`
   (`services/host-agent/internal/engine/orchestrator/contract_binders_test.go:25`)
   and `TestShippedCatalog_ContractDeclarationsAreComplete`
   (`services/host-agent/internal/catalog/contract_declarations_test.go:23`) catch
   a forgotten binder or a missing declaration, but a change to a contract's
   `Secrets`, `Values`, or `SatisfiedBy` that keeps the table self-consistent
   lands without a diff a reviewer can read.

This plan designs a conformance gate that closes all four gaps, and it states a
decided position on contract versioning and capability negotiation.

## Design

### Decision 1: golden snapshots of PreStart output

**What is snapshotted.** The bytes each configurator's `PreStart` writes into
its `AppState.DataPath` and `AppState.BloudDataPath`, given a fixed synthetic
`AppState`. That is the config the app's own container boots from: the
`config.yaml`, `.env`, `dotenv`, `ini`, and template files the configurator
renders from resolved contract bindings and OIDC or LDAP output.

The synthetic `AppState` is the same one the conformance table already builds
in `stateForSpec` (`apps/conformance_test.go:167`): fixed OIDC, LDAP, `appApi`,
`agentApi`, and `mediaServer` bindings with literal values such as
`conformance-secret` and `http://app.localhost:8080/mCallback`. The golden test
adds one input the current harness omits: a deterministic
`configurator.AppSecretsProvider` that returns a fixed literal for
`GenerateAppAdminPassword`, `GetAppSecret`, and `GetAppContractValue`. With a
deterministic secret provider and a fixed `AppState`, the only per-run variance
is the absolute path of the two temp directories.

**Where the golden files live.** Under `apps/<app>/testdata/golden/<node>/`,
mirroring the relative paths of the files PreStart wrote. One golden file per
written file. A binary file is stored verbatim; the diff message then says
"binary files differ" instead of a text diff.

**How they are regenerated.** A `-update` flag on the golden test, following the
Go convention. From `apps/`, `go test . -run TestConformanceGolden -update` rewrites the
golden tree from the current output, and the author reviews the diff before it
lands. Without `-update`, a mismatch fails.

**How a diff fails the test.** The test renders to a temp dir, walks every file
written, normalizes it, and compares byte-for-byte against the committed golden.
On a mismatch it prints the file path and a unified diff, and names the command
that regenerates it. A file written with no golden counterpart, or a golden
file no longer written, also fails.

**Normalization.** One rule, and it is mechanical: replace the absolute temp
`DataPath` with the literal `{{DATA_DIR}}` and the absolute temp `BloudDataPath`
with `{{BLOUD_DATA_DIR}}` before comparing. Nothing else is normalized.
Timestamps, ports, and secrets are fixed by construction: ports and URLs come
from the fixed bindings, secrets come from the deterministic provider, and a
configurator that embeds the current time fails the golden diff. That failure is
a real finding, not noise: a config file that embeds "now" is non-deterministic,
and non-deterministic output is exactly what the snapshot exists to forbid.

**What it must not duplicate.** `configtest.Run` already asserts that a second
PreStart asks for no recreate (`AssertPreStartIdempotent`,
`apps/configtest/configtest.go:303`) and that PreStart makes no network call
(`AssertPreStartOffline`, `apps/configtest/configtest.go:272`). The golden
snapshot does not re-assert either. It adds one new property: the written bytes
are pinned, so a change to the config a consumer parses is a reviewed diff
rather than a silent drift. Idempotency-of-recreate and byte-determinism are
different claims, and a configurator can satisfy the first while breaking the
second.

### Decision 2: the conformance gate over the whole catalog

**What already runs.** The fast tier runs the whole `apps` module through
`go-apps` (`validation.yaml`), which is `go test ./...` with coverage
(`scripts/coverage.mjs`, `measureGo`). That already runs `conformance_test.go`,
`configtest`, `waitbudget_test.go`, and `registry_test.go`. The wait-budget
guard (`apps/configtest/waitbudget_test.go:41`) therefore already fails the
build on a `Within()` at or above `configurator.PhaseBudget`, and on one above
`appclient.MaxWaitBudget`. Nothing in this plan moves it; the plan names it as
part of the gate.

**What is missing, and the mechanism that closes it.**

- *Every app covered.* The completeness test walks the registry. Add a
  catalog-driven completeness test in the `apps` package that walks
  `apps/*/metadata.yaml` directly, and for every app directory that declares a
  `registration.go`, asserts that each node the app registers appears in
  `conformanceTable`. This is the failure the brief asks for: a new app whose
  `metadata.yaml` lands without a conformance row fails the test by name. The
  existing registry-driven test stays, because it catches a row that names a
  node the registry does not register.
- *SSO and LDAP variants.* A row today runs one variant: `WithSSO` rows run with
  OIDC on, other rows run with it off. Add the missing half as a second
  assertion per row: every `native-oidc` or `ldap` app runs PreStart once with
  the provider present and once with it absent, and both runs must produce the
  shape the app promises (the locked-down fallback versus the real config). The
  golden snapshot records both variants, so a change to either path is a diff.
- *PostStart.* `configtest.Run` adds `AssertPostStartIdempotent`: run PostStart
  twice against a fake `appclient` HTTP factory that records and answers each
  dial, and require the second run to make no additional call and write no
  different file. PostStart is the network phase by design, so the assertion is
  "the second pass changes nothing", not "PostStart is offline". The fake
  factory is already the mechanism `OfflineDeps` uses (`configtest.go`),
  extended to answer instead of fail.
- *The wait budget.* Already enforced. No new mechanism.

**Failure messages.** The coverage test fails with:
`app "foo" declares configurators [apps-foo] but has no conformance table row`.
The wait-budget test already names the file and both budgets it compares.

### Decision 3: defer contract version fields

**Recommendation: do not add version fields.** A `version` on a contract, on a
provider offer, or on a consumer declaration would add a second resolution
input. Invariant 15 states that dependencies are a set with no picker and no
resolution input; a version match is a resolution input. The whole catalog also
ships as one unit inside the host-agent binary, so a provider and a consumer
cannot be on different commits. When a contract changes, the change and every
provider and consumer it touches land in the same commit, and the loader rejects
the mismatches at load time (`validateProvides`, `loader.go:308`;
`validateIntegrations`, `loader.go:187`).

**What replaces version fields now.** Three existing checks and one new one:

- The contract table stays the single vocabulary. The loader rejects an unknown
  contract name, secret, or value (`loader.go:308`, `loader.go:477`), so a
  consumer or provider that names something the table dropped fails the load.
- `TestContractBindersComplete` proves every payload-bearing contract has a
  binder, so a new or changed payload cannot silently bind nothing.
- `TestShippedCatalog_ContractDeclarationsAreComplete` proves every
  payload-carrying pairing in the shipped catalog has a matching provider
  declaration.
- **New: a contract-registry diff test.** Serialize the contract table
  (`contracts.go:49`) to a golden file: each contract's `Name`, `Secrets`,
  `Values` with their `AbsolutePath`, `Optional`, and `PathSegment` flags, and
  `SatisfiedBy`. A change to any of these is a reviewed diff. This is the
  plan-time compatibility check that version fields would otherwise provide,
  and it costs one golden file instead of a schema and a resolver branch.

**The trigger that would introduce versions.** A manifest that ships outside
this tree. When an app's `metadata.yaml` can be distributed separately from the
host-agent binary that loads it, a consumer and a provider can be on different
commits, and a contract name alone no longer states compatibility. That is the
event that earns a version field, and it is not the case today.

### Decision 4: no capability negotiation

**Out.** Negotiation is the runtime half of versioning. With versions deferred
and the catalog shipped as one unit, there is nothing to negotiate: a consumer's
`compatible` set resolves against the same catalog snapshot it was declared in.
The one fallback that matters today is already expressed as `SatisfiedBy`
(`inference` promotes from `modelSource`), and it is a declarative fallback, not
a runtime handshake. Negotiation would add a protocol where a declarative
fallback already covers the case.

### Decision 5: the definition of a breaking change

A change is breaking in exactly two ways:

1. **A contract change.** Adding, removing, or renaming a contract `Name`, a
   `Secret`, a `ValueSpec` (or one of its flags), or a `SatisfiedBy` entry.
   Caught by the loader (unknown names fail the load) and by the new
   contract-registry diff test (the change is a reviewed diff).
2. **A configurator output change.** Any change to the bytes a PreStart or
   PostStart writes for a fixed binding. Caught by the golden snapshot test.

Both are breaking for the same reason: a consumer or the app's own container is
configured by those fields or bytes, and a change not accompanied by every
reader in the same commit leaves a mismatch that fails at runtime, far from the
diff.

## Seams

| Change | File | Type |
|---|---|---|
| Golden harness entry point | `apps/configtest/golden.go` (new) | `Case.GoldenNode`, `AssertGolden(t, tc)` |
| Deterministic secrets | `apps/configtest/golden.go` (new) | a fake `configurator.AppSecretsProvider` |
| Golden test + `-update` | `apps/golden_test.go` (new) | walks `conformanceTable`, calls `AssertGolden` |
| Golden files | `apps/<app>/testdata/golden/<node>/` (new) | committed snapshot tree |
| PostStart assertion | `apps/configtest/configtest.go` | add `AssertPostStartIdempotent`, extend `Run` |
| Catalog-driven coverage | `apps/conformance_test.go` | add `TestConformanceCoverageIsCatalogDriven` |
| Variant coverage | `apps/conformance_test.go` | extend `stateForSpec` and `TestConformance` |
| Contract-registry diff | `services/host-agent/internal/catalog/contracts_test.go` (new) | golden of `AllContracts()` |
| Contract-registry golden | `services/host-agent/internal/catalog/testdata/contracts.golden` (new) | committed snapshot |

The fake `appclient` factory for PostStart reuses the dial recorder already in
`configtest.go` (`Recorder`). No change to `pkg/configurator`, `pkg/bindings`,
or the orchestrator is needed: the gate reads the public `NodeLifecycle` and
`AppState` contracts only.

## Phases

### Phase 1: golden snapshots

Land `AssertGolden`, the deterministic secret provider, the `-update` flag, and
a golden tree for every current node. This phase changes no configurator; it
records what they already write. It validates on `go test ./...` in `apps` and
on the whole `apps` fast-tier leg.

### Phase 2: PostStart and variant coverage

Add `AssertPostStartIdempotent` and extend `TestConformance` to run the SSO and
LDAP variants both ways. Apps whose PostStart is genuinely non-idempotent get a
documented exception in the table, held to the same no-op guard the conformance
table already uses for `AllowNetwork` and `AllowRemover`.

### Phase 3: catalog-driven coverage gate and contract-registry diff

Add `TestConformanceCoverageIsCatalogDriven` (walks `apps/*/metadata.yaml`) and
the contract-registry golden diff. This is the phase that turns "the catalog is
covered" from a claim into a failure message, and makes a contract change a
reviewed diff.

Each phase lands and validates independently, and none of them changes runtime
behavior. A change to an app's output therefore shows up in phase 1 or phase 3
as a diff the app author reviews, which is the point.

## Tests and observables

- `TestConformanceGolden` (new): every `conformanceTable` node renders its
  PreStart bytes and matches `apps/<app>/testdata/golden/<node>/`. `-update`
  regenerates.
- `AssertPostStartIdempotent` (new, folded into `configtest.Run`): a second
  PostStart changes nothing.
- `TestConformanceCoverageIsCatalogDriven` (new): a new `apps/*/metadata.yaml`
  with a `registration.go` but no conformance row fails by name.
- `TestAssertWaitBudgetsReachable` (existing): the wait-budget gate, named here
  as part of the conformance gate.
- `TestContractRegistryGolden` (new, in `internal/catalog`): the serialized
  contract table matches its golden file.
- Existing completeness and pairing tests stay and keep their exact failure
  text.

An example failure message, from the golden test:

```
--- FAIL: TestConformanceGolden/apps-radarr
    golden.go:91: config/config.yaml differs from golden; run
        go test . -run TestConformanceGolden -update
        and review the diff:
    --- apps/radarr/testdata/golden/apps-radarr/config/config.yaml
    +++ (actual, normalized)
    @@ -1,4 +1,4 @@
    -  url: http://apps-prowlarr:9696
    +  url: http://apps-prowlarr:9999
```

## Non-goals

- **Version fields and a negotiation protocol.** Deferred for the reason in
  Decision 3; the trigger that earns them is a manifest that ships outside this
  tree.
- **A runtime conformance check.** The gate runs at build time in the fast tier.
  It does not run against a live instance, and it does not replace the
  integration tier or `./bloud e2e lifecycle`, which still prove the real
  dependency graph and the browser journeys.
- **PostStart golden snapshots.** PostStart is the network phase; it is held to
  idempotency and offline-dial accounting, not byte pinning. The bytes it writes
  that an app reads at boot are PreStart's job and are already snapshotted.
- **Per-provider golden files for the AI endpoint pool.** The four Settings
  contracts (`inference`, `transcription`, `embeddings`, `tts`) are operator
  rows, not app configurators, so they have no PreStart output to snapshot.
  Their shape is pinned by the contract-registry diff instead.

## Open decisions for the maintainer

1. **Golden file location and one-file-versus-tree.**
   Recommendation: `apps/<app>/testdata/golden/<node>/` as a tree. It stays next
   to the app it pins and diffs as ordinary files. Rejected: a single txtar per
   app, which needs a new convention and reads worse in review.
2. **Whether PostStart non-idempotency gets an exception list or a hard fail.**
   Recommendation: a hard fail first, with the existing exception pattern
   (`AllowNetwork`, `AllowRemover`) available only for a documented reason. Most
   configurators are already written to converge; the few that are not should be
   fixed, not listed.
3. **Which temp path placeholder spelling.**
   Recommendation: `{{DATA_DIR}}` and `{{BLOUD_DATA_DIR}}`, one per path, so a
   reader can tell which root the app wrote under. A single `{{DATA}}` is
   shorter but hides which of the two roots a path belongs to.

## What was not verified

- The exact set of files each of the 36 nodes writes under a synthetic
  `AppState`; the plan records them mechanically in phase 1 rather than guessing
  them here.
- Whether any current configurator's PostStart is non-idempotent; phase 2 runs
  the assertion and reports the list.
- Whether any current PreStart output embeds a timestamp or another
  non-deterministic value; the golden diff in phase 1 will surface each one.
