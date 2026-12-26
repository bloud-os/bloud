// SPDX-License-Identifier: AGPL-3.0-only
//
// The top search and the `?q=` handoff start one chat turn.
//
//   node harness/bin/browser.mjs run chat-search
//
// The endpoint points at an unreachable loopback port so the setup notice clears
// without a model server. The check holds the chat stream open to read the
// pending composer, then releases one reply. It restores the AI settings.

export const name = 'chat search';
export const description =
  'the top search sends the question once, a reload does not resend it, and an empty prompt or setup notice sends nothing';
export const options = { target: 'bloud', timeoutMs: 5 * 60_000, open: false };

const UNREACHABLE = 'http://127.0.0.1:1/v1';
const SEARCH_QUESTION = 'What is installed?';
const REPLY = 'Harness answer.';

function holdRequest() {
  let release;
  const promise = new Promise((resolve) => {
    release = resolve;
  });
  return { promise, release };
}

function sseBody() {
  return [
    `data: ${JSON.stringify({ type: 'session', id: 'harness-chat' })}\n\n`,
    `data: ${JSON.stringify({ type: 'delta', text: REPLY })}\n\n`,
    `data: ${JSON.stringify({ type: 'done' })}\n\n`,
  ].join('');
}

export default async function ({ api, page, check, note, shot, session, harness }) {
  const before = await api.getAISettings();
  const requests = [];
  let added = null;
  let holdGate = null;
  let stateMode = 'needs_ai';

  await page.route(/\/api\/chat\/state$/, async (route) => {
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ state: stateMode, logs_url: '/logs?app=hermes' }),
    });
  });

  await page.route(/\/api\/chat\/turns$/, async (route) => {
    let body = {};
    try {
      body = route.request().postDataJSON();
    } catch {
      body = {};
    }
    requests.push(body);
    const gate = holdGate;
    holdGate = null;
    if (gate) await gate.promise;
    await route.fulfill({ status: 200, contentType: 'text/event-stream', body: sseBody() });
  });

  const restore = async () => {
    const selection = before.capabilities.inference ?? {};
    await api
      .setAICapability('inference', {
        endpointId: selection.endpointId ?? '',
        model: selection.model ?? '',
      })
      .catch((err) => note(`could not restore the inference row: ${err?.message ?? String(err)}`));
    if (added) {
      await api
        .deleteAIEndpoint(added.id)
        .catch((err) => note(`could not remove the harness endpoint: ${err?.message ?? String(err)}`));
    }
  };

  try {
    added = await api.addAIEndpoint({ name: 'Harness Chat', baseUrl: UNREACHABLE });
    await api.setAICapability('inference', { endpointId: added.id, model: 'harness-model' });
    stateMode = 'ready';

    // 1. A question from the top search sends once and starts the reply.
    await session.open('dashboard', 'next');
    await check.appears('.gsearch.hero input', 'the home hero offers the top search', 30_000);
    const gate = holdRequest();
    holdGate = gate;
    const beforeSearch = requests.length;
    const search = page.locator('.gsearch.hero input');
    await search.fill(SEARCH_QUESTION);
    await search.press('Enter');
    await check.must('the search opens Chat and sends the question', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000,
      });
      await harness.waitFor(
        'the user message appears',
        async () =>
          (await page.locator('.message.user .bubble.user-bubble').filter({ hasText: SEARCH_QUESTION }).count()) > 0,
        20_000,
      );
      return true;
    });
    await check.poll('one chat request starts from the search', async () => requests.length === beforeSearch + 1, 10_000);
    check.eq(requests.at(-1)?.message, SEARCH_QUESTION, 'the request carries the search question');
    await check.poll(
      'the composer is not editable while the automatic turn is in flight',
      async () => await page.locator('.composer-box textarea').isDisabled(),
      10_000,
    );
    note(`pending turn: ${await shot('chat-search-pending')}`);
    gate.release();
    await check.poll(
      'the reply starts without a second action',
      async () =>
        (await page.locator('.message.assistant .bubble.bot').filter({ hasText: REPLY }).count()) > 0,
      15_000,
    );

    // 2. A reload does not send the prompt again.
    const afterSearch = requests.length;
    await page.reload({ waitUntil: 'domcontentloaded' });
    await check.appears('.chat-card', 'Chat paints after a reload', 30_000);
    await session.settle(5_000);
    check.eq(requests.length, afterSearch, 'a reload does not send the prompt again');

    // 3. Opening `/chat?q=...` directly sends the same way.
    const beforeDirect = requests.length;
    await page.goto(`/chat?q=${encodeURIComponent('What is degraded?')}&ui=next`, {
      waitUntil: 'domcontentloaded',
    });
    await check.must('the direct chat address opens and clears the query', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000,
      });
      await harness.waitFor(
        'the direct prompt appears',
        async () =>
          (await page.locator('.message.user .bubble.user-bubble').filter({ hasText: 'What is degraded?' }).count()) > 0,
        20_000,
      );
      return true;
    });
    await check.poll('the direct address sends once', async () => requests.length === beforeDirect + 1, 10_000);
    check.eq(requests.at(-1)?.message, 'What is degraded?', 'the direct address carries its prompt');

    // The classic look reads the same address through the same send path.
    const beforeClassic = requests.length;
    await page.goto(`/chat?q=${encodeURIComponent('Classic question')}&ui=classic`, {
      waitUntil: 'domcontentloaded',
    });
    await check.must('the classic look shows the direct question', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000,
      });
      await harness.waitFor(
        'the classic user message appears',
        async () =>
          (await page.locator('.message.user .bubble').filter({ hasText: 'Classic question' }).count()) > 0,
        20_000,
      );
      return true;
    });
    await check.poll('the classic address sends once', async () => requests.length === beforeClassic + 1, 10_000);

    // 4. An empty prompt starts no turn.
    const beforeEmpty = requests.length;
    await page.goto('/chat?q=&ui=next', { waitUntil: 'domcontentloaded' });
    await check.must('an empty prompt drops the parameter', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000,
      });
      await session.settle(5_000);
      return true;
    });
    check.eq(requests.length, beforeEmpty, 'an empty prompt starts no turn');

    // 5. The setup notice blocks the automatic turn when Chat has no model.
    await api.setAICapability('inference', { endpointId: '', model: '' });
    stateMode = 'needs_ai';
    const beforeNotice = requests.length;
    await page.goto(`/chat?q=${encodeURIComponent('Blocked question')}&ui=next`, {
      waitUntil: 'domcontentloaded',
    });
    await check.appears('.chat-state', 'the setup state shows without a Chat model', 20_000);
    await check.must('the blocked address drops the parameter', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000,
      });
      await session.settle(5_000);
      return true;
    });
    check.eq(requests.length, beforeNotice, 'the setup notice starts no turn');

    // 6. The same send works at 390px in both color schemes.
    await api.setAICapability('inference', { endpointId: added.id, model: 'harness-model' });
    stateMode = 'ready';
    for (const scheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: scheme });
      await page.setViewportSize({ width: 390, height: 844 });
      const beforePhone = requests.length;
      const prompt = `Phone ${scheme} question`;
      await page.goto(`/chat?q=${encodeURIComponent(prompt)}&ui=next`, {
        waitUntil: 'domcontentloaded',
      });
      await check.poll(`the ${scheme} phone prompt sends once`, async () => requests.length === beforePhone + 1, 15_000);
      await check.must(`the ${scheme} phone view shows the sent question`, async () => {
        await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
          timeout: 20_000,
        });
        await harness.waitFor(
          'the phone message appears',
          async () => (await page.locator('.message.user .bubble.user-bubble').filter({ hasText: prompt }).count()) > 0,
          20_000,
        );
        return true;
      });
      const overflow = await page.evaluate(
        () => document.documentElement.scrollWidth - document.documentElement.clientWidth,
      );
      check.ok(overflow <= 0, `the ${scheme} phone layout does not scroll sideways`, `overflow ${overflow}px`);
      note(`${scheme} 390px: ${await shot(`chat-search-${scheme}-390`)}`);
    }
  } finally {
    await page.unroute(/\/api\/chat\/turns$/).catch(() => {});
    await page.unroute(/\/api\/chat\/state$/).catch(() => {});
    await restore();
  }
}
