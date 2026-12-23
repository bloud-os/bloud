// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';

/**
 * The chat page on a phone: the conversations drawer.
 *
 * Two papercuts that only show up at phone width, the same shape the
 * navigation drawer had in mobile-nav.spec.ts:
 *
 * - The closed drawer kept its controls in the tab order, so a keyboard
 *   user tabbed through four invisible controls between the nav menu and
 *   the composer.
 * - The drawer opened without moving focus into it, did not close on
 *   Escape, and left focus on the toggle under the scrim.
 */

const PHONE = { width: 390, height: 844 };

test.describe('chat', () => {
  test('the closed conversations drawer is not in the tab order', async ({ authenticatedPage: page }) => {
    await page.setViewportSize(PHONE);
    await page.goto('/chat');
    await page.waitForSelector('.chat-header', { timeout: 60_000 });

    // The nav menu sits before the drawer in the tab order, so one Tab from
    // it must land on the conversations toggle, not on the hidden drawer.
    await page.getByRole('button', { name: 'Open navigation' }).focus();
    await page.keyboard.press('Tab');
    const next = await page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? '');
    expect(next).toBe('Show conversations');
  });

  test('the drawer takes focus, and Escape gives it back', async ({ authenticatedPage: page }) => {
    await page.setViewportSize(PHONE);
    await page.goto('/chat');
    await page.waitForSelector('.chat-header', { timeout: 60_000 });

    await page.getByRole('button', { name: 'Show conversations' }).click();
    await expect
      .poll(() => page.evaluate(() => document.activeElement?.textContent?.trim() ?? ''))
      .toBe('New chat');

    await page.keyboard.press('Escape');
    await expect(page.getByRole('button', { name: 'Show conversations' })).toBeVisible();
    await expect
      .poll(() => page.evaluate(() => document.activeElement?.getAttribute('aria-label') ?? ''))
      .toBe('Show conversations');
  });
});