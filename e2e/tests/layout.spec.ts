// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect, clearLaunchers, type Page } from '../lib/fixtures';
import { addLauncher, ensureSignedIn, homeTile, listLaunchers } from '@bloud/browser-harness';

/**
 * Where a tile ends up when it is dropped, and whether that survives a reload.
 *
 * The regression this pins: GridStack dispatches its `change` event only for
 * nodes its engine still reports as dirty, and a dragged node's recorded origin
 * has already moved with it. A drop therefore reported no change, the layout was
 * never sent, and the tile came back in its old place on the next read. Every
 * drag a person made was discarded and nothing said so.
 *
 * Launchers are the fixture because they need no install: two tiles, one drag,
 * no container in the way.
 */

/** Layout rows are keyed by a user, so they are read and written through the
 *  public origin with the session cookie. The internal-port bypass has no user,
 *  and a write there is refused by the foreign key. */
async function homeState(page: Page) {
  const res = await page.request.get(new URL('/api/user/home', page.url()).toString());
  expect(res.ok()).toBeTruthy();
  const body = await res.json();
  return {
    revision: body.layoutRevision as number,
    rows: [...(body.apps ?? []), ...(body.launchers ?? [])].map((row) => ({
      id: row.id as string,
      x: row.x as number | null,
      y: row.y as number | null,
    })),
  };
}

async function homeLayout(page: Page) {
  return (await homeState(page)).rows;
}

interface LayoutPosition {
  type: string;
  id: string;
  x: number;
  y: number;
  w: number;
  h: number;
}

interface Point {
  x: number;
  y: number;
}

interface RevisionBody {
  revision: number;
}

/** Write the full layout with the revision the server currently holds. */
async function putLayout(page: Page, positions: LayoutPosition[]) {
  const { revision } = await homeState(page);
  const res = await page.request.put(new URL('/api/user/layout', page.url()).toString(), {
    data: { revision, positions },
  });
  const text = await res.text();
  expect(res.ok(), `${res.status()} ${text} body=${JSON.stringify({ revision, positions })}`).toBeTruthy();
  return (JSON.parse(text) as RevisionBody).revision;
}

/** One tile by its name, and the drag pitch of the grid it sits in. */
async function tileGeometry(page: Page, name: string) {
  const tile = homeTile(page, name);
  await expect(tile).toBeVisible({ timeout: 15_000 });
  const box = await tile.boundingBox();
  if (!box) throw new Error(`no box for the ${name} tile`);
  // A column is the tile plus the gutter between tiles: a tile is one pitch per
  // column, not one width.
  const gutter = await page.evaluate(() =>
    Number.parseFloat(
      getComputedStyle(document.querySelector('.gridstack-container')!).getPropertyValue('--grid-gutter'),
    ),
  );
  return { center: { x: box.x + box.width / 2, y: box.y + box.height / 2 }, pitch: box.width + gutter };
}

/** Press, cross the row, release. */
async function dragBy(page: Page, from: Point, distance: number) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.waitForTimeout(80);
  await page.mouse.move(from.x + Math.sign(distance) * 40, from.y, { steps: 4 });
  await page.mouse.move(from.x + distance, from.y, { steps: 12 });
  await page.mouse.up();
}

