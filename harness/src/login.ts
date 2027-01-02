// SPDX-License-Identifier: AGPL-3.0-only
import type { Page } from '@playwright/test';
import { CREDENTIALS } from './config';
import { LOGIN_SELECTORS } from './login-selectors.js';

/**
 * Page Object Model for the Authentik login flow.
 * Handles the identifier-first login (username → password).
 */
/**
 * What the sign-in page actually painted, as the browser computed it.
 *
 * A stylesheet can say one thing and a page can serve another. That is the
 * failure this exists to catch: a page that keeps its light palette when the
 * visitor asked for dark. Nothing errors, so the only way to see it is to read
 * the colors back off the running page.
 */
export interface Palette {
  theme: string | null;
  canvas: string;
  card: string;
  text: string;
  button: string;
  buttonText: string;
}

export class LoginPage {
  constructor(private page: Page) {}

  get usernameField() {
    return this.page.locator(LOGIN_SELECTORS.username);
  }

  get passwordField() {
    return this.page.locator(LOGIN_SELECTORS.password);
  }

  get loginButton() {
    return this.page.getByRole('button', { name: LOGIN_SELECTORS.loginButton });
  }

  get continueButton() {
    return this.page.getByRole('button', { name: LOGIN_SELECTORS.continueButton });
  }

  /**
   * The card Authentik paints around the sign-in form.
   *
   * It sits inside a shadow root, so a `document.querySelector` from the page
   * misses it and a Playwright locator does not.
   */
  get card() {
    return this.page.locator('.pf-c-login__main').first();
  }

  /**
   * The color scheme the page resolved for itself, or null when it recorded none.
   *
   * Authentik writes its answer on the document element. A page can resolve one
   * scheme and paint another, so this is read next to the painted colors rather
   * than instead of them.
   */
  async theme(): Promise<string | null> {
    return this.page.evaluate(() => document.documentElement.dataset.theme ?? null);
  }

  /**
   * What the page actually painted, as the browser computed it.
   *
   * A stylesheet can say one thing and a page can serve another, and that is the
   * failure this exists to catch: a sign-in page that keeps its light palette when
   * the visitor asked for dark. Nothing errors, so the only way to see it is to
   * read the colors back off the running page.
   */
  async palette(): Promise<Palette> {
    await this.card.waitFor({ state: 'visible', timeout: 30_000 });
    return {
      theme: await this.theme(),
      canvas: await this.page.evaluate(() => getComputedStyle(document.body).backgroundColor),
      card: await this.card.evaluate((el) => getComputedStyle(el).backgroundColor),
      text: await this.card.evaluate((el) => getComputedStyle(el).color),
      button: await this.submit.evaluate((el) => getComputedStyle(el).backgroundColor),
      buttonText: await this.submit.evaluate((el) => getComputedStyle(el).color),
    };
  }

  /**
   * The flow's submit button.
   *
   * It sits in a deeper shadow root than the card, so a stylesheet rule cannot
   * reach it and only an inherited custom property can. That is where a flipped
   * fill with an unflipped label hides.
   */
  get submit() {
    return this.page.locator('.pf-c-form .pf-c-button.pf-m-primary').first();
  }

  async isVisible(): Promise<boolean> {
    return this.usernameField
      .isVisible({ timeout: 5_000 })
      .catch(() => false);
  }

  /** Wait for the identity provider's prompt to render. */
  async waitForPrompt(timeoutMs = 30_000): Promise<void> {
    await this.usernameField.waitFor({ state: 'visible', timeout: timeoutMs });
  }

  /**
   * Complete the prompt while a caller polls for the end of the flow.
   *
   * The flow hops through pages that re-render after document load, so
   * checking once is unreliable. `done` names the end state; it is checked
   * before the login form, so a completed flow does not sign in again.
   * Returns true when `done` became true, false when the budget expired.
   */
  async completeSignIn(
    done: () => boolean | Promise<boolean>,
    timeoutMs: number,
    intervalMs = 500,
  ): Promise<boolean> {
    const deadline = Date.now() + timeoutMs;
    for (;;) {
      if (await Promise.resolve(done()).catch(() => false)) return true;
      if (Date.now() > deadline) return false;
      if (await this.isVisible()) {
        await this.login();
        continue;
      }
      await this.page.waitForTimeout(intervalMs);
    }
  }

  async login(
    username = CREDENTIALS.username,
    password = CREDENTIALS.password,
  ): Promise<void> {
    await this.usernameField.click();
    await this.usernameField.fill(username);
    await this.loginButton.click();

    await this.passwordField.waitFor({ state: 'visible', timeout: 10_000 });
    await this.passwordField.click();
    await this.passwordField.fill(password);
    await this.continueButton.click();
  }

  /** If the login page is showing, complete it. Otherwise no-op. */
  async loginIfNeeded(
    username = CREDENTIALS.username,
    password = CREDENTIALS.password,
  ): Promise<void> {
    if (await this.isVisible()) {
      await this.login(username, password);
    }
  }
}
