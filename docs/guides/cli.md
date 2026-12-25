# `./bloud` CLI reference

> Moved from [`../../AGENTS.md`](../../AGENTS.md). The CLI source is [`../../cli/`](../../cli/); [`../guides/dev-loop.md`](dev-loop.md) covers the dev loop itself.


```
Setup:       setup                Select runtime backend, check prerequisites, build CLI
Dev (VM):    dev [--reset]       Build + deploy + run host-agent (Ctrl-C to stop)
                                 --reset wipes the runtime first (same as reset -y, no prompt)
                                 --verbose / -v streams raw subprocess output
                                 (all of it is mirrored to .bloud/logs/dev.log)
            start                Show quick-start instructions
            stop | status | services | logs
            attach | shell [cmd] Shell / run command on the VM
            install <app> | uninstall <app>    via host-agent API (:3000)
            reset [-y]           Wipe VM data (keep VM); -y skips the prompt
            destroy              Delete the VM (prompts)
Validation:  validate [flags]     Tiered validation (default --tier changed)
            validate --tier pr  The pre-PR gate: fast, integration, and the e2e
                                 legs the change selects, in one run
            e2e                  Playwright against the running runtime
            e2e lifecycle        Self-contained install→restart→uninstall lifecycle
            e2e app              Single app's spec (BLOUD_E2E_APP=jellyfin|navidrome|
                                 immich|affine|install-streaming) on a
                                 self-contained runtime; used by CI
            e2e affected         Print the Playwright projects a change set needs
                                 (sizes the CI e2e matrix)
Other:       depgraph             Full dependency graph from app metadata
                                 (no flag: print the Mermaid form to stdout)
            depgraph --write     Refresh the generated block in the target doc
                                 (default README.md)
            depgraph --check     Exit 1 when that doc is not what the catalog
                                 produces (the fast-tier gate; the
                                 merge-to-main job commits the refresh)
            depgraph --json      The whole catalog as the developer-graph JSON
                                 (nodes + edges) the dashboard consumes
            depgraph --target F  File to write or check
            catalogdoc           README's catalog list + one-login table,
                                 generated from apps/*/metadata.yaml
                                 (no flag: print both generated blocks)
            catalogdoc --write   Replace both generated blocks in README.md
            catalogdoc --check   Exit 1 when either block is not what the
                                 catalog produces (the fast-tier gate)
            catalogdoc --target F File to write or check
            ports                The debug port forwards, derived from
                                 apps/*/metadata.yaml (every app `port:` and
                                 every `containers[].ports[].host`)
            ports --write        Replace the generated block in dev/lima.yaml,
                                 dev/qemu.yaml, and the AGENTS.md port table
            ports --check        Exit 1 when one of those is not what the
                                 catalog produces (the fast-tier gate)
            ports --target F     Narrow the run to one of those files
            openapi              OpenAPI 3.1 document generated from the route
                                 manifest and the Go payload types
            openapi --write      Write docs/api/openapi.json
            openapi --check      Exit 1 when docs/api/openapi.json is stale
                                 (the fast-tier gate)
            openapi --out F      File to write or check
Release:     package             Build the .deb (see docs/operations/packaging.md)
            release check [v]   Exit 1 when a publish would fail, and name every reason
            release publish [v] Cut the version, build, checksum, and upload one release in
                                 one step. With no version it takes the next patch, cuts the
                                 changelog section from the merged pull requests, commits,
                                 and tags it. Prints a plan unless --yes is passed. Builds
                                 linux/amd64 (install.sh serves one .deb to every machine)
                                 and refuses any other arch. Ships the .deb, install.sh,
                                 SHA256SUMS, and the notes, and pushes the tag;
                                 the tag is created on a commit the artifact
                                 repository already holds
            changelog            Print the newest CHANGELOG.md section
            changelog --check    Exit 1 when a release cannot be published from it
                                 (the fast-tier gate)
            changelog --notes V  Render the release notes for one version
            changelog --check-pr F  Check a pull request body for its entry
            changelog collect --bump major|minor|patch
                                 Cut the next section from the merged pull requests
```

