// SPDX-License-Identifier: AGPL-3.0-only
//
// Live chat: the real Hermes state transitions, sessions, and MCP tool card.
//
//   node harness/bin/browser.mjs run chat-search
//
// The check starts a local OpenAI-compatible model server so Hermes makes a
// deterministic MCP tool call. It points the inference setting at that server,
// drives the real host-agent proxy, and restores the AI settings on exit. The
// needs_ai and starting states come from the live host-agent, not from mocks.
// Hermes must already be installed or installable on the running stack.

import http from 'node:http';

export const name = 'chat search';
export const description =
  'live chat states, one MCP tool card in both color schemes, and the search handoff';
export const options = { target: 'bloud', timeoutMs: 15 * 60_000, open: false };

const PORT = Number(process.env.BLOUD_CHAT_FAKE_PORT ?? 18080);
const MODEL = 'harness-model';
const ENDPOINT = `http://127.0.0.1:${PORT}/v1`;
const RUN = Date.now().toString(36);
const SEARCH_QUESTION = `What is installed? ${RUN}`;
const DIRECT_QUESTION = `What is degraded? ${RUN}`;
const REPLY = 'The status is ready.';

function json(res, status, body) {
  const data = JSON.stringify(body);
  res.writeHead(status, { 'content-type': 'application/json', 'content-length': Buffer.byteLength(data) });
  res.end(data);
}

function startModelServer() {
  const calls = [];
  const server = http.createServer(async (req, res) => {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    let body = {};
    try {
      body = raw ? JSON.parse(raw) : {};
    } catch {
      body = {};
    }
    calls.push({ method: req.method, path: req.url, body });

    if (req.method === 'GET' && req.url.endsWith('/models')) {
      return json(res, 200, {
        object: 'list',
        data: [{ id: MODEL, object: 'model', created: 0, owned_by: 'harness' }]
      });
    }
    if (req.method !== 'POST' || !req.url.endsWith('/chat/completions')) {
      return json(res, 200, { ok: true });
    }

    const messages = Array.isArray(body.messages) ? body.messages : [];
    const system = messages
      .filter((message) => message?.role === 'system')
      .map((message) => String(message.content ?? ''))
      .join('\n');
    const namedTitle = /name chat sessions/i.test(system);
    const hasToolResult = messages.some((message) => message?.role === 'tool');
    const hasTools = Array.isArray(body.tools) && body.tools.length > 0;
    const callTool = hasTools && !namedTitle && !hasToolResult;

    const message = namedTitle
      ? { role: 'assistant', content: JSON.stringify({ title: 'Check the Hermes status' }) }
      : callTool
        ? {
            role: 'assistant',
            content: null,
            tool_calls: [
              {
                id: 'call_harness_1',
                type: 'function',
                function: {
                  name: 'mcp__bloud__bloud_app_status',
                  arguments: JSON.stringify({ app: 'hermes' })
                }
              }
            ]
          }
        : { role: 'assistant', content: REPLY };
    const finish = callTool ? 'tool_calls' : 'stop';

    await new Promise((resolve) => setTimeout(resolve, 250));

    if (!body.stream) {
      return json(res, 200, {
        id: 'chatcmpl-harness',
        object: 'chat.completion',
        created: Math.floor(Date.now() / 1000),
        model: body.model ?? MODEL,
        choices: [{ index: 0, message, finish_reason: finish }],
        usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 }
      });
    }

    res.writeHead(200, {
      'content-type': 'text/event-stream',
      'cache-control': 'no-cache',
      connection: 'close'
    });
    const base = {
      id: 'chatcmpl-harness',
      object: 'chat.completion.chunk',
      created: Math.floor(Date.now() / 1000),
      model: body.model ?? MODEL
    };
    const delta = callTool
      ? {
          role: 'assistant',
          content: null,
          tool_calls: [
            {
              index: 0,
              id: 'call_harness_1',
              type: 'function',
              function: {
                name: 'mcp__bloud__bloud_app_status',
                arguments: JSON.stringify({ app: 'hermes' })
              }
            }
          ]
        }
      : { role: 'assistant', content: message.content };
    res.write(`data: ${JSON.stringify({ ...base, choices: [{ index: 0, delta, finish_reason: null }] })}\n\n`);
    res.write(
      `data: ${JSON.stringify({
        ...base,
        choices: [{ index: 0, delta: {}, finish_reason: finish }],
        usage: { prompt_tokens: 1, completion_tokens: 1, total_tokens: 2 }
      })}\n\n`
    );
    res.write('data: [DONE]\n\n');
    res.end();
  });

  return new Promise((resolve, reject) => {
    server.once('error', reject);
    server.listen(PORT, '127.0.0.1', () => {
      resolve({
        calls,
        close: () =>
          new Promise((done) => {
            server.close(() => done());
            server.closeAllConnections?.();
          })
      });
    });
  });
}

