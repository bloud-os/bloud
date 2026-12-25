# Dashboard

The next look is the default dashboard. This document describes the classic
shell, which stays reachable with `?ui=classic` for one release.

The classic home screen (`/`) is the app launcher plus optional widgets, on a
single drag-and-drop grid.

## Layout model

- **One grid, two element kinds.** Apps are fixed 1x1 tiles. Widgets take their
  default size from `src/lib/widgets/registry.ts` (`size` is the default *and*
  the minimum, `maxSize` the ceiling). Both live in one GridStack grid, six
  columns wide at desktop.
- **The grid packs upward.** `float` is off, so the layout is compact: a hole
  left by a removed or moved tile collapses and the tiles below move up into
  it. GridStack does this itself (top-gravity pack on every drop, removal, and
  load), so no restore logic is needed. This used to be free placement, where a
  tile stayed where it was dropped and the hole stayed open; compact mode is the
  common dashboard behavior and leaves no empty space above a tile.
- **The grid owns positions; the server owns membership.** A home snapshot
  (`GET /api/user/home`) decides which tiles exist: a new tile joins, a gone
  tile leaves, and a snapshot never moves a tile already on the grid. GridStack
  owns where each tile sits while the page is open. The settled layout is sent
  back to `PUT /api/user/layout` as a side effect of every change, and
  `store.SetForUser` replaces the whole position set in one transaction. Each
  save carries the layout revision it was read at. A stale revision is rejected,
  and the dashboard refetches the stored layout instead of merging. The
  store mirrors each settled position through `LAYOUT_POSITIONS_SET`, so a
  snapshot landing mid-drag cannot snap a tile back to a stale place.
  Uninstalling an app deletes its position row, so a reinstall does not
  resurrect an old spot.
- **A widget exists only if it has a position row.** There is no separate
  "enabled widgets" record: toggling a widget in the picker inserts or removes
  its row. Clearing the layout therefore clears the widgets too.
- **The layout is authored at desktop width.** Narrower viewports get fewer
  columns (4 below ~820px of grid width, 2 below ~560px) as a *read-only
  preview*: drag and resize are disabled, the preview is laid out densely from
  scratch, and nothing is persisted. Widening returns to the stored layout
  exactly, because the store, not the compressed view, stays authoritative.
- **New widgets open a block below the app tiles** rather than filling the first
  gap among them (`firstFreeSlot` in `src/lib/utils/gridPlacement.ts`), so apps
  and widgets do not interleave into a staircase.
- **A finished drag or resize saves the layout itself.** GridStack dispatches
  its `change` event only for nodes its engine still reports as dirty, and by
  the time a drop ends the node's recorded origin has already moved with it.
  A drag therefore reported no change at all, and every user drag was discarded
  on the next read. The grid listens for `dragstop`/`resizestop`, which run
  after GridStack has written the new position, and sends the layout from
  there. Install, uninstall, and a widget toggle save directly for the reason
  already in the code: `batchUpdate` swallows `change`.
- **A drop never opens the app.** The click that follows a drag is swallowed in
  the capture phase, before the tile's own handler runs.

## The tiles

An app on the grid is its icon and its name, on the canvas. There is no card,
no border, and no well behind the icon: those were three frames around one
glyph, and at six columns they were most of what the eye landed on. The cell
takes a wash of one tone step while the pointer is on it or the keyboard is
inside it, and that wash is the drag affordance as well.

`TileShell.svelte` is the one shape an app and a launcher share. What differs
arrives as a snippet (`icon`, `menu`) or a callback: `AppTile.svelte` draws the
icon, a state word, and the actions control; `LauncherTile.svelte` draws an
external icon and opens the operator's URL.

## Adding to the home screen

One **Add** button in the page header, one menu, three kinds:

- **App** installs one from the catalog.
- **Widget** opens the widget picker.
- **External app** adds a launcher or a remote install.

Before this, the header carried **Browse catalog** as a button of its own beside
an **Add** menu holding the other two, so one job was split across two controls
of different shapes and neither said what the other did. Arrow keys move
between the rows, Escape closes the menu and returns focus to the button.

## Status on a tile

`running` opens the app; `installing`/`starting`/`failed`/`error` open the
install detail modal, because investigation is the point. The tile shows only
the app name while installing; the icon carries the spinner, and live phase
detail lives in the modal.

## The catalog

