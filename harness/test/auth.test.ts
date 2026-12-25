// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { Page } from '@playwright/test';
import { ensureSignedIn } from '../src/auth';
import { LoginPage } from '../src/login';
import { CREDENTIALS } from '../src/config';

const ROOT = 'http://localhost:8080/';
const FLOW = 'http://localhost:8080/if/flow/default-authentication-flow/';

interface Stub {
  page: Page;
  /** The values typed into form fields, in order. */
  fills: string[];
}

interface StubPageOptions {
  flowArrives: boolean;
  signedIn: boolean;
}

/**
 * A stand-in for the Playwright page. The redirect chain either arrives at
 * the flow page or it does not, and `/api/auth/me` answers `signedIn`.
 * Every locator method is a no-op, except `fill`, which records.
 */
function stubPage(opts: StubPageOptions): Stub {
  const fills: string[] = [];
  const locator = {
    click: async () => {},
    fill: async (value: string) => {
      fills.push(value);
    },
    isVisible: async () => false,
    waitFor: async () => {},
  };
  const page = {
    goto: async () => {},
    waitForURL: async (pred: (url: URL) => boolean) => {
      if (pred(new URL(FLOW))) {
        if (opts.flowArrives) return;
        throw new Error('Timeout 15000ms exceeded.');
      }
      if (pred(new URL(ROOT))) return;
      throw new Error('unexpected URL predicate');
    },
    evaluate: async () => opts.signedIn,
    getByRole: () => locator,
    locator: () => locator,
  };
  return { page: page as unknown as Page, fills };
}

describe('ensureSignedIn', () => {
  it('returns when the session is already authenticated', async () => {
    const { page, fills } = stubPage({ flowArrives: false, signedIn: true });
    await expect(ensureSignedIn(page)).resolves.toBeUndefined();
    expect(fills).toEqual([]);
  });

  it('does not read a slow redirect chain as an existing session', async () => {
    // The shape of issue #23: the identity provider is slow, the flow page
    // does not arrive inside the first budget, and nobody is signed in. The
    // old code treated the timeout as "signed in" and returned silently.
    const { page } = stubPage({ flowArrives: false, signedIn: false });
    await expect(ensureSignedIn(page)).rejects.toThrow(
      /did not reach the sign-in flow/,
    );
  });

  it('signs in when the flow page arrives', async () => {
    const { page, fills } = stubPage({ flowArrives: true, signedIn: false });
    await expect(ensureSignedIn(page)).resolves.toBeUndefined();
    expect(fills).toEqual([CREDENTIALS.username, CREDENTIALS.password]);
  });
});
interface LoginStubOptions {
  visible?: boolean;
  onFill?: (value: string) => void;
  onWaitFor?: (options: unknown) => void;
}

describe('LoginPage.completeSignIn', () => {
  function stubPage(options: LoginStubOptions = {}) {
    const fills: string[] = [];
    const locator = {
      click: async () => {},
      fill: async (value: string) => {
        fills.push(value);
        options.onFill?.(value);
      },
      isVisible: async () => options.visible ?? true,
      waitFor: async (waitOptions: unknown) => {
        options.onWaitFor?.(waitOptions);
      },
    };
    const page = {
      waitForTimeout: async (ms: number) => new Promise((resolve) => setTimeout(resolve, ms)),
      locator: () => locator,
      getByRole: () => locator,
    };
    return { page: page as unknown as Page, fills };
  }

  it('keeps signing in until the caller reports the flow finished', async () => {
    let done = false;
    const { page, fills } = stubPage({
      onFill: (value) => {
        if (value === CREDENTIALS.password) done = true;
      },
    });
    await expect(
      new LoginPage(page).completeSignIn(() => done, 1_000, 1),
    ).resolves.toBe(true);
    expect(fills).toEqual([CREDENTIALS.username, CREDENTIALS.password]);
  });

  it('returns false when the budget expires before the flow finishes', async () => {
    const { page } = stubPage({ visible: false });
    await expect(
      new LoginPage(page).completeSignIn(() => false, 20, 1),
    ).resolves.toBe(false);
  });

  it('waits on the prompt field with the caller budget', async () => {
    let waited: unknown;
    const { page } = stubPage({ onWaitFor: (options) => (waited = options) });
    await new LoginPage(page).waitForPrompt(1_234);
    expect(waited).toEqual({ state: 'visible', timeout: 1_234 });
  });
});
