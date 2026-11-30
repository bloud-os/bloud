# Review: the v0.2.6 release publish (2026-10-28)

**Scope:** how a patch release of an already-tagged commit turned into a burned
version number, three failed publishes, and one manual delete.
**Verdict:** the tool publishes a package whose architecture nothing checks, and
the platform makes the mistake impossible to undo.

## What happened

| Time (PT) | Event |
|---|---|
| 16:14 | `./bloud release check v0.2.6` fails: this clone has no `github` artifact remote. |
| 16:16 | Remote added. `release check v0.2.6` prints `v0.2.6 is ready to publish`. |
| 16:17 | `release publish v0.2.6 --yes` publishes `bloud_0.2.6_arm64.deb`. |
| 16:19 | Reading `install.sh` shows it takes the first `.deb` with no arch match. v0.2.5 shipped `amd64`. The published package is the wrong architecture for an x86_64 home server. |
| 16:20 | The operator deletes the v0.2.6 release. |
| 16:22 | Re-publish of v0.2.6 fails: `tag_name was used by an immutable release`. The name is burned. |
| 20:26 | v0.2.7 carries the same code plus its changelog section, publishes `bloud_0.2.7_amd64.deb`, and becomes `Latest`. |

`install.sh` on a current release resolves to
`.../download/v0.2.7/bloud_0.2.7_amd64.deb`.

## Why the published package was wrong

Three facts that no artifact connected:

1. `parseReleaseFlags` defaults the architecture to the release machine's own
   architecture (`cli/release.go`: `releaseRun{arch: runtime.GOARCH}`). This
   machine is Apple Silicon, so the default is `arm64`.
2. `install.sh` picks the first `.deb` asset of the newest release. It contains
   no `dpkg --print-architecture` call and no arch match, so exactly one
   architecture is shippable per release, and every machine installs it.
3. A Bloud home server is x86_64. v0.2.5 shipped `bloud_0.2.5_amd64.deb`.

Put together: the release machine's CPU decided the customer's package. A
release built on an arm64 laptop hands every x86_64 install a package `apt`
refuses.

## Why nothing caught it

Each layer that should have stopped it had a hole:

| Layer | What it checks | Why it passed |
|---|---|---|
| `./bloud release check` | tag exists, notes render, tree clean, `gh` authenticated, release not already published | architecture is not in the gate at all |
| `./bloud release publish` plan output | prints `architecture linux/<arch>` | it prints the wrong value with the same confidence as a right one |
| `npm run check:image-pins`, fast tier | container image pins | unrelated |
| `docs/operations/releases.md` | the whole publish process | the word `arch` never appears in it |
| `AGENTS.md` | daily loop, ports, invariants | no release architecture rule |
| The release page itself | asset names | `bloud_0.2.6_arm64.deb` looks like a healthy asset |

There is no post-build assertion either. Nothing reads the `Architecture` field
back out of the `.deb`, and the build host has no `dpkg-deb`, so the only
evidence of the architecture is the file name that the same flag produced.

## Why it could not be undone

GitHub release immutability reserves the tag name of every release it has ever
published on that repository. Deleting the release does not free the name:

```text
HTTP 422: Validation Failed
tag_name was used by an immutable release
```

Creating `refs/tags/v0.2.6` on the artifact repository is refused the same way,
while any other tag name succeeds. So the sequence publish, delete, re-publish
is closed, and the only way to ship the same code was the next version number.
That is what turned a wrong flag into a burned release.

Two related facts worth writing down:

- The artifact repository was renamed to `bloud-os/bloud`. `install.sh` and the
  CLI still named the old one at the time and worked only because GitHub
  redirects a renamed repository. A fresh clone had no `github` remote, so
  `release check` failed until one was added by hand.
- `./bloud changelog --check` requires the newest tag and the newest section to
  be the same version. Run before the tag exists, it reports a false problem:
  `the newest tag is v0.2.6 but CHANGELOG.md has no section for it`. The
  documented order (commit, tag, then check) is the only order that passes.

## Process failures in this session

These are separate from the tool gap, and each is cheap to fix:

1. The publish ran before anyone read `install.sh`. The asset list of the
   previous release answered the architecture question in one call, and it was
   available before the publish.
2. The published asset list was not read back after the publish. That is the
   check that would have caught it in ten seconds.
3. A question was asked about how to recover after the damage, not before the
   publish, where the same question would have prevented it.
4. Two probes were run against the live artifact repository (`--help` on a
   subcommand, and a throwaway tag to test ref creation). The tag was deleted
   again, but neither belongs on the release host.

## The fixes

| # | Fix | Shape | Status |
|---|---|---|---|
| 1 | The release architecture is `amd64`, not the host's. | `cli/release.go`: default `--arch` to `amd64`, with the reason at the constant. | done |
| 2 | `release check` refuses a non-`amd64` release. | A gate entry, so the mistake is a failed command rather than a published artifact. | done |
| 3 | Ship both architectures, and let the installer choose. | `release publish` builds `amd64` and `arm64`, `SHA256SUMS` covers both, and `install.sh` selects by `dpkg --print-architecture`. This removes the single-arch constraint instead of guarding it. | open |
| 4 | One command publishes a release. | `./bloud release publish --yes` cuts the version, the changelog section, the commit, and the tag, then builds and uploads. No remote setup, no arch flag, no manual step. | done |
| 5 | Write the rule down. | `AGENTS.md` and `docs/operations/releases.md` name the architecture and why. | done |

Fix 3 is the one that ends the class of failure. Fixes 1, 2, and 5 make the
current single-arch shape safe until it lands.

Fix 4 also closed a gap the plan carried as open: `collect` read pull-request
bodies with `gh`, which cannot read Codeberg, so the section could not be cut
automatically. It now reads the Forgejo API at the host the `origin` remote
names, authenticated by `BLOUD_FORGE_TOKEN` or the git credential store.

## Cost

One version number, one manual release delete, three failed publishes, and
roughly thirty minutes of operator attention, for a release whose only new
content was a changelog section.
