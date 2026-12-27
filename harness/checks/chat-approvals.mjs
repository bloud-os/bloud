// SPDX-License-Identifier: AGPL-3.0-only
//
// Chat approval cards in the running page, in both color schemes.
//
//   node harness/bin/browser.mjs run chat-approvals
//
// The check signs in through the real stack and drives the real /chat page.
// It intercepts only the chat API responses so every approval state is
// deterministic: a Bloud change and destructive call, a terminal command, the
// capability-off path, both answers, keyboard focus, and a reload while the
// approval waits.

export const name = 'chat approvals';
export const description =
  'approval cards, keyboard focus, both answers, destructive and capability-off states, and reload while pending in both color schemes';
export const options = { target: 'bloud', timeoutMs: 5 * 60_000, open: false };

const SCHEMES = ['light', 'dark'];

function frame(value) {
  return `data: ${JSON.stringify(value)}\n\n`;
}

function sse(frames) {
  return frames.map(frame).join('');
}

const MARKERS = {
  change: '#approval-change',
  destructive: '#approval-destructive',
  terminal: '#approval-terminal',
  capabilityOff: '#approval-capability-off'
};

function scenarioFor(message) {
  for (const [kind, marker] of Object.entries(MARKERS)) {
    if (message.includes(marker)) return kind;
  }
  return 'change';
}

function approvalFor(kind, scheme) {
  const base = {
    runId: `run-${kind}-${scheme}`,
    requestId: `req-${kind}-${scheme}`,
    body: {
      type: 'approval',
      request_id: `req-${kind}-${scheme}`,
      run_id: `run-${kind}-${scheme}`,
      choices: ['once', 'session', 'always', 'deny']
    }
  };
  if (kind === 'change') {
    return {
      ...base,
      body: {
        ...base.body,
        title: 'Install Immich',
        description: 'Install the app',
        effect: 'Installs Immich and the apps it requires.',
        preview: 'immich',
        app: 'bloud-mcp',
        display: 'Bloud MCP',
        tool: 'bloud_install_app',
        name: 'mcp__bloud__bloud_install_app',
        tier: 'change'
      }
    };
  }
  if (kind === 'destructive') {
    return {
      ...base,
      body: {
        ...base.body,
        title: 'Uninstall Immich',
        description: 'Remove the app',
        effect: 'Removes Immich and its containers. Its data stays on disk.',
        preview: 'immich',
        app: 'bloud-mcp',
        display: 'Bloud MCP',
        tool: 'bloud_uninstall_app',
        name: 'mcp__bloud__bloud_uninstall_app',
        tier: 'destructive'
      }
    };
  }
  if (kind === 'terminal') {
    return {
      ...base,
      body: {
        ...base.body,
        title: 'delete in root path',
        description: 'delete in root path',
        command: 'rm -rf /tmp/bloud-harness-approval-test',
        preview: 'rm -rf /tmp/bloud-harness-approval-test',
        choices: ['once', 'session', 'deny'],
        tool: 'terminal',
        name: 'terminal'
      }
    };
  }
  return {
    ...base,
    body: {
      ...base.body,
      title: 'Install Immich',
      description: 'Install the app',
      effect: 'Installs Immich and the apps it requires.',
      preview: 'immich',
      app: 'bloud-mcp',
      display: 'Bloud MCP',
      tool: 'bloud_install_app',
      name: 'mcp__bloud__bloud_install_app',
      tier: 'change',
      capability_off: true,
      reason: 'mcp_write_disabled'
    }
  };
}

function storedApproval(event) {
  return {
    id: `approval-${event.request_id}`,
    type: 'approval',
    request_id: event.request_id,
    run_id: event.run_id,
    title: event.title,
    description: event.description,
    preview: event.preview,
    command: event.command,
    effect: event.effect,
    choices: event.choices,
    app: event.app,
    display: event.display,
    icon: event.icon,
    tool: event.tool,
    name: event.name,
    tier: event.tier,
    capability_off: event.capability_off,
    reason: event.reason
  };
}

