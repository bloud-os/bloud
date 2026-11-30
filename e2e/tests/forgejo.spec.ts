// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import type { Page } from '@playwright/test';
import { describeApp } from '../lib/app-suite';
import { LoginPage, appOrigin, appUrlPattern, CREDENTIALS } from '@bloud/browser-harness';

const FORGEJO_URL = appOrigin('forgejo');

// Forgejo signs in through its own OAuth2 client: the Bloud identity provider is
// an authentication source the configurator writes with `forgejo admin auth
// add-oauth`, and the sign-in starts on the app's own page and finishes on the
// issuer origin, where this context has no session yet.
describeApp('forgejo', (app) => {
  test('the forge is private, and its sign-in page offers Bloud', async () => {
    test.setTimeout(180_000);
    const forgejo = await app.page.context().newPage();
    try {
      // A page that holds data sends an anonymous visitor to the sign-in page.
      // The home page is a landing page and answers 200 either way, so this is
      // the route that shows the gate.
      await forgejo.goto(`${FORGEJO_URL}/explore/repos`);
      await expect(forgejo).toHaveURL(appUrlPattern('forgejo', '/user/login'), {
        timeout: 60_000,
      });

      await expect(providerLink(forgejo)).toBeVisible();
      // No password form: nothing in this install creates a local account, so a
      // form that asked for one could only fail.
      await expect(forgejo.locator('input[name="user_name"]')).toHaveCount(0);
    } finally {
      await forgejo.close();
    }
  });

  test('signs in through OIDC and reaches the forge', async () => {
    test.setTimeout(360_000);
    const forgejo = await app.page.context().newPage();
    try {
      await forgejo.goto(`${FORGEJO_URL}/user/login`);
      await providerLink(forgejo).click();

      // Complete the Authentik login on the issuer origin. The flow hops
      // through /if/flow/... steps that re-render after document load, so
      // poll for the form within a deadline instead of checking once.
      const loginPage = new LoginPage(forgejo);
      const deadline = Date.now() + 240_000;
      for (;;) {
        if (onForgejoPage(forgejo)) break;
        if (Date.now() > deadline) break;

        if (await loginPage.isVisible()) {
          await loginPage.login();
          continue;
        }

        await forgejo.waitForTimeout(500);
      }

      await expect(forgejo).toHaveURL(appUrlPattern('forgejo'), { timeout: 120_000 });

      // The app's own chrome is the proof of the session. Forgejo's API takes a
      // token and answers 403 to a browser session, so the page is the surface
      // that can answer. The sign-out form renders only for a signed-in visitor,
      // and the account named beside it is the one the provider vouched for:
      // nothing in this install creates a local account.
      await expect(forgejo.locator('#logout-user-action')).toHaveCount(1);
      await expect(forgejo.locator('.navbar-right')).toContainText(CREDENTIALS.username);
    } finally {
      await forgejo.close();
    }
  });
}, {
  label: 'Forgejo',
});

/**
 * The provider button Forgejo renders for the source Bloud creates. The href
 * names the source; the class names the provider type, which every OIDC source
 * shares.
 */
function providerLink(page: Page) {
  return page.locator('a.oauth-login-link[href="/user/oauth2/bloud"]');
}

/** True once the tab is back on Forgejo and off its own sign-in page. */
function onForgejoPage(page: Page): boolean {
  return page.url().startsWith(FORGEJO_URL) && !page.url().includes('/user/login');
}
