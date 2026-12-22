# Releases

A release is a semver tag, and its notes are the matching section of
[`../../CHANGELOG.md`](../../CHANGELOG.md). Nothing publishes a release with
placeholder notes: a tag with no section fails before anything is uploaded.

The commands that carry the process:

| Command | What it does |
|---|---|
| `./bloud changelog --check` | Reports a changelog that cannot be published from. A command in the fast validation tier. |
| `./bloud changelog collect --bump <major\|minor\|patch>` | Gathers the entries of the pull requests merged since the last tag, and writes the next section into `CHANGELOG.md`. |
| `./bloud changelog --notes <v> --out FILE` | Renders the release notes for one version. `./bloud release publish` writes this file. |
| `./bloud changelog --check-pr FILE` | Checks one pull request body for its Changelog section. |
| `./bloud release check [v]` | Reports every reason a publish would fail, and changes nothing. |
| `./bloud release publish [v] --yes` | Builds the `.deb` for `linux/amd64`, writes `SHA256SUMS` and the notes, pushes the tag, and creates the release on it. |

## Every pull request carries its entry

The pull request template has a `## Changelog` section. It takes one bullet per
user-visible change, and each bullet starts with a category:

```markdown
## Changelog

- Added: A searchable time zone picker under Settings.
- Fixed: The waiting page no longer hides an app's own 503.
```

The categories are Added, Changed, Deprecated, Removed, Fixed, and Security. The
text after the colon is a sentence: it appears in the release notes under that
category, next to the sentences from every other pull request. Write `n/a` on
its own line when nothing a user sees changes.

`.github/workflows/pr-changelog.yml` runs this check on every pull request, and
`./bloud changelog --check-pr body.md` runs the same rule on a body you saved:

```bash
./bloud changelog --check-pr body.md
```

**The pull request body is the only copy of the entry.** This repository
merge-commits pull requests, so the subject that lands on `main` names the pull
request and its body is empty. An entry that
is not in the pull request body is recorded nowhere, and the release notes then
omit the change. That is why the check is a build failure rather than advice.

## Cutting a release

A release is cut on GitHub, and merging its pull request is the approval. Open the
**Cut release** workflow, choose the bump, and run it:

```bash
gh workflow run cut-release.yml -f bump=minor
```

That run gathers the entries from the `## Changelog` sections of the pull requests
merged since the last tag, commits `release: v0.2.11` on a `release/v0.2.11`
branch, pushes it, and prints the command that opens the pull request. Run that
command, read the body, then merge it. Nothing is tagged and nothing is published
until you do.

**GitHub does not let Actions open the pull request, and that setting stays off on
purpose.** `Settings → Actions → General → Allow GitHub Actions to create and
approve pull requests` is off, and a run that calls `gh pr create` fails with
`GitHub Actions is not permitted to create or approve pull requests`. With
`required_approving_review_count` at 0, a workflow that could open a pull request
could also merge one, and `main` would stop needing a person. The trade is one
command, and the job summary prints it with the version filled in:

```bash
git fetch origin release/v0.2.11 && git switch release/v0.2.11
./bloud changelog --notes v0.2.11 --out /tmp/notes.md
printf '## Changelog\n\nn/a\n\n## Release v0.2.11\n\n' | cat - /tmp/notes.md > /tmp/body.md
gh pr create --base main --head release/v0.2.11 --title "release: v0.2.11" --body-file /tmp/body.md
```

If the run is re-run after its branch exists, it stops and prints the same
`gh pr create` line rather than cutting the version twice.

Merging it runs the rest, in this order:

| Workflow | Trigger | What it does |
|---|---|---|
| `release-publish.yml` | the merge touches `CHANGELOG.md` | tags the commit that wrote the section, then runs `./bloud release publish`, which builds the `.deb` for `linux/amd64`, writes `SHA256SUMS` and the notes, and uploads them |
| `release.yml` | every push to `main` | builds the `.deb` and keeps it as a workflow artifact, and publishes nothing |

**The tag and the publish are one workflow, because a tag a workflow pushes starts
nothing.** GitHub fires no workflow for an event created with `GITHUB_TOKEN`. An
earlier shape split the two: one workflow pushed the tag and a tag push started the
publish. On 2026-12-02 the merge tagged `v0.2.11` and published nothing, and every
run reported success. The tag had to be published by hand, which is what the
`version` input below is for.

