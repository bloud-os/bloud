// SPDX-License-Identifier: AGPL-3.0-only
//
// The next-look journeys from issue #246: open a next route, toggle looks, remove
// and reinstall an app through the app sheet, open the terminal, and read logs.
//
//   node harness/bin/browser.mjs run next-look
//   node harness/bin/browser.mjs run next-look --out /tmp/next-tests-shots
//
// The check uses one installed, running user app, radicale by default. It
// registers as an extra argument. The app is removed with its data kept and
// installed again, so the instance ends with the same user apps it started with.

export const name = 'next look';
export const description =
  'the next look: open its routes, toggle looks, install and remove an app, open the terminal, and read logs';
export const options = { target: 'bloud', timeoutMs: 15 * 60_000, open: false };

const DEFAULT_APP = 'radicale';

async function userAppIds(api) {
  const apps = await api.listInstalledApps();
  return apps
    .filter((app) => !app.is_system)
    .map((app) => app.catalog_id)
    .sort();
}

async function waitForApp(api, app, wanted, timeoutMs) {
  const deadline = Date.now() + timeoutMs;
  let last = '';
  for (;;) {
    const apps = await api.listInstalledApps();
    const found = apps.find((entry) => entry.catalog_id === app);
    last = found ? found.status : 'not installed';
    if (last === wanted) return;
    if (Date.now() >= deadline) {
      throw new Error(`${app} never reached "${wanted}" (last state: ${last})`);
    }
    await new Promise((resolve) => setTimeout(resolve, 3_000));
  }
}

async function restoreApp(api, app) {
  let status = await api.getAppStatus(app).catch(() => null);
  if (status === 'running') return;
  if (status === 'uninstalling') {
    await waitForApp(api, app, 'not installed', 120_000);
    status = null;
  }
  if (status === 'installing' || status === 'starting') {
    await waitForApp(api, app, 'running', 8 * 60_000);
    return;
  }
  await api.installApp(app);
  await waitForApp(api, app, 'running', 8 * 60_000);
}

function exactLabel(value) {
  return new RegExp(`^\\s*${value.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}\\s*$`);
}

