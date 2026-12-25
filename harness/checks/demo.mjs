// SPDX-License-Identifier: AGPL-3.0-only
//
// Record the integration demo into an MP4 and a GIF.
//
//   npm run demo
//   node harness/bin/browser.mjs run demo --out docs/assets
//
// The demo starts with no user apps, installs Home Assistant and signs in
// through Bloud, installs AFFiNE, the two MCP servers, and Hermes, then holds
// on the Hermes MCP page and the developer graph. The script removes the five
// apps with their data at the end.

import { existsSync } from 'node:fs';
import { createRecorder } from '../demo/recorder.mjs';

export const name = 'demo';
export const description = 'record the integration demo into an MP4 and a GIF';
export const options = { target: 'bloud', look: 'classic', open: false, signedIn: false, timeoutMs: 30 * 60_000 };

const HA_APP = 'homeassistant';
const HA_NAME = 'Home Assistant';
const AFFINE_APP = 'affine';
const AFFINE_NAME = 'AFFiNE';
const HA_MCP_APP = 'ha-mcp';
const HA_MCP_NAME = 'Home Assistant MCP';
const AFFINE_MCP_APP = 'affine-mcp';
const AFFINE_MCP_NAME = 'AFFiNE MCP';
const AGENT_APP = 'hermes';
const AGENT_NAME = 'Hermes';

/** The uninstall order: consumers first, then the apps they depend on. */
const DEMO_APPS = [AGENT_APP, AFFINE_MCP_APP, HA_MCP_APP, AFFINE_APP, HA_APP];