**The release must arrive as a pull request.** A repository ruleset requires every
change to `main` to come through one, and it names no bypass actor, so no workflow
may commit the section to `main` directly. An earlier run pushed
`HEAD:refs/heads/main` together with its tag, and GitHub refused the pair:

```text
remote: error: GH013: Repository rule violations found for refs/heads/main.
remote: - Changes must be made through a pull request.
 ! [remote rejected] HEAD -> main (push declined due to repository rule violations)
 ! [remote rejected] v0.2.11 -> v0.2.11 (atomic transaction failed)
```

`--atomic` rolled the tag back with the commit, so the version was never spent and
the next run cut it again. Tags sit outside that ruleset, which is why
`release-publish.yml` may push one and `cut-release.yml` may not.

The release pull request runs no validation of its own, and none is wanted. Its
diff is `CHANGELOG.md` alone, and every line of it was checked when the pull
request it came from merged. Give its body a `## Changelog` section of `n/a`,
because the per-pull-request check reads every body and does not know what a
release pull request is. The command above writes that section for you.

### From a laptop

The same steps stay available as one command, on `main`, with the pull requests you
want already merged:

```bash
./bloud release publish --yes
```

That run cuts the next patch version, gathers its entries from the `## Changelog`
sections of the pull requests merged since the last tag, commits
`release: v0.2.8`, tags it, builds the `.deb` for `linux/amd64`, writes
`SHA256SUMS` and the notes, pushes the tag, and uploads the release assets. It
runs the gate first, so a dirty tree, a pull request with no Changelog section,
a missing `gh` login, a release that already exists, and the wrong architecture
all fail before anything is built or uploaded.

**The laptop path is second class now, and only in one way.** It publishes a real
release, and it pushes the tag, which the ruleset allows. It cannot push its own
`release: v...` commit to `main`, because that commit would have to arrive as a
pull request. The release then exists on a tag whose commit is on one laptop. Open
the release PR for that version instead, or use the workflow path from the start.

| Flag | What it changes |
|---|---|
| `--yes` | Do it. Without it the run prints the plan, including the section it would write, and stops. |
| `v0.3.0` | Name the version instead of taking the next patch. |
| `--bump minor` | Take the next minor (or `major`) instead of the next patch. |

`./bloud release check [v]` runs the same gate and changes nothing.

The steps are still available on their own, and `./bloud changelog collect
--bump patch` is the one to reach for when a run fails partway: it writes the
section and stops. The rest of this page documents what each step does, which
matters the moment one of them fails.

**`collect` reads the pull request bodies through `gh`.** A GitHub `origin` is the
expected case. `cli/forgejo.go` also reads a self-hosted forge, chosen from the
host `origin` names, for a fork that keeps its pull requests elsewhere.

**`changelog --check` wants the tag to exist first.** It requires the newest tag
and the newest section to be the same version, so run it after `git tag`, not
before. Run early, it reports `the newest tag is v0.2.6 but CHANGELOG.md has no
section for it` about a section you just wrote.

### The release command moves one tag

`./bloud release publish` writes the changelog section, the release commit, and the
tag in your clone. It then pushes that tag to the remote it publishes on, which is
`origin` unless `--remote` or `BLOUD_RELEASE_REMOTE` names another, and uploads the
assets to the release on it.

The tag is pushed before the assets, so a failed upload leaves a tag you can retry
against. The branch is not pushed: `git push origin main` stays a separate act, so
the commit a release names reaches the remote when you decide it does. Under the
ruleset that separate act is a pull request, which is what makes the workflow path
the normal one.

### Finishing a tag that has no release

A tag can be pushed and never published, when the build fails after the tag push or
the runner dies. That version is not spent: GitHub reserves a tag name only once an
immutable release exists. Finish the owed tag rather than cutting past it:

```bash
gh workflow run release-publish.yml -f version=v0.2.11
```

`cut-release.yml` refuses to cut a new version while the newest tag has no release,
so a half-finished release stops the next one instead of hiding it.

### The package architecture is amd64

Published releases carry one `linux/amd64` `.deb`. `install.sh` selects the
asset by the host Debian architecture and fails clearly when the release has no
`.deb` for it, so a second architecture needs no installer change. A home
server is x86_64, and one build serves every machine.