export default async function ({ api, page, check, note, shot, session, harness, args }) {
  const app = args[0] ?? DEFAULT_APP;
  const before = await check.must('the API reports the installed user apps', () => userAppIds(api));
  const target = await check.must(`the API reports ${app} as an installed user app`, async () => {
    const apps = await api.listInstalledApps();
    return apps.find((entry) => entry.catalog_id === app && !entry.is_system) ?? false;
  });
  const displayName = target.display_name || app;
  check.ok(
    target.status === 'running',
    `${app} is running before the journeys`,
    `its state is "${target.status}"`,
  );
  note(`using the installed app "${displayName}" (${app})`);

  let aborted = null;
  try {
    // 1. Open a next route and check the next shell is the one that rendered.
    await check.must('the next home route opens', () => session.open('dashboard', 'next'));
    const uiMode = await page.evaluate(() => document.documentElement.dataset.ui);
    check.eq(uiMode, 'next', 'the home route reports the next look');
    await check.appears('.next-shell .navpill', 'the next look navigation renders', 30_000);
    check.ok(
      (await page.locator('.next-shell').count()) === 1,
      'the next shell replaces the classic shell',
    );
    await check.textIncludes(/Your apps|installed/i, 'the next home renders its launcher');
    note(`home: ${await shot('next-home')}`);

    // 2. Toggle looks both ways: the account menu returns to classic, and the
    // classic sidebar offers the new look again.
    await page.getByRole('button', { name: 'Account menu' }).click();
    const backToClassic = page.getByRole('menuitem', { name: 'Back to classic' });
    await check.must('the account menu offers Back to classic', async () => {
      await backToClassic.waitFor({ state: 'visible', timeout: 10_000 });
      return true;
    });
    await backToClassic.click();
    await check.poll(
      'the account menu switches the page to the classic look',
      async () =>
        (await page.evaluate(() => document.documentElement.dataset.ui)) === 'classic' &&
        (await page.locator('.app .sidebar').isVisible().catch(() => false)),
      15_000,
    );
    check.eq(
      await page.evaluate(() => localStorage.getItem('bloud-ui-mode')),
      'classic',
      'the classic choice is stored',
    );

    const tryNewLook = page.getByRole('button', { name: 'Try the new look' });
    await check.must('the classic sidebar offers the new look', async () => {
      await tryNewLook.waitFor({ state: 'visible', timeout: 10_000 });
      return true;
    });
    await tryNewLook.click();
    await check.poll(
      'the sidebar switches the page back to the next look',
      async () =>
        (await page.evaluate(() => document.documentElement.dataset.ui)) === 'next' &&
        (await page.locator('.next-shell .navpill').isVisible().catch(() => false)),
      15_000,
    );
    check.eq(
      await page.evaluate(() => localStorage.getItem('bloud-ui-mode')),
      'next',
      'the next choice is stored',
    );

    // 3. Remove the app through the next-look app sheet, keeping its data, then
    // install it again from the catalog sheet.
    const cardAction = page
      .locator('article.card .card-action')
      .filter({ hasText: exactLabel(displayName) })
      .first();
    const openSheet = async () => {
      await cardAction.click();
      const sheet = page.locator('.sheet.open');
      await sheet.waitFor({ state: 'visible', timeout: 15_000 });
      return sheet;
    };

    await check.must('the next catalog route opens', () => session.open('catalog', 'next'));
    await check.must('the next catalog paints the app card', async () => {
      await cardAction.waitFor({ state: 'visible', timeout: 30_000 });
      return true;
    });
    const sheet = await openSheet();
    check.eq(
      ((await sheet.locator('#next-app-sheet-title').innerText()) ?? '').trim(),
      displayName,
      'the app sheet names the app',
    );
    check.ok(
      (await sheet.locator('.state-card.ok').count()) === 1,
      'the app sheet reports the app as running',
    );

    await sheet.getByRole('button', { name: 'Remove app' }).click();
    const confirm = sheet.locator('.confirm-box');
    await check.must('the remove confirmation appears in the app sheet', async () => {
      await confirm.waitFor({ state: 'visible', timeout: 10_000 });
      return true;
    });
    const keepData = confirm.getByRole('button', { name: 'Remove and keep data' });
    const deleteData = confirm.getByRole('button', { name: 'Remove and delete data' });
    check.ok(
      (await keepData.count()) === 1 && (await deleteData.count()) === 1,
      'the remove confirmation offers keep-data and delete-data choices',
    );
    await keepData.click();
    await check.must(`${app} is removed through the app sheet`, async () => {
      await waitForApp(api, app, 'not installed', 3 * 60_000);
      return true;
    });

    await check.must('the next catalog route opens after removal', () => session.open('catalog', 'next'));
    await check.must('the catalog offers the removed app again', async () => {
      await harness.waitFor(
        'the card offers installation',
        async () =>
          ((await cardAction.getAttribute('aria-label')) ?? '').startsWith('View and install'),
        30_000,
      );
      return true;
    });
    const installSheet = await openSheet();
    const installButton = installSheet.getByRole('button', { name: 'Install' });
    await check.must('the app sheet offers Install after removal', async () => {
      await installButton.waitFor({ state: 'visible', timeout: 10_000 });
      return true;
    });
    await installButton.click();
    await check.must(`${app} installs and reaches running`, async () => {
      await waitForApp(api, app, 'running', 5 * 60_000);
      return true;
    });
    await session.open('catalog', 'next');
    await check.must('the catalog marks the app installed again', async () => {
      await harness.waitFor(
        'the card offers Manage',
        async () => ((await cardAction.getAttribute('aria-label')) ?? '').includes(`Manage ${displayName}`),
        30_000,
      );
      return true;
    });

    // 4. Open the terminal in the next look and run one command.
    await check.must('the next terminal route opens', () => session.open('terminal', 'next'));
    const picker = page.locator('[data-testid="terminal-app-select"]');
    await check.must('the terminal picker offers the app', async () => {
      await picker.waitFor({ state: 'visible', timeout: 30_000 });
      return (await picker.locator(`option[value="${app}"]`).count()) > 0;
    });
    await picker.selectOption(app);
    const status = page.locator('[data-testid="terminal-status"]');
    await check.must('the terminal status says connected', async () => {
      await harness.waitFor(
        'the terminal status says connected',
        async () => ((await status.textContent()) ?? '').trim() === 'Connected',
        60_000,
      );
      return true;
    });
    const surface = page.locator('[data-testid="terminal-surface"]');
    await surface.click();
    await page.keyboard.type('echo bloud-next-$((6*7))');
    await page.keyboard.press('Enter');
    await check.must('the terminal shows the command output', async () => {
      await harness.waitFor(
        'the terminal text contains bloud-next-42',
        async () => (await surface.innerText()).includes('bloud-next-42'),
        30_000,
      );
      return true;
    });
    note(`terminal ends with: ${JSON.stringify(((await surface.innerText()) ?? '').trim().slice(-120))}`);
    note(`terminal: ${await shot('next-terminal')}`);

    // 5. Read the app's logs in the next look, then filter them through the UI.
    await check.must('the next logs route opens', () => session.open('logs', 'next'));
    const appSelect = page.locator('select.log-select');
    await check.must('the logs page offers the app', async () => {
      await appSelect.waitFor({ state: 'visible', timeout: 30_000 });
      return (await appSelect.locator(`option[value="${app}"]`).count()) > 0;
    });
    await appSelect.selectOption(app);
    await check.must('the logs page shows lines for the app', async () => {
      await harness.waitFor(
        'a log line appears',
        async () => (await page.locator('.raw-line').count()) > 0,
        30_000,
      );
      return true;
    });
    const total = await page.locator('.raw-line').count();
    const firstLine = ((await page.locator('.raw-line').first().innerText()) ?? '').trim();
    note(`logs: ${total} line(s); first starts ${JSON.stringify(firstLine.slice(0, 80))}`);
    const token =
      firstLine
        .split(/\s+/)
        .find((word) => word.length >= 5 && /[a-z]/i.test(word) && !/^\d/.test(word)) ?? firstLine;
    const search = page.getByRole('searchbox', { name: 'Search log lines' });
    await search.fill(token);
    await check.must('the log search keeps a matching line', async () => {
      await harness.waitFor(
        'a filtered log line appears',
        async () => (await page.locator('.raw-line').count()) > 0,
        15_000,
      );
      return true;
    });
    const filtered = await page.locator('.raw-line').allInnerTexts();
    check.ok(
      filtered.length <= total,
      'the log search narrows the visible lines',
      `${filtered.length} visible of ${total}`,
    );
    check.ok(
      filtered.every((line) => line.toLowerCase().includes(token.toLowerCase())),
      'every visible log line matches the search',
      `search token ${JSON.stringify(token)}`,
    );
    check.ok(
      (await page.locator('.raw-line mark.log-hit').count()) > 0,
      'the log search marks the matching text',
    );
    note(`logs: ${await shot('next-logs')}`);
  } catch (err) {
    if (err instanceof harness.CheckAborted) aborted = err;
    else throw err;
  } finally {
    try {
      await restoreApp(api, app);
    } catch (err) {
      check.fail(`${app} is restored to running`, err?.message ?? String(err));
    }
  }

  const restored = await api.getAppStatus(app).catch(() => null);
  check.eq(restored, 'running', `${app} is running again after the journeys`);
  check.eq(
    await userAppIds(api).catch(() => []),
    before,
    'the instance holds the same user apps at the end',
  );
  // The classic home screen (the one the toggle renders over) reads its
  // external apps before the session identifies the caller, so it answers 401
  // during a sign-in round trip. Catalog cards for apps with no icon answer 404
  // on purpose. Both are set aside and printed, not hidden.
  const setAside = { auth: 0, icons: new Set() };
  await check.noProblems('the next-look journeys recorded no problems', (problem) => {
    if (harness.isAuthRoundTripNoise(problem)) {
      setAside.auth += 1;
      return true;
    }
    if (problem.kind === 'http' && /\b401\b/.test(problem.detail) && /\/api\/external-apps$/.test(problem.url ?? '')) {
      setAside.auth += 1;
      return true;
    }
    const missing = harness.missingIconApp(problem);
    if (missing) {
      setAside.icons.add(missing);
      return true;
    }
    return false;
  });
  if (setAside.auth > 0) note(`set aside: ${setAside.auth} sign-in round-trip problem(s)`);
  if (setAside.icons.size > 0) note(`set aside: ${setAside.icons.size} app icon(s) have no image`);
  if (aborted) throw aborted;
}
