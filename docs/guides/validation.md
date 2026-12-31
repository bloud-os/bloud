# Validation tiers and test suites

> Moved from [`../../AGENTS.md`](../../AGENTS.md). [`../../validation.yaml`](../../validation.yaml) is the single source of truth for what runs.

`validation.yaml` is the single source of truth for what to run. `./bloud validate`
writes a JSON ledger per run to `.bloud/validation/` (timestamped + `latest.json`,
pruned to the newest 20).

| Tier | Command | What happens |
|---|---|---|
| `fast` (~30s) | `./bloud validate --tier fast` | host-agent go tests, orchestrator race tests, apps go tests, cli go tests, pkg go tests, pluginboundary go tests, coverage ratchet (per Go package and per TS workspace), Go lint (golangci-lint cyclop complexity gate + nolintlint, `.golangci.yml`), Go formatting (gofmt), web vitest + svelte-check, harness vitest + typecheck (`tsc --noEmit`), license header check, image pin check, file length ratchet, comment length ratchet, write-path check (`check:no-component-writes`: no mutating client call outside `store/commands/`), chmod guard (`check:no-bare-chmod`: no `os.Chmod` outside the two `pkg/managedfile` helpers that tolerate a container-owned directory), commit-message check (`check:no-harness-attribution`: no commit credits a coding agent), prose lint (Vale), em dash check, docs link check, generated-doc check (`depgraph --check` + `catalogdoc --check` + `ports --check`), changelog check (`changelog --check`: a release the workflow cannot publish notes for) |
| `changed` (default) | `./bloud validate` | `git diff` (default base `HEAD`; `--since <ref>`) → infer commands via `inference.paths` globs in validation.yaml; reports risk areas + affected apps. The `**` catch-all always runs the whole-tree checks, and a root config/script change triggers the full tier, so no file is ever unmapped. The `pr` tier runs this one with the merge base as the diff base; use it directly while you work |
| `integration` | `./bloud validate --tier integration` | Requires the VM: builds host-agent and the integration test binary locally, or uses a directory set in `BLOUD_INTEGRATION_ARTIFACTS_DIR` (CI builds once and each matrix leg reuses the binaries; no frontend build, see below); deploys them plus the app catalog to the guest's `/var/tmp/bloud-validate-runtime` behind a systemd user service (`bloud-validate-host-agent.service`) with `init-secrets`; waits for API convergence; then runs the prebuilt test binary in the VM (the tests install an app through the real API). `--test-run <regex>` narrows the suite to one app group, so CI runs one matrix leg per group in parallel |
| `pr` (the pre-PR gate) | `./bloud validate --tier pr` | Every gate the CI workflows ran, in one command: the `fast` tier, the `integration` tier, one `./bloud e2e app` leg per project the change selects (see `./bloud e2e affected`), and the `./bloud e2e lifecycle` journey. The change base is the merge base with `origin/main`, so the gate sees every commit on the branch; `--since <ref>` overrides it. Each gate runs as its own process and streams its output, and the tier ends with one verdict plus per-gate duration. That is about 90 minutes on a developer host for a change that selects every leg, so run it once before you open a pull request, not on every save. A full run pulls each app image set, so the tier prunes unused images on the native backend when the container store drops below 6 GB. |

Flags: `--tier fast|changed|integration|pr`, `--app <name>`, `--dry-run`, `--explain`,
`--json`, `--since <ref>`, `--test-run <regex>`, `--verbose` / `-v` (stream each command's raw output;
`BLOUD_VALIDATE_VERBOSE=1` does the same). The console is quiet by default: one
line per command plus a pass/fail summary, with the full per-command output
dumped only for failures and mirrored to `.bloud/logs/validate-<tier>.log`.
The integration tier uses the same split for its bring-up phases (provision,
preflight, build or prebuilt-artifacts, deploy, start, wait-for-convergence) as for the test command
itself. A short phase is one line. The two long ones are not, because a phase
that runs for minutes with nothing printed is worse than noisy: in GitHub
Actions a step that writes nothing for 10 minutes is killed by the runner's
idle timeout, so a slow-but-healthy convergence reads as a hung job and the
evidence of what it was waiting on never appears. So those two phases stream
their state changes live (`cli/validate_progress.go`):