/** Output length of a compressed install wait, in milliseconds. */
const HA_WAIT_MS = 2_200;
const AFFINE_WAIT_MS = 1_800;
const MCP_WAIT_MS = 1_200;
const AGENT_WAIT_MS = 2_200;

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
  const installed = (await api.listInstalledApps()).filter((app) => !app.is_system);
  if (installed.length > 0) {
    check.fail(
      'the demo starts with no installed apps',
      `uninstall first: ${installed.map((app) => app.catalog_id).join(', ')}`,
    );
    return;
  }
  check.ok(true, 'the instance has no installed apps before the demo');

  const recorder = createRecorder(page);
  let recordedError = null;
  let ssoSubmittedAt = null;

  async function openCatalog(caption) {
    await recorder.caption(caption, 150, page);
    await recorder.click(bloud.addMenuButton);
    await recorder.click(bloud.addMenuAppItem);
    await bloud.catalogTitle.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
  }

  async function searchCatalog(query, name) {
    await bloud.catalogSearch.click();
    await bloud.catalogSearch.fill('');
    await recorder.typeInto(bloud.catalogSearch, query, { delay: 80 });
    await sleep(350);
    await recorder.click(bloud.catalogCardAction(name));
    await bloud.catalogDetailTitle.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
  }

  async function hoverBrief(ms) {
    if ((await bloud.catalogBrief.count()) > 0) {
      await recorder.moveTo(bloud.catalogBrief, { fx: 0.5, fy: 0.45 });
    }
    await sleep(ms);
  }

  /** Install the app whose detail is open, then close its timeline. */
  async function installWithTimeline(name, app, caption, targetMs) {
    await recorder.click(bloud.installButton);
    await bloud.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.click(bloud.catalogCloseButton);
    await bloud.catalogTitle.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
    const tile = bloud.tile(name);
    await tile.waitFor({ state: 'visible', timeout: 20_000 });
    await recorder.sync(page);
    await recorder.click(tile);
    await bloud.installTimeline.waitFor({ state: 'visible', timeout: 15_000 });
    await recorder.sync(page);
    await recorder.caption(caption, 300, page);
    const start = Date.now();
    await api.waitForApp(app, 'running', 12 * 60_000);
    await bloud.waitForInstallTimelineDone(60_000);
    recorder.addFastSegment(start, Date.now(), targetMs);
    await sleep(600);
    await recorder.click(bloud.installCloseButton);
    await bloud.installTimeline.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
  }

  /** Install a headless app whose card stays on the open catalog list. */
  async function installHeadless(app, name, targetMs) {
    await recorder.click(bloud.installButton);
    await bloud.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    const start = Date.now();
    await api.waitForApp(app, 'running', 10 * 60_000);
    await bloud.waitForCatalogInstalled(name);
    recorder.addFastSegment(start, Date.now(), targetMs);
    await sleep(350);
  }

  /** Walk the Home Assistant SSO gate to its dashboard. */
  async function finishSignIn(target, ha) {
    const prompt = new harness.LoginPage(target);
    const deadline = Date.now() + 150_000;
    let captioned = false;
    let consented = false;
    for (;;) {
      if (await ha.dashboard.first().isVisible().catch(() => false)) return;
      if (await ha.continueButton.first().isVisible().catch(() => false)) {
        await recorder.sync(target);
        if (!consented) {
          consented = true;
          await recorder.caption('Allow Home Assistant on this device.', 200, target);
        }
        await recorder.click(ha.continueButton.first(), { target });
        await sleep(600);
        continue;
      }
      if (await prompt.usernameField.isVisible().catch(() => false)) {
        await recorder.sync(target);
        if (!captioned) {
          captioned = true;
          await recorder.caption('The same Bloud account signs in here.', 200, target);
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
        ssoSubmittedAt = Date.now();
        await recorder.click(prompt.continueButton, { target });
        await sleep(600);
        continue;
      }
      if (Date.now() > deadline) {
        throw new Error(`Home Assistant sign-in did not finish; the page is ${target.url()}`);
      }
      await sleep(300);
    }
  }

  await recorder.start();
  try {
    // Scene 1: an anonymous visitor reaches the sign-in page.
    await page.goto('/?ui=classic');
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

    // Scene 2: the empty home screen.
    await page.waitForURL((url) => url.pathname === '/', { timeout: 60_000 });
    await bloud.emptyState.waitFor({ state: 'visible', timeout: 30_000 });
    recorder.addFastSegment(homeWaitStart, Date.now(), 700);
    await recorder.sync(page);
    await recorder.caption('Start with a clean home server.', 800, page);

    // Scene 3: install Home Assistant.
    await openCatalog('Pick an app in the catalog.');
    await searchCatalog(HA_NAME, HA_NAME);
    await recorder.caption('Bloud wires the route and the sign-in.', 300, page);
    await hoverBrief(400);
    await installWithTimeline(HA_NAME, HA_APP, 'No keys to copy. No wiring steps.', HA_WAIT_MS);

    // Scene 4: Home Assistant signs in through Bloud.
    await recorder.sync(page);
    await recorder.caption('Home Assistant opens on its own address.', 200, page);
    const haPromise = page.waitForEvent('popup', { timeout: 30_000 });
    await recorder.click(bloud.tile(HA_NAME));
    const haPage = await haPromise;
    recorder.usePage(haPage);
    await haPage.waitForLoadState('domcontentloaded').catch(() => {});
    const ha = new harness.HomeAssistantPage(haPage);
    await ha.loginWithBloudLink.first().waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.sync(haPage);
    await recorder.caption('Home Assistant signs you in through Bloud.', 350, haPage);
    await recorder.click(ha.loginWithBloudLink.first(), { target: haPage });
    await finishSignIn(haPage, ha);
    await ha.userBadge.first().waitFor({ state: 'visible', timeout: 30_000 }).catch(() => {});
    if (ssoSubmittedAt) {
      recorder.addFastSegment(ssoSubmittedAt, Date.now(), 800);
      ssoSubmittedAt = null;
    }
    await recorder.sync(haPage);
    await recorder.caption('Signed in. One account reaches every app.', 1_500, haPage);

    // Scene 5: install AFFiNE.
    recorder.usePage(page);
    await recorder.sync(page);
    await openCatalog('Now add another app.');
    await searchCatalog(AFFINE_NAME, AFFINE_NAME);
    await recorder.caption('Bloud gives it a route and sign-in too.', 300, page);
    await hoverBrief(350);
    await installWithTimeline(AFFINE_NAME, AFFINE_APP, 'Each install arrives already wired.', AFFINE_WAIT_MS);

    // Scene 6: give each app an MCP server for agents.
    await recorder.sync(page);
    await openCatalog('MCP servers give an app tools an agent can call.');
    await searchCatalog('MCP', AFFINE_MCP_NAME);
    await recorder.caption('The AFFiNE MCP server finds AFFiNE on its own.', 300, page);
    await hoverBrief(350);
    await recorder.caption('Install a server beside the app it serves.', 150, page);
    await installHeadless(AFFINE_MCP_APP, AFFINE_MCP_NAME, MCP_WAIT_MS);
    await searchCatalog('MCP', HA_MCP_NAME);
    await recorder.caption('Every app can have its own tool server.', 300, page);
    await hoverBrief(350);
    await recorder.caption('Home Assistant MCP gets the app token from Bloud.', 150, page);
    await installHeadless(HA_MCP_APP, HA_MCP_NAME, MCP_WAIT_MS);
    await recorder.click(bloud.catalogCloseButton);
    await bloud.catalogTitle.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});

    // Scene 7: install Hermes.
    await recorder.sync(page);
    await openCatalog('Now add an agent to use them.');
    await searchCatalog(AGENT_NAME, AGENT_NAME);
    await recorder.caption('Hermes finds both MCP servers.', 300, page);
    await hoverBrief(400);
    await installWithTimeline(AGENT_NAME, AGENT_APP, 'It connects to both on its own.', AGENT_WAIT_MS);

    // Scene 8: the Hermes MCP page, already signed in through Bloud.
    await recorder.sync(page);
    await recorder.caption('Hermes opens with your Bloud sign-in.', 200, page);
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
    await recorder.caption('Hermes opens with your Bloud sign-in.', 700, hermes);
    await recorder.click(hermes.getByText('MCP', { exact: true }).first());
    await hermes
      .getByText(/Your MCP servers/i)
      .first()
      .waitFor({ state: 'visible', timeout: 30_000 });
    await recorder.sync(hermes);
    await recorder.caption('Both MCP servers are ready as agent tools.', 1_600, hermes);

    // Scene 9: the developer graph with every app and connection.
    recorder.usePage(page);
    await recorder.sync(page);
    await recorder.caption('Every app, container, and connection, in one graph.', 200, page);
    await recorder.click(bloud.sidebarLink('Developer'));
    await page.waitForURL((url) => url.pathname === '/developer', { timeout: 15_000 });
    const agentNode = bloud.developerNode(AGENT_NAME);
    await agentNode.waitFor({ state: 'visible', timeout: 30_000 });
    await recorder.sync(page);
    // Zoom out one step so every app is in frame, then let the viewer read it.
    await recorder.click(bloud.developerControl('Zoom Out'));
    await sleep(500);
    await recorder.moveTo(agentNode, { fx: 0.5, fy: 0.35 });
    await sleep(2_400);
    await recorder.moveTo(bloud.developerNode(AFFINE_MCP_NAME), { fx: 0.5, fy: 0.4 });
    await sleep(2_000);
    await recorder.moveTo(bloud.developerNode(HA_MCP_NAME), { fx: 0.5, fy: 0.4 });
    await sleep(2_200);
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
