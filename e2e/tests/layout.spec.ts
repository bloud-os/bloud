// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect, type Page } from '../lib/fixtures';
import { addLauncher, listLaunchers, removeLauncher } from '@bloud/browser-harness';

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
async function homeLayout(page: Page) {
  const res = await page.request.get(new URL('/api/user/home', page.url()).toString());
  expect(res.ok()).toBeTruthy();
  const body = await res.json();
  return [...(body.apps ?? []), ...(body.launchers ?? [])].map((row) => ({
    id: row.id,
    x: row.x as number | null,
    y: row.y as number | null,
  }));
}

/** One tile by its name, and the drag pitch of the grid it sits in. */
async function tileGeometry(page: Page, name: string) {
  const tile = page.locator('.app-slot', { hasText: name }).first();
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
async function dragBy(page: Page, from: { x: number; y: number }, distance: number) {
  await page.mouse.move(from.x, from.y);
  await page.mouse.down();
  await page.waitForTimeout(80);
  await page.mouse.move(from.x + Math.sign(distance) * 40, from.y, { steps: 4 });
  await page.mouse.move(from.x + distance, from.y, { steps: 12 });
  await page.mouse.up();
}

test.describe('home layout', () => {
  async function clearLaunchers() {
    for (const launcher of await listLaunchers()) await removeLauncher(launcher.id);
  }

  test.beforeEach(clearLaunchers);
  test.afterEach(clearLaunchers);

  test('a dragged tile stays where it was dropped, and the grid packs around it', async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const url = 'http://localhost:8080/catalog';
    await addLauncher({ name: 'Layout A', url });
    await addLauncher({ name: 'Layout B', url });

    const launchers = await listLaunchers();
    const byName = new Map(launchers.map((launcher) => [launcher.name, launcher.id]));

    await page.goto('/');
    // Put the fixture in known places: A first, B two columns across, so the
    // drag crosses B on its way to a free cell. That is the pass-through case.
    await page.request.put(new URL('/api/user/layout', page.url()).toString(), {
      data: [
        { type: 'launcher', id: byName.get('Layout A'), x: 0, y: 0, w: 1, h: 1 },
        { type: 'launcher', id: byName.get('Layout B'), x: 2, y: 0, w: 1, h: 1 },
      ],
    });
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
   * The regression this pins: a home snapshot that carries a stale position for
   * a tile the user already dropped must not move that tile. The grid owns
   * placed positions, so a snapshot only reconciles membership (which tiles
   * exist), never where a placed tile sits. Before the rework the store rebuilt
   * every position from each snapshot and the grid diffed against it, so a
   * snapshot landing after a drop snapped the tile back to the stale column.
   *
   * The stale position is staged with a direct layout write (a save from
   * elsewhere, or one that landed out of order); the snapshot is then forced by
   * adding a launcher, which fires apps-changed and re-sends the full payload.
   */
  test('a snapshot that lands after a drop does not move the tile', async ({
    authenticatedPage,
  }) => {
    const page = authenticatedPage;
    const url = 'http://localhost:8080/catalog';
    await addLauncher({ name: 'Snap A', url });
    await addLauncher({ name: 'Snap B', url });

    const launchers = await listLaunchers();
    const byName = new Map(launchers.map((launcher) => [launcher.name, launcher.id]));

    await page.goto('/');
    await page.request.put(new URL('/api/user/layout', page.url()).toString(), {
      data: [
        { type: 'launcher', id: byName.get('Snap A'), x: 0, y: 0, w: 1, h: 1 },
        { type: 'launcher', id: byName.get('Snap B'), x: 2, y: 0, w: 1, h: 1 },
      ],
    });
    await page.reload();
    await page.waitForSelector('.app-slot');

    // Drag A to column 4 and let the save land.
    const { center, pitch } = await tileGeometry(page, 'Snap A');
    await dragBy(page, center, pitch * 4);
    await expect
      .poll(async () => (await homeLayout(page)).find((row) => row.id === byName.get('Snap A'))?.x)
      .toBe(4);
    await page.waitForTimeout(400);

    const tileA = page.locator('.app-slot', { hasText: 'Snap A' }).first();
    const boxAfterDrop = await tileA.boundingBox();

    // Stage a stale server position behind the open page: a save from elsewhere
    // put A back at column 0. A layout write fires no event, so the open page
    // does not hear about it yet.
    await page.request.put(new URL('/api/user/layout', page.url()).toString(), {
      data: [
        { type: 'launcher', id: byName.get('Snap A'), x: 0, y: 0, w: 1, h: 1 },
        { type: 'launcher', id: byName.get('Snap B'), x: 2, y: 0, w: 1, h: 1 },
      ],
    });

    // Force a snapshot: adding a launcher fires apps-changed, and the stream
    // re-sends the full home payload, which carries A at the stale column 0.
    await addLauncher({ name: 'Snap C', url });
    await page.locator('.app-slot', { hasText: 'Snap C' }).first().waitFor({ timeout: 15_000 });
    await page.waitForTimeout(400);

    // The snapshot's only job here was membership: C joined, and A is still
    // rendered where the drop put it. A stale position in the payload cannot
    // move a placed tile.
    const boxAfterSnapshot = await tileA.boundingBox();
    expect(boxAfterDrop).not.toBeNull();
    expect(Math.abs((boxAfterSnapshot?.x ?? 0) - (boxAfterDrop?.x ?? 0))).toBeLessThan(2);

    // And the position the page persists next still carries A at column 4, not
    // the stale 0: the grid's settled geometry is what goes back to the server.
    await expect
      .poll(async () => (await homeLayout(page)).find((row) => row.id === byName.get('Snap A'))?.x)
      .toBe(4);
  });
});
