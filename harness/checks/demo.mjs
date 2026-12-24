// SPDX-License-Identifier: AGPL-3.0-only
//
// Record the integration demo into an MP4 and a GIF.
//
//   npm run demo
//   node harness/bin/browser.mjs run demo --out docs/assets
//
// The demo installs Navidrome MCP, Hermes, and AFFiNE. Navidrome MCP consumes
// the Navidrome install already on the instance and publishes an MCP server.
// Hermes consumes that MCP server, and AFFiNE signs in through the same Bloud
// account. The developer graph shows the connections. The script removes all
// three apps with their data at the end.

import { existsSync } from 'node:fs';
import { createRecorder } from '../demo/recorder.mjs';

export const name = 'demo';
export const description = 'record the integration demo into an MP4 and a GIF';
export const options = { target: 'bloud', open: false, signedIn: false, timeoutMs: 25 * 60_000 };

/** The tools server this demo adds to the existing Navidrome install. */
const MCP_APP = 'navidrome-mcp';
const MCP_NAME = 'Navidrome MCP';
/** The agent that consumes the MCP server and signs in through Bloud. */
const AGENT_APP = 'hermes';
const AGENT_NAME = 'Hermes';
/** The native SSO app with an explicit sign-in button. */
const SSO_APP = 'affine';
const SSO_NAME = 'AFFiNE';

const DEMO_APPS = [SSO_APP, AGENT_APP, MCP_APP];

/** Output length of a compressed install wait, in milliseconds. */
const MCP_WAIT_MS = 2_000;
const AGENT_WAIT_MS = 3_000;
const SSO_WAIT_MS = 2_400;

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/** Wait until `condition` is true, or fail with a readable message. */
async function waitUntil(label, condition, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  for (;;) {
    if (await condition()) return;
    if (Date.now() > deadline) throw new Error(`timed out waiting for ${label}`);
    await sleep(250);
  }
}

