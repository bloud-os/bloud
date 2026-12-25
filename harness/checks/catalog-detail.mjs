// SPDX-License-Identifier: AGPL-3.0-only
//
// The second view of the catalog: the app detail, the uninstall confirmation,
// and the keyboard contract that carries the operator between them. The list
// and the toolbar have `catalog-review`; this file owns what happens after a
// card is chosen. Run it with:
//
//   node harness/bin/browser.mjs run catalog-detail
//
// The confirmation leg needs an installed app and an admin session. An
// instance that holds neither skips the leg and says so.

export const name = 'catalog-detail';
export const description =
  'the catalog detail view, the uninstall confirmation, and the keyboard path between them';
export const options = { target: 'catalog', look: 'classic', timeoutMs: 5 * 60_000 };

export default async function ({ check, open, shot, note, page }) {
  await check.must('the catalog opens', () => open('catalog'));
  await page.locator('.app-card').first().waitFor({ state: 'visible', timeout: 15_000 });

  // The field takes the caret when the dialog opens, because the operator
  // reached the dialog to search and focus on the close button is the control
  // nobody came for.
  check.ok(
    await page.evaluate(() => document.activeElement?.matches('input[type="search"]') ?? false),
    'the search field holds focus when the dialog opens',
  );

  // Tab walks the toolbar before the cards, so the keyboard meets the controls
  // that constrain the list first.
  const stops = [];
  for (let i = 0; i < 4; i += 1) {
    await page.keyboard.press('Tab');
    stops.push(
      await page.evaluate(() => {
        const el = document.activeElement;
        return el?.getAttribute('aria-label') || el?.textContent?.trim().slice(0, 24) || 'none';
      }),
    );
  }
  note(`tab stops from the search field: ${stops.join(' | ')}`);
  check.ok(
    stops.includes('Filter'),
    'Tab reaches the filter button before the cards',
    stops.join(' | '),
  );

  // The detail of an uninstalled app names the app and states the download
  // before the install, not after it.
  const first = page.locator('.app-card').first();
  const firstName = (await first.locator('.app-title').textContent())?.trim() ?? '';
  await first.locator('.card-action').click();
  await check.must('the detail opens for the first card', () =>
    page.locator('#app-detail-title').waitFor({ state: 'visible', timeout: 10_000 }),
  );
  check.eq((await page.locator('#app-detail-title').textContent())?.trim(), firstName, 'the detail is named after the card');
  check.ok(
    (await page.locator('.detail-footer button', { hasText: /^Install$/ }).count()) === 1,
    'an uninstalled app offers Install',
  );
  check.ok(
    (await page.locator('.brief-section').count()) >= 1,
    'the detail states what the install will do',
  );
  await shot('catalog-detail');

  // Back swaps the list back in, the way a phone app swaps a panel back.
  await page.locator('button[title="Back to catalog"]').click();
  await page.locator('.apps-grid').waitFor({ state: 'visible', timeout: 10_000 });
  check.ok(true, 'Back returns to the list');

  // The confirmation leg. It needs an installed app to remove and an admin to
  // be offered the button; anything else skips it out loud.
  const installedCard = page.locator('.app-card.installed').first();
  if ((await installedCard.count()) === 0) {
    check.skip('the uninstall confirmation', 'no installed app on this instance');
  } else {
    const installedName = (await installedCard.locator('.app-title').textContent())?.trim() ?? '';
    await installedCard.scrollIntoViewIfNeeded();
    await installedCard.locator('.card-action').click();
    await page.locator('#app-detail-title').waitFor({ state: 'visible', timeout: 10_000 });
    check.ok(
      (await page.locator('.installed-notice').count()) === 1,
      'the installed detail says the app is installed',
    );

    // The launch URL is shown and copied with the same control the chat answer
    // uses: a keyboard-reachable button that names the copy and announces it.
    const launch = page.locator('.launch-url');
    const launchUrl = (await launch.locator('code').textContent())?.trim() ?? '';
    check.ok(launchUrl.startsWith('http'), 'the installed detail shows the launch URL', launchUrl);
    const copyLaunch = launch.getByRole('button', { name: 'Copy launch URL' });
    check.ok((await copyLaunch.count()) === 1, 'the launch URL has a copy control');
    await copyLaunch.focus();
    check.ok(
      await copyLaunch.evaluate((el) => el === document.activeElement),
      'the launch URL copy takes keyboard focus',
    );
    await page
      .context()
      .grantPermissions(['clipboard-read', 'clipboard-write'], { origin: new URL(page.url()).origin });
    await copyLaunch.click();
    check.ok(
      await launch.locator('[role="status"]').isVisible(),
      'the launch URL copy announces success',
    );
    check.eq(
      await page.evaluate(() => navigator.clipboard.readText()),
      launchUrl,
      'the launch URL copy writes the shown address',
    );

    await page.locator('.detail-footer button', { hasText: 'Uninstall' }).click();
    // The title carries the catalog id, which is not always the display name
    // case for case, so the compare ignores case.
    const title = (await page.locator('#uninstall-title').textContent())?.trim() ?? '';
    check.ok(
      title.toLowerCase() === `remove ${installedName.toLowerCase()}?`,
      'the confirmation names the app and the act',
      title,
    );
    check.ok(
      await page.evaluate(() => document.activeElement?.textContent?.trim() === 'Cancel'),
      'the confirmation puts the caret on Cancel',
    );

    // The consequence text follows the data choice, so the copy the operator
    // reads is the copy that runs.
    const keepText = (await page.locator('#uninstall-consequence').textContent()) ?? '';
    await page.locator('.confirm-data-option input[value="true"]').check();
    const deleteText = (await page.locator('#uninstall-consequence').textContent()) ?? '';
    check.ok(
      keepText !== deleteText && deleteText.includes('deleted'),
      'choosing Delete data rewrites the consequence text',
      `keep: "${keepText.trim()}" / delete: "${deleteText.trim()}"`,
    );

    // Cancel hands the surface back to the detail. Remove is never clicked:
    // the check must not destroy the instance it reviews.
    await page.locator('.confirm-footer button', { hasText: 'Cancel' }).click();
    await page.locator('#app-detail-title').waitFor({ state: 'visible', timeout: 10_000 });
    check.ok(true, 'Cancel returns to the detail');
  }

  // Escape leaves the dialog the way a dialog leaves: the whole catalog closes
  // and the dashboard is what remains.
  await page.keyboard.press('Escape');
  await page.waitForURL(/\/$/, { timeout: 10_000 });
  check.ok(true, 'Escape closes the catalog back to the dashboard');
}