# The browser harness

## Use it for every visible change

A change to a page is not finished until you have looked at the page. Bring the stack up with
`./bloud dev`, then drive it from here. The commands are in
[AGENTS.md](../../AGENTS.md#start-here-the-working-loop).

This guide is the reference for that loop. It is not only for the e2e suite. The same page
objects and the same selectors back an ad-hoc look, so a manual probe and a gate test cannot
disagree about what a screen is.

The browser harness is the one place that holds the knowledge of driving the
Bloud UI in a browser. It is an npm package, `@bloud/browser-harness`, in the
top-level `harness/` directory. The e2e suite and an ad-hoc agent recipe both
import it.

## Why it exists

The browser code used to live in `e2e/lib/`. Only the Playwright suite could
use it. When a person or an agent wanted a manual look, they wrote a second
script with its own selectors. The two copies then disagreed. A hand probe
once declared a working Authentik page blank, because it read `innerText`
across a shadow boundary that the suite already handled.

The harness removes the second copy. One module answers what the login is, what
an app origin is, and what a dashboard tile is. The gate suite and the ad-hoc
recipe agree because they run the same code.

## The library rule

The library never imports `@playwright/test` at run time. It imports the types
only. Three reasons:

1. Playwright refuses to load twice in one process. The e2e runner already
   loads it, so a second copy in the library fails the whole run.
2. An e2e spec and a CLI recipe must be able to use the library with different
   Playwright owners.
3. The library can report a problem without the test runner.

The library observes and acts. It throws an `Error` with a readable message
when something is wrong. The caller asserts. This keeps the same library usable
from a spec, from the CLI, and from a plain Node script.

## Page objects

`harness/src/page-objects/` names the screens. A page object owns two things:
the locators that identify a screen, and the actions a user takes on it. It does
not assert. The caller asserts, because a gate test and a sign-in test read the
same screen for different reasons, and an object that asserts hides which of the
two failed.

| Object | The screen it owns |
|---|---|
| `PageObject` | The base: `page`, `diag`, `text()`, `title()`, `shot()`, `describe()`. |
| `BloudPage` | Sign-in, the catalog grid, the home grid, the per-app waiting page. |
| `SettingsPage` | Settings: the tab bar, the address field, the time zone picker, and each endpoint form. |
| `HomeAssistantPage` | Home Assistant, including its shadow-DOM sign-in route. |

A spec builds one over a Playwright page and keeps its own assertions:

```ts
const settings = new SettingsPage(page);
await settings.open();
await settings.addressInput.fill('https://bloud.example.test');
await expect(settings.address.save).toBeDisabled();
```

Settings is a tab bar over three routes, so `open()` names the tab whose blocks
you want: `open()` is General, and `open('ai')` is the AI tab. A section is only
on the page while its own tab is open.

A check does not build them. The context hands over `bloud` and `settings`, so
an ad-hoc probe drives the same objects the gate specs drive.

Two rules keep the layer small:

- A locator for the dashboard's own DOM goes in a page object or in
  `src/dashboard.ts`, never in a spec. The spec keeps the judgment.
- A page object per app is worth writing only when a flow is reused or the DOM
  fights back. Home Assistant earns one because it renders inside nested shadow
  roots. A spec that reads one selector once does not.

## The two consumers

### The e2e suite

`e2e/package.json` depends on `@bloud/browser-harness` through a `file:` link.
The spec files import the platform code straight from the package. What stays
in `e2e/` is the runner wiring only:

- `e2e/lib/fixtures.ts` builds the Playwright fixtures.
- `e2e/lib/app-suite.ts` declares the shared behavior ladders.

An assertion that needs the Playwright `expect` surface lives here, next to the
runner.

### An agent recipe

`harness/bin/browser.mjs` is the agent entry. It reads the command line, sets the
recipe in the environment, then runs `harness/cli/recipe.spec.ts` through the
harness's own Playwright.

```bash
node harness/bin/browser.mjs shot jellyfin          # capture a screenshot
node harness/bin/browser.mjs shot settings          # a named Bloud screen
node harness/bin/browser.mjs shot settings-ai       # one Settings tab
node harness/bin/browser.mjs shot bloud --full      # full dashboard shot
node harness/bin/browser.mjs review immich          # url, title, text, problems
node harness/bin/browser.mjs verify jellyfin        # exit nonzero on problems
node harness/bin/browser.mjs review https://x --anon
node harness/bin/browser.mjs shot settings --scheme dark   # the dark palette
node harness/bin/browser.mjs shot logs --look next         # the next look
node harness/bin/browser.mjs run signin-theme             # both schemes, measured
node harness/bin/browser.mjs apps                   # what is installed, and its state
node harness/bin/browser.mjs status                 # health, setup, address, clock
node harness/bin/browser.mjs api GET /api/system/diagnostics
node harness/bin/browser.mjs run app-health jellyfin  # a targeted check
node harness/bin/browser.mjs run ux-review            # every screen, photographed
node harness/bin/browser.mjs run next-look            # the next-look journeys
node harness/bin/browser.mjs run screenshots --out screenshots  # every breakpoint
node harness/bin/browser.mjs run screenshots --look both --out screenshots  # both looks
node harness/bin/browser.mjs checks                 # list the built-in checks
```

The recipes are:

| Recipe | What it does |
|---|---|
| `shot` | Signs in, opens the target, captures a PNG, and prints its path. |
| `review` | Prints the page URL, title, visible text, and the diagnostics report. |
| `verify` | The same report, and exits nonzero when the page recorded a problem. |
| `apps` | Lists installed apps with their state, port, and the orchestrator's own words. |
| `status` | Prints health, setup, the public URL, the clock, and DNS diagnostics. |
| `api` | Sends one call to the host-agent API and prints the response. |
| `run <check>` | Runs a check: a targeted validation, written as one small file. |
| `checks` | Lists the built-in checks in `harness/checks/`. |

A `verify` failure names requests, console errors, page errors, and failed
WebSocket upgrades. It does not fail on a request that is still pending,
because a healthy app can hold a WebSocket open forever.

The target is `bloud` for the dashboard, one of Bloud's own screens (`dashboard`,
`catalog`, `chat`, `settings`, `settings-general`, `settings-users`, `settings-ai`,
`developer`, `advanced`, `logs`, `terminal`), an app id such as `jellyfin` for that
app's origin, or any `http(s)` URL. `--anon` skips the sign-in, and `--mobile`
drives a 390px viewport, which is the width the dashboard layouts break at.

