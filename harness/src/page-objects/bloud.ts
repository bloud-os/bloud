// SPDX-License-Identifier: AGPL-3.0-only
import type { Locator, Page } from '@playwright/test';
import { PageObject } from './base';
import {
  assertInstalledInCatalog,
  assertRunningTile,
  catalogCard,
  homeTile,
  openAppFromHome,
} from '../dashboard';
import { ensureSignedIn } from '../auth';
import { waitFor } from '../wait';

/**
 * The Bloud dashboard itself: sign-in, catalog grid, home grid.
 *
 * The locators live in `../dashboard` rather than being restated here, because
 * that module already carries the hard-won scoping rules (a display name is
 * not a unique key, and a card's text includes its description). This class is
 * the object-shaped surface over them, not a second copy.
 */
export class BloudPage extends PageObject {
  /** Complete Authentik SSO on the Bloud origin. No-ops when already signed in. */
  async signIn(): Promise<void> {
    await ensureSignedIn(this.page);
  }

  async openCatalog(): Promise<void> {
    await this.page.goto('/catalog');
  }

  async openHome(): Promise<void> {
    await this.page.goto('/');
  }

  card(label: string): Locator {
    return catalogCard(this.page, label);
  }

  tile(label: string): Locator {
    return homeTile(this.page, label);
  }

  async assertInstalled(label: string): Promise<void> {
    await this.openCatalog();
    await assertInstalledInCatalog(this.page, label);
  }

  async assertRunningTile(label: string): Promise<void> {
    await this.openHome();
    await assertRunningTile(this.page, label);
  }

  /** True once the catalog card marks the app as installed. */
  async catalogCardIsInstalled(label: string): Promise<boolean> {
    return (await this.card(label).locator('.badge', { hasText: /^Installed$/ }).count()) > 0;
  }

  /** Wait until the catalog card marks the app as installed. */
  async waitForCatalogInstalled(label: string, timeoutMs = 30_000): Promise<void> {
    await waitFor(
      `the catalog card for ${label} to be marked installed`,
      () => this.catalogCardIsInstalled(label),
      timeoutMs,
    );
  }

  /** Labels currently drawn on the home grid, in DOM order. */
  async tileLabels(): Promise<string[]> {
    return (await this.page.locator('.app-tile .tname').allInnerTexts())
      .map((t) => t.trim())
      .filter((label) => label && label !== 'Add app');
  }

  /** The per-app waiting page Traefik serves while an app is down. */
  async openLoadingPage(app: string): Promise<void> {
    await this.page.goto(`/bloud-loading/${app}`);
    await this.page.locator('body').waitFor({ state: 'visible' });
  }

  /** One link in the primary navigation, by its visible label. */
  navLink(label: string): Locator {
    return this.page
      .getByRole('navigation', { name: 'Main' })
      .getByRole('link', { name: label });
  }

  /** Click one link in the primary navigation by its visible label. */
  async openNavLink(label: string): Promise<void> {
    await this.navLink(label).click();
  }

  /** The developer graph node for an app, by its display name. */
  developerNode(label: string): Locator {
    return this.page.locator('.svelte-flow__node', { hasText: label }).first();
  }

  /** A control on the developer graph canvas, by its accessible name. */
  developerControl(name: string): Locator {
    return this.page.getByRole('button', { name });
  }

  /**
   * Open an installed app from its home tile and return the popup page.
   *
   * The tile opens a new tab, so the returned page is what the app answers on.
   */
  async openApp(label: string): Promise<Page> {
    return openAppFromHome(this.page, label);
  }
}
