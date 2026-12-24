# Plan: configurators as signed executables

**Status:** draft, with a working proof of concept
**Last updated:** 2026-10-22

## Problem

A configurator is Go code compiled into the host-agent binary. `apps/registry.go`
blank-imports every app package, and `apps/go.mod` links `pkg` by a `replace`
directive, not a version. The ship boundary is the whole binary.

So an app cannot change without a host-agent release. The measurement in
[appendix A](#appendix-a-measured-churn) shows the cost: 76 of 216 commits that
touch `apps/` (35 percent) are platform changes that dragged app files along.
Three refactors in two days touched 24, 13, and 20 app directories.

Declarative metadata solved the other half of the problem already. Upstream
version drift across all 24 apps cost exactly one commit (`#356`). The remaining
churn is Bloud's own.

We decided that a configurator must stay code. The remaining options are an
in-process plugin loader and an out-of-process one. Go plugins via `.so` are
rejected: they require an exact toolchain match and tolerate no version skew.
This plan covers the out-of-process model.

## Decision

1. A configurator ships as a **signed executable**, not as linked code.
2. The shipping unit is a **lifecycle family**, not a single app.
3. The host drives the executable over a **versioned RPC contract**.
4. The manifest declares **permissions**, and the host enforces what the RPC
   layer can enforce.
5. The host supports **more than one protocol version at the same time**.

## Measured artifact sizes

Builds on 2026-10-22, `CGO_ENABLED=0`, `-trimpath -ldflags="-s -w"`.

| Artifact | Size |
|---|---|
| `apps/radarr` only, no transport | 5,226,680 B (5.2 MB) |
| All 24 apps, no transport | 6,602,936 B (6.6 MB) |
| Transport only, no app code (`go-plugin`) | 10,793,144 B (10.8 MB) |
| `cmd/radarr-plugin`, transport plus one app | 13,627,684 B (13.6 MB) |
| All 24 apps plus transport | 13,836,472 B (13.8 MB) |
| Engine, `dist/payload/host-agent` | 17,535,160 B (17.5 MB) |

Three facts follow, and they decide the shipping unit.

1. **The transport is a fixed cost of 10.8 MB per artifact.** `go-plugin`
   imports the gRPC and protobuf stack unconditionally, even in netrpc mode.
   `go list -deps` counts 100 such packages in a binary that never speaks gRPC.
2. **The marginal cost of an app is about 61 KB.** All 24 apps add 1.4 MB over
   one app with no transport.
3. So the transport is 78 percent of a one-app artifact. Granularity multiplies
   the fixed cost, not the app code.

| Shipping unit | Artifacts | Total bytes |
|---|---|---|
| One bundle, all apps | 1 | 13.8 MB |
| One bundle per family | about 5 | about 61 MB |
| One binary per app | 24 | about 326 MB |

## The shipping unit is one bundle

The earlier draft of this plan said one bundle per lifecycle family. The
measurement rejects it. Five bundles cost 4.5 times one bundle, and they buy
granularity that [appendix A](#appendix-a-measured-churn) says the catalog does
not use: upstream drift across all 24 apps cost one commit.

So ship **one bundle**, and keep version granularity inside it. One binary can
carry two versions of the same app's configurator for about 61 KB extra, and the
manifest selects which one runs for a given app version. That gives per-app
version selection without per-app artifacts.

| Property | One bundle |
|---|---|
| Per-app artifact | no |
| Per-app version selection | **yes**, from the manifest |
| Independent of the engine | **yes** |
| Signed artifacts to manage | 1 |

That is still the goal the plan started from. An app's configurator no longer
needs a host-agent release. It needs a bundle release, which is a much smaller
and more frequent thing.

**Migration is incremental even though the artifact is singular.** The bundle
starts with one family and grows. The in-process registry stays the default
path, so an app that has not migrated keeps working exactly as it does today.

Family boundaries still matter, but as an *extraction* order rather than a
*shipping* boundary, because a family with a shared `pkg/` package is the
cheapest thing to move.

The config-file family does not exist yet. Six apps render a file from bindings
and then write it with a mode and a per-node stamp. Extracting that into
`pkg/configfile` is useful on its own, and it makes that family cheap to move.

## The boundary: what tunnels and what links

`Deps` and `AppState` contain nine function-typed fields. Functions cannot cross
a process boundary. The resolution is to split them by whether the host owns the
resource.

### Tunnelled to the host

| Service | Methods | Why the host owns it |
|---|---|---|
| `Secrets` | `GenerateAppAdminPassword`, `GetAppSecret`, `SetAppSecret`, `DeleteAppSecrets`, `GetAppContractValue`, `SetAppContractValue` | The store holds every credential |
| `Runtime` | `RestartContainer`, `Exec`, `ContainerRunning` | Invariant 1, the orchestrator stays the single writer |

Logging needs no method. `go-plugin` forwards the child's standard error to the
host, and a small `hclog` adapter turns it into structured records, so the
records land in the host log without any protocol surface. The proof of concept
implements that adapter in `pluginlog.go`.

The proof of concept implements `Secrets` and leaves `Runtime` for the migration
step. Radarr's `PreStart` does not call `Runtime`, so the boundary is proven
without it.

### Linked into the plugin binary

`pkg/appclient`, `pkg/appasset`, `pkg/bindings`, `pkg/bootstrap`,
`pkg/managedfile`, `pkg/mcp`, `pkg/mcpwrapper`, `pkg/servarr`, `pkg/slug`,
`pkg/xmlutil`.

This works because invariant 14 keeps host internals out of `pkg/`. The host
already constructs these from nothing: `appconfig/register.go` writes
`HTTP: appclient.Factory{}` and `Assets: appasset.Installer{}`. A plugin binary
constructs the same values itself. If `appclient` still lived under `internal/`,
this contract would have about thirty methods instead of about twelve.

Consequences worth stating:

- A plugin makes its own HTTP calls. It needs network reach and it gets the
  provider address from its bindings, as it does today.
- `PrimaryBaseURL` and `OperatorUsername` stop being functions across the
  boundary. The host sends a value snapshot on each phase call. This is
  equivalent because both phases already run on every pass.
- `PhaseBudget` gets stronger. A hung plugin is a process the host kills, so the
  five-minute ceiling is enforced by the operating system and not only by
  context cancellation.

### The two calls that stay

`Name`, `PreStart`, `PostStart`. Optional: `Remove`, `RevokeSessions`, `Port`.
These are the contract itself.

## Scoped permissions

The current SDK is over-permissive and it does not have to be. Three findings
from the code:

1. `GetAppSecret(appName, key)` takes an app name. The store holds every
   credential. So any configurator can read any app's secret today.
2. `Runtime.Exec` and `Runtime.RestartContainer` take a container name and do
   not check the owner.
3. A plugin that runs as the host user can read `secrets.json` directly. **A
   process boundary gives lifecycle isolation, not security isolation.**

The manifest declares permissions. The default is deny.

```yaml
permissions:
  secrets: own                  # own app only
  contracts: [sso, downloadClient]   # which bindings it may read
  containers: own               # own app's containers only
  paths:
    read:  ["{{appDataDir}}"]
    write: ["{{appDataDir}}", "{{bloudDataDir}}/downloads"]
  network: [own, "sso.localhost:8080"]
```

### What is enforced and what is only declared

| Scope | v1 enforcement |
|---|---|
| Secrets | **Enforced.** The host injects the owning app name. The RPC carries no app name, so a plugin cannot ask for another app's secret. |
| Containers | **Enforced.** The host checks the container's `io.bloud.app` label against the owning app. |
| Contracts | **Enforced.** The host sends only the bindings the manifest lists. |
| Paths | **Declared, not enforced.** The plugin runs as the host user and can open any path. |
| Network | **Declared, not enforced.** No shim in v1. |

So v1 is honest about one thing: a malicious plugin can still read the
filesystem. Two follow-ups close it, in order of cost:

1. Run each plugin under a separate uid with access to `data/apps/<app>/` only.
   The rootless podman setup already needs subordinate uids and user
   namespaces, so the machinery exists.
2. Apply a Landlock path allowlist in the plugin before it runs app code. This
   is Linux-only and it composes with option 1.

Until one of those lands, the signature check is the only real gate. That is why
signing is a hard requirement and not a hardening step.

### The SDK improves rather than wraps

Removing the `appName` parameter from the secret methods is a protocol change.
The in-process v1 keeps today's shape. Protocol v2 carries no app name. That is
the first example of the compatibility rule below.

## Signing and trust

Today `release publish` writes `SHA256SUMS` (`cli/release_publish.go`,
`fileSHA256`). A checksum verifies transport, not authorship.

So each plugin artifact needs:

1. A signature over the artifact, made with a key held offline.
2. Verification before the host loads the artifact, not after.
3. A refusal that names the reason, on failure.

The plugin channel also needs a fourth allowed asset name in
`scripts/artifact-guard.mjs`. The guard currently allows the package, the
installer, and `SHA256SUMS`. Extend it deliberately. Do not loosen it.

The risk is the highest in the product. A plugin binary receives app
credentials, `podman exec` inside a container, and network access to every app.
That is close to full control of the instance.

## Protocol version negotiation

Support more than one protocol version at the same time.

`go-plugin` has this shape already: `VersionedPlugins` maps a protocol version
to a server implementation. The host keeps a shim for each version it still
supports. Do not add a single version that must match exactly. Go plugins,
Python C extensions, and Node native addons all chose that and all ended in
dependency hell.

Two prerequisites do not exist yet:

1. **The host-agent has no version at all.** No `ldflags`, no version package.
   `cli/package.go` builds with `-s -w` only. Add this first. The `.deb` needs it.
2. **`pkg/configurator` has no format constant.** Use the same integer for the
   catalog format and the protocol version, so there is one number to bump.

## Selection

Selection is owned by `docs/plans/catalog-update-reconciliation.md` (Cases D
and E). The shape, restated here only because the boundary must carry it:

```
pick plugin P for app A where
  A.installedVersion  ∈ P.appVersionRange
  host.version        ∈ P.protocolRange
  and prefer the highest P.version
```

Selection must be **lenient** for an unknown version: keep a fallback plugin
that tolerates an unknown version, logs a warning, and still converges. A hard
failure here takes a working app offline because of a matrix gap. A *declared*
incompatibility is a different condition and is surfaced, not worked around;
that distinction is decided in the reconciliation plan.

## Cache layout

```
BLOUD_DATA_DIR/plugins/
  servarr/1.4.2/plugin          signed, digest pinned
  servarr/1.5.0/plugin
  mcpwrapper/2.0.1/plugin
  index.json                    what the artifact host offers
```

The `index.json` document holds both ranges for every bundle. That keeps the
compatibility matrix in one reviewed file instead of 24 metadata files. What
selection does with those ranges is decided in
`docs/plans/catalog-update-reconciliation.md`.

The resource-lifecycle review already records that nothing can delete a
container image, so the store grows on every bump (ledger items 53 and 54). A
plugin cache adds a second store with the same problem. Decide the eviction rule
when the directory is created, not after it fills.

## The update button

This work does not need the button, and the button does not need this work. They
meet in one place: `index.json` tells the host which plugin applies to the
version it offers.

`reconcileCatalogUpdates` already applies an image change with no operator
action. So the button is a **consent and visibility** feature, not a delivery
feature:

1. Set `version:` in every `metadata.yaml`. The field exists in `models.go` and
   no app sets it.
2. Add `update_available` and `available_version` to `installedAppResponse`,
   by comparing `apps.version` to `App.Version`. `apps.version` already exists
   and is written once at install.
3. The button posts the existing install intent. Install is already the upsert,
   with `ON CONFLICT ... version = excluded.version`.
4. For consent mode, treat the installed app version as an operator-owned input,
   the same way `public_url` works under the invariant 1 settings exception. The
   host then records the version it converged to, as it already does for SSO in
   `apps.sso_strategy`, and does not reset a node only because the catalog moved.

## Where the code lives

The proof of concept is a fifth Go module, `pluginboundary/`, linked by
`replace` directives to `apps/` and `pkg/` the same way the other modules are.

It is not in `pkg/` because `pkg/` is the app SDK, and invariant 14 says it
stays free of host concerns. `go-plugin` brings the gRPC stack with it, and an
app author must not inherit that. It is not in `apps/` because `apps/` is the
catalog, and the boundary is not catalog data.

Two packages will eventually need to separate, and the proof of concept keeps
them together only to stay small:

- the **host adapter**, which the host-agent imports;
- the **serve helper**, which a plugin binary imports.

A production split keeps the plugin binary from linking the host adapter and its
sinks, which is also what keeps the bundle at 13.8 MB rather than larger.

A new module needs its own validation entry, because a module scope stops at its
own `go.mod`. `validation.yaml` carries `go-pluginboundary` in the fast tier and
a `pluginboundary/**` inference glob, following the note that already explains
why `go-pkg` exists.

## What the proof of concept shows

`pluginboundary/` in this branch. Five tests pass against one real configurator.

| Claim | How the PoC shows it |
|---|---|
| The host can drive a real configurator out of process | Radarr's `PreStart` runs in a separate process |
| Behaviour is unchanged across the boundary | The test compares `config.xml` element by element and the published `apiKey` |
| The Secrets tunnel works | Radarr publishes its API key, and the test reads it from the host store |
| Secrets are scoped | A write to another app's secret fails, and that app's secret stays absent |
| Version skew is refused | The host refuses protocol 2 when it offers only 99 |
| A hung plugin cannot wedge the pass | A 150 ms budget kills the process after 152 ms |
| The shipped artifact works | The test builds `cmd/radarr-plugin` and drives it end to end |

Observed results:

```
identical 4-element config.xml and identical apiKey across the boundary
refused as expected: incompatible API version with plugin. Plugin version: 2, Client versions: [99]
killed after 152ms
artifact 13627684 bytes, protocol 2, config.xml written through the boundary
```

### What the proof of concept found

Four findings that change a decision or a test.

**1. The shipping unit is one bundle, not one per family.** The transport floor
is 10.8 MB. See [measured artifact sizes](#measured-artifact-sizes).

**2. The existing renderer is not byte-deterministic.** `EnsureExternalAuth`
builds its desired values as a Go map, so the order of the two auth elements it
writes varies between runs, in process and out. The equivalence test therefore
compares elements by name and value. This is not a boundary defect: `HasConfig`
already compares values rather than bytes, which is why the product tolerates it.

**3. Errors lose their type across `net/rpc`.** A Go error becomes a string, so
the sentinel type is gone on the host side. The orchestrator records any
`PostStart` error as a retryable failure, so the reply does not classify it
today. Any future need to treat a transient failure differently from a permanent
one must carry that distinction in the reply struct, not in the error.

**4. The plugin has no context deadline.** `net/rpc` carries no context, so the
plugin runs each phase with `context.Background()`. The host enforces the budget
by killing the process, which the test confirms. That is stronger than the
in-process cancellation it replaces, because a configurator that ignores its
context is stopped anyway.

`go-plugin` also exposes `ClientConfig.SecureConfig`, which verifies a checksum
before the child starts. That is the right hook for the artifact digest. It is
not a signature, so it does not replace the offline key.

### Not in the proof of concept

Signing, uid isolation, Landlock, the runtime tunnel, `index.json`, selection,
the update button, the permission manifest file, and the `pkg/configfile`
extraction.

## Sequencing

1. Give the host-agent a version.
2. Move `pluginboundary` out of the proof of concept and into the tree. Keep the
   in-process registry as the default path.
3. Move one family into the bundle. Servarr is the first candidate: 30 lines of
   data per app, both tests already green.
4. Add signing and verification, and set `SecureConfig` from the digest, before
   any bundle ships from a remote artifact.
5. Add the permission manifest and enforce secrets, containers, and contracts.
6. Add uid isolation or Landlock, then declare the filesystem scope enforced.
7. Add `index.json`, per-app version selection, and the update button.
8. Extract `pkg/configfile` and move that family.

## Open risks

- **The filesystem is not contained in v1.** State this in the release notes.
  Do not describe the plugin boundary as a sandbox.
- **The conformance harness must move.** `apps/configtest` asserts behaviour
  through the public contract. Once the contract is RPC, the harness must run
  over RPC. That is a gain, because it becomes a protocol test, but it is work.
- **Errors are strings across the boundary.** See finding 3 above.
- **The transport is 78 percent of a one-app artifact.** Any decision to add
  artifacts multiplies 10.8 MB. Re-measure before changing the shipping unit.
- **The e2e matrix doubles.** `./bloud validate --tier pr` is about 90 minutes
  when a change selects every leg. Two supported bundle versions roughly double
  the affected legs. One artifact keeps this cheaper than per-family bundles.
- **A second artifact store with no eviction.** See the cache section.
- **Garbage in the plugin protocol is a crash in the host process** unless the
  RPC types are validated on receipt. Validate, do not trust.

## Appendix A: measured churn

676 commits in the window 2026-01-11 to 2026-10-22. The repository squash-merges,
so one commit is one pull request.

| Measure | Value |
|---|---|
| Commits touching `apps/` | 216 |
| Platform-migration commits | 76 (35 percent) |
| Commits touching exactly one app | 111 (51 percent) |
| App configurator code | 9,898 lines across 24 apps |
| App lines touched by the three largest refactors | 5,127 |
| Commits for upstream version drift, all apps | 1 (`#356`) |

A platform-migration commit touches three or more app directories, or touches
`pkg/configurator` or `pkg/bindings`.

`pkg/servarr` is the control case. It has six commits for its whole life and
serves radarr and sonarr, which hold 30 lines of data each. Prowlarr shares only
the HTTP client and keeps a 463-line configurator. So the saving is not commit
count. It is lines edited per migration.

## Sources

- TrueNAS SCALE 24.04 apps documentation, last modified 2025-04-25.
  https://www.truenas.com/docs/scale/24.04/scaletutorials/apps/
  The host IP port binding migration shows that a version range schedules a
  breaking change rather than preventing it.
- TrueNAS forum, "TrueNAS SCALE app version relevancy, installing an older
  version", 2025-01-30.
  https://forums.truenas.com/t/truenas-scale-app-version-relevancy-installing-an-older-version/32672