`--look classic|next|both` asks for a look on a Bloud screen. The next look is
the default; `?ui=classic` keeps the classic shell reachable for one release.
The flag is added to the route as `?ui=classic` or `?ui=next`, so it wins over
the stored choice. `both` applies to the `screenshots` sweep only.

`--scheme light|dark` reports that color scheme to the page, which is the only way
to see a second theme without changing your own system settings. A page can resolve
one scheme and paint another, so read the colors back off the page rather than
trusting the stylesheet.

Screenshots go to `.bloud/screenshots/` by default. The `--out` option names
another directory.

The `api` recipe reads the operator token the same way the CLI does, so a call
that needs admin works with no extra setup. `BLOUD_API_TOKEN` overrides it.

## Write a targeted check

A check answers one question about a running instance, and it is one small file.
The runner signs in, opens the target, calls your function, prints one line per
assertion, and exits nonzero when any assertion failed.

This is the whole contract:

```js
// check-immich.mjs
export default async function ({ api, check, open }) {
  const immich = await api.getAppStatus('immich');
  check.ok(immich === 'running', 'the orchestrator reports Immich as running', `its state is "${immich}"`);

  await open('immich');
  await check.textIncludes(/login|assets/i, 'the Immich page renders its own content');
  await check.noProblemsIgnoringSignIn('Immich loaded without problems');
}
```