`./bloud release publish` therefore builds `linux/amd64` by default, whatever
the machine that runs it is, and `release check` refuses any other
architecture:

```text
architecture linux/arm64 cannot be published: install.sh hands one .deb to
every machine, and every machine is linux/amd64.
```

Do not pass `--arch` to get around that. The release machine's own CPU is not
an input to the release: an arm64 build published from an arm64 laptop is a
package `apt` refuses on every machine a user has. Passing `--arch` is for a
local `./bloud package` run, not for a publish.

The installer side of that fix is already in place: `install.sh` chooses the
asset with `dpkg --print-architecture`. What remains is publishing both
architectures. Item 3 of
[the 2026-10-28 review](../reviews/2026-10-28-release-publish.md) files it.

`collect` fails, and changes nothing, when:

- a merged pull request has no usable Changelog section. It names them, and you
  add the section to each one and run again.
- no pull request since the last tag carries an entry. A release with nothing to
  say is a release that should not exist yet.
- the version already has a section, or is not newer than the newest one.

Pick the bump by what changed:

| Bump | Use it when |
|---|---|
| `patch` | Fixes only. No new capability, and no change an operator must act on. |
| `minor` | A new capability: an app, a setting, a contract, a command. |
| `major` | A change an operator must act on to upgrade: a data migration with no rollback, or a removed interface. |

### When there is no tag to start from

`collect` takes its starting point from the newest `v*` tag. Pass `--since <ref>`
when the repository has no such tag yet, or when the release should start
somewhere else:

```bash
./bloud changelog collect --version v0.5.0 --since 4aaaccc
```

`v0.5.0` is the first release this process cut, and it started at the commit that
landed the `## Changelog` rule. Without `--since`, `collect` reads the whole
history, and a pull request merged before that rule has no section to contribute.
`collect` names each one and changes nothing, so the fix is the `--since` ref.
It is not an edit to an old pull request.

## Publishing

A tag publishes a release, and the tag comes from a merged release pull request.
The build and the upload run on `ubuntu-24.04`, so the release machine is the same
amd64 machine for every release and for every person who cuts one.

The source and its releases are one repository, `bloud-os/bloud` on GitHub. It
carries the branches, the pull requests, the reviews, the tags that name a
version, and one release per version with the `.deb`, `install.sh`,
`SHA256SUMS`, and the notes.

`release-publish.yml` publishes by running `./bloud release publish`, the same command the
laptop path runs. It did not always: the workflow used to build, checksum, render
notes, and call `gh release create` on its own, and the two paths disagreed about
what a release carries. The command publishes `install.sh` as an asset and points
its notes at `releases/latest/download/install.sh`. The workflow published no
`install.sh` and pointed at `raw.githubusercontent.com/.../main/install.sh`, so the
first tag it published would have shipped an install line naming an asset the
release did not carry. Every release up to `v0.2.10` came from the command, so
nothing published was wrong. `v0.2.11` was the first release the workflow published,
and it carries `install.sh`. There is one path now.

`./bloud release publish` runs these steps, and prints them as a plan when you
leave `--yes` off:

1. The gate: the tag exists, the changelog section renders notes, the tree is
   clean, `gh` is authenticated, and no release exists for that tag yet.
2. `./bloud package` at the tag version, into `dist/`.
3. `git show <v>:install.sh` into `dist/`, so the script and the package come
   from one commit.
4. `SHA256SUMS` over the `.deb`, in the format `sha256sum` writes.
5. The notes: the changelog section, then the install block.
6. `git push <remote> <tag>`, so the release names a commit anyone can fetch.
7. `gh release create` with the assets and the notes file, on that tag.

A failure that reads `403 Resource not accessible by personal access token`
means the token cannot write to the repository, and the tool appends what is
missing. A fine-grained token has to name it, with `Contents: Read and write`. A
classic token needs the `repo` scope.

### What the upload may carry

The asset allowlist in `release publish` refuses anything that is not the `.deb`,
`install.sh`, or `SHA256SUMS`, so a source archive cannot join a release by
accident. That is the whole rule: the tag carries the source, and the release
carries the built files.

The tag and its notes are one change: the section is committed before the tag is
cut, so the tag points at a commit that already carries the text the release page
shows.

Every file carries `SPDX-License-Identifier: AGPL-3.0-only` and `LICENSE` is the
verbatim AGPL-3.0 text. Section 6 of that license requires that a recipient of the
object code can get the corresponding source. The source is public, so a published
`.deb` meets it.

