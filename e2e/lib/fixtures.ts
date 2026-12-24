// SPDX-License-Identifier: AGPL-3.0-only
import { test as base, expect, type Page } from '@playwright/test';
import { api, ensureSignedIn } from '@bloud/browser-harness';

interface BloudFixtures {
  /** A page that has already completed Authentik SSO login. */
  authenticatedPage: Page;
  /** Host-agent API helpers (loopback, no auth needed). */
  api: typeof api;
}

export const test = base.extend<BloudFixtures>({
  authenticatedPage: async ({ page }, use) => {
    await ensureSignedIn(page);
    await use(page);
  },
  api: async ({}, use) => {
    await use(api);
  },
});

/**
 * Remove every external-app launcher the instance holds.
 *
 * Launchers are instance state and a suite runs against a shared instance:
 * clearing before and after a spec keeps a test's tile off the home grid.
 */
export async function clearLaunchers(): Promise<void> {
  for (const launcher of await api.listLaunchers()) {
    await api.removeLauncher(launcher.id);
  }
}

export { expect };
export type { Page };