```bash
node harness/bin/browser.mjs run ./check-immich.mjs
```

A check file is plain JavaScript, and it needs no import for the common case:
the runner hands over the library, the API client, the page, and the collector.
That is what lets `browser.mjs checks` list a built-in without a browser and
without a TypeScript transform.

### What the context holds

| Field | What it is |
|---|---|
| `check` | The assertions. Each one records a result and returns its boolean. |
| `page` | The Playwright page, signed in unless the run passed `--anon`. |
| `open(target?)` | Opens a target, or the one the command named. |
| `shot(name?)` | Captures a screenshot and returns its path. |
| `note(message)` | Prints a line of evidence while the run is still going. |
| `target` | What the command named: `bloud`, an app id, or a URL. |
| `targetGiven` | False when the command named no target, so a check can default to a set of screens. |
| `args` | The positional arguments after the target. |
| `origin(app)` | The origin an app's subdomain is served under. |
| `api` | The host-agent API client. |
| `bloud` | The `BloudPage` for this page: sign-in, catalog card, home tile. |
| `settings` | The `SettingsPage` for this page: tab bar, address, time zone, endpoint forms. |
| `harness` | The whole library, for anything the context does not lift. |
| `session` | The session that owns the page: `open`, `review`, `screenshot`, `diag`. |
| `diag` | What the page recorded: requests, console, page errors, sockets. |
| `newPage({ signedIn })` | A second page in its own browser context, signed in or not. |

Ask for a second page instead of navigating the first one away. The run's own
page keeps its sign-in, so an anonymous leg and a signed-in leg can both run in
one check.

### The assertions

| Assertion | What it asks |
|---|---|
| `ok(condition, label, detail?)` | The general case. `detail` explains a failure. |
| `fail(label, detail?)` | Records a failure you already decided on. |
| `skip(label, reason)` | Records a question this instance cannot answer. A skip is not a pass. |
| `eq(actual, expected, label)` | Compares values, including objects, and prints both sides. |
| `match(value, pattern, label)` | Matches a string against a pattern. |
| `includes(haystack, needle, label)` | Asks whether a string contains a substring. |
| `textIncludes(pattern, label)` | Reads the page text through open shadow roots, then matches. |
| `titleIs(pattern, label)` | Matches the page title. |
| `urlIs(pattern, label)` | Matches the page URL. |
| `visible(target, label)` | Asks whether a locator is on screen. |
| `appears(selector, label, ms?)` | Waits for a selector to exist. |
| `poll(label, condition, ms?)` | Waits for a condition, and reports the wait it cost. |
| `noProblems(label?, ignore?)` | Asserts the page recorded no failed request, console error, page error, or dead socket. |
| `noProblemsIgnoringSignIn(label?)` | The same, and prints the sign-in round-trip problems it set aside. |
| `must(label, step)` | Runs a step the rest of the check depends on. A failure stops the check. |

A pattern is a plain substring, or `/source/flags` for a regular expression. A
path such as `/if/flow` stays the path it looks like: only the flags JavaScript
knows make a pattern.

Use `check.must` for anything the next line cannot survive. A step that throws is
recorded as a failure with its own message, and the check stops there. Without
it, one dead address produces ten failures and hides which one to fix.

### What a check reports

The report prints one line per assertion, then a summary:

```
app health
  PASS jellyfin is running  (22ms)
  PASS the app address answers  (41ms)
  FAIL the signed-in page renders content  (1.9s)
        the page is blank at https://jellyfin.localhost:8080/
3 checks: 2 passed, 1 failed in 2.0s
```

`--json` prints the same facts as data: `ok`, the counts, and one result per
assertion with its label, detail, and duration. `note` lines stream as the run
goes, so a check that takes two minutes says what it is doing.

### Built-in checks

`harness/checks/` holds the checks that ship with the harness. Each one is a
worked example of the shape above.

