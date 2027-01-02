// SPDX-License-Identifier: AGPL-3.0-only
//
// Sign in through Playwright, then run the Bombadil spec with that session
// cookie. This keeps credentials out of the specification and reuses the same
// selectors and sign-in path the Playwright suite uses.
//
//   npm run bombadil
//   BLOUD_BOMBADIL_TIME_LIMIT=2m npm run bombadil

import { spawnSync } from 'node:child_process';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { chromium } from '@playwright/test';
import { LOGIN_SELECTORS } from '../../harness/src/login-selectors.js';

const here = dirname(fileURLToPath(import.meta.url));
const e2eDir = resolve(here, '..');
const base = process.env.BLOUD_URL ?? 'http://localhost:8080';
const timeLimit = process.env.BLOUD_BOMBADIL_TIME_LIMIT ?? '5m';
const username = process.env.BLOUD_E2E_USERNAME ?? 'admin';
const password = process.env.BLOUD_E2E_PASSWORD ?? 'password';

const chromePath = chromium.executablePath();
const browser = await chromium.launch();
let cookies = [];
try {
  const context = await browser.newContext({ baseURL: base });
  const page = await context.newPage();
  await page.goto('/');
  const usernameField = page.locator(LOGIN_SELECTORS.username);
  await usernameField.waitFor({ state: 'visible', timeout: 60_000 });
  await usernameField.click();
  await usernameField.fill(username);
  await page.getByRole('button', { name: LOGIN_SELECTORS.loginButton }).click();
  const passwordField = page.locator(LOGIN_SELECTORS.password);
  await passwordField.waitFor({ state: 'visible', timeout: 30_000 });
  await passwordField.click();
  await passwordField.fill(password);
  await page.getByRole('button', { name: LOGIN_SELECTORS.continueButton }).click();
  await page.waitForURL((url) => url.pathname === '/', { timeout: 30_000 });
  cookies = await context.cookies();
} finally {
  await browser.close();
}

const host = new URL(base).hostname;
const cookieArgs = cookies
  .filter((cookie) => {
    const domain = cookie.domain.replace(/^\./, '');
    return host === domain || host.endsWith(`.${domain}`);
  })
  .flatMap((cookie) => ['--cookie', `${cookie.name}=${cookie.value}`]);

const bombadil = join(e2eDir, 'node_modules', '.bin', 'bombadil');
const args = [
  'browser',
  'test',
  '--headless',
  '--no-sandbox',
  // Playwright's Chromium rejects the default local-network permission names.
  '--chrome-grant-permissions',
  'geolocation',
  '--exit-on-violation',
  '--time-limit',
  timeLimit,
  ...cookieArgs,
  base,
  join(here, 'specification.ts'),
];

const result = spawnSync(bombadil, args, {
  cwd: e2eDir,
  stdio: 'inherit',
  env: { ...process.env, CHROME: chromePath },
});
if (result.error) {
  console.error(result.error.message);
  process.exit(1);
}
process.exit(result.status ?? 1);
