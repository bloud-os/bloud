# Dashboard

The dashboard has one look. The home screen (`/`) shows the installed apps, the
server summary, and recent activity. The catalog (`/catalog`) shows what can be
installed, and the app sheet holds the details and actions for one app.

## Home screen

- **Your apps** is the launcher for installed apps. Each tile shows the app icon,
  the app name, and a status dot. A running app opens in a new tab. A tile that
  needs attention opens the app sheet. A right-click opens the app sheet on any
  tile. The last tile links to the catalog.
- **Server** shows the installed app count, host uptime, the last reconciler
  check, and storage used by apps. It reads the status, storage, and health
  slices through the store poll.
- **Activity** shows recent lifecycle events, newest first. The empty state says
  that nothing has changed yet.
- **Get started** links to the catalog.

The top search accepts an app name or a question. An app match opens the app
sheet. Any other text goes to Chat through `?q=`.

An attention banner names each app that stopped or failed. Its link opens the
logs page filtered to that app.

## Catalog and app sheet

The catalog page has one search field, category chips, and one card per app.
The card shows the app icon, display name, description, category, size estimate,
and one action. An installed app offers Open or Review. An available app offers
View.

Choosing a card opens the app sheet. The sheet shows the app name, what Bloud
sets up, integrations with other apps, and the actions for its current state:

- an available app offers Install;
- a running app offers Open app when it has a web address;
- an administrator can remove an installed app, and the confirmation offers
  keep-data and delete-data choices;
- an administrator can open logs or the terminal for a running app with a
  container.

The sheet is a dialog. It traps keyboard focus, closes on Escape, and returns
focus to the control that opened it.

## Route map

|Route|Role|
|---|---|
|`src/routes/+page.svelte`|The home screen|
|`src/routes/catalog/+page.svelte`|The catalog page|
|`src/routes/chat/+page.svelte`|Chat, including the `?q=` handoff|
|`src/routes/advanced/+page.svelte`|Advanced status and tools|
|`src/routes/logs/+page.svelte`|Log viewer|
|`src/routes/terminal/+page.svelte`|Container terminal|
|`src/routes/settings/+page.svelte`|Settings landing page|
|`src/routes/settings/general/+page.svelte`|Host address and time zone|
|`src/routes/settings/users/+page.svelte`|Accounts|
|`src/routes/settings/ai/+page.svelte`|AI endpoint pool and roles|
|`src/routes/developer/+page.svelte`|Developer graph|

## Files

|File|Role|
|---|---|
|`src/lib/components/NextShell.svelte`|Top bar, primary navigation, account menu, mobile tab bar|
|`src/lib/components/NextHome.svelte`|Home screen layout and store reads|
|`src/lib/components/NextHomeLauncher.svelte`|Installed app tiles and the add link|
|`src/lib/components/NextHomeServerCard.svelte`|Server summary card|
|`src/lib/components/NextHomeActivity.svelte`|Recent activity card|
|`src/lib/next/NextSearch.svelte`|Top search and app or Chat routing|
|`src/lib/components/NextCatalog.svelte`|Catalog page, filters, and cards|
|`src/lib/components/NextCatalogCard.svelte`|One catalog card|
|`src/lib/next/NextAppSheet.svelte`|App sheet details and actions|
|`src/lib/next/Sheet.svelte`|Dialog frame and keyboard rules|
|`src/lib/store/`|Reads, writes, and store hooks shared by the screens|

## Tests

The source contracts live in `src/lib/components/__tests__/`. The browser
journeys live in `harness/checks/journeys.mjs` and `harness/checks/dashboard.mjs`.
The Playwright app suite checks that each app appears in the catalog and on the
home launcher, and that its tile opens the app.