| Check | What it answers |
|---|---|
| `api-smoke` | Does the API answer, and does it agree with itself? |
| `chat-search` | Do the live chat states, an MCP tool card in both schemes, and the top search handoff work against Hermes? |
| `chat-approvals` | Do the approval cards show focus, choices, answers, reload, destructive and capability-off states in both schemes? |
| `app-health <app>` | One app: orchestrator state, its own address, a signed-in page, an anonymous one. |
| `dashboard` | Does the dashboard render the grid, the catalog, and the gate? |
| `developer-edge-status` | Does a labeled developer graph edge show its state and age in both color schemes? |
| `next-look` | The next look: its routes, the look toggle, install and remove, the terminal, and logs. |
| `settings-roundtrip` | Does a setting saved through the API reach the page and come back? |
| `signin-theme` | Does the sign-in page paint a different, readable palette in each color scheme? |
| `ux-review` | Every Bloud screen, photographed, with what each one recorded. |
| `screenshots` | Every screen at every breakpoint, one stable file per pair, for a visual review. |
| `demo` | Records the integration demo into `bloud-demo.mp4` and `bloud-demo.gif` under the output directory. |

```bash
node harness/bin/browser.mjs checks                 # list them
node harness/bin/browser.mjs run app-health jellyfin
node harness/bin/browser.mjs run ./my-check.mjs some-target --arg
```

### Photograph the whole surface

`ux-review` is the check for a look at how the product reads. With no target it
walks the home screen, the catalog, and Settings. It saves one PNG each, prints
the paths together at the end, and notes what a person would ask about: the tile
labels the grid paints, the apps that have no icon, and the problems it set
aside. Name targets to narrow it, and add `--mobile` for the phone layout:

```bash
node harness/bin/browser.mjs run ux-review
node harness/bin/browser.mjs run ux-review settings immich
node harness/bin/browser.mjs run ux-review --mobile
```

It asserts only that each screen rendered and recorded nothing alarming. Whether
a screen looks right stays a human judgment.

A built-in may name its own default target in `export const options`. The
command line wins when the caller names one.

### Keep a breakpoint set current

`screenshots` answers a different question from `ux-review`. It photographs every
screen at 390, 768, 1024, and 1440 pixels, and it names each file after the
screen and the width instead of the time:

```bash
npm run screenshots                       # the committed set in screenshots/
node harness/bin/browser.mjs run screenshots --out /tmp/shots
node harness/bin/browser.mjs run screenshots --look next --out /tmp/shots
node harness/bin/browser.mjs run screenshots --look both --out /tmp/shots
node harness/bin/browser.mjs run screenshots settings --out /tmp/shots
BLOUD_SHOT_WIDTHS=390,1440 npm run screenshots
```

`--look` picks the set: `classic` (the sweep default), `next`, or `both`. The
next look writes its files with a `next-` prefix, so both looks can share one
directory. `signin` is one screen for both looks because Authentik serves it.

A stable name is what makes the set reusable. A timestamped capture leaves two
pictures of one screen after two runs, and nothing compares them. With one name
per pair, a refresh replaces the image, and the image diff in a pull request is
the review.

The set lives in [`screenshots/`](../../screenshots/README.md), and `npm run
screenshots` refreshes it. The check captures the sign-in page on a page with no
session, because the run's own page holds one and signing it out would take the
rest of the sweep with it. `BLOUD_SHOT_WIDTHS` replaces the width list; an
unknown screen name fails the run rather than being dropped.

### Record the demo

`demo` produces the video at the top of the README. It starts signed in, in dark
mode, with no user apps, on the home screen. It configures the local model
endpoint before recording, then opens Chat to show the assistant install. It asks
the assistant to install Home Assistant through the Bloud MCP tools, makes an
automation with the Home Assistant MCP tools, then signs in to Home Assistant and
shows the automation. It draws a cursor and a caption over the page, speeds up
the install waits, and clears inference, removes the app with its data, and
disables agent changes at the end.

