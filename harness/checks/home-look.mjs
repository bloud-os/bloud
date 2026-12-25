// SPDX-License-Identifier: AGPL-3.0-only
//
// Look at the home screen the way a person does: a tile under the pointer, the
// Add menu open, and the same screen at a phone width. It takes the three
// screenshots a review needs and checks the controls are reachable and labelled.
//
//   node harness/bin/browser.mjs run home-look
//
// The behaviour underneath (a drop is saved, and moves nothing else) is the
// gate's job and lives in e2e/tests/layout.spec.ts. This file is for looking.

export const name = 'home-look';
export const description = 'photograph the home tiles on hover, the Add menu, and the phone layout';
export const options = { target: 'bloud', look: 'classic' };

export default async function ({ page, check, note, shot, open }) {
  await open('bloud');
  await page.waitForSelector('.app-slot', { timeout: 45_000 });

  const tile = page.locator('.app-slot').first();
  await tile.hover();
  await page.waitForTimeout(350);
  note(`hover: ${await shot('home-hover')}`);

  // The cell is a drag handle, so the cursor has to say so.
  const cursor = await page
    .locator('.app-slot')
    .first()
    .evaluate((el) => getComputedStyle(el).cursor);
  check.ok(cursor === 'grab', 'the tile offers a drag cursor', `cursor is ${cursor}`);

  // A tile is activatable from the keyboard, and it says which app it opens.
  const label = await page.locator('.app-slot').first().locator('[role="button"]').getAttribute('aria-label');
  check.ok(!!label?.trim(), 'a tile names its app to a screen reader', `aria-label=${label}`);

  await page.getByRole('button', { name: /^Add/ }).click();
  await page.waitForSelector('[role="menu"]');
  await page.waitForTimeout(250);
  note(`menu: ${await shot('home-add-menu')}`);

  const items = await page.locator('[role="menuitem"]').allInnerTexts();
  check.ok(items.length === 3, 'the Add menu offers three kinds', items.join(' | '));

  // Keyboard: the menu takes focus, and Escape closes it.
  const focused = await page.evaluate(() => document.activeElement?.getAttribute('role'));
  check.ok(focused === 'menuitem', 'the opened menu takes focus', `focus is on ${focused}`);
  await page.keyboard.press('Escape');
  const expanded = await page.getByRole('button', { name: /^Add/ }).getAttribute('aria-expanded');
  check.ok(expanded === 'false', 'Escape closes the Add menu', `aria-expanded=${expanded}`);

  await page.setViewportSize({ width: 390, height: 844 });
  await page.waitForTimeout(500);
  note(`phone: ${await shot('home-phone')}`);

  const overflow = await page.evaluate(
    () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
  );
  check.ok(overflow <= 0, 'the phone layout does not scroll sideways', `overflow ${overflow}px`);
}
