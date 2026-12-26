// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import type { BrowserContext, Page } from '@playwright/test';
import { createSign, generateKeyPairSync } from 'node:crypto';
import { describeApp } from '../lib/app-suite';
import {
  LoginPage,
  addAIEndpoint,
  appOrigin,
  appUrlPattern,
  deleteAIEndpoint,
  getAISettings,
  setAICapability,
} from '@bloud/browser-harness';

const HERMES_ORIGIN = appOrigin('hermes');
const INFERENCE_ENDPOINT = 'http://127.0.0.1:1/v1';

/**
 * Wait for Hermes to serve before a test visits it.
 *
 * A convergence pass can rewrite the Hermes config and recreate the container
 * after the install reports RUNNING. A visit during that window lands on the
 * waiting page, whose reload sets the SSO attempt cookie and makes the gate
 * show its sign-in chooser instead of the provider redirect. /api/health is
 * Hermes' public liveness route, exempt from its auth gate by design.
 */
async function waitForHermesServing(page: Page): Promise<void> {
  await expect
    .poll(async () => (await page.request.get(`${HERMES_ORIGIN}/api/health`)).status(), {
      timeout: 120_000,
      message: 'Hermes did not answer its health route',
    })
    .toBe(200);
}
let beforeInference: { endpointId?: string; model?: string } = {};
let addedEndpointId = '';

// One test case per observable behavior; serial mode (from describeApp)
// means the first failure skips the rungs behind it.
//
// Hermes is a native-oidc app that joins Authentik as a PUBLIC PKCE client
// through the Hermes dashboard's bundled self-hosted OIDC provider. The
// dashboard enforces its own auth gate on the bind Bloud reaches it through,
// and that gate hands the browser to the shared Authentik issuer, so the
// observable Bloud contract is the same shape as the other native-oidc apps:
// the gate is on, and a user can complete the Authentik round-trip and land
// back authenticated. The issuer origin is the host loopback
// (localhost:8080), which the dashboard reaches because the container runs
// with the host network namespace (catalog sso.loopbackIssuer).
//
// The sign-in rungs use an isolated browser context. The shared suite context
// authenticated as the E2E user carries an Authentik session, and the
// dashboard's gate hands such a visitor straight through; only a session-less
// context observes the sign-in prompt and exercises the credential exchange.
describeApp('hermes', (app) => {
  test.beforeAll(async () => {
    const before = await getAISettings();
    beforeInference = before.capabilities.inference ?? {};
    const endpoint =
      before.endpoints.find((e) => e.name === 'Hermes E2E') ??
      (await addAIEndpoint({ name: 'Hermes E2E', baseUrl: INFERENCE_ENDPOINT }));
    addedEndpointId = endpoint.id;
    await setAICapability('inference', { endpointId: endpoint.id, model: 'e2e-model' });
  });

  test.afterAll(async () => {
    await setAICapability('inference', {
      endpointId: beforeInference.endpointId ?? '',
      model: beforeInference.model ?? '',
    }).catch(() => {});
    if (addedEndpointId) {
      await deleteAIEndpoint(addedEndpointId).catch(() => {});
    }
  });

  test('the auth gate is on: a session-less visitor is handed to sign-in', async () => {
    test.setTimeout(120_000);
    const ctx = await newIsolatedContext(app);
    const hermes = await ctx.newPage();
    try {
      // No Bloud and no Authentik session here, so the dashboard's gate must
      // intercept: its single registered provider hands the visitor to the
      // shared Authentik flow on the loopback issuer origin instead of
      // serving the app.
      await waitForHermesServing(hermes);
      await hermes.goto(`${HERMES_ORIGIN}/`);
      await new LoginPage(hermes).waitForPrompt(60_000);
    } finally {
      await ctx.close();
    }
  });

  test('signs in through Authentik and lands back authenticated', async () => {
    test.setTimeout(360_000);
    const ctx = await newIsolatedContext(app);
    const hermes = await ctx.newPage();
    try {
      // Start at the app origin: the gate bounces an unauthenticated visitor
      // into the self-hosted provider's authorization-code + PKCE flow, which
      // is the shared Authentik issuer, not the Nous Portal.
      await waitForHermesServing(hermes);
      await hermes.goto(`${HERMES_ORIGIN}/`);

      // Complete the Authentik login on the issuer origin. The flow hops
      // through steps that re-render after document load, so poll within a
      // deadline rather than checking once.
      await new LoginPage(hermes).completeSignIn(() => {
        const url = hermes.url();
        return url.startsWith(HERMES_ORIGIN) && !url.includes('/login') && !url.includes('/auth/');
      }, 240_000);

      // Back on the app origin, off the sign-in route.
      await expect(hermes).toHaveURL(appUrlPattern('hermes'), {
        timeout: 120_000,
      });
      await expect(hermes).not.toHaveURL(/\/login/, { timeout: 120_000 });

      // The dashboard authenticates the session against the issuer, so a
      // successful /api/auth/me is the proof the round-trip established a
      // real session (landing off /login alone would also match a dead page).
      const status = await hermes.evaluate(
        async () => (await fetch('/api/auth/me')).status,
      );
      expect(status).toBe(200);
    } finally {
      await ctx.close();
    }
  });

  test('opens the next-look sheet for the derived app without direct actions', async () => {
    test.setTimeout(120_000);
    await app.page.goto('/?ui=next');
    const tile = app.page
      .locator('.launcher .app-tile')
      .filter({ has: app.page.locator('.tname', { hasText: /^\s*Hermes\s*$/ }) })
      .first();
    await tile.waitFor({ state: 'visible', timeout: 30_000 });
    await tile.click({ button: 'right' });
    const sheet = app.page.locator('.sheet.open');
    await sheet.waitFor({ state: 'visible', timeout: 30_000 });
    await expect(sheet.locator('#next-app-sheet-title')).toHaveText(/^\s*Hermes\s*$/);
    await expect(sheet.getByText('App not available')).toHaveCount(0);
    await expect(sheet.getByText('What Bloud sets up')).toBeVisible();
    await expect(sheet.getByRole('button', { name: 'Remove app' })).toHaveCount(0);
    await expect(sheet.getByRole('button', { name: 'Try again' })).toHaveCount(0);
  });

  test('an unverifiable session reaches the app\'s own answer, not the waiting page', async () => {
    // The app is up here: the gateway is running, the dashboard process is
    // healthy, and Traefik can reach it. This is not a container coming back.
    //
    // What Bloud must not do is answer for the app. The waiting-page middleware
    // exists for the case where Traefik could not reach the container at all,
    // and it replaces whatever came back with a page that reloads on its own.
    // When the app itself produced the answer, that page is a lie: the reload
    // lands on the same answer every time, so the tab sits on "Hermes is
    // re-loading" over an install that has been healthy for hours while the
    // app's own diagnosis is never shown to anyone.
    //
    // Hermes verifies its dashboard session against the issuer's JWKS. A session
    // token signed with a key the issuer no longer publishes cannot be verified,
    // so Hermes treats it as an unrecognized session and answers with its own
    // session-expired response: a redirect to the app's login page, keeping the
    // cookie. That redirect is the app's own answer, and Bloud must let it
    // through instead of replacing it with the waiting page.
    test.setTimeout(120_000);
    const ctx = await newIsolatedContext(app);
    const hermes = await ctx.newPage();
    try {
      // Prove the app is reachable first, so the rung cannot pass by accident
      // on an app that is genuinely down.
      await waitForHermesServing(hermes);

      await ctx.addCookies([
        { name: 'hermes_session_at', value: unverifiableSessionToken(), url: HERMES_ORIGIN },
      ]);

      const doc = await hermes.goto(`${HERMES_ORIGIN}/`, { waitUntil: 'domcontentloaded' });
      expect(doc).not.toBeNull();

      // Bloud did not answer for the app: no waiting-page marker, and none of
      // its prose in the body.
      expect(doc!.headers()).not.toHaveProperty('x-bloud-loading');
      expect(await doc!.text()).not.toContain('is re-loading');

      // And the app's own answer arrived: Hermes' session-expired handling
      // redirects to its own login page. That is the app's response, not
      // Bloud's waiting page.
      expect(doc!.url()).toContain('/login');
    } finally {
      await ctx.close();
    }
  });
}, { label: 'Hermes', derived: true });