- `wait-for-convergence` follows the validation unit's journal (`journalctl
  --user -u bloud-validate-host-agent.service -n 0 -f -o cat`) while the
  health poll runs, and prints the orchestrator's records as they land: the
  convergence step, and each node moving through `PreStart` /
  `EnsureContainer` / `HealthCheck` to `RUNNING`. The API is behind the
  bootstrap gate for exactly this window, so the journal is the only thing
  that can say which node is stuck. The follow and the poll are **one guest
  script**, not a Go-side follower process cancelled when the poll ends: a
  `journalctl -f` started by `bash -c` is a grandchild of the CLI, so the
  context kill reaches the shell and leaves journalctl holding the stdout
  pipe open. Go's copy goroutine then never sees EOF, `cmd.Wait()` never
  returns, and the tier hangs to the CI job timeout. The script owns its
  tailer and kills and reaps it in an `EXIT` trap, which is what closes the
  pipe before the shell exits.
- the test phase streams `go test -v` as one line per case at start and
  finish (`▶` / `✓` / `✗` / `⊘`, with the per-case duration), plus a tally.
  A run where the `-test.run` regex matched nothing says so out loud rather
  than exiting 0 looking like a pass.

Both are filters over the same captured bytes, not a replacement for the
capture: the raw stream still lands in the phase transcript and in
`.bloud/logs/validate-integration.log`, and a failing phase still replays in
full. There is deliberately no heartbeat: both producers emit real events
often enough to keep the console visibly alive. `--verbose` skips the filters
entirely and streams raw, which is the right thing when the filter itself is
what you are debugging.

The integration tier builds no frontend. The fast tier's `web-build` command
already gates the production bundle whenever web files change, and no
integration test reads the dashboard, so rebuilding the same artifact here
would prove the same thing twice and add a minute of vite chunk listing to the
log. The validation runtime is deployed without `web/build`, so host-agent
serves its documented missing-build fallback page (invariant 11), and the CI
job that runs the tier installs no Node.js at all.

Run individual suites directly (from the repo root unless noted). host-agent
links the Podman Go bindings, so its builds and tests pass
`-tags containers_image_openpgp,exclude_graphdriver_btrfs`: the first selects
the cgo-free signer in containers/image and the second drops the btrfs
graphdriver that needs a system header on Linux. The `./bloud` commands pass
both tags for you.

```bash
cd services/host-agent && go test -tags containers_image_openpgp,exclude_graphdriver_btrfs ./...   # backend unit tests
cd services/host-agent && go test -tags containers_image_openpgp,exclude_graphdriver_btrfs -race ./internal/engine/orchestrator/...
cd apps && go test ./...                          # configurator tests
cd cli && go test ./...
npm run lint:go                                 # golangci-lint v2 / cyclop (all four Go modules; pinned v2.15.0 via go run)
npm run check:gofmt                             # gofmt over every tracked *.go (the Go version CI installs stays authoritative)
npm run lint:prose                              # Vale: tracked *.md, *.go, *.ts, *.js, *.svelte, *.yml, *.yaml, *.css, *.html, *.sql
npm run check:no-emdash                         # em dashes anywhere in tracked files (covers what Vale cannot read)
npm run check:docs-links                        # relative links and their #anchors
npm run check:image-pins                        # every container image names a specific version (see "Image pins" below)
npm run check:file-length                       # no source file grows past its recorded ceiling (see "File length" below)
npm run check:file-length:update                # lower the ratchet baseline after a split (it cannot raise one)
npm run check:comment-length                    # no comment block grows past its recorded ceiling (see "Comment length" below)
npm run check:comment-length:update             # lower the comment baseline after a cleanup (it cannot raise one)
npm run check:coverage                          # run unit coverage and compare every floor (see "Coverage ratchet" below)
npm run check:coverage:update                   # raise floors to current coverage (it cannot lower one)
npm run check:no-bare-chmod                     # no os.Chmod outside pkg/managedfile (see "The chmod tolerance" below)
npm run test --workspace=@bloud/host-agent-web    # vitest
npm run check --workspace=@bloud/host-agent-web   # svelte-check (typecheck)
cd e2e && npx playwright test                     # browser e2e (see below)
```

**Hooks (husky) split by event, not by importance.** A commit happens hundreds of
times a week and a push once per branch of work, so the cheap tier is charged at
the frequent event and the expensive tier at the rare one. Putting the test
suites in `pre-commit` charged the expensive tier at the frequent one: fixing a
markdown typo ran three golangci-lint passes, eslint and both test suites.

| Hook | What it runs | Cost |
|---|---|---|
| `pre-commit` | license header, gofmt, em dash, prose, doc links, file length, comment length, over the **staged files only** | ~1-2s |
| `commit-msg` | the message being written, so a credit to a coding agent is refused before the commit exists | instant |
| `pre-push` | the same hygiene over the **pushed range**, plus Go lint, the host-agent, apps, and pkg Go tests, eslint and vitest, each triggered only when its area is in the range, and the commit-message check over that range. | ~5-25s |

The two hygiene tiers run their checks concurrently (`scripts/checks.mjs`), so
the wall clock is the slowest check rather than the sum. Scope narrows only where the
failure lives in the files you touched: `check:docs-links`, `check:image-pins`,
`check:file-length` and `check:comment-length` scan the whole tree on purpose,
because a relative link is broken by the file you *deleted*, an image-pin
exception table goes stale when an app is removed rather than edited, and a
ratchet baseline has to be reconciled against every governed file or a deleted
exempt file leaves a stale ceiling behind. All four cost well under a second.

Neither hook is the gate. The gate is `./bloud validate --tier pr`: the fast
tier, the integration tier, and the e2e legs the change selects. It is the same
job set the CI workflows ran. Run it once before you open a pull request. The
`changed` tier is the quick answer while you work (the subset of the fast tier
the changed files trigger, complete by construction: the `**` catch-all always
runs the whole-tree checks, and a root config change runs the full tier). Both
hooks stay cheap on purpose, so `git commit --no-verify` costs you a few seconds
of feedback, not correctness. That is deliberate: a hook nobody can bypass is a
hook people disable globally, and then the hygiene layer is gone for everyone.

By hand: `npm run test:precommit` runs every check over the whole tree (the
shape the `fast` tier mirrors); `npm run checks:commit` and `npm run checks:push`
run the two hook tiers against the staged files and the pushed range. `BLOUD_CHECK_JOBS=n` caps
concurrency. The per-file checks also take a list directly:
`npm run check:gofmt -- apps/jellyfin/configurator.go`.

Image pins: every container image Bloud runs must name a specific version
(`npm run check:image-pins`, `scripts/pinned-images.mjs`). A rolling tag is
republished upstream, so `:release` today and `:release` next month are different
bytes: a crash stops being reproducible, a bump stops being reviewable, and one bad
upstream push lands on every install at once. Pinned means a version tag in any
registry shape (`1.2.3`, `v3.4`, `7-alpine`, `2.6.5.5623-ls161`) or an
`@sha256:` digest. It rejects no tag at all (the runtime reads that as `:latest`),
`:latest`, and the rolling channels (`stable`, `release`, `staging`, `edge`,
`nightly`, `main`, `dev`, `canary`, `beta`, and friends, including prefixed
variants like `release-cuda`). The check reads `containers[].image` in
`apps/*/metadata.yaml` and registry-qualified image literals in non-test Go under
`apps/` and `services/`. Exceptions are declared in the `EXCEPTIONS` table in that
script with a reason; the check prints them on every run so a floating tag is never
invisible, and it fails an exception that matches nothing, so the list cannot rot.
The one live exception is the Tailscale sidecar: a pinned Tailscale client drifts
from its coordination server and its peers, and that failure shows up as broken
transport rather than as a version mismatch, so it tracks `:stable` on purpose.

File length: no source file may grow past 500 code lines, where a code line is a
non-blank line that is not entirely a comment (`npm run check:file-length`,
`scripts/file-length.mjs`). It governs Go, TypeScript, and Svelte; Go tests are
exempt for the reason already recorded in `.golangci.yml` for `funlen`, and
Markdown is out because a long spec is not the same problem as a long module.

It is a ratchet, not a cap. Any file that is already over 500 is recorded in the
`BASELINE` block with its current size as a ceiling it may not exceed, so the
check is green on a clean tree and gets stricter on its own every time someone
splits a file. A plain cap over a tree that already contains long files is red
for reasons nobody introduced, which makes it safe to ignore. The baseline is
empty today: the nine files that needed the ratchet are split, so the plain cap
applies everywhere and the block is the assertion that nothing is exempt. Two
things fail: a new file over 500 with no exemption, and an exempt file grown
past its recorded ceiling. A baseline entry for a file that no longer exists,
or one looser than the file it guards, is an improvement. The check prints it
and passes, and the author runs the update command and commits the rewritten
baseline with the change, so the tightening lands inside the pull request and
a reviewer sees it. The update command can only lower a number or drop an
entry. It cannot add one, so a new
exemption has to be typed into the block by hand and shows up in the diff.
This is the same shape as the `EXCEPTIONS` table above and the `internal/wire`
completeness test: the exemption is data, it is reviewed, and an exemption that
guards nothing is removed on its own.

Coverage ratchet: unit-test line coverage has a floor for each Go package (in
all five Go modules) and each TypeScript workspace (`web` and `harness`),
recorded in `scripts/coverage.baseline.json` (`npm run check:coverage`,
`scripts/coverage.mjs`). The `fast` tier's unit commands run through that script,
so the tests run once and the coverage check is part of the same command. The
baseline floors only rise: `npm run check:coverage:update` raises a floor when
coverage grows, adds a new package or workspace, and drops a deleted one, but it
refuses to lower an existing floor. An intentional drop is edited into the JSON
by hand so the decision appears in review. A floor looser than the current tree
is an improvement: the check prints it and passes, and the author runs the
update command and commits the rewritten floor with the change. Each floor
allows 0.10 percentage points of
jitter, because timing-dependent tests and re-executed test binaries can move
one or two statements between runs.

Comment length: no comment block may grow past 12 consecutive comment lines
(`npm run check:comment-length`, `scripts/comment-length.mjs`). It governs the
same file set as the code-length ratchet plus the `.mjs` tooling, and it is a
ratchet with the same two failures and the same behavior on an improvement:
the check prints a stale entry and passes, and the update command lowers it.
The recorded ceilings live in
`scripts/comment-length.baseline.json`.

Ratchet updates run in the pull request, not in CI. The repository ruleset
requires every change to main to arrive as a pull request and names no bypass
actor, so no job can commit a ratchet after merge; the post-merge
`Ratchet baselines` workflow was removed for that reason. A change that
improves a metric makes the baseline looser than the tree: the check prints
the improvement and names the update command, and the author runs it and
commits the rewritten baseline with the change. The update command only
tightens, so the rewritten baseline stays a reviewed part of the diff.

The check exists because both other size gates exclude comments on purpose:
`funlen` sets `ignore-comments: true`, and `check:file-length` counts non-comment
lines only. That is right for what each measures, and together they left comment
growth ungated, so the tree grew blocks of forty and fifty lines. A block that
long cannot be reviewed in a diff and cannot be held in mind, so it is skimmed,
and the trust in every other comment drops with it.

What a declaration carries is what it does and the constraint a reader must not
break. What moves to `docs/` is the design reasoning, the alternatives rejected,
and the incident that taught the lesson, because a reader looking for them wants
them in one place a reviewer can read whole, not bolted to whichever literal
happened to need them. `docs/specs/contracts.md` is the worked example: the
registry in `internal/catalog/contracts.go` is a table again, and the reasoning
for each of its eighteen entries lives in the doc.

License headers: every source file starts with a single
`SPDX-License-Identifier: AGPL-3.0-only` comment line (syntax per language;
`.svelte` files carry it inside `<script>`). No per-file copyright line:
a notice is informational, and a name there would claim sole authorship of
files contributors wrote; attribution comes from the git history, and
`LICENSE` stays the verbatim AGPL-3.0 text.
`npm run license:check` verifies, `npm run license:fix` stamps (and strips
retired per-file copyright lines). Excluded: JSON, go.mod/go.sum, docs,
binaries, `*.golden.yml` testdata, and the runtime-managed
`apps-routes.yml` (see `scripts/license-header.mjs`).

### The chmod tolerance (`npm run check:no-bare-chmod`)

A bind-mounted directory does not stay Bloud's. The container that writes there chowns
what it creates, and rootless podman maps that uid onto a subordinate host uid, so the
host agent is neither the owner nor a group member. POSIX permits `chmod` only by the
owner or by `CAP_FOWNER`, so a bare `os.Chmod` returns `EPERM` there and keeps returning
it forever. A configurator that returns that error fails its pass, and a failed
`PreStart` leaves the app's own config unwritten.

`pkg/managedfile` owns the two answers: `EnsureWritable` for "at least these
permissions", and `EnsureDirMode` for "exactly this mode, sticky bit included". Both
report a foreign owner instead of failing. The check fails any other `os.Chmod` call
site, its allowlist prints on every run, and an allowlist entry that matches nothing is
itself a failure. The worked example is
[`apps/hermes/INTEGRATION.md`](../../apps/hermes/INTEGRATION.md#the-shared-trees-get-taken-over-the-same-way).


### No credit to a coding agent (`npm run check:no-harness-attribution`)

A commit names the person who stands behind it. A tool is not an author.
`Co-Authored-By: Claude <noreply@anthropic.com>` gives a share of the blame for a change
to an account that cannot answer a review, own a bug, or be asked why. It also writes a
vendor's name into the permanent record of every clone, where nobody chose to put it.

`scripts/no-harness-attribution.mjs` reads commit messages, never the diff, and fails on
two shapes:

1. **A credit trailer that names an agent.** `Co-Authored-By` and its synonyms. A human
   co-author stays allowed.
2. **A line that announces generation and names an agent.** This catches the signature
   block an agent appends to the body. The announcement is required, so a subject such as
   `point Bloud at an OpenAI-compatible server` stays legal: the rule reads the frame and
   not the word.

The harness table carries one entry per agent, and an entry owns its own pattern. That is
what lets a name which is also a common word, such as `pi`, be matched only in a place
where a credit would appear. A new agent on the market is one entry.

The check reads the range a branch carries, so a push to the default branch falls back to
the commit being pushed. Three callers:

- the `fast` tier, over the range the branch carries;
- `pre-push`, over the range being published;
- `commit-msg`, over the message before the commit exists.

`node scripts/no-harness-attribution.mjs --all` audits the whole history. Set
`BLOUD_HARNESS_VERBOSE=1` to print the pattern table with the result.
