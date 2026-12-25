// SPDX-License-Identifier: AGPL-3.0-only
//
// The client-credential reveal surface, driven through the tile menu.
//
//   node harness/bin/browser.mjs run client-access
//
// This exists because the reveal policy is a declaration an app makes and the panel
// is the only place it becomes a button. A panel that hides the button on a spent
// reveal is invisible in review: the credential block still paints, the label still
// reads correctly, and the operator is left with a password they cannot retrieve and
// nothing to click. Terminus hit exactly that, on a credential that cannot rotate.

export const name = 'client access';
export const description = 'every published credential can still be revealed, through the control a person sees';
export const options = { target: 'bloud', look: 'classic', timeoutMs: 4 * 60_000 };

export default async function ({ page, api, check, note, shot, harness }) {
  const apps = await check.must('the API reports what is installed', () => api.listInstalledApps());
  const grid = apps.filter((app) => !app.is_system);

  await check.appears('.app-slot', 'the home screen paints a grid', 45_000);

  let examined = 0;
  for (const app of grid) {
    const credentials = await api.listClientCredentials(app.catalog_id);
    if (credentials.length === 0) continue;

    examined += 1;
    note(`${app.display_name} publishes ${credentials.length} credential(s)`);

    const tile = harness.homeTile(page, app.display_name);
    await check.must(`the home screen shows ${app.display_name}`, () => tile.waitFor({ timeout: 15_000 }));
    // The menu is wired to `oncontextmenu`, and the visible control routes the
    // same handler. Right-click is the path that does not depend on a hover
    // transition landing first.
    await tile.click({ button: 'right' });
    const item = page.locator('.context-item', { hasText: 'Client access' }).first();
    await check.appears('.context-item', `${app.display_name} opens its action menu`, 8_000);
    await item.click();
    await check.appears('.credential', `${app.display_name} renders its credential block`, 10_000);

    for (const cred of credentials) {
      const block = page.locator('.credential', { hasText: cred.label }).first();
      const visible = await block.count();
      if (visible === 0) {
        check.fail(`${app.display_name} shows "${cred.label}"`, 'the block is not on screen');
        continue;
      }
      check.ok(true, `${app.display_name} shows "${cred.label}"`);

      if (cred.reveal === 'never') {
        check.eq(
          await block.locator('button', { hasText: 'Reveal' }).count(),
          0,
          `"${cred.label}" is declared never, so it offers no reveal`,
        );
        continue;
      }

      // The rule the panel broke: an `always` credential stays revealable after
      // its first reveal, and a `once` credential that is spent must say so
      // rather than render nothing.
      const offersReveal = (await block.locator('button', { hasText: 'Reveal' }).count()) > 0;
      const saysSpent = (await block.locator('.hint', { hasText: 'already revealed' }).count()) > 0;
      if (cred.reveal === 'always') {
        check.ok(offersReveal, `"${cred.label}" is declared always, so a Reveal control is on screen`);
      } else {
        check.ok(
          offersReveal || saysSpent,
          `"${cred.label}" either offers a reveal or explains that its one window is spent`,
        );
      }
    }

    await shot(`client-access-${app.catalog_id}`);
    await page.keyboard.press('Escape');
    await page.waitForTimeout(300);
  }

  if (examined === 0) {
    check.skip('a published credential offers a control', 'no installed app publishes a client credential');
  }
}
