// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import type { Page } from '@playwright/test';
import { describeApp } from '../lib/app-suite';
import { LoginPage, appOrigin, CREDENTIALS } from '@bloud/browser-harness';

const CODER_URL = appOrigin('coder');

// Coder signs in through its own OpenID Connect client. The identity provider
// mints the client at install and the configurator writes its credentials into
// the container's environment, so what this spec proves is the whole chain:
// the app reports the provider, the sign-in starts, the provider vouches for
// the account, and the session comes back to the app.
//
// A fresh deployment has no user yet, so the app's login page sits behind its
// first-user setup form, and the setup form itself offers no OIDC button. The
// sign-in button's own href is the flow's start URL, and the first OIDC
// sign-in creates the deployment's Owner, so the spec drives that URL: it is
// the path the button takes, and it leaves no local account behind.
describeApp('coder', (app) => {
  test('the deployment reports the Bloud identity provider', async () => {
    test.setTimeout(180_000);
    const coder = await app.page.context().newPage();
    try {
      await coder.goto(CODER_URL);
      // The sign-in page renders from this endpoint, so an app that never
      // received the provider's credentials reports the method disabled.
      const enabled = await coder.evaluate(async () => {
        const res = await fetch('/api/v2/users/authmethods');
        if (!res.ok) return null;
        const body = await res.json();
        return body?.oidc?.enabled ?? null;
      });
      expect(enabled).toBe(true);
    } finally {
      await coder.close();
    }
  });

  test('signs in through OIDC as the first user', async () => {
    test.setTimeout(360_000);
    const coder = await app.page.context().newPage();
    try {
      // The flow's start URL: the middleware redirects a request without a
      // code to the provider, and with no user in the deployment this
      // sign-in creates the Owner.
      await coder.goto(`${CODER_URL}/api/v2/users/oidc/callback?redirect=%2F`);

      // Complete the Authentik login on the issuer origin. The flow hops
      // through /if/flow/... steps that re-render after document load, so
      // poll for the form within a deadline instead of checking once.
      const loginPage = new LoginPage(coder);
      const deadline = Date.now() + 240_000;
      let username: string | null = null;
      for (;;) {
        username = await signedInUser(coder);
        if (username !== null || Date.now() > deadline) break;

        if (await loginPage.isVisible()) {
          await loginPage.login();
          continue;
        }

        await coder.waitForTimeout(500);
      }

      // The session is the app's own cookie, and the app's own API answers
      // it: the account the provider vouched for is the deployment's user.
      expect(username).toBe(CREDENTIALS.username);
    } finally {
      await coder.close();
    }
  });
}, {
  label: 'Coder',
});

/**
 * The signed-in account's username, or null while the page is anywhere but on
 * the app, mid-navigation, or holding no session. The app's own API is the
 * surface that can answer: nothing else in the flow distinguishes a session
 * from no session.
 */
async function signedInUser(page: Page): Promise<string | null> {
  if (!page.url().startsWith(CODER_URL)) return null;
  try {
    return await page.evaluate(async () => {
      const res = await fetch('/api/v2/users/me');
      if (!res.ok) return null;
      const user = await res.json();
      return typeof user?.username === 'string' ? user.username : null;
    });
  } catch {
    // The page is mid-navigation; the next poll tries again.
    return null;
  }
}