async function activeText(page) {
  return page.evaluate(() => document.activeElement?.textContent?.trim() ?? '');
}

async function startFreshChat(page) {
  await page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' });
  await page.evaluate(() => sessionStorage.clear());
  await page.reload({ waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.composer-box textarea', { timeout: 30_000 });
}

async function sendPrompt(page, text) {
  await page.locator('.composer-box textarea').fill(text);
  await page.locator('.composer-box textarea').press('Enter');
}

async function waitForFocus(page, harness, label, timeout = 10_000) {
  await harness.waitFor(
    `focus lands on ${label}`,
    async () => (await activeText(page)) === label,
    timeout
  );
}

async function focusChoiceWithKeyboard(page, label) {
  for (let step = 0; step < 4; step++) {
    if ((await activeText(page)) === label) return true;
    await page.keyboard.press('Shift+Tab');
  }
  return (await activeText(page)) === label;
}

async function choiceLabels(card) {
  const buttons = card.locator('.approval-choice');
  const count = await buttons.count();
  const labels = [];
  for (let i = 0; i < count; i++) {
    labels.push(((await buttons.nth(i).textContent()) ?? '').trim());
  }
  return labels;
}

async function waitForLine(page, harness, label, timeout = 10_000) {
  await harness.waitFor(
    `the decision line reads ${label}`,
    async () => {
      const line = page.locator('.approval-line').last();
      return (await line.count()) > 0 && ((await line.textContent()) ?? '').trim() === label;
    },
    timeout
  );
}

export default async function ({ page, check, note, shot, session, harness }) {
  const state = {
    sessionBlocks: [],
    pendingByRun: new Map(),
    answers: []
  };
  let currentScheme = 'light';

  await page.route('**/api/chat/**', async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const path = url.pathname;
    const method = request.method();
    const json = (body, status = 200) =>
      route.fulfill({ status, contentType: 'application/json', body: JSON.stringify(body) });

    if (path === '/api/chat/state') return json({ state: 'ready' });
    if (path === '/api/chat/sessions' && method === 'GET') {
      return json([{ id: 's1', title: 'Approval check' }]);
    }
    if (path === '/api/chat/sessions/s1' && method === 'GET') {
      return json({ session: { id: 's1' }, blocks: state.sessionBlocks });
    }
    if (path === '/api/chat/turns' && method === 'POST') {
      const body = JSON.parse(request.postData() ?? '{}');
      const message = String(body.message ?? '');
      const kind = scenarioFor(message);
      const scenario = approvalFor(kind, currentScheme);
      const event = scenario.body;
      state.sessionBlocks = [{ id: 'u1', type: 'user', text: message }];
      state.pendingByRun.set(scenario.runId, event);
      const frames = [
        { type: 'session', id: 's1' },
        { type: 'run_state', status: 'waiting_for_approval', run_id: scenario.runId },
        event
      ];
      if (kind === 'capabilityOff') {
        frames.push({ type: 'approval_answered', request_id: event.request_id, choice: 'deny' });
      }
      return route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body: sse(frames)
      });
    }
    if (path.startsWith('/api/chat/runs/') && path.endsWith('/approval') && method === 'POST') {
      const parts = path.split('/');
      const runId = decodeURIComponent(parts[4]);
      const body = JSON.parse(request.postData() ?? '{}');
      state.answers.push({ runId, ...body });
      const event = state.pendingByRun.get(runId);
      if (event) {
        state.pendingByRun.delete(runId);
        state.sessionBlocks = [
          ...state.sessionBlocks,
          storedApproval(event),
          {
            id: `answer-${event.request_id}`,
            type: 'approval_answered',
            request_id: event.request_id,
            choice: body.choice
          }
        ];
      }
      return json({ request_id: body.request_id, choice: body.choice });
    }
    if (path.startsWith('/api/chat/runs/') && path.endsWith('/events') && method === 'GET') {
      return route.fulfill({
        status: 200,
        contentType: 'text/event-stream',
        body: sse([{ type: 'done' }])
      });
    }
    const runMatch = path.match(/^\/api\/chat\/runs\/([^/]+)$/);
    if (runMatch && method === 'GET') {
      const runId = decodeURIComponent(runMatch[1]);
      const event = state.pendingByRun.get(runId);
      if (event) {
        return json({
          run_id: runId,
          status: 'waiting_for_approval',
          approval: {
            request_id: event.request_id,
            run_id: event.run_id,
            title: event.title,
            description: event.description,
            command: event.command,
            preview: event.preview,
            effect: event.effect,
            choices: event.choices,
            app: event.app,
            display: event.display,
            icon: event.icon,
            tool: event.tool,
            name: event.name,
            tier: event.tier,
            capability_off: event.capability_off,
            reason: event.reason
          }
        });
      }
      return json({ run_id: runId, status: 'completed' });
    }
    return json({ error: `unexpected ${method} ${path}` }, 404);
  });

  try {
    for (const scheme of SCHEMES) {
      currentScheme = scheme;
      await page.emulateMedia({ colorScheme: scheme });
      await page.setViewportSize({ width: 1280, height: 900 });

      // 1. A Bloud change approval survives a reload while pending, then answers
      //    once or deny and keeps the decision line after another reload.
      await startFreshChat(page);
      await sendPrompt(page, `install immich ${MARKERS.change}`);
      const changeCard = page.locator('.approval-card').last();
      await changeCard.waitFor({ state: 'visible', timeout: 15_000 });
      const waitingText = page.locator('.waiting-approval');
      check.eq((await waitingText.innerText()).trim(), 'Waiting for your approval', `${scheme} change: the composer says an approval waits`);
      const stopButton = page.locator('.composer-box button.stop');
      check.ok(await stopButton.isVisible(), `${scheme} change: the Stop control stands in while the approval waits`);
      check.ok(await stopButton.isEnabled(), `${scheme} change: the Stop control is enabled while the approval waits`);
      await waitForFocus(page, harness, 'Deny');
      check.eq(await changeCard.getAttribute('data-request-id'), `req-change-${scheme}`, `${scheme} change: the card carries its request id`);
      check.includes(await changeCard.locator('.tool-owner').innerText(), 'Bloud MCP', `${scheme} change: the card names the provider`);
      check.eq((await changeCard.locator('.approval-title').innerText()).trim(), 'Install Immich', `${scheme} change: the card shows the plain action`);
      check.includes(await changeCard.locator('.tool-effect').innerText(), 'Installs Immich and the apps it requires.', `${scheme} change: the card shows the effect`);
      check.eq(await choiceLabels(changeCard), ['Allow once', 'Allow for this chat', 'Deny'], `${scheme} change: only the allowed choices appear`);
      check.ok(await focusChoiceWithKeyboard(page, 'Allow once'), `${scheme} change: every choice is reachable from the keyboard`);
      await waitForFocus(page, harness, 'Allow once');
      await page.keyboard.press('Escape');
      check.ok((await changeCard.count()) > 0, `${scheme} change: Escape does not answer the approval`);
      note(`${scheme} pending change card: ${await shot(`chat-approval-change-${scheme}`)}`);

      await page.reload({ waitUntil: 'domcontentloaded' });
      const reloadedCard = page.locator('.approval-card').last();
      await reloadedCard.waitFor({ state: 'visible', timeout: 15_000 });
      check.ok(await page.locator('.composer-box button.stop').isEnabled(), `${scheme} reload: the Stop control stays enabled while the approval waits`);
      await waitForFocus(page, harness, 'Deny');
      check.eq(await reloadedCard.getAttribute('data-request-id'), `req-change-${scheme}`, `${scheme} reload: the same approval returns`);
      check.eq((await reloadedCard.locator('.approval-title').innerText()).trim(), 'Install Immich', `${scheme} reload: the same action returns`);
      check.eq(await choiceLabels(reloadedCard), ['Allow once', 'Allow for this chat', 'Deny'], `${scheme} reload: the same choices return`);

      if (scheme === 'light') {
        check.ok(await focusChoiceWithKeyboard(page, 'Allow once'), `${scheme} reload: Allow once is reachable by keyboard`);
        await page.keyboard.press('Enter');
        await waitForLine(page, harness, 'Approved once');
      } else {
        await reloadedCard.locator('.choice-deny').click();
        await waitForLine(page, harness, 'Denied');
      }
      const answer = state.answers.at(-1);
      check.eq(answer?.request_id, `req-change-${scheme}`, `${scheme} change: the answer names the request`);
      check.eq(answer?.choice, scheme === 'light' ? 'once' : 'deny', `${scheme} change: the answer carries the chosen option`);
      await page.reload({ waitUntil: 'domcontentloaded' });
      await waitForLine(page, harness, scheme === 'light' ? 'Approved once' : 'Denied');
      check.ok(true, `${scheme} change: the decision line survives a reload`);

      // 2. A destructive tool offers once and deny only.
      await startFreshChat(page);
      await sendPrompt(page, `uninstall immich ${MARKERS.destructive}`);
      const destructiveCard = page.locator('.approval-card').last();
      await destructiveCard.waitFor({ state: 'visible', timeout: 15_000 });
      await waitForFocus(page, harness, 'Deny');
      check.includes(await destructiveCard.locator('.approval-title').innerText(), 'Uninstall Immich', `${scheme} destructive: the card shows the action`);
      check.includes(await destructiveCard.locator('.tier-destructive').innerText(), 'Destructive', `${scheme} destructive: the card shows the tier`);
      check.eq(await choiceLabels(destructiveCard), ['Allow once', 'Deny'], `${scheme} destructive: session and always are not offered`);
      check.ok(await focusChoiceWithKeyboard(page, 'Allow once'), `${scheme} destructive: Allow once is reachable by keyboard`);
      await waitForFocus(page, harness, 'Allow once');
      await page.keyboard.press('Enter');
      await waitForLine(page, harness, 'Approved once');
      check.eq(state.answers.at(-1)?.choice, 'once', `${scheme} destructive: the answer carries once`);

      // 3. Capability off shows the Settings link and no choices.
      await startFreshChat(page);
      await sendPrompt(page, `install immich ${MARKERS.capabilityOff}`);
      const offCard = page.locator('.approval-card').last();
      await offCard.waitFor({ state: 'visible', timeout: 15_000 });
      check.includes(await offCard.locator('.approval-off').innerText(), 'Agent changes are off.', `${scheme} capability off: the card says changes are off`);
      const link = offCard.locator('.approval-settings');
      check.eq((await link.innerText()).trim(), 'Open Settings', `${scheme} capability off: the Settings link is shown`);
      check.ok((await link.getAttribute('href'))?.endsWith('/settings/ai'), `${scheme} capability off: the link opens AI settings`);
      check.eq(await choiceLabels(offCard), [], `${scheme} capability off: no approval choices are offered`);
      check.includes(await offCard.locator('.approval-answer').innerText(), 'Denied', `${scheme} capability off: the proxy denial is shown`);
      note(`${scheme} capability off: ${await shot(`chat-approval-capability-off-${scheme}`)}`);

      // 4. A terminal command renders in a monospace block.
      await startFreshChat(page);
      await sendPrompt(page, `delete a directory ${MARKERS.terminal}`);
      const terminalCard = page.locator('.approval-card').last();
      await terminalCard.waitFor({ state: 'visible', timeout: 15_000 });
      await waitForFocus(page, harness, 'Deny');
      const commandBlock = terminalCard.locator('pre.tool-command');
      check.eq((await commandBlock.innerText()).trim(), 'rm -rf /tmp/bloud-harness-approval-test', `${scheme} terminal: the card shows the command`);
      const font = await commandBlock.evaluate((el) => getComputedStyle(el).fontFamily);
      check.match(font, /mono/i, `${scheme} terminal: the command block uses a monospace font`);
      await terminalCard.locator('.choice-deny').click();
      await waitForLine(page, harness, 'Denied');
    }

    await session.settle(200);
    await check.noProblemsIgnoringSignIn('the approval checks recorded no page problems');
  } finally {
    await page.unroute('**/api/chat/**').catch(() => {});
  }
}
