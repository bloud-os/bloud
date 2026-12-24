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

  /** Labels currently drawn on the home grid, in DOM order. */
  async tileLabels(): Promise<string[]> {
    return (await this.page.locator('.app-label').allInnerTexts())
      .map((t) => t.trim())
      .filter(Boolean);
  }

  /** The per-app waiting page Traefik serves while an app is down. */
  async openLoadingPage(app: string): Promise<void> {
    await this.page.goto(`/bloud-loading/${app}`);
    await this.page.locator('body').waitFor({ state: 'visible' });
  }

  /**
   * The modal dialog that is on screen, when one is open.
   *
   * The catalog and the install progress are dialogs. A closed modal can stay
   * in the DOM hidden, so every control inside one is scoped to the open
   * dialog, and only one dialog is open at a time.
   */
  get dialog(): Locator {
    return this.page.locator('dialog[open]');
  }

  /** Open the catalog through the home header Add menu, as a person does. */
  async openCatalogFromAddMenu(): Promise<void> {
    await this.addMenuButton.click();
    await this.addMenuAppItem.click();
    await this.catalogTitle.waitFor({ state: 'visible', timeout: 15_000 });
  }

  /** The home header Add button that opens the Add menu. */
  get addMenuButton(): Locator {
    return this.page.locator('.add-menu').getByRole('button', { name: /^Add$/ }).first();
  }

  /** The App entry in the Add menu, which opens the catalog. */
  get addMenuAppItem(): Locator {
    return this.page
      .locator('.add-menu-item')
      .filter({ has: this.page.locator('.add-menu-name', { hasText: /^App$/ }) });
  }

  /** The title of the open catalog dialog. */
  get catalogTitle(): Locator {
    return this.dialog.locator('#catalog-title');
  }

  /** The search field of the open catalog dialog. */
  get catalogSearch(): Locator {
    return this.dialog.locator('.search-input');
  }

  /** The card grid of the open catalog dialog. */
  get catalogGrid(): Locator {
    return this.dialog.locator('.apps-grid');
  }

  /** The close control of the open catalog dialog. */
  get catalogCloseButton(): Locator {
    return this.dialog.locator('.catalog-close button').first();
  }

  /** Type a query into the open catalog's search field. */
  async searchCatalog(query: string): Promise<void> {
    await this.catalogSearch.click();
    await this.catalogSearch.fill('');
    await this.catalogSearch.pressSequentially(query, { delay: 60 });
  }

  /** The catalog card for an app, scoped to the open catalog dialog. */
  catalogCard(label: string): Locator {
    return catalogCard(this.page, label, this.dialog);
  }

  /** The action button inside an app's catalog card. */
  catalogCardAction(label: string): Locator {
    return this.catalogCard(label).locator('.card-action');
  }

  /** The title of the app detail inside the open catalog dialog. */
  get catalogDetailTitle(): Locator {
    return this.dialog.locator('#app-detail-title');
  }

  /** Open one app's detail from the catalog list. */
  async openCatalogDetail(label: string): Promise<void> {
    await this.catalogCardAction(label).click();
    await this.catalogDetailTitle.waitFor({ state: 'visible', timeout: 10_000 });
  }

  /** The install brief on the open detail view: what the install will wire. */
  get catalogBrief(): Locator {
    return this.dialog.locator('.brief').first();
  }

  /** The Install button on the open detail view. */
  get installButton(): Locator {
    return this.dialog.locator('.detail-footer').getByRole('button', { name: /^Install$/ });
  }

  /** Click Install on the open detail view and wait for the catalog list. */
  async clickInstall(): Promise<void> {
    await this.installButton.click();
    await this.catalogGrid.waitFor({ state: 'visible', timeout: 10_000 });
  }

  /** True once the open catalog marks the app as installed. */
  async catalogCardIsInstalled(label: string): Promise<boolean> {
    return ((await this.catalogCard(label).getAttribute('class')) ?? '').includes('installed');
  }

  /** Wait until the open catalog marks the app as installed. */
  async waitForCatalogInstalled(label: string, timeoutMs = 30_000): Promise<void> {
    await waitFor(
      `the catalog card for ${label} to be marked installed`,
      () => this.catalogCardIsInstalled(label),
      timeoutMs,
    );
  }

  /** Close the open catalog and return to the dashboard behind it. */
  async closeCatalog(): Promise<void> {
    await this.catalogCloseButton.click();
    await this.catalogTitle
      .waitFor({ state: 'hidden', timeout: 10_000 })
      .catch(() => {});
    await this.page.locator('.app-slot').first().waitFor({ state: 'visible', timeout: 20_000 });
  }

  /** Click an installing tile and wait for its install timeline to open. */
  async openInstallProgress(label: string): Promise<void> {
    await this.tile(label).click();
    await this.installTimeline.waitFor({ state: 'visible', timeout: 15_000 });
  }

  /** The install timeline steps in the open install dialog. */
  get installTimeline(): Locator {
    return this.dialog.locator('.timeline');
  }

  /** Wait until every install step reports done. */
  async waitForInstallTimelineDone(timeoutMs = 60_000): Promise<void> {
    await this.page.waitForFunction(
      () => {
        const steps = [...document.querySelectorAll('dialog[open] .timeline .step')];
        return steps.length > 0 && steps.every((step) => step.classList.contains('done'));
      },
      null,
      { timeout: timeoutMs },
    );
  }

  /** Close the open install dialog. */
  async closeInstallModal(): Promise<void> {
    await this.installCloseButton.click();
    await this.installTimeline.waitFor({ state: 'hidden', timeout: 10_000 }).catch(() => {});
  }

  /** The close control of the open install dialog. */
  get installCloseButton(): Locator {
    return this.dialog.getByRole('button', { name: 'Close' }).first();
  }

  /** One link in the sidebar navigation, by its visible label. */
  sidebarLink(label: string): Locator {
    return this.page
      .getByRole('navigation', { name: 'Main navigation' })
      .getByRole('link', { name: label });
  }

  /** The developer graph node for an app, by its display name. */
  developerNode(label: string): Locator {
    return this.page.locator('.svelte-flow__node', { hasText: label }).first();
  }

  /** A control on the developer graph canvas, by its accessible name. */
  developerControl(name: string): Locator {
    return this.page.getByRole('button', { name });
  }

  /** The empty home screen, shown before the first app is installed. */
  get emptyState(): Locator {
    return this.page.locator('.empty-state');
  }

  /** Click one link in the sidebar navigation by its visible label. */
  async openSidebarLink(label: string): Promise<void> {
    await this.sidebarLink(label).click();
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
