# The Playwright e2e suite

> Moved from [`../../AGENTS.md`](../../AGENTS.md). The suite source is [`../../e2e/`](../../e2e/); the shared browser code is [`../../harness/`](../../harness/), and [`browser-harness.md`](browser-harness.md) covers the ad-hoc entry.


- `e2e/` is a standalone npm package, not one of the root workspaces, so the
  root install does not cover it: install it with `npm --prefix e2e ci`
  (`npm run setup` does) and CI installs it in every job that launches a
  browser. The suite resolves `@playwright/test` from `e2e/node_modules`
  rather than from a root hoist, which is also why the root no longer carries
  Playwright now that the graph image renderer is gone. The harness CLI is the
  same shape: `npm --prefix harness ci` installs the CLI's own Playwright, and
  the e2e suite does not need it.
- The shared browser code lives in `harness/` (`@bloud/browser-harness`), not in
  `e2e/lib/`. The specs import the platform code from that package; `e2e/lib`
  holds the runner wiring only (`fixtures.ts` and the behavior ladders in
  `app-suite.ts`). The same package backs an ad-hoc entry,
  `node harness/bin/browser.mjs shot|review|verify`, so a manual look and the
  gate suite resolve one set of selectors. The library imports
  `@playwright/test` as types only: Playwright refuses to load twice in one
  process, so the e2e runner and the harness CLI each own their instance. See
  [browser-harness.md](browser-harness.md).
- Browser tests target the **public port**: `BLOUD_URL` (default
  `http://localhost:8080`): user journeys go through Traefik.
- API helpers target the **internal port**: `BLOUD_API_URL` (default
  `http://localhost:3000`): loopback, no auth needed.
- Selection is the part that can hide a whole spec. A catalog app with
  `e2e/tests/<app>.spec.ts` gets its own matrix leg, and that leg runs
  `playwright test --grep <app>`, so the title must contain the app name
  (`describeApp` does that). A spec that belongs to no app cannot be selected
  that way. Such a file goes in `validation.yaml`'s `e2e.framework` list and
  runs as the `framework` leg, which passes the files to Playwright by name.
  The list holds `a11y.spec.ts`, `app-loading.spec.ts`, `launcher.spec.ts`,
  `settings-address.spec.ts`, `settings-ai.spec.ts`, `settings-tabs.spec.ts`, and
  `settings-timezone.spec.ts`. `TestEveryE2ESpecIsSelected` in `cli` fails
  a spec file that neither mechanism selects, fails an exception that matches
  nothing, and prints which leg owns each file. Fixtures: `lib/fixtures.ts`
  (`authenticatedPage`, `api`); login, origins, page objects, and the host-agent
  API client live in `@bloud/browser-harness`.
- Config: single worker, 15 min/test, trace/screenshot/video retained on
  failure. Retries: 1 in CI, 0 locally, both overridable with
  `BLOUD_E2E_RETRIES`. A spec that only passed on the retry is named by
  `e2e/report-retries.mjs` as a PR warning annotation, so the retry is
  reported rather than absorbed. That reporting is the condition guardrail 2
  of `docs/plans/ci-flakiness-reduction.md` attached to adding a retry: a
  retry nobody sees quietly becomes the norm. The local default stays 0 so a
  flake surfaces while a human is watching it.
- `./bloud e2e lifecycle [--host-only] [--keep]` is self-contained: deploys
  host-agent + catalog to the VM as systemd user service
  `bloud-e2e-host-agent.service` into `/var/tmp/bloud-e2e-runtime`, **installs
  Jellyfin through the real host-agent API (the dependency-graph path)**, runs
  Playwright, restarts services, re-runs Playwright, uninstalls and asserts
  cleanup. Key env: `BLOUD_E2E_LIMA_INSTANCE` (default `bloud-dev`),
  `BLOUD_E2E_QEMU_INSTANCE`, `BLOUD_E2E_SSH_TARGET`, `BLOUD_E2E_RUNTIME_DIR`,
  `BLOUD_E2E_GOARCH` (amd64|arm64), `BLOUD_E2E_USERNAME`/`BLOUD_E2E_PASSWORD`
  (defaults `e2etest`/`e2etest123`), `BLOUD_E2E_TRAEFIK_DYNAMIC_DIR`,
  `BLOUD_E2E_RETRIES` (Playwright retries; CI sets 1, local default 0),
  `BLOUD_E2E_WIPE` (`1` starts from an empty runtime; the `pr` tier sets it for
  every leg, as the CI workflow's wipe step did).
  `./bloud e2e app` (used by `.github/workflows/e2e-apps.yml` on the native
  backend) adds `BLOUD_E2E_APP` (required) and `BLOUD_E2E_PLAYWRIGHT_FILTER`.
- CI sizes the e2e runs to the change. The reusable
  `.github/workflows/e2e-affected.yml` runs `./bloud e2e affected`, whose logic
  reuses the app registry derived from the catalog (file globs and `e2e-project`): an
  `apps/<name>/`-only change runs just that app's spec, a markdown-only change
  runs none, and any other change runs every app, the `framework` leg, and the
  Jellyfin lifecycle run. On a pull request the change set is the whole PR
  (`--base origin/main`,
  diffed from the merge base), not just the latest push; on `main` it is the
  pushed range (`--since`).

## Property-based exploration with Bombadil

The Playwright suite checks fixed journeys. Bombadil checks invariants over
random paths through the dashboard, catalog, and settings. It finds state
sequences that a scripted test does not think to try.

The specification is `e2e/bombadil/specification.ts`. It exports these
properties:

- Every known Bloud route shows the main navigation once it is not loading.
- No route shows a raw proxy error, `Internal Error`, or a 404.
- The public address form enables Save only after the restart warning shows and
  its checkbox is checked.
- The app sheet never shows Install beside Remove or Open, and its actions match
  its lifecycle state.
- The home header count, server count, and grid tile count agree.
- The default browser properties pass: no console errors, no uncaught
  exceptions, no unhandled promise rejections, and no HTTP error response.

It also exports these action generators:

- safe clicks, with install, uninstall, save, delete, and sign-out controls
  removed from random clicks
- links between the supported routes
- edits to the public address field, a case-only save that keeps the stored
  origin, reload, viewports, and a short settle action
- an install and remove cycle for Bloopfeed through its app sheet

The run changes the instance: it installs and removes Bloopfeed and saves the
public address with a case-only change. Run it only on a disposable or
resettable instance.

Run it against a running instance:

```bash
cd e2e
npm run bombadil
```

`BLOUD_BOMBADIL_TIME_LIMIT` sets the time budget (default `5m`). `BLOUD_URL`
sets the origin (default `http://localhost:8080`). `BLOUD_E2E_USERNAME` and
`BLOUD_E2E_PASSWORD` set the sign-in (defaults `admin` and `password`).

The runner signs in through Playwright with the same selectors as the harness,
passes the session cookie to Bombadil, and sets `CHROME` to the Playwright
Chromium binary that `e2e` already installs. It overrides the default
`--chrome-grant-permissions` value because Playwright's Chromium rejects the
`local-network` permission descriptor.

Bombadil is not part of the validation tiers and does not run in CI yet. Treat
it as an explorer. When it finds a violation, copy the reduced action sequence
into a Playwright spec in `e2e/tests/` so the gate checks it forever. Inspect a
stored trace with `bombadil browser inspect <trace-file>`.