The README's graph is a Mermaid diagram, embedded directly in the `## the full graph` section
between the generated-block markers. GitHub renders the fence inline, so the committed bytes are
the picture: nothing draws a PNG in a browser to produce it, the topology is readable in the
diff, and `depgraph --write` / `--check` govern the same artifact a reader sees. An earlier
shape of this committed `docs/assets/dependency-graph.png`, rendered headlessly from the
`--json` snapshot with the dashboard's own graph components; that pipeline, its renderer
script, and the `/graph` route built to be its render target are all gone.

The README's `## catalog` list and `## one login` table are generated the same way, from the
same `apps/*/metadata.yaml`, by `catalogdoc`. Each block sits between HTML comment markers
and everything outside them is hand-written prose, so the voice of the section is not
generated and the entries are. Neither block carries a count of how many apps there are: a
count is one more thing to keep in sync, and the list underneath it answers the question.

The debug-port list is generated the same way, by `ports`, into three documents at once: the
`portForwards` block in `dev/lima.yaml`, the same block in `dev/qemu.yaml`, and the table in
"Ports (forwarded to host localhost)" above. `cli/portspec` is the one function that answers
which ports exist, and the QEMU launch arguments read it too, so the VM that forwards the
ports and the documents that list them cannot disagree. Before this, the same number lived in
five hand-written places, and two of them were wrong: the QEMU launch list omitted guest 8000
and 8222 while the backend's port map advertised both, and every app added later was in no
forward list at all. A declared port that cannot be forwarded is named in the block with its
reason rather than dropped: Traefik's declared port on guest 8080 yields to the public
entrypoint, which is already published on host 8080.

The login table has one override, the `loginQuirks` table in `cli/catalogdoc.go`, for the
case where the strategy an app declares at the ingress is not the login a reader would
perform. Seerr declares `none` because it cannot delegate authentication, but its users sign
in with their Jellyfin account, which is LDAP-backed through Authentik, so it renders under
**LDAP** rather than under "App-local accounts". It is an override in the generator rather
than a new value in the strategy enum because invariant 6 is a runtime contract and Seerr's
`none` is correct for it; only the README's grouping was wrong. It is data, the same shape
as the `EXCEPTIONS` table in `scripts/pinned-images.mjs`: every entry carries its reason,
and `checkLoginQuirks` fails an entry that names an app that is gone, targets a system app,
duplicates another entry, points at a strategy with no README label, or agrees with what the
app already declares and so does nothing. An override that guards nothing is itself a
failure, so the table cannot quietly keep asserting something the catalog stopped being true
of. The overrides are also printed on every `--write` / `--check` run.

The `generated-docs` workflow regenerates all of it on merge to `main`, scoped by path to
what the artifacts depend on: `apps/**/metadata.yaml`, the generators (`cli/depgraph.go`,
`cli/catalogdoc.go`, `cli/genblock.go`), and the workflow itself. A merge that touches none
of those leaves the committed artifacts untouched. The job needs Go and the CLI: no frontend
build, no browser, no Chromium install.

The CLI resolves the project root from cwd using the `rootMarkers` list in
`cli/dev.go` (stable root-level files such as `validation.yaml` and
`AGENTS.md`), and loads a gitignored root `.env` (existing env vars win). Backend selection: `./bloud setup` stores the choice
in gitignored `.bloud/preferences.yaml` (macOS: `lima` automatically; Linux:
`qemu` | `native`, prompted if unset); `BLOUD_BACKEND=lima|qemu|native`
overrides the stored preference (CI relies on the override; `native` cannot be
combined with instance/SSH-target env vars). Instance overrides:
`BLOUD_E2E_LIMA_INSTANCE` (default `bloud-dev`), `BLOUD_QEMU_INSTANCE`
(default `bloud-qemu`).