The catalog is a modal over the dashboard, not a route with a layout of its
own. It opens from **Add → App** in the Home header, and from the empty
state's **Browse catalog** button, which runs the same action. `/catalog` still
exists: it renders the dashboard with the modal open, so the address is
shareable and the browser Back button closes the modal. Closing returns to
`/`.

The modal has two views. The list is the search field, the category filters,
and the card grid. Choosing a card swaps the list for that app's page in the
same dialog, and **Back** swaps it back. Before, the catalog was a route and
the app detail was a second modal stacked on top of it, so the detail covered
the list it came from and the only way back was to close it.

The app page is `AppDetail.svelte`, without a dialog of its own.
`CatalogModal` owns the dialog and the two views, and names the dialog by the
heading that is showing.

## External tiles

A launcher or a remote install of a catalog app renders as a `LauncherTile`
and is not an installed app, so it gets its own affordances rather than the
lifecycle ones:

- **Add** lives in the page header behind one **Add** menu with **Widget** and
  **External app**, not in the catalog. An external app is not a catalog entry,
  and putting it in the catalog list made it look like one: the same card shape,
  the same place you go to install, and no install behind it.
- **Right-click** opens a menu with **Configure** and **Remove**. Configure
  edits the record the operator declared: name and endpoint always, the icon
  for a launcher, and for a remote install the credentials and values the
  provider's `provides:` does not already answer, generated the same way the
  add form generates them. The record's kind and source are not editable:
  changing what a record *is* means removing it and adding the other thing.
- **Remove** confirms first, and the confirmation says what it does not do:
  nothing on the remote machine is touched, so a credential Bloud minted
  over there stays until it is revoked in that app's own settings.

The config form never has to retype a stored credential. The list endpoint
does not echo secrets, so a blank secret is dropped from the PATCH body rather
than sent empty: omitted means "keep what is on file", and blank reads as a
credential the operator typed. That rule lives in
`src/lib/utils/externalAppPatch.ts` and is unit-tested, because the two
words "omitted" and "blank" are the whole difference between a save that
works and one that wipes a credential.

A bare contract provider (an AI upstream, owned by Settings -> AI) never
reaches the grid: it is an endpoint, not a destination, so it has no tile to
right-click.

## Files

|File|Role|
|---|---|
|`src/lib/components/HomeView.svelte`|The dashboard: header, toolbar, empty/loading/error states, modals|
|`src/routes/catalog/+page.svelte`|The `/catalog` deep link: the dashboard plus the catalog modal|
|`src/lib/components/CatalogModal.svelte`|The catalog dialog: list and one app's page|
|`src/lib/components/AppDetail.svelte`|One app's page, shared by the catalog dialog|
|`src/lib/components/GridStackGrid.svelte`|GridStack instance, mounting, sync, persistence|
|`src/lib/components/AppTile.svelte`|App tile (`app-slot`, `install-spinner`, `phase-label` are e2e contracts)|
|`src/lib/components/TileShell.svelte`|The shape an app tile and a launcher tile share: cell, icon plane, name, state word, actions control|
|`src/lib/components/LauncherTile.svelte`|Tile for a launcher or a remote install|
|`src/lib/components/ExternalAppContextMenu.svelte`|Right-click menu for an external tile|
|`src/lib/components/ExternalAppConfigModal.svelte`|Edit one external record: endpoint, values, credentials|
|`src/lib/components/ExternalAppRemoveModal.svelte`|Confirm dropping an external record|
|`src/lib/utils/externalAppPatch.ts`|PATCH body rules for an external record (pure, unit-tested)|
|`src/lib/store/reducers/layout.ts`|Grid membership and the position mirror; a snapshot reconciles membership only, never moves a placed tile|
|`src/lib/utils/gridDiff.ts`|Store-vs-grid diff (pure, unit-tested)|
|`src/lib/utils/gridPlacement.ts`|Free-slot search (pure, unit-tested)|
|`src/lib/widgets/`|Widget registry, chrome (`Widget.svelte`), picker, widget components|

## Adding a widget

1. Add the component under `src/lib/widgets/`.
2. Add a registry entry: `id`, `name`, `description`, `icon`, `component`,
   `size`, `maxSize`.
3. Add `static/icons/<icon>.svg` (a 24x24 stroke SVG; the icon is used as a CSS
   mask, so it must be monochrome with `currentColor`).

A stored position whose id is not in the registry is dropped from the grid, so
removing a widget from the registry is safe.
