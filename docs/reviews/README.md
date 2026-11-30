# Dated reviews

Every full review of this codebase, oldest first.

A review is a snapshot. It records what was true on its date, against the commit
named in its header. Do not add a finding to a review. New findings go to
[`docs/operations/tech-debt.md`](../operations/tech-debt.md), the one living
ledger for backend debt. Each review carries a status table that names the
findings repaid since it was written, so a reader does not repay a debt that is
already paid.

| Review | Date | Scope | What it found |
|---|---|---|---|
| [2026-09-17.md](2026-09-17.md) | 2026-09-17 | High-level design and architecture | The first full audit. It named the inert install path (C1) and the hardcoded fallback secrets (C4). Both are closed. |
| [2026-09-19.md](2026-09-19.md) | 2026-09-19 | The whole repository: runtime, apps, CLI, frontend, CI, docs | Nine parallel subsystem audits. The P0 was a remote admin bypass through one spoofed header, closed the same day. |
| [2026-10-03-aposd.md](2026-10-03-aposd.md) | 2026-10-03 | The Go runtime, read through *A Philosophy of Software Design* (APoSD) | Module depth and information hiding in the runtime. Its findings became ledger items 26 to 34, and eight of the ten are closed. |
| [2026-10-12-aposd-appsurface.md](2026-10-12-aposd-appsurface.md) | 2026-10-12 | The app-extension surface an app author compiles against | It asked whether the app registries should have to exist at all, after the app-addition-tax plan removed them. |
| [2026-10-19-reliability.md](2026-10-19-reliability.md) | 2026-10-19 | The runtime, the API, and the settings write path, read for silent failures | It found one P1: a system container that dies is never brought back. It also found a stub shutdown, a torn `secrets.json`, two dead address knobs, and three write paths that report success for work they did not do. |
| [2026-10-20-resource-lifecycle.md](2026-10-20-resource-lifecycle.md) | 2026-10-20 | What Bloud creates on disk and what it ever gives back: images, networks, volumes, app data, logs, caches, credentials | It found two P1s: nothing ever removes a container image, and no surface can reclaim the data an uninstalled app leaves. It also found anonymous podman volumes outside the backup, no log limit on any container, and a clear-data path with no route. Section 7 sketches the catalog-aware garbage collector the fixes need. |

| [2026-10-28-release-publish.md](2026-10-28-release-publish.md) | 2026-10-28 | One patch release, end to end: the tool, the checks, and the artifact host | It published the wrong architecture because the release machine's own CPU was the default, and nothing checked the result. The version number could not be reused after the delete, because GitHub immutability reserves the tag name forever. The fixes are an `amd64` default, a gate that refuses any other arch, and a one-command publish. |

## Naming

One file per review, named for its date: `YYYY-MM-DD.md`. Add a short suffix only
where it separates two reviews on the same day or names the lens in use, as
`-aposd` does. The directory says what the file is, so a file name does not
repeat it.
