# Bloud: resource lifecycle review (2026-10-20)

**Reviewer:** research pass on what Bloud creates on disk and what it ever gives
back.
**Scope:** the container runtime boundary (`internal/podman`, `internal/container`),
the orchestrator's create and remove paths, the app data tree (`internal/dirs`),
the secrets and settings stores, `pkg/appasset`, the CLI's dev and validation
runtimes, and the operator scripts (`backup.sh`, `update.sh`, `install.sh`).
**Code under review:** `3bb7e7ab` ("fix(api): see the container runtime in health,
and survive a failed boot (#382)"), `main`.
**Lens:** one question per finding. Something is created, and then what? Does any
path ever delete it, and under whose authority?

**Relationship to prior work.** The earlier reviews covered the security boundary
([2026-09-19](2026-09-19.md)), module shapes
([2026-10-03](2026-10-03-aposd.md)), the app surface
([2026-10-12](2026-10-12-aposd-appsurface.md)), and silent failure
([2026-10-19](2026-10-19-reliability.md)). This one asks the storage question:
Bloud is a long-lived process on a home server, and a home server has one disk.
Two findings overlap the ledger ([`../operations/tech-debt.md`](../operations/tech-debt.md)):
networks are ledger item 22, and the dead clear-data path is
[tech-debt-repayment.md PR 10 item 2](../plans/tech-debt-repayment.md). Both are
referenced here rather than duplicated.

**Result.** Eleven findings. Two are P1: nothing in the product ever removes a
container image, and no surface can reclaim the data directory an uninstalled app
leaves behind. Five are P2: image-declared `VOLUME` paths silently become
anonymous podman volumes outside the backup, container removal does not remove
those volumes, networks are never removed, no container carries a log limit, and
an uninstall never deletes the credentials it minted. Four are P3: no disk
preflight, no eviction for the asset cache, backup archives kept forever by
default, and a documented orphan sweep that does not exist.

The structural point is in section 7. Bloud has a create path and a delete path
for containers, and nothing else. There is no garbage collector, and the
orchestrator, which is the only component that knows what is still wanted, never
looks at the disk.

**Status since publication.** Nothing. This is the snapshot.

**Method note.** Every code claim was read at the line named in its evidence
column. Every size claim was measured on a live native-backend runtime with 29
managed containers on 2026-10-20. The commands are in the appendix. No command
in this review changed any state.

---

## 0. What one instance holds today

The measurement is a developer workstation running the native backend. It is a
young instance: every image in its store is a version the catalog still declares,
so the growth this review describes has not happened yet on this machine. That is
the point of section 1.

| What | Measured | Bound Bloud sets |
| --- | --- | --- |
| Container image store | 25 images, 22.13 GB | none |
| `~/.local/share/containers` | 23 GB | none |
| Container writable layers | 29 containers, 56.48 MB | none |
| Podman local volumes | 22, of which 6 are attached to a container | none |
| Journald (container logs plus host-agent) | 3.6 GB | journald's own policy, not Bloud's |
| Sum of the `estimatedSizeMB` the catalog declares (25 of its 26 apps) | 21,062 MB | n/a (a declared estimate) |

The catalog pins a specific version of every image
(`npm run check:image-pins`). That is the right policy, and it has a cost the
runtime does not pay: every pin bump is a new image, and the old one stays.

---

## 1. The image store

### 1.1 Nothing in the product removes an image (P1)

`internal/podman` has two image calls: `PullImage` (`pull.go:182`) and
`ImageSize` (`client.go:242`). There is no remove, no prune, and no list. The
`Runtime` interface (`internal/container/runtime.go:92-104`) offers `Ensure`,
`Remove`, `EnsureNetwork`, `Inspect`, `ListContainers`, and `Exec`, and the
`podmanClient` under it (`runtime.go:131-144`) adds pull, create, start, remove,
and `RemoveHostPath`. Neither has an image delete or a prune, so nothing anywhere
can.

The consequence is a monotonic store. `replaceContainer`
(`internal/container/runtime.go:226-248`) pulls the new image, removes the old
container, and creates the new one. Podman keeps the previous image because it is
still tagged: `immich-server:v3.3.3` and `immich-server:v3.3.4` are two images,
and both are named. Only an untagged image is dangling, and Bloud's pin policy
means a bump never untags anything.

Measured cost per bump on the live instance: the ten largest images run 780 MB to
2.8 GB. A catalog-wide version bump is a multi-gigabyte step function, and the
only way back is a human running `podman image prune -a` by hand, which is wrong
(see 1.2).

This is also the one finding that grows without any operator action. Every other
finding needs an uninstall, a crash, or a settings change.

**Smallest repair.** A catalog-aware image GC owned by the orchestrator, section
7. It is precise work, not a prune: Bloud knows the exact set of image references
every installed app declares, so it can delete what nothing declares instead of
deleting everything nothing is using.

### 1.2 `podman system prune` does not reach the case, and the CLI says nothing about it (P3)

`./bloud reset` runs `podman rm -f $(podman ps -aq)` and `podman system prune -f`
(`cli/dev_reset.go:96-106`). Per [`podman-system-prune(1)`](https://docs.podman.io/en/latest/markdown/podman-system-prune.1.html),
that removes stopped containers, unused networks, and **dangling** images. A
Bloud image left behind by a pin bump is tagged, so it survives. The one command
in the repository that looks like a garbage collector reclaims none of the growth
in 1.1.

`./bloud reset` also never runs on a real instance, so the operator has no
documented reclaim path at all. `docs/operations/backup-restore.md` and
`docs/operations/packaging.md` describe update and restore and never mention disk.

**Smallest repair.** Document the truth in `docs/operations/`, and name the
precise command rather than the blunt one. Then replace it with 1.1.

### 1.3 No install checks the disk, and the field that would say how much is unused (P2)

`catalog.Resources` declares `MinRam`, `MinDisk`, and `GPU`
(`internal/catalog/models.go:227-232`). No `apps/*/metadata.yaml` sets any of
them, and no Go code reads them. The only reader is the JSON tag.

The install path does have a size estimate: `estimatedSizeMB` is declared per app
and filled from the local image size when absent
(`internal/api/apps_module.go:145-163`). The dashboard shows it on the catalog
card (`web/src/lib/components/CatalogAppCard.svelte:29`). Nothing compares it
with the free space on the filesystem. A user can install a 5 GB app onto a full
disk, and the failure will surface as a container that will not start.

The only disk surface is `GET /api/system/storage`
(`internal/system/monitor.go:114-127`), which reports `/` used, total, free, and
percent. The Storage widget shows one bar and turns it red at 90 percent
(`web/src/lib/widgets/Storage.svelte`). It does not say what is using it, and it
does not know the image store is a directory.

**Smallest repair.** Two steps, both small. Reject an install when the estimate
exceeds the free space minus a floor, and name both numbers in the 400. Then
break the storage read down: image store, `apps/`, `media/` plus `downloads/`,
and the journal.

---

## 2. Networks, volumes, and the backup blind spot

### 2.1 Image-declared `VOLUME` paths become anonymous volumes that no one owns (P2)

Bloud mounts everything it declares as a bind mount. Every `volumes:` entry in
every `apps/*/metadata.yaml` is a host path, and `toPodmanConfig`
(`internal/container/runtime.go:393-400`) emits `type: "bind"` for all of them.
That is a good design, and it hides one thing: an image can declare a `VOLUME`
that Bloud never declares, and podman then creates an anonymous volume for it.

Six such volumes sit on the measured instance.

| Container | Anonymous volume path | What lives there |
| --- | --- | --- |
| `apps-authentik-redis` | `/data` | `dump.rdb` |
| `apps-immich-redis` | `/data` | `dump.rdb` |
| `apps-paperless-ngx-redis` | `/data` | `dump.rdb` |
| `apps-affine-redis` | `/data` | `dump.rdb` |
| `apps-immich-server` | `/data` | empty on this instance |
| `apps-radicale` | `/var/lib/radicale` | the parent of the mounted `collections` tree |

Three consequences follow, and none of them is about disk.

1. **The data is outside the backup.** `backup.sh` archives `$BLOUD_DATA_DIR` and
   excludes `./.local/share/containers` (`backup.sh:297`). Anonymous volumes live
   under that excluded path. Anything an app writes there is invisible to
   `backup.sh` and to `restore.sh`.
2. **The data resets on every recreate.** A new container gets a new anonymous
   volume. Redis loses its persisted state on every image bump, every `TZ` save,
   and every spec change. Nothing reports that.
3. **The old volume is orphaned forever.** See 2.2.

The escalation condition matters more than the finding. If any installed app's
user-visible state lands in an anonymous volume, this is a backup-coverage P1.
The check is one command per app: `podman inspect <container>` and read the
`Type: volume` mounts, then ask whether the app would lose anything there on a
restore. Immich's `/data` is empty on the measured instance, which is not an
answer about immich in general.

**Smallest repair.** A catalog lint, run in the fast tier: for every image in the
catalog, compare its declared `VOLUME` paths with the mounts its metadata
declares, and fail on a `VOLUME` that is neither mounted nor explicitly waived.
The exception table is the same shape as `EXCEPTIONS` in
`scripts/pinned-images.mjs`: one entry per waiver, with a reason, and an entry
that matches nothing is itself a failure.

### 2.2 Container removal never removes the anonymous volumes it created (P2)

`PodmanRuntime.Remove` calls `RemoveContainer(ctx, name, true)`
(`internal/container/runtime.go:268`). `RemoveContainer`
(`internal/podman/client.go:371-394`) sets only `force=true` on the DELETE. It
never sets the volumes parameter. Per
[`podman-rm(1)`](https://docs.podman.io/en/latest/markdown/podman-rm.1.html),
`-v, --volumes` is what removes anonymous volumes, and it is opt-in.

The measured store shows the result: 22 local volumes, 6 attached to a running
container, 16 attached to nothing. Those 16 are the residue of recreates on this
one machine. They are small today (4 KB to 20 KB each) only because the images
involved write little there.

**Smallest repair.** Pass the volumes flag on the delete call, and scope it to
anonymous volumes. Bloud names every volume it intends to keep, so an anonymous
volume is by definition one Bloud did not ask for. Verify the exact query
parameter against the API version the client pins (`/v5.0.0`, see
[`api.html`](https://docs.podman.io/en/latest/_static/api.html)); the CLI flag is
`-v`.

### 2.3 Networks are created and never removed (P2, ledger item 22)

`ensureNetworksForContainer` calls `EnsureNetwork` for every user-defined network
(`internal/engine/orchestrator/execution.go:397-418`). The `Runtime` interface has
no `RemoveNetwork` (`internal/container/runtime.go:93,141`), and no uninstall
path mentions a network. An uninstall of Immich leaves `immich-internal` behind;
an install of a different app that reuses the name gets the old network with
whatever drivers and attachments it accumulated.

Ledger item 22 records this and records the part that is closed: the container
half now has `reconcileCatalogUpdates` and `pruneContainer`. The network half has
no owner.

**Smallest repair.** `RemoveNetwork` on the runtime, then a delete after the last
container that named it is gone. The rule must be "no live container names it",
never "no metadata names it", because two apps can share a network by declaration.

---

## 3. App data

### 3.1 Every dashboard uninstall keeps the data directory, and nothing can reclaim it (P1)

`removeMultiContainerApp` deletes `dirs.AppDataDir(...)` only when `clearData` is
true (`internal/engine/orchestrator/removal.go:120-126`). Keeping the data is the
right default: those bytes are the operator's photos, calendars, and documents.

The problem is the other half. There is no way to reach a clear-data uninstall,
and no way to reclaim an orphan.

| Path | What it does |
| --- | --- |
| Dashboard uninstall | `uninstallApp(name)` posts with no body (`web/src/lib/clients/appClient.ts:31-33`), so `clearData` is false |
| `POST /api/apps/{name}/uninstall` | accepts `clearData` (`internal/api/apps_module.go:537-556`); no caller in the tree sends it |
| `appsModule.ClearData` | the only orphan reclaimer (`internal/api/apps_module.go:269-300`); **no route registers it** |
| `ClearAppDataIntent` | declared and compile-asserted (`internal/engine/orchestrator/intent.go:65-74,191`), dropped by the `applyIntents` switch (`pipeline.go:20-31`) |
| `TestAPI_ClearData_NotFound` | posts to `/api/apps/nonexistent/clear-data` and asserts 404 (`api_test.go:837-841`). It passes because the route does not exist |

So the API advertises a capability no client uses, the one method that could
reclaim an orphan is unreachable, and the test that appears to cover it is
vacuous. [tech-debt-repayment.md PR 10 item 2](../plans/tech-debt-repayment.md)
already orders the deletion of this dead path, and one half of its warning is now
stale: `ClearData` resolves `dirs.AppDataDir(m.dataDir, name)`, not the catalog
directory. The method is safe. It is just unreachable.

The user-visible result: uninstall Immich from the dashboard, and its upload tree
stays under `apps/immich/` forever, with no tile, no size, and no button.

**Smallest repair.** Make the uninstall a choice in the dashboard, with the size
of what is kept in the label. Then wire clear-data as an orchestrator intent, per
the plan's rule that the single writer resolves the data-dir path, and delete the
vacuous test.

### 3.2 The orphan sweep under `apps/` that the doc describes does not exist (P3)

`internal/dirs/dirs.go:36-40` states that uninstall "reaches `AppDataDir(<app>)`
and the orphan sweep under `apps/`". There is no such sweep. The only mechanisms
are the `clearData` branch in removal and the unreachable `ClearData`. A
directory under `apps/` whose app is gone, because the uninstall died halfway,
because the app was dropped from the catalog, or because it was copied in by hand,
outlives everything.

This is a doc bug and a missing feature at once. The code is honest; the comment
is not.

**Smallest repair.** Either write the sweep (section 7 gives the safety rule) or
correct the comment to name the two paths that exist.

### 3.3 What is deliberately kept (no finding)

Three retentions are decisions, not gaps, and they are recorded where they are
made.

- Shared trees outlive both of their apps, and `dirs.go:32-40` says so and why:
  what is in there is someone's uploads.
- `media/` and `downloads/` are excluded from a backup by default, and
  `docs/operations/backup-restore.md` documents `--include-shared`.
- `restore.sh` and `backup.sh` refuse to run against a live writer, and the
  archive is written only after `tar` succeeds.

---

## 4. Logs and caches

### 4.1 No container carries a log limit (P2)

`toPodmanConfig` (`internal/container/runtime.go:363-402`) sets name, image, env,
hosts, labels, networks, entrypoint, command, restart policy, and shm size. It
sets no log configuration, and no metadata field exists to ask for one. Every
managed container therefore inherits the host's `containers.conf` default.

On the measured instance the default is journald
(`podman inspect` reports `driver=journald`), and the journal holds 3.6 GB. That
is bounded, but by systemd's retention policy, which Bloud neither sets nor
reads, and which does not shrink when a container is removed.

The dev VM is worse. `dev/lima.yaml:91-96` writes
`log_driver = "k8s-file"` into the guest's `containers.conf`. A k8s-file log is a
plain file under the podman storage tree with no rotation, and nothing in the
repo passes `--log-opt max-size`. A chatty app fills the Lima VM disk, and the
symptom is a container that cannot write, far from any cause.

**Smallest repair.** Add a log limit to the container spec, with a per-container
metadata override, and set a default small enough for a home server. Then set the
same limit in `dev/lima.yaml` so dev and production agree.

### 4.2 The asset cache has no eviction (P3)

`pkg/appasset` keeps a content-addressed cache at `<data>/asset-cache`
(`internal/appconfig/register.go:127`, `pkg/appasset/cache.go:12-48`). The key is
the SHA-256 of the payload, so a new pinned version is a new file and the old one
stays. The only delete is `deleteCache` on a checksum mismatch
(`pkg/appasset/install.go:57`).

The cache is small and it buys a real thing: a re-install does not re-download.
It is unbounded only in the number of versions one operator has run, which is a
slow leak. It is also invisible: nothing reports it, and it sits inside the tree
`backup.sh` archives, so every archive carries a copy of every cached asset.

**Smallest repair.** Keep the newest N entries per asset name, or drop cache
entries no installed app's `Asset.SHA256` names. The second rule is the same
catalog-aware GC as 1.1, applied to a directory.

### 4.3 `backup.sh` keeps every archive by default (P3)

`keep=0` means "keep all" (`backup.sh:66`), and `prune_archives` returns
immediately at zero (`backup.sh:262-272`). Each archive is a gzip of the whole
data directory. `update.sh` forwards `--keep` when given
(`update.sh:60-63`) and does not default it.

A scheduled backup with no `--keep` fills the disk it is protecting. The flag
exists and the docs name it, so this is a default, not a missing feature.

**Smallest repair.** Default `--keep` to a small number, print the retained count
on every run, and say in `docs/operations/backup-restore.md` that a rotation is a
choice the operator must make once, not per run.

---

## 5. Credentials

### 5.1 An uninstall never deletes the secrets it minted (P2)

`Manager.DeleteAppSecrets` exists (`internal/secrets/manager.go:457-458`) and is
called for external apps (`orchestrator/external_apps.go:166`) and for the
inference migration (`internal/inference/migrate.go:96`). No catalog-app
uninstall calls it. `removeMultiContainerApp` removes containers, graph nodes,
and (optionally) the data directory, and never touches the secrets store.

Only two configurators implement `configurator.Remover` at all
(`apps/homeassistant/companion.go:193`, `internal/appconfig/traefik.go:139`), and
neither clears secrets. `apps/configtest` asserts that a configurator which
implements `Remover` is a declared teardown owner, so the surface is honest. It
just does not include credentials.

The result is bounded per app name, because a reinstall writes the same keys. It
is still wrong twice: credentials for an app that is no longer installed stay on
disk, and an app dropped from the catalog leaves its scope forever.

**Smallest repair.** Call `DeleteAppSecrets(app.CatalogID)` in the uninstall
path, after the containers are gone. It belongs to the same decision as
`clearData`: an operator who keeps the data may also want to keep the credential
for a reinstall, so make it the same flag and say so.

---

## 6. What is in good shape

The create and delete path for containers is careful, and the bounded stores are
bounded on purpose.

- **One row per app and node, not one per event.** `operations` has
  `PRIMARY KEY (app_name, node)` (`internal/schema/schema.sql:84-96`), so a
  thousand convergence passes write one row. This is the pattern the image and
  volume stores should copy.
- **Sessions expire.** `DELETE FROM sessions WHERE expires_at <= ?`
  (`internal/store/sessions.go:167`) runs as a purge, not a hope.
- **Routing is one file, rewritten.** `traefikgen` writes a temp file and renames
  it (`internal/traefikgen/generator.go:49-55`), so no stale per-app file can
  accumulate.
- **SSO objects are deprovisioned.** `deprovisionAppSSO`
  (`internal/engine/orchestrator/removal.go:14-55`) reads the stored strategy and
  deletes the provider, and it works after the catalog entry is gone.
- **A resync that changes nothing writes nothing.** `managedfile` reports
  `changed=false` on identical bytes, and `Ensure` compares the spec revision
  before it touches a container. Steady state is a read.
- **Removal handles mapped uids.** `removeAppData` goes through
  `RemoveHostPath` (podman unshare) because a postgres-owned tree is undeletable
  by the host user, and it runs after the containers are gone on purpose
  (`removal.go:128-147`).
- **Destructive runtime calls check ownership.** `isManaged` gates every remove
  (`runtime.go:274-276`), so a name collision cannot destroy a foreign container.
  Any GC must keep that gate.

---

## 7. The shape a fix has to take

Bloud has no GC, and the reason is not laziness. Invariant 1 makes the
orchestrator the only writer of lifecycle state, and a GC is a writer. So the GC
has to be the orchestrator's, or it has to be nothing.

**One owner.** A maintenance pass inside the orchestrator, run after a lifecycle
drive and on its own idle timer, in the same shape as `selfheal.go`. Never during
bootstrap (invariant 5). Never from an API handler.

**The input is intent, not a scan.** The pass computes the wanted set from what
Bloud knows it has: the image references in every installed app's metadata, the
live container set, the live network set, the volume set, the names under `apps/`,
and the `Asset.SHA256` values the installed configurators declare. Then it deletes
what is outside that set and older than a grace period.

**Rules, each with a never clause.**

| Resource | Delete when | Never when |
| --- | --- | --- |
| Image | no installed app declares the reference, no container uses it, and it was pulled more than N days ago | any installed app declares it, or the app is installed but its container is down |
| Anonymous volume | no container references it | any container references it, or it is named (Bloud names nothing it does not want) |
| Network | no live container names it | any live container names it, including another app's |
| `apps/<dir>` | no installed app and no catalog app names it, and it is older than N days | it is a shared tree, a media or downloads root, or the name is unknown and young |
| Asset cache entry | no installed configurator declares the digest | it is the newest entry for its asset |
| App secrets | the app is uninstalled and `clearData` was set | the data was kept |

**Report before it deletes.** Three steps, in this order: a report endpoint and a
`WARN` line naming every candidate and its size, then a setting that turns
enforcement on, then default-on. The report is the product. An operator who can
see 8 GB of old images and one command to drop them is not the same customer as
one who suspects the install is broken.

**Budget and failure policy.** Same rule as the operation recorder: best effort,
never fail the pass, log the reason. Cap the wall clock, because a GC that holds
the loop is worse than one that never runs, and the resync cost watchdog already
proves the engine can measure this (invariant 2, `resync_cost.go`).

**Keep the ownership gate.** Every delete goes through the `isManaged` check the
container path uses. A GC that guesses is worse than a GC that never runs.

---

## 8. Repayment order

1. **2.2, the anonymous-volume flag.** One parameter, and it stops the leak that is
   already visible on a young machine.
2. **3.1, the uninstall choice and the clear-data route.** The only finding here a
   user can feel, and the plan for it is already written.
3. **1.1 with 7, the catalog-aware GC, report-only first.** The largest reclaim,
   and the report makes the rest of the list reviewable.
4. **2.1, the `VOLUME` lint.** Fast-tier, cheap, and it decides whether the backup
   blind spot is P2 or P1.
5. **4.1, the log limit.** Small, and it bounds the largest single number in
   section 0.
6. **5.1, secrets on uninstall.** Small, and it is a hygiene debt that compounds
   silently.
7. **1.3, 2.3, 3.2, 4.2, 4.3.** Each is one small change, and 2.3 is already
   ledger item 22.

Every finding here is filed in the ledger as items 53 to 63, in
[`docs/operations/tech-debt.md`](../operations/tech-debt.md), section "Resource
lifecycle review (2026-10-20)". The mapping, ledger item first: 53 is 1.1, 54 is
3.1, 55 is 2.2, 56 is 2.1, 57 is 4.1, 58 is 5.1, 59 is 1.3, 60 is 4.2, 61 is 4.3,
62 is 3.2, and 63 is 1.2. Item 22 (networks, finding 2.3) and item 16 (the dead
`ClearAppDataIntent`, half of finding 3.1) already existed and gained a pointer
here instead of a duplicate.

---

## Appendix A: how the numbers were taken

All read-only, on a native-backend runtime with 29 managed containers, 2026-10-20.

```bash
podman system df                       # images, containers, volumes, reclaimable
podman images --format '{{.Repository}}:{{.Tag}} {{.Size}}' | sort
du -sh ~/.local/share/containers       # the whole podman store
journalctl --disk-usage                # container logs plus host-agent
podman volume ls                       # 22 anonymous volumes, hex-named
# which containers hold an anonymous volume, and where
for c in $(podman ps -a --format '{{.Names}}'); do
  podman inspect "$c" --format '{{range .Mounts}}{{if eq .Type "volume"}}{{.Name}}->{{.Destination}} {{end}}{{end}}'
done
# images the store holds that the catalog no longer declares: none, today
grep -h "image:" apps/*/metadata.yaml | sed 's/.*image: *//' | sort -u
```

## Appendix B: external sources

- [`podman-rm(1)`](https://docs.podman.io/en/latest/markdown/podman-rm.1.html):
  `-v, --volumes` removes anonymous volumes associated with the container, and
  named volumes are out of scope. It is opt-in.
- [`podman-volume-prune(1)`](https://docs.podman.io/en/latest/markdown/podman-volume-prune.1.html):
  by default only anonymous unused volumes are removed, and an anonymous volume
  is one created with a container.
- [`podman-image-prune(1)`](https://docs.podman.io/en/latest/markdown/podman-image-prune.1.html):
  dangling by default, `--all` for every image no container uses.
- [`podman-system-prune(1)`](https://docs.podman.io/en/latest/markdown/podman-system-prune.1.html):
  stopped containers, unused networks, dangling images.
- [Podman REST API](https://docs.podman.io/en/latest/_static/api.html): the libpod
  API surface the client pins at `/v5.0.0`.
