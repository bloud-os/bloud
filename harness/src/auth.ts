// SPDX-License-Identifier: AGPL-3.0-only
import type { Page } from '@playwright/test';
import { LoginPage } from './login';

const LOGIN_PATH = '/if/flow';

/**
 * Budget for the dashboard to reach the identity provider's flow page.
 * The redirect chain takes a few seconds per hop when the provider is
 * under load, so the budget has to cover a slow chain, not a fast one.
 */
const FLOW_TIMEOUT_MS = 60_000;

/**
 * Navigate to / and sign in via Authentik if needed.
 * No-ops if the session is already authenticated.
 * Throws if the setup wizard is showing (the instance is not provisioned).
 *
 * All browser access goes through Traefik (port 8080), which routes
 * /auth/login and /if/flow/* to Authentik on the same origin.
 */
export async function ensureSignedIn(page: Page): Promise<void> {
  await page.goto('/');

  // SvelteKit loads at /, checks auth, then redirects through
  // /auth/login → /if/flow/... (all on the same Traefik origin).
  const isAuthPage = await page
    .waitForURL((url) => url.pathname.startsWith(LOGIN_PATH), {
      timeout: 15_000,
    })
    .then(() => true)
    .catch(() => false);

  // Fail fast if the setup wizard is showing: the instance is not configured.
  const isSetupWizard = await page
    .getByRole('heading', { name: 'Welcome to Bloud' })
    .isVisible();
  if (isSetupWizard) {
    throw new Error(
      'Bloud is unconfigured: the setup wizard is showing. ' +
        'Provision the instance before driving it with the browser harness.',
    );
  }

  if (!isAuthPage) {
    // A waitForURL timeout is not proof of a session. The redirect chain
    // can outrun the budget when the identity provider is slow, and
    // reading that timeout as "signed in" once let a suite run against a
    // login page (issue #23). Ask the API, and keep waiting for the flow
    // page when nobody is signed in.
    const signedIn = await isSignedIn(page);
    if (signedIn) return;
    await page
      .waitForURL((url) => url.pathname.startsWith(LOGIN_PATH), {
        timeout: FLOW_TIMEOUT_MS,
      })
      .catch(() => {
        throw new Error(
          'the dashboard did not reach the sign-in flow within ' +
            `${FLOW_TIMEOUT_MS / 1000}s, and /api/auth/me says nobody is signed in`,
        );
      });
  }

  const loginPage = new LoginPage(page);
  await loginPage.login();
  // String patterns match loosely; require the pathname to actually be the
  // Bloud origin root so we never treat a still-on-Authentik page as signed in.
  await page.waitForURL((url) => url.pathname === '/', { timeout: 30_000 });
}

/**
 * True when the instance answers an identity for this session. A failed
 * read counts as not signed in: a navigation that ends the request, or an
 * error, is not an answer that a session exists.
 */
async function isSignedIn(page: Page): Promise<boolean> {
  return page
    .evaluate(async () =>
      (await fetch('/api/auth/me', { headers: { Accept: 'application/json' } })).ok,
    )
    .catch(() => false);
}