test.describe('home layout', () => {
  test.beforeEach(clearLaunchers);
  test.afterEach(clearLaunchers);

  test('a dragged tile stays where it was dropped, and the grid packs around it', async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const url = 'http://localhost:8080/catalog';
    await addLauncher({ name: 'Layout A', url });
    await addLauncher({ name: 'Layout B', url });
    await expect.poll(async () => (await listLaunchers()).length).toBe(2);

    const launchers = await listLaunchers();
    const byName = new Map(launchers.map((launcher) => [launcher.name, launcher.id]));

    await page.goto('/');
    // Put the fixture in known places: A first, B two columns across, so the
    // drag crosses B on its way to a free cell. That is the pass-through case.
    await putLayout(page, [
      { type: 'launcher', id: byName.get('Layout A')!, x: 0, y: 0, w: 1, h: 1 },
      { type: 'launcher', id: byName.get('Layout B')!, x: 2, y: 0, w: 1, h: 1 },
    ]);
    await page.reload();
    await page.waitForSelector('.app-slot');

    // A launcher opens a tab. Releasing a drag over it must not.
    let opened = false;
    page.on('popup', () => (opened = true));

    const { center, pitch } = await tileGeometry(page, 'Layout A');
    const TARGET_COLUMN = 4;
    await dragBy(page, center, pitch * TARGET_COLUMN);
    await expect.poll(async () => (await homeLayout(page)).find((row) => row.id === byName.get('Layout A'))?.x).toBe(
      TARGET_COLUMN,
    );

    const afterDrop = await homeLayout(page);
    const at = (name: string) => afterDrop.find((row) => row.id === byName.get(name));
    expect(at('Layout A')?.x).toBe(TARGET_COLUMN);
    // The grid packs: B no longer holds its fixture column, because the hole
    // A left collapses into. Where B lands is the engine's; that the fixture
    // place is gone, and that the packed layout is what gets saved, is the
    // product's.
    expect(at('Layout B')?.x).not.toBe(2);
    expect(opened).toBe(false);

    // The point of saving: the positions are still there after a fresh read.
    await page.reload();
    await page.waitForSelector('.app-slot');
    const afterReload = await homeLayout(page);
    expect(afterReload.find((row) => row.id === byName.get('Layout A'))?.x).toBe(TARGET_COLUMN);
    expect(afterReload.find((row) => row.id === byName.get('Layout B'))?.x).toBe(at('Layout B')?.x);
  });

  /**
   * The regression this pins: a stale save must refetch the authoritative
   * layout and move the tile back on screen. Before the replace signal, the
   * store replaced its elements but the grid ignored the geometry update, so
   * the tile stayed at the optimistic position and the next save overwrote the
   * server layout.
   *
   * The newer layout is staged with a direct write under the current revision,
   * as another tab would do. The open page still holds the previous revision,
   * so its next drag is rejected with 409.
   */
  test('a stale save refetches the layout and moves the tile back', async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const url = 'http://localhost:8080/catalog';
    await addLauncher({ name: 'Snap A', url });
    await addLauncher({ name: 'Snap B', url });
    await expect.poll(async () => (await listLaunchers()).length).toBe(2);

    const launchers = await listLaunchers();
    const byName = new Map(launchers.map((launcher) => [launcher.name, launcher.id]));
    const fixture = [
      { type: 'launcher', id: byName.get('Snap A')!, x: 0, y: 0, w: 1, h: 1 },
      { type: 'launcher', id: byName.get('Snap B')!, x: 2, y: 0, w: 1, h: 1 },
    ];

    await page.goto('/');
    await putLayout(page, fixture);
    await page.reload();
    await page.waitForSelector('.app-slot');

    const initial = await tileGeometry(page, 'Snap A');
    const initialBox = await homeTile(page, 'Snap A').boundingBox();
    expect(initialBox).not.toBeNull();

    // Drag A to column 4 and let the save land.
    await dragBy(page, initial.center, initial.pitch * 4);
    await expect
      .poll(async () => (await homeLayout(page)).find((row) => row.id === byName.get('Snap A'))?.x)
      .toBe(4);
    await page.waitForTimeout(400);

    // Another tab saves A back at column 0. The open page holds the previous
    // revision and does not hear about the write.
    await putLayout(page, fixture);

    // Drag A one column further; the save carries the stale revision.
    const moved = await tileGeometry(page, 'Snap A');
    await dragBy(page, moved.center, moved.pitch);
    await expect(page.getByText('The layout changed in another tab.')).toBeVisible();

    // The conflict refetch replaced the layout, so the tile moved back to the
    // authoritative column 0 and the rejected position was not saved.
    await expect
      .poll(async () => {
        const box = await homeTile(page, 'Snap A').boundingBox();
        return Math.abs((box?.x ?? 0) - (initialBox?.x ?? 0));
      })
      .toBeLessThan(2);
    const afterConflict = await homeLayout(page);
    expect(afterConflict.find((row) => row.id === byName.get('Snap A'))?.x).toBe(0);
  });
});

test.describe('look selection', () => {
  test('a fresh context lands on the next look, and ?ui=classic reaches the classic shell', async ({
    browser,
  }) => {
    const context = await browser.newContext();
    try {
      const page = await context.newPage();
      await ensureSignedIn(page);
      await expect(page.locator('.next-shell .navpill')).toBeVisible({ timeout: 30_000 });
      expect(await page.evaluate(() => localStorage.getItem('bloud-ui-mode'))).toBeNull();

      await page.goto('/?ui=classic');
      await expect(page.locator('.app .sidebar')).toBeVisible({ timeout: 30_000 });
      await expect(page.locator('.next-shell')).toHaveCount(0);
    } finally {
      await context.close();
    }
  });
});
