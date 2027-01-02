// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import { describeApp } from '../lib/app-suite';
import { LoginPage, appOrigin, appUrlPattern, escapeRegExp, openAppFromHome } from '@bloud/browser-harness';

// One test case per observable behavior; serial mode (from describeApp)
// means the first failure skips the rungs behind it. Bloopfeed uses
// native-oidc with REQUIRE_AUTH=true and local login off: the unauthenticated
// root redirects to the app's own /login page, whose only sign-in path is the
// SSO button, and the flow round-trips through Authentik on the issuer host
// (sso.localhost), where this context has no session, so it settles on the
// login prompt.
describeApp('bloopfeed', (app) => {
  test('SSO gates the app: the sign-in page offers SSO, not a local form', async () => {
    test.setTimeout(180_000);
    const bloopfeed = await openAppFromHome(app.page, 'Bloopfeed');
    try {
      // With auth required and no session, the workspace load redirects to
      // /login. A regression that left local login on, or that gated the app
      // at the proxy instead of inside the app, lands somewhere else.
      await expect(bloopfeed).toHaveURL(appUrlPattern('bloopfeed', '/login'), {
        timeout: 60_000,
      });
      await expect(
        bloopfeed.getByRole('heading', { name: /^sign in$/i }),
      ).toBeVisible({ timeout: 30_000 });

      // SSO is the only sign-in path Bloud wires: the button launches the
      // OIDC flow, and the local username form is absent.
      const ssoButton = bloopfeed.getByRole('link', { name: /sign in with sso/i });
      await expect(ssoButton).toBeVisible({ timeout: 30_000 });
      await expect(bloopfeed.locator('#username')).toHaveCount(0);

      // Clicking the button launches the flow, which round-trips to the
      // issuer, where this context has no session, so it must settle on the
      // Authentik login form.
      await ssoButton.click();
      await bloopfeed.waitForURL(/sso\.localhost/, { timeout: 60_000 });
      await new LoginPage(bloopfeed).waitForPrompt();
    } finally {
      await bloopfeed.close();
    }
  });

  test('signs in through OIDC and reaches the feed workspace', async () => {
    test.setTimeout(360_000);
    const bloopfeed = await openAppFromHome(app.page, 'Bloopfeed');
    try {
      await bloopfeed.waitForURL(appUrlPattern('bloopfeed', '/login'), {
        timeout: 60_000,
      });
      await bloopfeed
        .getByRole('link', { name: /sign in with sso/i })
        .click();
      await bloopfeed.waitForURL(/sso\.localhost/, { timeout: 60_000 });

      // Complete the Authentik login on the issuer origin. The flow can hop
      // through /if/flow/... steps that re-render after document load, so
      // poll for the form within a deadline instead of checking once.
      const signedInRoot = new RegExp('^' + escapeRegExp(appOrigin('bloopfeed')) + '/?$');
      await new LoginPage(bloopfeed).completeSignIn(
        () => signedInRoot.test(bloopfeed.url()),
        240_000,
      );

      // The callback exchanges the code, sets the session cookie, and
      // redirects back to the app root. The signed-in workspace shows the
      // feed list; a failed sign-in lands back on /login with an error alert.
      // A fresh install has no feeds, so the library shows its onboarding
      // link instead of the "Add podcast" control a populated library shows.
      await expect(bloopfeed).toHaveURL(signedInRoot, { timeout: 120_000 });
      await expect(
        bloopfeed.getByRole('heading', { name: /^podcasts$/i }),
      ).toBeVisible({ timeout: 30_000 });
      await expect(
        bloopfeed.getByRole('link', { name: /find a podcast/i }),
      ).toBeVisible({ timeout: 30_000 });
    } finally {
      await bloopfeed.close();
    }
  });
}, { label: 'Bloopfeed' });