Every release stays immutable, because the repository has GitHub's release
immutability setting enabled. See
[packaging.md](packaging.md#why-there-is-no-rolling-asset) for what that rules
out, and for how [`install.sh`](../../install.sh) resolves the newest or a
pinned release at install time.

To install one published version, for a rollback, pin the version:

```bash
curl -fsSL https://github.com/bloud-os/bloud/releases/latest/download/install.sh | sudo sh -s -- --version v0.6.0
```

The installer accepts `vMAJOR.MINOR.PATCH` or `MAJOR.MINOR.PATCH`. A version
the releases API does not publish is an error before the download, and the
installer never falls back to the newest release.

**A version number is spent the moment it publishes, and deleting the release
does not give it back.** GitHub reserves the tag name of every release
immutability has ever published on that repository:

```text
HTTP 422: Validation Failed
tag_name was used by an immutable release
```

Creating the tag by hand is refused the same way, while any other tag name
succeeds. So publish, delete, and re-publish is not a recovery path: a wrong
artifact forces the next version number. That is what a wrong architecture cost
on 2026-10-28, and it is why the gate refuses one instead of warning. See
[the review](../reviews/2026-10-28-release-publish.md).

### Verifying a release

Every published `.deb` and `SHA256SUMS` carries a GitHub build provenance
attestation. The `release-publish.yml` workflow creates it with
`actions/attest-build-provenance`, and the trust root is GitHub's OIDC
identity of that workflow. The model is keyless: there is no signing key to
store, publish, or rotate, and no key to leak.

`install.sh` pins that identity when it verifies a download, after the
`SHA256SUMS` check passes and before `apt-get` runs:

```sh
gh attestation verify bloud_1.2.3_amd64.deb \
  --repo bloud-os/bloud \
  --signer-workflow bloud-os/bloud/.github/workflows/release-publish.yml
```

The same command verifies a release by hand against a downloaded `.deb`. A
failed check stops the install with a clear message; no verification failure
reaches `apt-get`. See
[packaging.md](packaging.md#integrity) for the full installer behavior.

Rotation applies to the pinned identity, not to a key. Moving the attestation
to another workflow path, or to another repository, means updating the pinned
verification identity in `install.sh` and in the docs together, in one change.
An installer that still pins the old identity refuses every new release.

## The checks, and where each one runs

| Check | Where | What it catches |
|---|---|---|
| `./bloud changelog --check-pr -` | By hand, on the pull request body before it merges | A pull request with no Changelog section, a section left as the template left it, a bullet with no category. |
| `./bloud changelog --check` | The fast validation tier, so on every `./bloud validate` run | A section with no entries, releases out of order, a line the parser cannot read, and a `v*` tag with no section. |
| `./bloud release check` | By hand, before a laptop publish. `release publish --yes` runs the same gate in CI before it uploads. | A missing tag, a section that renders nothing, a dirty tree, a missing `gh` login, and a tag that is already published. |

`--check` is the one that closes the old gap. Before this process,
`.github/workflows/release.yml` wrote this note on every release:

```text
Automated build of the Bloud .deb from f1a025d9c3828d9089cb3da295e52ddffed52a2f.
```

That string said nothing about what the release contained, and it was the same
for every release. Now the notes are the changelog section, and a release with
no section does not get published.

## The file format

`CHANGELOG.md` is strict, because a machine reads it to build release notes and
silently ignores what it cannot parse.

```markdown
## [v0.2.0] - 2026-02-10

### Added

- A searchable time zone picker under Settings. (#365)

### Fixed

- The waiting page no longer hides an app's own 503. (#311)
```

- A release heading is `## [vMAJOR.MINOR.PATCH] - YYYY-MM-DD`.
- A group heading is one of the six categories, and a group appears once, in the
  canonical order.
- An entry is a bullet. An indented line continues the entry above it, so a long
  entry can wrap at the column count the rest of the tree uses.
- The renderer writes one line per entry, so a `collect` run reflows a wrapped
  entry in an older section. Item 37 of
  [the debt ledger](tech-debt.md#release-tooling-debt-2026-10-18) tracks that.
- Releases go newest first.
- Nothing else may appear inside a release section. The header above the first
  release is free text.

`--check` reports the line number of the first thing it cannot read.
