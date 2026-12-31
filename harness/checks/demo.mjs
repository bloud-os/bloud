// SPDX-License-Identifier: AGPL-3.0-only
//
// Record the integration demo into an MP4 and a GIF.
//
//   npm run demo
//   node harness/bin/browser.mjs run demo --out docs/assets
//
// The demo starts signed in, in dark mode, with no user apps. It connects the
// local model in Settings -> AI, installs Home Assistant through the assistant,
// builds an automation, shows it in Home Assistant, then cleans up.

import { existsSync } from 'node:fs';
import { createRecorder } from '../demo/recorder.mjs';

export const name = 'demo';
export const description = 'record the integration demo into an MP4 and a GIF';
export const options = { target: 'bloud', open: false, timeoutMs: 30 * 60_000 };

const ENDPOINT_NAME = 'Local AI';
const ENDPOINT_URL = 'https://inference.thebloud.org/v1';
const MODEL = 'qwen4-35b-a3b';
const HA_APP = 'homeassistant';
const HA_NAME = 'Home Assistant';
const HA_MCP_APP = 'ha-mcp';
const AGENT_APP = 'hermes';
const HA_SETUP_PROMPT =
  'Use the Bloud MCP server to install homeassistant. Call bloud_install_app for homeassistant, ' +
  'then reply that the install started. Do not wait for the install to finish.';
const AUTOMATION_PROMPT =
  "Use the Home Assistant MCP server to create a new automation named 'Good Morning'. " +
  "It must run every day at sunrise and create a persistent notification that says 'Good morning'. " +
  'Do not run shell or code.';

/** Derived apps Bloud installs and removes from the inference setting. */
const DERIVED_APPS = [AGENT_APP, HA_MCP_APP];

/** Output length of a compressed wait, in milliseconds. */
const AGENT_WAIT_MS = 2_600;
const HA_INSTALL_WAIT_MS = 3_600;
const PROMPT_WAIT_MS = 2_200;
const AUTOMATION_WAIT_MS = 2_600;
const SSO_WAIT_MS = 800;