async function chatState(api) {
  const res = await api.request('GET', '/api/chat/state');
  return res.ok ? JSON.parse(res.body) : { state: 'error', error: res.body };
}

async function waitChatState(api, want, ms, note) {
  const deadline = Date.now() + ms;
  let last = '';
  while (Date.now() < deadline) {
    const state = await chatState(api);
    last = state.state;
    if (state.state === want) return state;
    await new Promise((resolve) => setTimeout(resolve, 1500));
  }
  note(`chat state stayed ${last} while waiting for ${want}`);
  return chatState(api);
}

async function waitHermesAbsent(api, ms) {
  const deadline = Date.now() + ms;
  while (Date.now() < deadline) {
    const res = await api.request('GET', '/api/apps/installed');
    const apps = res.ok ? (JSON.parse(res.body).apps ?? []) : [];
    if (!apps.some((app) => app.catalog_id === 'hermes')) return true;
    await new Promise((resolve) => setTimeout(resolve, 1000));
  }
  return false;
}

async function newChatPage(page) {
  await page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' });
  await page.waitForSelector('.composer-box textarea', { timeout: 60_000 });
}

async function elementText(locator) {
  if ((await locator.count()) === 0) return '';
  return (await locator.first().textContent({ timeout: 5_000 })) ?? '';
}

async function checkToolCard(page, check, label) {
  const card = page.locator('.tool-card').last();
  await card.waitFor({ state: 'visible', timeout: 30_000 });
  check.eq(await card.getAttribute('data-app'), 'bloud-mcp', `${label}: the card carries the Bloud app`);
  check.includes(await elementText(card.locator('.tool-owner')), 'Bloud MCP', `${label}: the card shows the display name`);
  check.includes(await elementText(card.locator('.tier')), 'Read', `${label}: the card shows the tier`);
  check.includes(
    await elementText(card.locator('.tool-effect')),
    'Reports the status of Hermes and its containers.',
    `${label}: the card shows the substituted effect`
  );
  check.eq(await card.getAttribute('data-status'), 'completed', `${label}: the card shows completed`);
}

