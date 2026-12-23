// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';

/**
 * The dashboard on a phone: the navigation drawer and the Add menu.
 *
 * Three papercuts that only show up at phone width:
 *
 * - The closed drawer kept its links in the tab order, so a keyboard
 *   user tabbed through seven invisible controls.
 * - The drawer opened without moving focus into it, did not close on
 *   Escape, and left focus on the button under the scrim.
 * - The Add menu, anchored to a button on the left, opened 218px off
 *   the left edge of a 390px screen.
 */

const PHONE = { width: 390, height: 844 };

/** The dashboard waits for one of its two settled states: the tile grid, or
 *  the empty state a grid with no apps and no launchers shows. The framework
 *  leg of the e2e suite installs no app, so the empty state is the normal
 *  one there, and a wait that names only `.app-slot` times out on it. */
const DASHBOARD_SETTLED = '.app-slot, .empty-state';

test.describe('mobile nav', () => {
  test('the closed drawer is not in the tab order', async ({ authenticatedPage: page }) => {
    await page.setViewportSize(PHONE);
    await page.goto('/');
    await page.waitForSelector(DASHBOARD_SETTLED, { timeout: 60_000 });

    await page.getByRole('button', { name: 'Open navigation' }).focus();
    await page.keyboard.press('Tab');
    const next = await page.evaluate(() => document.activeElement?.textContent?.trim() ?? '');
    expect(next).toContain('Add');
  });

  test('the drawer takes focus, and Escape gives it back', async ({ authenticatedPage: page }) => {
    await page.setViewportSize(PHONE);
    await page.goto('/');
    await page.waitForSelector(DASHBOARD_SETTLED, { timeout: 60_000 });

    await page.getByRole('button', { name: 'Open navigation' }).click();
    await expect
      .poll(() => page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? ''))
      .toBe('Close navigation');

    await page.keyboard.press('Escape');
    await expect(page.getByRole('button', { name: 'Open navigation' })).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? ''))
      .toBe('Open navigation');
  });

  test('the Add menu fits on a phone', async ({ authenticatedPage: page }) => {
    await page.setViewportSize(PHONE);
    await page.goto('/');
    await page.waitForSelector(DASHBOARD_SETTLED, { timeout: 60_000 });

    await page.getByRole('button', { name: 'Add' }).click();
    await page.waitForSelector('.add-menu-list');
    const box = await page.locator('.add-menu-list').boundingBox();
    expect(box).not.toBeNull();
    expect(box!.x).toBeGreaterThanOrEqual(0);
    expect(box!.x + box!.width).toBeLessThanOrEqual(PHONE.width);
  });
});