/**
 * A Hermes session token that Hermes' identity provider cannot vouch for.
 *
 * Hermes verifies its dashboard session against the issuer's JWKS. When the
 * provider no longer publishes the key a token was signed with, that lookup
 * fails with "Unable to find a signing key that matches". Hermes classifies
 * that as a token it cannot verify, not a provider outage, and treats the
 * session as unrecognized: it answers with its own session-expired response
 * (a redirect to the login page) while deliberately keeping the cookie.
 *
 * An RS256 JWT signed here with a throwaway key, naming a `kid` the issuer has
 * never heard of, reproduces that on any deployment without touching Authentik.
 * The signature lookup happens before any claim is read, so the issuer and
 * audience in the payload do not change the outcome.
 */
function unverifiableSessionToken(): string {
  const { privateKey } = generateKeyPairSync('rsa', { modulusLength: 2048 });
  const b64 = (input: Buffer) => input.toString('base64url');
  const header = b64(
    Buffer.from(
      JSON.stringify({ alg: 'RS256', typ: 'JWT', kid: 'bloud-e2e-key-the-issuer-never-had' }),
    ),
  );
  const now = Math.floor(Date.now() / 1000);
  const payload = b64(
    Buffer.from(
      JSON.stringify({
        iss: 'https://issuer.invalid/application/o/hermes/',
        sub: 'e2e@bloud.invalid',
        aud: 'hermes-client',
        email: 'e2e@bloud.invalid',
        iat: now,
        exp: now + 3600,
      }),
    ),
  );
  const signer = createSign('RSA-SHA256');
  signer.update(`${header}.${payload}`);
  return `${header}.${payload}.${b64(signer.sign(privateKey))}`;
}

interface PageFixture {
  page: Page;
}

// newIsolatedContext opens a browser context with no inherited cookies, so the
// gate and sign-in rungs observe a genuinely session-less visitor.
async function newIsolatedContext(app: PageFixture): Promise<BrowserContext> {
  const browser = app.page.context().browser();
  if (!browser) {
    throw new Error('no browser handle for an isolated context');
  }
  return browser.newContext();
}