export default async function ({ api, page, check, note, shot, session, harness, newPage }) {
  const before = await api.getAISettings();
  const prior = before.capabilities.inference ?? {};
  const model = await startModelServer();
  let added = null;
  const turnRequests = [];
  page.on('request', (request) => {
    if (/\/api\/chat\/turns$/.test(request.url()) && request.method() === 'POST') {
      let body = {};
      try {
        body = JSON.parse(request.postData() ?? '{}');
      } catch {
        body = {};
      }
      turnRequests.push(body);
    }
  });

  const restore = async () => {
    await api
      .setAICapability('inference', {
        endpointId: prior.endpointId ?? '',
        model: prior.model ?? ''
      })
      .catch((err) => note(`could not restore the inference row: ${err?.message ?? String(err)}`));
    if (added) {
      await api
        .deleteAIEndpoint(added.id)
        .catch((err) => note(`could not remove the harness endpoint: ${err?.message ?? String(err)}`));
    }
    await model.close().catch(() => {});
  };

  try {
    added = await api.addAIEndpoint({ name: 'Harness Chat', baseUrl: ENDPOINT });
    await api.setAICapability('inference', { endpointId: added.id, model: MODEL });
    const ready = await waitChatState(api, 'ready', 180_000, note);
    check.eq(ready.state, 'ready', 'the live stack reaches ready with Hermes');
    if (ready.state !== 'ready') {
      note(`chat state error: ${ready.error ?? '(none)'}`);
      return;
    }

    // 1. One live turn with an MCP tool card in both color schemes. Reloading
    //    the stored session shows the same card from Hermes' transcript.
    for (const scheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: scheme });
      await page.setViewportSize({ width: 1280, height: 900 });
      await newChatPage(page);
      await page.locator('.composer-box textarea').fill(`Check the Hermes status (${scheme}) ${RUN}`);
      await page.locator('.composer-box textarea').press('Enter');
      await check.must(`the ${scheme} live turn shows the MCP tool card and answer`, async () => {
        await harness.waitFor(
          'the answer appears',
          async () =>
            (await page.locator('.message.assistant .bubble.bot').filter({ hasText: REPLY }).count()) > 0,
          60_000
        );
        return true;
      });
      await checkToolCard(page, check, `${scheme} live`);
      note(`${scheme} live turn: ${await shot(`chat-live-${scheme}`)}`);

      await page.reload({ waitUntil: 'domcontentloaded' });
      await check.must(`the ${scheme} reloaded session restores the transcript`, async () => {
        await page.waitForSelector('.tool-card', { timeout: 30_000 });
        return true;
      });
      await checkToolCard(page, check, `${scheme} reloaded`);
      await check.textIncludes(REPLY, `${scheme} reloaded: the answer survives`);
      note(`${scheme} reloaded session: ${await shot(`chat-live-${scheme}-reloaded`)}`);
    }

    // 2. The top search starts one live turn, and a reload or empty prompt
    //    sends no second turn.
    await page.emulateMedia({ colorScheme: 'light' });
    await session.open('dashboard', 'next');
    await check.appears('.gsearch.hero input', 'the home hero offers the top search', 30_000);
    const beforeSearch = turnRequests.length;
    const search = page.locator('.gsearch.hero input');
    await search.fill(SEARCH_QUESTION);
    await search.press('Enter');
    await check.must('the search opens Chat and sends the question', async () => {
      await page.waitForURL(
        (url) =>
          url.pathname === '/chat' && url.searchParams.has('session') && !url.searchParams.has('q'),
        { timeout: 20_000 }
      );
      check.ok(
        new URL(page.url()).searchParams.get('session'),
        'the search session has its own address'
      );
      await harness.waitFor(
        'the user message appears',
        async () =>
          (await page.locator('.message.user .bubble.user-bubble').filter({ hasText: SEARCH_QUESTION }).count()) > 0,
        20_000
      );
      return true;
    });
    await check.poll('one turn request starts from the search', async () => turnRequests.length === beforeSearch + 1, 10_000);
    check.eq(turnRequests.at(-1)?.message, SEARCH_QUESTION, 'the request carries the search question');
    await check.poll(
      'the reply starts without a second action',
      async () =>
        (await page.locator('.message.assistant .bubble.bot').filter({ hasText: REPLY }).count()) > 0,
      60_000
    );
    const afterSearch = turnRequests.length;
    await page.reload({ waitUntil: 'domcontentloaded' });
    await check.appears('.chat-card', 'Chat paints after a reload', 30_000);
    await session.settle(5_000);
    check.eq(turnRequests.length, afterSearch, 'a reload does not send the prompt again');

    // 3. A direct /chat?q= sends once, and an empty query sends nothing.
    const beforeDirect = turnRequests.length;
    await page.goto(`/chat?q=${encodeURIComponent(DIRECT_QUESTION)}&ui=next`, {
      waitUntil: 'domcontentloaded'
    });
    await check.must('the direct chat address opens and clears the query', async () => {
      await page.waitForURL(
        (url) => url.pathname === '/chat' && !url.searchParams.has('q'),
        { timeout: 20_000 }
      );
      await harness.waitFor(
        'the direct prompt appears',
        async () =>
          (await page.locator('.message.user .bubble.user-bubble').filter({ hasText: DIRECT_QUESTION }).count()) > 0,
        20_000
      );
      return true;
    });
    await check.poll('the direct address sends once', async () => turnRequests.length === beforeDirect + 1, 10_000);
    await check.poll(
      'the direct session has its own address',
      async () => Boolean(new URL(page.url()).searchParams.get('session')),
      10_000
    );

    const beforeEmpty = turnRequests.length;
    await page.goto('/chat?q=&ui=next', { waitUntil: 'domcontentloaded' });
    await check.must('an empty prompt drops the parameter', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000
      });
      await session.settle(5_000);
      return true;
    });
    check.eq(turnRequests.length, beforeEmpty, 'an empty prompt starts no turn');

    // 4. needs_ai is the real state when inference is cleared. Hermes uninstalls
    //    keep-data, and the setup notice blocks a pending question.
    await api.setAICapability('inference', { endpointId: '', model: '' });
    check.ok(await waitHermesAbsent(api, 90_000), 'clearing inference removes Hermes from the installed list');
    const beforeNotice = turnRequests.length;
    for (const scheme of ['light', 'dark']) {
      await page.emulateMedia({ colorScheme: scheme });
      await page.goto(`/chat?q=${encodeURIComponent('Blocked question')}&ui=next`, {
        waitUntil: 'domcontentloaded'
      });
      await check.appears('.chat-state', 'the setup state shows without an inference model', 20_000);
      await check.textIncludes('Set up the AI endpoint in Settings', `${scheme} needs_ai: the setup state names Settings`);
      note(`${scheme} needs_ai: ${await shot(`chat-needs-ai-${scheme}`)}`);
    }
    await check.must('the blocked address drops the parameter', async () => {
      await page.waitForURL((url) => url.pathname === '/chat' && !url.searchParams.has('q'), {
        timeout: 20_000
      });
      await session.settle(3_000);
      return true;
    });
    check.eq(turnRequests.length, beforeNotice, 'the setup notice starts no turn');

    // 5. Setting inference back starts a live install. Both color schemes see
    //    starting, then become ready by polling without a manual reload.
    await api.setAICapability('inference', { endpointId: added.id, model: MODEL });
    await page.emulateMedia({ colorScheme: 'light' });
    const dark = await newPage({ colorScheme: 'dark' });
    try {
      await dark.setViewport(1280, 900);
      await page.setViewportSize({ width: 1280, height: 900 });
      await Promise.all([
        page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' }),
        dark.page.goto('/chat?ui=next', { waitUntil: 'domcontentloaded' })
      ]);
      await check.must('both color schemes show the starting state', async () => {
        for (const [label, where] of [
          ['light', page],
          ['dark', dark.page]
        ]) {
          await where.waitForSelector('.chat-state', { timeout: 20_000 });
          const text = await where.locator('.chat-state').innerText();
          check.includes(text, 'Starting the assistant', `${label} starting: the page says it is starting`);
        }
        return true;
      });
      note(`light starting: ${await shot('chat-starting-light')}`);
      note(`dark starting: ${await dark.screenshot('chat-starting-dark')}`);
      await check.must('the page becomes ready without a manual reload', async () => {
        await Promise.all([
          page.waitForSelector('.composer-box textarea', { timeout: 180_000 }),
          dark.page.waitForSelector('.composer-box textarea', { timeout: 180_000 })
        ]);
        return true;
      });
      check.eq((await chatState(api)).state, 'ready', 'the live state reaches ready after starting');
    } finally {
      await dark.close().catch(() => {});
    }
  } finally {
    await restore();
  }
}