function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function exactLabel(text) {
  return new RegExp(`^\\s*${text.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*$`);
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

async function mcpWritesEnabled(api) {
  const res = await api.request('GET', '/api/settings/mcp-write-enabled');
  if (!res.ok) throw new Error(`read MCP write setting: ${res.status} ${res.body}`);
  return Boolean(JSON.parse(res.body).enabled);
}

async function setMcpWrites(api, enabled) {
  const res = await api.request(
    'PUT',
    '/api/settings/mcp-write-enabled',
    JSON.stringify({ enabled }),
  );
  if (!res.ok) throw new Error(`write MCP write setting: ${res.status} ${res.body}`);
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

  const aiBefore = await api.getAISettings();
  if (aiBefore.endpoints.length > 0 || aiBefore.capabilities.inference?.endpointId) {
    check.fail(
      'the demo starts with no AI endpoint',
      'clear the AI endpoint pool before recording the demo',
    );
    return;
  }
  check.ok(true, 'the AI endpoint pool is empty before the demo');

  if (await mcpWritesEnabled(api)) {
    check.fail(
      'the demo starts with agent changes off',
      'disable Allow agents to change this instance before recording the demo',
    );
    return;
  }
  check.ok(true, 'agent changes are off before the demo');

  await page.emulateMedia({ colorScheme: 'dark' });
  const recorder = createRecorder(page);
  let recordedError = null;
  let ssoSubmittedAt = null;
  let ssoLinkClickedAt = 0;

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
          if (ssoLinkClickedAt) {
            recorder.addFastSegment(ssoLinkClickedAt, Date.now(), 900);
            ssoLinkClickedAt = 0;
          }
          await recorder.caption('The same Bloud account signs in here.', 200, target);
        }
        await recorder.typeInto(prompt.usernameField, harness.CREDENTIALS.username, {
          delay: 55,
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

  /**
   * Send one prompt and wait for the run to finish. The first approval card is
   * handed to `onApproval`; later ones are approved with the same default.
   */
  async function runTurn(text, { delay = 32, onApproval, onFirstApproval } = {}) {
    const composer = page.locator('.composer-box textarea');
    await composer.waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.typeInto(composer, text, { delay });
    await recorder.click(page.locator('.composer-box button.send'));
    const sentAt = Date.now();
    let sawRunning = false;
    let answered = 0;
    const deadline = Date.now() + 15 * 60_000;
    for (;;) {
      if (Date.now() > deadline) throw new Error('the assistant turn did not finish');
      const stopCount = await page.locator('.composer-box button.send.stop').count();
      if (stopCount > 0) sawRunning = true;
      const cards = page.locator('.approval-card');
      const cardCount = await cards.count();
      if (cardCount > 0) {
        sawRunning = true;
        const card = cards.last();
        const allow = card.getByRole('button', { name: /^Allow once$/ });
        if ((await allow.count()) > 0 && !(await allow.isDisabled().catch(() => true))) {
          if (answered === 0 && onFirstApproval) await onFirstApproval(card, allow, sentAt);
          else if (onApproval) await onApproval(card, allow);
          else await allow.click();
          answered += 1;
          await sleep(1_200);
          continue;
        }
      }
      if (sawRunning && stopCount === 0 && cardCount === 0) {
        await sleep(1_200);
        const stopAfter = await page.locator('.composer-box button.send.stop').count();
        const cardsAfter = await page.locator('.approval-card').count();
        if (stopAfter === 0 && cardsAfter === 0) {
          return { sentAt, endedAt: Date.now(), approvals: answered };
        }
      }
      await sleep(300);
    }
  }

  await recorder.start();
  try {
    // Scene 1: connect the local model in Settings -> AI.
    await page.goto('/settings/ai', { waitUntil: 'domcontentloaded' });
    const endpoints = page.locator('[data-ai-endpoints]');
    await endpoints.waitFor({ state: 'visible', timeout: 30_000 });
    await recorder.sync(page);
    recorder.skipBefore(Date.now() - 150);
    await recorder.caption('Connect a local model.', 450, page);
    await recorder.click(endpoints.getByRole('button', { name: 'Add endpoint' }));
    const form = endpoints.locator('form');
    await form.waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    await recorder.typeInto(form.getByLabel('Name'), ENDPOINT_NAME, { delay: 40 });
    await recorder.typeInto(form.getByLabel('Address'), ENDPOINT_URL, { delay: 22 });
    await recorder.caption('Bloud reads the model list from the server.', 250, page);
    await recorder.click(form.getByRole('button', { name: /^Add$/ }));

    let endpoint = null;
    await waitUntil(
      'the endpoint model list',
      async () => {
        const live = await api.getAISettings();
        endpoint = live.endpoints.find((e) => e.baseUrl === ENDPOINT_URL) ?? null;
        return Boolean(endpoint?.models?.includes(MODEL));
      },
      60_000,
    );
    const endpointRow = page.locator(`[data-endpoint="${endpoint.id}"]`);
    await endpointRow.waitFor({ state: 'visible', timeout: 20_000 });
    await sleep(400);
    await recorder.sync(page);
    await recorder.caption('Pick the model for chat.', 300, page);

    const inferenceRow = page.locator('[data-capability="inference"]');
    const endpointSelect = inferenceRow.locator('#endpoint-inference');
    await recorder.moveTo(endpointSelect);
    await endpointSelect.selectOption(endpoint.id);
    await page.waitForFunction(
      (model) => {
        const select = document.querySelector('#model-inference');
        return (
          select instanceof HTMLSelectElement &&
          [...select.options].some((option) => option.value === model)
        );
      },
      MODEL,
      { timeout: 30_000 },
    );
    const modelSelect = inferenceRow.locator('#model-inference');
    const derivedStart = Date.now();
    await recorder.moveTo(modelSelect);
    await modelSelect.selectOption(MODEL);
    await waitUntil(
      'the inference capability to save',
      async () => {
        const live = await api.getAISettings();
        const inference = live.capabilities.inference ?? {};
        return inference.endpointId === endpoint.id && inference.model === MODEL;
      },
      30_000,
    );

    // Scene 2: the assistant installs from the inference setting.
    await page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' });
    await page.locator('.composer-box textarea, .chat-state').first().waitFor({
      state: 'visible',
      timeout: 30_000,
    });
    await recorder.sync(page);
    await recorder.caption('Bloud installs the assistant and connects the model.', 200, page);
    await page.locator('.composer-box textarea').waitFor({ state: 'visible', timeout: 15 * 60_000 });
    recorder.addFastSegment(derivedStart, Date.now(), AGENT_WAIT_MS);
    await recorder.sync(page);
    await sleep(500);
    await recorder.caption('The assistant is ready on the local model.', 700, page);

    await recorder.caption('Allow the assistant to make changes.', 200, page);
    const agentMenu = page.getByRole('button', { name: 'Connect an agent' });
    await recorder.click(agentMenu);
    await page.locator('#agent-popover').waitFor({ state: 'visible', timeout: 10_000 });
    await recorder.sync(page);
    const writes = page.locator('.agent-write input[type="checkbox"]');
    await recorder.moveTo(writes);
    await sleep(500);
    await recorder.click(writes);
    await waitUntil('agent changes to enable', () => mcpWritesEnabled(api), 15_000);
    await sleep(500);
    await recorder.click(agentMenu);
    await page.locator('#agent-popover').waitFor({ state: 'hidden', timeout: 5_000 }).catch(() => {});

    // Scene 3: ask the assistant to install Home Assistant through bloud-mcp.
    await recorder.sync(page);
    await recorder.caption('Ask the assistant to install Home Assistant.', 200, page);
    let installApprovalAt = 0;
    let installApprovalClickedAt = 0;
    const installTurn = await runTurn(HA_SETUP_PROMPT, {
      delay: 15,
      onFirstApproval: async (card, allow, sentAt) => {
        installApprovalAt = Date.now();
        recorder.addFastSegment(sentAt, installApprovalAt, PROMPT_WAIT_MS);
        await recorder.sync(page);
        await recorder.caption('Bloud asks before the assistant makes a change.', 400, page);
        await recorder.moveTo(card, { fx: 0.5, fy: 0.35 });
        await sleep(1_300);
        await recorder.click(allow);
        installApprovalClickedAt = Date.now();
        await recorder.caption('Home Assistant and its MCP server install.', 200, page);
      },
    });
    await Promise.all([
      api.waitForApp(HA_APP, 'running', 12 * 60_000),
      api.waitForApp(HA_MCP_APP, 'running', 12 * 60_000),
      api.waitForApp(AGENT_APP, 'running', 12 * 60_000),
    ]);
    await waitUntil(
      'the chat to become ready again',
      async () => {
        const res = await api.request('GET', '/api/chat/state');
        return res.ok && JSON.parse(res.body).state === 'ready';
      },
      5 * 60_000,
    );
    if (installApprovalClickedAt) {
      recorder.addFastSegment(installApprovalClickedAt, Date.now(), HA_INSTALL_WAIT_MS);
    }
    check.ok(
      (await api.getAppStatus(HA_MCP_APP)) === 'running',
      'the Home Assistant install brings in the Home Assistant MCP server',
    );
    await recorder.sync(page);
    await recorder.caption('Home Assistant is ready. Its MCP server came with it.', 1_200, page);

    // Scene 4: ask the assistant to build an automation through ha-mcp.
    const chatReloadAt = Date.now();
    await page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' });
    await page.locator('.composer-box textarea').waitFor({ state: 'visible', timeout: 60_000 });
    recorder.addFastSegment(chatReloadAt, Date.now(), 400);
    await recorder.sync(page);
    await recorder.caption('Now make an automation.', 200, page);
    await recorder.click(page.locator('.new-chat-btn'));
    await page.locator('.composer-box textarea').waitFor({ state: 'visible', timeout: 20_000 });
    await sleep(300);
    await recorder.sync(page);
    let automationApprovalAt = 0;
    let automationApprovalClickedAt = 0;
    const automationTurn = await runTurn(AUTOMATION_PROMPT, {
      delay: 13,
      onFirstApproval: async (card, allow, sentAt) => {
        automationApprovalAt = Date.now();
        recorder.addFastSegment(sentAt, automationApprovalAt, PROMPT_WAIT_MS);
        await recorder.sync(page);
        await recorder.caption('Approve the automation.', 350, page);
        await recorder.moveTo(card, { fx: 0.5, fy: 0.35 });
        await sleep(1_300);
        await recorder.click(allow);
        automationApprovalClickedAt = Date.now();
        await recorder.caption('The assistant writes the automation in Home Assistant.', 200, page);
      },
    });
    if (automationApprovalClickedAt) {
      recorder.addFastSegment(automationApprovalClickedAt, automationTurn.endedAt, AUTOMATION_WAIT_MS);
    }
    await recorder.sync(page);
    await recorder.caption('The automation is ready.', 1_100, page);

    // Scene 5: open Home Assistant, sign in through Bloud, and show it.
    recorder.usePage(page);
    const homeReloadAt = Date.now();
    await page.goto('/', { waitUntil: 'domcontentloaded' });
    const haTile = page
      .locator('.launcher .app-tile')
      .filter({ has: page.locator('.tname', { hasText: exactLabel(HA_NAME) }) })
      .first();
    await haTile.waitFor({ state: 'visible', timeout: 30_000 });
    recorder.addFastSegment(homeReloadAt, Date.now(), 500);
    await recorder.sync(page);
    await recorder.caption('Open Home Assistant from Bloud.', 300, page);
    const haPromise = page.waitForEvent('popup', { timeout: 30_000 });
    await recorder.click(haTile);
    const haPage = await haPromise;
    await haPage.emulateMedia({ colorScheme: 'dark' });
    recorder.usePage(haPage);
    await haPage.waitForLoadState('domcontentloaded').catch(() => {});
    const ha = new harness.HomeAssistantPage(haPage);
    await ha.loginWithBloudLink.first().waitFor({ state: 'visible', timeout: 60_000 });
    await recorder.sync(haPage);
    await recorder.caption('Sign in with your Bloud account.', 350, haPage);
    ssoLinkClickedAt = Date.now();
    await recorder.click(ha.loginWithBloudLink.first(), { target: haPage });
    await finishSignIn(haPage, ha);
    await ha.userBadge.first().waitFor({ state: 'visible', timeout: 30_000 }).catch(() => {});
    if (ssoSubmittedAt) {
      recorder.addFastSegment(ssoSubmittedAt, Date.now(), SSO_WAIT_MS);
      ssoSubmittedAt = null;
    }
    await recorder.sync(haPage);
    await sleep(500);

    const origin = new URL(haPage.url()).origin;
    await haPage.goto(`${origin}/config/automation/dashboard`, { waitUntil: 'domcontentloaded' });
    const automationRow = haPage.getByText(/Good Morning/i).first();
    await automationRow.waitFor({ state: 'visible', timeout: 45_000 });
    await recorder.sync(haPage);
    await recorder.caption('The automation from the chat is here.', 350, haPage);
    await recorder.moveTo(automationRow, { fx: 0.5, fy: 0.5 });
    await sleep(1_500);
    await recorder.click(automationRow);
    await haPage.waitForURL((url) => url.pathname.startsWith('/config/automation/edit/'), {
      timeout: 20_000,
    });
    await haPage.getByText(/Persistent notification/i).first().waitFor({
      state: 'visible',
      timeout: 30_000,
    });
    await recorder.sync(haPage);
    await recorder.caption('It runs at sunrise and sends a notification.', 350, haPage);
    await sleep(2_200);
  } catch (err) {
    recordedError = err;
    note(err?.stack ?? String(err));
  } finally {
    await recorder.stop().catch(() => {});
    await cleanup(api, note, check);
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

/**
 * Clear inference so Bloud removes the derived apps, remove the demo endpoint,
 * disable agent changes, and remove Home Assistant with its data.
 */
async function cleanup(api, note, check) {
  await api
    .setAICapability('inference', { endpointId: '', model: '' })
    .catch((err) => note(`clear inference: ${err.message}`));
  for (const app of DERIVED_APPS) {
    try {
      await waitUntil(
        `${app} to be removed`,
        async () => (await api.getAppStatus(app)) === null,
        5 * 60_000,
      );
    } catch (err) {
      check.fail(`clearing inference removes ${app}`, err.message);
    }
  }
  const ai = await api.getAISettings().catch(() => ({ endpoints: [] }));
  for (const endpoint of ai.endpoints) {
    if (endpoint.baseUrl !== ENDPOINT_URL) continue;
    await api
      .deleteAIEndpoint(endpoint.id)
      .catch((err) => note(`delete endpoint: ${err.message}`));
  }
  await setMcpWrites(api, false).catch((err) => note(`disable agent changes: ${err.message}`));

  const status = await api.getAppStatus(HA_APP).catch(() => null);
  if (status !== null) {
    await api
      .request('POST', `/api/apps/${HA_APP}/uninstall`, JSON.stringify({ clearData: true }))
      .catch((err) => note(`uninstall ${HA_APP}: ${err.message}`));
    try {
      await waitUntil(
        `${HA_APP} to be removed`,
        async () => (await api.getAppStatus(HA_APP)) === null,
        4 * 60_000,
      );
    } catch (err) {
      check.fail('the demo removes Home Assistant', err.message);
      return;
    }
  }
  check.ok(true, 'the demo clears inference, removes its apps, and disables agent changes');
}
