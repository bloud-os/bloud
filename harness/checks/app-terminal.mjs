// SPDX-License-Identifier: AGPL-3.0-only
//
// The app terminal on the developer page, driven the way an operator drives
// it: pick the app, see the session connect, read the drift notice, run one
// command, and see its output.
//
//   node harness/bin/browser.mjs run app-terminal
//   node harness/bin/browser.mjs run app-terminal jellyfin
//
// The app name is the first extra argument, or the target the command named
// when it is not the developer screen, or traefik. The check holds no timers:
// it waits with the harness `waitFor` and Playwright locator waits.

export const name = 'app terminal';
export const description =
  'the app terminal: picker, connected status, drift notice, one command and its output';
export const options = { target: 'developer', timeoutMs: 5 * 60_000, open: false };

export default async function ({ args, target, targetGiven, api, page, check, open, shot, note, harness }) {
  const app = args[0] ?? (targetGiven && target !== 'developer' ? target : 'traefik');
  note(`checking the terminal of "${app}"`);

  // 1. The app is installed and running, or every later step reads as noise.
  //    The installed list carries user apps only. A system app such as
  //    traefik is asserted against the developer graph, which is the read the
  //    terminal picker itself uses.
  const apps = await check.must('the API reports what is installed', () => api.listInstalledApps());
  const installed = apps.find((a) => a.catalog_id === app);
  if (installed) {
    check.ok(
      installed.status === 'running',
      `${app} reports running`,
      installed.status === 'running' ? '' : `its state is "${installed.status}"`,
    );
    if (installed.status !== 'running') return;
  } else {
    const node = await check.must(`the API reports ${app} as installed`, async () => {
      const graph = await api.request('GET', '/api/system/developer');
      if (!graph.ok) return false;
      const parsed = JSON.parse(graph.body);
      const found = (parsed.nodes ?? []).find((n) => n.nodeType === 'app' && n.id === app);
      if (!found) {
        note(
          `neither the installed list nor the graph carries ${app}. Install it first: ` +
            `node harness/bin/browser.mjs api POST /api/apps/${app}/install '{}'`,
        );
        return false;
      }
      return found;
    });
    check.ok(
      node.status === 'running',
      `${app} reports running`,
      node.status === 'running' ? '' : `its state is "${node.status}"`,
    );
    if (node.status !== 'running') return;
  }

  // 2. The developer page, signed in. The runner signed in before handing
  // over the session, so this open lands on an authenticated page.
  await open('developer');

  // 3. The terminal drawer opens from the toggle button the page shows to an
  // admin. The button appears once the session store knows the caller.
  const toggle = page.getByRole('button', { name: 'Terminal', exact: true });
  await check.must('the Terminal button appears on the developer page', async () => {
    await toggle.waitFor({ state: 'visible', timeout: 30_000 });
    return true;
  });
  await toggle.click();

  // 4. The picker offers the app. The picker only renders once the graph
  // payload lists the apps that own a container, so the wait covers both.
  const picker = page.locator('[data-testid="terminal-app-select"]');
  await check.must('the terminal picker appears', async () => {
    await picker.waitFor({ state: 'visible', timeout: 30_000 });
    return true;
  });
  await check.must(`the picker offers ${app}`, async () => {
    if ((await picker.locator(`option[value="${app}"]`).count()) > 0) return true;
    const offered = await picker.locator('option').evaluateAll((options) =>
      options.map((option) => option.value),
    );
    note(`the picker offers: ${offered.join(', ') || '(none)'}`);
    return false;
  });
  await picker.selectOption(app);

  // 5. The session connects. The status word is the component's own: an error
  // message lands there too, so a timeout reads as that message, not a hang.
  const status = page.locator('[data-testid="terminal-status"]');
  await check.must('the terminal status says connected', async () => {
    let last = '';
    try {
      await harness.waitFor(
        'the terminal status says connected',
        async () => {
          last = ((await status.textContent()) ?? '').trim();
          return last === 'connected';
        },
        60_000,
      );
    } catch (err) {
      note(`terminal status read "${last}"`);
      throw err;
    }
    return true;
  });

  // 6. The drift notice is visible and names what repairs the container.
  await check.visible('[data-testid="terminal-drift-notice"]', 'the drift notice is visible');
  const drift = ((await page.locator('[data-testid="terminal-drift-notice"]').textContent()) ?? '').trim();
  check.ok(
    /reconciler/i.test(drift),
    'the drift notice mentions the reconciler',
    `it reads ${JSON.stringify(drift)}`,
  );

  // 7. One command, typed into the surface, and its output comes back.
  const surface = page.locator('[data-testid="terminal-surface"]');
  await surface.click();
  await page.keyboard.type('echo bloud-terminal-check');
  await page.keyboard.press('Enter');
  await check.must('the terminal shows the command output', async () => {
    await harness.waitFor(
      'the terminal text contains bloud-terminal-check',
      async () => (await surface.innerText()).includes('bloud-terminal-check'),
      30_000,
    );
    return true;
  });
  const terminalText = ((await surface.innerText()) ?? '').trim();
  note(`terminal text ends with: ${JSON.stringify(terminalText.slice(-200))}`);
  note(`screenshot: ${await shot('app-terminal')}`);

  // 8. The page recorded no problems along the way. The sign-in round trip
  // that precedes this check answers a 401 on its own session probe, which
  // the harness sets aside by name; anything else still fails.
  await check.noProblemsIgnoringSignIn('the developer page recorded no problems');
}