export default async function ({ check, page, api, note, harness, bloud }) {
  const outDir = process.env.BLOUD_HARNESS_OUT ?? '.bloud/screenshots';
  const present = [];
  for (const app of DEMO_APPS) {
    if ((await api.getAppStatus(app)) !== null) present.push(app);
  }
  if (present.length > 0) {
    check.fail(
      'the demo apps are absent before the demo',
      `these are already installed: ${present.join(', ')}. Remove them first.`,
    );
    return;
  }
  check.ok(
    (await api.getAppStatus('navidrome')) === 'running',
    'Navidrome is installed before the demo',
    'the demo wires the MCP server to the Navidrome install, so it must exist',
  );

  const recorder = createRecorder(page);
  let recordedError = null;
  let oauthSubmittedAt = null;

  /** Complete the Authentik prompt if it shows, then wait for the forge. */
  async function finishOAuth(target) {
    const prompt = new harness.LoginPage(target);
    const origin = harness.appOrigin(SSO_APP);
    const deadline = Date.now() + 120_000;
    let captioned = false;
    for (;;) {
      const url = target.url();
      const path = url.startsWith(origin) ? new URL(url).pathname : '';
      if (
        url.startsWith(origin) &&
        !path.startsWith('/oauth') &&
        !path.includes('/sign-in') &&
        !path.includes('login')
      ) {
        return;
      }
      if (await prompt.usernameField.isVisible().catch(() => false)) {
        await recorder.sync(target);
        if (!captioned) {
          captioned = true;
          await recorder.caption('The same Bloud account signs in here.', 250, target);
        }
        await recorder.typeInto(prompt.usernameField, harness.CREDENTIALS.username, {
          delay: 60,
          target,
        });
        await recorder.click(prompt.loginButton, { target });
        await prompt.passwordField.waitFor({ state: 'visible', timeout: 20_000 });
        await recorder.sync(target);
        await recorder.typeInto(prompt.passwordField, harness.CREDENTIALS.password, {
          delay: 45,
          target,
        });
        await recorder.click(prompt.continueButton, { target });
        oauthSubmittedAt = Date.now();
        await sleep(900);
        continue;
      }
      if (Date.now() > deadline) {
        throw new Error(`app sign-in did not finish; the page is ${target.url()}`);
      }
      await sleep(300);
    }
  }

  await recorder.start();
  try {
    // Scene 1: an anonymous visitor reaches the sign-in page.
    await page.goto('/');
    const prompt = new harness.LoginPage(page);
    await prompt.usernameField.waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.sync(page);
    recorder.skipBefore(Date.now() - 120);
    await recorder.caption('One sign-in for your home server.', 450, page);
    await recorder.typeInto(prompt.usernameField, harness.CREDENTIALS.username, { delay: 110 });
    await recorder.click(prompt.loginButton);
    await prompt.passwordField.waitFor({ state: 'visible', timeout: 20_000 });
    await recorder.sync(page);
    await recorder.typeInto(prompt.passwordField, harness.CREDENTIALS.password, { delay: 80 });
    const homeWaitStart = Date.now();
    await recorder.click(prompt.continueButton);

    // Scene 2: the home grid.
    await page.waitForURL((url) => url.pathname === '/', { timeout: 60_000 });
    await page.locator('.app-slot').first().waitFor({ state: 'visible', timeout: 30_000 });
    recorder.addFastSegment(homeWaitStart, Date.now(), 700);
    await recorder.sync(page);
    await recorder.caption('Your apps, all in one place.', 1_000, page);

    // Scene 3: install Navidrome MCP, wired to the existing Navidrome install.
    await recorder.click(bloud.addMenuButton);
    await recorder.click(bloud.addMenuAppItem);
    await bloud.catalogTitle.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
    await recorder.caption('Pick an app in the catalog.', 450, page);
    await recorder.typeInto(bloud.catalogSearch, MCP_NAME, { delay: 80 });
    await sleep(450);
    await recorder.click(bloud.catalogCardAction(MCP_NAME));
    await bloud.catalogDetailTitle.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    await recorder.caption('Bloud connects it to Navidrome for you.', 500, page);
    if ((await bloud.catalogBrief.count()) > 0) {
      await recorder.moveTo(bloud.catalogBrief, { fx: 0.5, fy: 0.45 });
    }
    await sleep(700);
    await recorder.click(bloud.installButton);
    await bloud.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    await recorder.caption('It writes the connection and the credentials.', 600, page);
    const mcpWaitStart = Date.now();
    await api.waitForApp(MCP_APP, 'running', 8 * 60_000);
    await bloud.waitForCatalogInstalled(MCP_NAME);
    recorder.addFastSegment(mcpWaitStart, Date.now(), MCP_WAIT_MS);
    await sleep(450);

    // Scene 4: install Hermes in the same catalog and show its timeline.
    await recorder.caption('Now add an agent that uses it.', 250, page);
    await bloud.catalogSearch.click();
    await bloud.catalogSearch.fill('');
    await recorder.typeInto(bloud.catalogSearch, AGENT_NAME, { delay: 80 });
    await sleep(450);
    await recorder.click(bloud.catalogCardAction(AGENT_NAME));
    await bloud.catalogDetailTitle.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    await sleep(600);
    await recorder.click(bloud.installButton);
    await bloud.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.click(bloud.catalogCloseButton);
    await bloud.catalogTitle.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
    const agentTile = bloud.tile(AGENT_NAME);
    await agentTile.waitFor({ state: 'visible', timeout: 20_000 });
    await recorder.sync(page);
    await recorder.click(agentTile);
    await bloud.installTimeline.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
    await recorder.caption('No keys to copy. No wiring steps.', 600, page);
    const agentWaitStart = Date.now();
    await api.waitForApp(AGENT_APP, 'running', 10 * 60_000);
    await bloud.waitForInstallTimelineDone(60_000);
    recorder.addFastSegment(agentWaitStart, Date.now(), AGENT_WAIT_MS);
    await sleep(1_000);
    await recorder.click(bloud.installCloseButton);
    await bloud.installTimeline.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});

    // Scene 5: the developer graph with the integration edges.
    await recorder.click(bloud.sidebarLink('Developer'));
    await page.waitForURL((url) => url.pathname === '/developer', { timeout: 15_000 });
    const agentNode = bloud.developerNode(AGENT_NAME);
    await agentNode.waitFor({ state: 'visible', timeout: 30_000 });
    await recorder.sync(page);
    await recorder.caption('Every app, container, and connection, in one graph.', 500, page);
    await recorder.moveTo(agentNode, { fx: 0.5, fy: 0.35 });
    await sleep(1_500);

    // Scene 6: the Hermes dashboard, signed in, on its MCP page.
    await recorder.click(bloud.sidebarLink('Home'));
    await page.locator('.app-slot').first().waitFor({ state: 'visible', timeout: 20_000 });
    await recorder.sync(page);
    await recorder.caption('Hermes opens with your Bloud sign-in.', 300, page);
    const hermesPromise = page.waitForEvent('popup', { timeout: 30_000 });
    await recorder.click(bloud.tile(AGENT_NAME));
    const hermes = await hermesPromise;
    recorder.usePage(hermes);
    await hermes.waitForLoadState('domcontentloaded').catch(() => {});
    await hermes.waitForURL(
      (url) => url.hostname.startsWith('hermes.') && !url.pathname.includes('login'),
      { timeout: 90_000 },
    );
    await hermes.getByText('Gateway Status').first().waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.sync(hermes);
    await recorder.caption('Hermes opens with your Bloud sign-in.', 1_000, hermes);
    await recorder.click(hermes.getByText('MCP', { exact: true }).first());
    await hermes
      .getByText(/Your MCP servers/i)
      .first()
      .waitFor({ state: 'visible', timeout: 30_000 });
    await recorder.sync(hermes);
    await recorder.caption('Navidrome is already there as agent tools.', 2_000, hermes);

    // Scene 7: install Forgejo, a native SSO app, from the main tab.
    recorder.usePage(page);
    await recorder.sync(page);
    await recorder.caption('Now add an app with its own sign-in.', 250, page);
    await recorder.click(bloud.addMenuButton);
    await recorder.click(bloud.addMenuAppItem);
    await bloud.catalogTitle.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
    await bloud.catalogSearch.click();
    await bloud.catalogSearch.fill('');
    await recorder.typeInto(bloud.catalogSearch, SSO_NAME, { delay: 80 });
    await sleep(450);
    await recorder.click(bloud.catalogCardAction(SSO_NAME));
    await bloud.catalogDetailTitle.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    await sleep(600);
    await recorder.click(bloud.installButton);
    await bloud.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.click(bloud.catalogCloseButton);
    await bloud.catalogTitle.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
    const ssoTile = bloud.tile(SSO_NAME);
    await ssoTile.waitFor({ state: 'visible', timeout: 20_000 });
    await recorder.sync(page);
    await recorder.click(ssoTile);
    await bloud.installTimeline.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
    await recorder.caption('Bloud wires its sign-in while it installs.', 500, page);
    const ssoWaitStart = Date.now();
    await api.waitForApp(SSO_APP, 'running', 10 * 60_000);
    await bloud.waitForInstallTimelineDone(60_000);
    recorder.addFastSegment(ssoWaitStart, Date.now(), SSO_WAIT_MS);
    await sleep(900);
    await recorder.click(bloud.installCloseButton);
    await bloud.installTimeline.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});

    // Scene 8: AFFiNE opens, offers its Bloud sign-in, and lands signed in.
    await recorder.sync(page);
    await recorder.caption('Each app opens on its own address.', 350, page);
    const ssoAppPromise = page.waitForEvent('popup', { timeout: 30_000 });
    await recorder.click(bloud.tile(SSO_NAME));
    const ssoApp = await ssoAppPromise;
    recorder.usePage(ssoApp);
    await ssoApp.waitForLoadState('domcontentloaded').catch(() => {});
    await recorder.sync(ssoApp);
    const oidcButton = ssoApp.getByRole('button', { name: /continue with oidc/i }).first();
    await oidcButton.waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.sync(ssoApp);
    await recorder.caption('AFFiNE asks Bloud who you are.', 450, ssoApp);
    await recorder.click(oidcButton);
    await finishOAuth(ssoApp);
    await ssoApp.waitForFunction(
      () => /All docs|Docs management/.test(document.body?.innerText ?? ''),
      null,
      { timeout: 60_000 },
    );
    // The app boots its workspace in a skeleton after the callback. Show it as
    // a short load, not the seconds it can take on a first visit.
    if (oauthSubmittedAt) recorder.addFastSegment(oauthSubmittedAt, Date.now(), 1_000);
    await recorder.sync(ssoApp);
    await recorder.caption('One account for every app.', 1_800, ssoApp);
  } catch (err) {
    recordedError = err;
    note(err?.stack ?? String(err));
  } finally {
    await recorder.stop().catch(() => {});
    await uninstall(api, note, check);
  }

  if (recordedError) {
    note(`frames kept for inspection: ${recorder.framesDir}`);
    throw recordedError;
  }

  let result;
  try {
    result = recorder.encode({ outDir });
  } catch (err) {
    check.fail('the demo encodes into an MP4 and a GIF', err.message);
    note(`frames kept for inspection: ${recorder.framesDir}`);
    return;
  }
  check.ok(existsSync(result.mp4), 'the demo MP4 was written', result.mp4);
  check.ok(existsSync(result.gif), 'the demo GIF was written', result.gif);
  note(
    `captured ${result.frames} frames, encoded ${result.emitted} frames ` +
      `(${(result.durationMs / 1000).toFixed(1)}s)`,
  );
  note(`mp4: ${result.mp4} (${Math.round(result.mp4Bytes / 1024)} KB)`);
  note(`gif: ${result.gif} (${Math.round(result.gifBytes / 1024)} KB)`);
  recorder.dispose();
}

/** Remove the demo apps with their data and wait until the instance drops them. */
async function uninstall(api, note, check) {
  for (const app of DEMO_APPS) {
    const status = await api.getAppStatus(app).catch(() => null);
    if (status === null) continue;
    await api
      .request('POST', `/api/apps/${app}/uninstall`, JSON.stringify({ clearData: true }))
      .catch((err) => note(`uninstall ${app}: ${err.message}`));
    try {
      await waitUntil(
        `${app} to be removed`,
        async () => (await api.getAppStatus(app)) === null,
        4 * 60_000,
      );
    } catch (err) {
      check.fail(`the demo removes ${app}`, err.message);
      return;
    }
  }
  check.ok(true, 'the demo apps are removed after recording');
}
