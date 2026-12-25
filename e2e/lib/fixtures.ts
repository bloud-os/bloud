// SPDX-License-Identifier: AGPL-3.0-only
import { test as base, expect, type BrowserContext, type Page } from '@playwright/test';
import { api, ensureSignedIn } from '@bloud/browser-harness';

interface BloudFixtures {
  /** A page that has already completed Authentik SSO login. */
  authenticatedPage: Page;
  /** Host-agent API helpers (loopback, no auth needed). */
  api: typeof api;
}

/**
 * Keep the classic look for the one release it stays reachable.
 *
 * The existing suite drives the classic shell's dashboard, catalog modal, and
 * settings tabs. The new look is the default now, so each spec context pins
 * the classic look through the escape hatch. Delete this helper with the
 * classic shell (issue #266).
 */
export async function pinClassicLook(context: BrowserContext): Promise<void> {
  await context.addInitScript(() => {
    try {
      window.localStorage.setItem('bloud-ui-mode', 'classic');
    } catch {
      // Storage disabled: the page falls back to the default look.
    }
  });
}

export const test = base.extend<BloudFixtures>({
  authenticatedPage: async ({ page, context }, use) => {
    await pinClassicLook(context);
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