```bash
npm run demo                              # writes docs/assets/bloud-demo.{mp4,gif}
node harness/bin/browser.mjs run demo --out /tmp/demo
```

The check needs a running instance with no user apps installed, an empty AI
endpoint pool, agent changes off, `BLOUD_DEMO_AI_ENDPOINT` set to the model
endpoint, and `ffmpeg` on the `PATH`. It configures and clears inference during
the run. The recorder behind it lives in `harness/demo/recorder.mjs`; the page
object in `harness/src/page-objects/bloud.ts` owns the controls the demo clicks.

### Rules a check follows

- Name each assertion so the line reads as an answer. "the app converged" beats
  "status is running".
- Print what you saw in the `detail` of a failure. The reader is not in the
  browser.
- Set aside the sign-in round trip, and say you did. An app that delegates
  authentication answers 401 on its own session probe until the identity
  provider has finished. `noProblemsIgnoringSignIn` exists so a check does not
  call that a fault, and does not hide it either.
- Wait for the page, do not sleep. `open` settles the page; `appears` and `poll`
  wait for a condition.
- One check, one question. Two unrelated questions in one file produce a report
  that names two things when one broke.

## Install

The CLI runs its own Playwright, so the harness needs its own install:

```bash
npm --prefix harness ci
npm --prefix harness run install-browsers
```

The e2e suite does not need this install. It links the library from its own
`node_modules`, and the library loads no Playwright at run time.

## Environment

| Variable | Default | Meaning |
|---|---|---|
| `BLOUD_URL` | `http://localhost:8080` | The public origin (Traefik). |
| `BLOUD_APP_BASE_URL` | `BLOUD_URL` | Overrides the app subdomains only. |
| `BLOUD_API_URL` | `http://localhost:3000` | The host-agent API. |
| `BLOUD_E2E_USERNAME` | `admin` | The sign-in user. |
| `BLOUD_E2E_PASSWORD` | `password` | The sign-in password. |
| `BLOUD_SHOT_WIDTHS` | `390,768,1024,1440` | The widths the `screenshots` check captures. |
| `BLOUD_HARNESS_COLOR_SCHEME` | unset | The color scheme to report; `--scheme` sets it. |
| `BLOUD_HARNESS_LOOK` | unset | The look to request on a Bloud route; `--look` sets it. |

The sign-in credentials must match a user on the target instance. The defaults
work only if that instance has a user with those exact credentials. `./bloud e2e`
provisions its own runtime as `e2etest` / `e2etest123`. Set these variables to
what your instance actually accepts, or sign-in fails before the check runs.

## Where new code goes

- A new app origin rule, a new dashboard locator, or a new API call goes in
  `harness/src/`.
- A new screen, or a new block of the dashboard's own DOM, goes in
  `harness/src/page-objects/`. A spec never carries a selector for the dashboard
  itself.
- A new observation an agent needs goes in `harness/cli/recipe.spec.ts` and
  in the usage text of `harness/bin/browser.mjs`.
- A check worth keeping goes in `harness/checks/`, so the next person runs it
  instead of writing it again. A check for one question, once, can live outside
  the repository and pass its path to `run`.
- A new test-runner behavior, such as a fixture or a shared ladder, stays in
  `e2e/`.

## Tests

`harness/test/` holds the unit tests for the parts an agent writes against: the
check collector, the report text, and the command line. They drive no browser.

```bash
npm --prefix harness test        # vitest
npm --prefix harness run check   # tsc --noEmit
```

The fast validation tier runs both when a file under `harness/` changes.

## Maintenance

`e2e/` links this package through a `file:` dependency, so `e2e/package-lock.json`
records this package's dependencies. A change to `harness/package.json`
dependencies needs a refreshed lock:

```bash
npm --prefix e2e install --package-lock-only
```
