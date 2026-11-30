// SPDX-License-Identifier: AGPL-3.0-only
import type { Locator } from '@playwright/test';
import { PageObject } from './base';

/**
 * One settings form: its own fields, its own Save, its own consent gate.
 *
 * Each Settings tab holds its blocks, and every one of them repeats
 * the same shape: a Save button, a restart callout that only appears once the
 * form is dirty, and the checkbox that unlocks Save. That shape is what three
 * specs used to each re-derive by hand.
 *
 * The section returns locators and performs actions. It does not assert, so a
 * caller keeps `expect` and its failure message, and the same section reads the
 * same way from a gate spec and from an agent check.
 */
export class SettingsSection {
  constructor(
    readonly root: Locator,
    readonly name: string,
  ) {}

  /** The Save control. Anchored so "Save" does not match a longer label. */
  get save(): Locator {
    return this.root.getByRole('button', { name: /^Save$/ });
  }

  /** The control that clears the setting, present only while one is stored. */
  get remove(): Locator {
    return this.root.getByRole('button', { name: /^Remove$/ });
  }

  /**
   * The warning a dirty form raises before Save unlocks.
   *
   * Scoped to the callout rather than to any matching text on the page, so an
   * assertion about the warning cannot be satisfied by the section's own
   * description prose.
   */
  get restartWarning(): Locator {
    return this.root.locator('.callout');
  }

  /** The consent checkbox inside the callout. It is what unlocks Save. */
  get acknowledge(): Locator {
    return this.root.getByRole('checkbox');
  }

  /** A field by the `id` the markup writes, for example `transcription-key`. */
  field(id: string): Locator {
    return this.root.locator(`#${id}`);
  }

  /** A field by its accessible label. */
  labelled(label: string): Locator {
    return this.root.getByLabel(label);
  }

  /** True when Save is greyed out: the form is clean, empty, or unacknowledged. */
  async saveIsDisabled(): Promise<boolean> {
    return this.save.first().isDisabled();
  }

  async clickSave(): Promise<void> {
    await this.save.first().click();
  }

  async clickRemove(): Promise<void> {
    await this.remove.first().click();
  }

  async acknowledgeRestart(): Promise<void> {
    await this.acknowledge.first().check();
  }

  async withdrawRestart(): Promise<void> {
    await this.acknowledge.first().uncheck();
  }

  /** True when the restart callout is on screen. */
  async restartWarningIsShown(): Promise<boolean> {
    return this.restartWarning.first().isVisible();
  }
}

/**
 * One row of the endpoint pool: the endpoint's name, its address, and its buttons.
 */
export class EndpointRow {
  constructor(
    readonly root: Locator,
    readonly id: string,
  ) {}

  get edit(): Locator {
    return this.root.getByRole('button', { name: 'Edit' });
  }

  get remove(): Locator {
    return this.root.getByRole('button', { name: 'Remove' });
  }

  /** The address as the page shows it, so a test can read what was stored. */
  get address(): Locator {
    return this.root.locator('code');
  }

  /** The model count, or the discovery failure the page reports in its place. */
  get status(): Locator {
    return this.root.locator('.status');
  }
}

/**
 * The form that adds or edits one endpoint.
 *
 * Discovery runs on the server as part of the save, so the form has no test or
 * list-models control to wait on: the save is the whole interaction.
 */
export class EndpointForm {
  constructor(readonly root: Locator) {}

  get name(): Locator {
    return this.root.getByLabel('Name');
  }

  get baseUrl(): Locator {
    return this.root.getByLabel('Address');
  }

  get apiKey(): Locator {
    return this.root.getByLabel('API key');
  }

  get submit(): Locator {
    return this.root.getByRole('button', { name: /^(Add|Save)$/ });
  }

  get cancel(): Locator {
    return this.root.getByRole('button', { name: 'Cancel' });
  }

  async create(name: string, baseUrl: string, apiKey = ''): Promise<void> {
    await this.name.fill(name);
    await this.baseUrl.fill(baseUrl);
    if (apiKey) await this.apiKey.fill(apiKey);
    await this.submit.click();
  }
}

/**
 * One capability row: the endpoint it points at, and the model it uses.
 *
 * Both controls are selects and both save on change, so a test sets one and then
 * reads the row back rather than hunting for a Save button that does not exist.
 */
export class CapabilityRow {
  constructor(
    readonly root: Locator,
    readonly contract: string,
  ) {}

  get endpoint(): Locator {
    return this.root.locator(`#endpoint-${this.contract}`);
  }

  get model(): Locator {
    return this.root.locator(`#model-${this.contract}`);
  }

  /** The line naming who downstream this row reaches. */
  get served(): Locator {
    return this.root.locator('.served');
  }

  async chooseEndpoint(id: string): Promise<void> {
    await this.endpoint.selectOption(id);
  }

  async chooseModel(model: string): Promise<void> {
    await this.model.selectOption(model);
  }

  /** The endpoint id the row holds, '' when the row reads "Not used". */
  async selectedEndpoint(): Promise<string> {
    return this.endpoint.inputValue();
  }

  async selectedModel(): Promise<string> {
    return this.model.inputValue();
  }
}

/**
 * The Settings subpages, by the short name a caller uses.
 *
 * Settings is a tab bar over one route per tab, so a caller names the tab it
 * needs and the page object owns the URL that reaches it.
 */
export const SETTINGS_TABS = {
  general: '/settings',
  users: '/settings/users',
  ai: '/settings/ai',
} as const;

/** The names `SettingsPage.open()` takes. */
export type SettingsTab = keyof typeof SETTINGS_TABS;

/**
 * Settings, seen from a browser.
 *
 * The page is a tab bar over three subpages, and each one holds its blocks.
 * Every block is a `SettingsSection`, so a caller reaches a field without
 * knowing that the address block carries the class `address-section` or that an
 * endpoint block is marked with `data-contract`. Those are the dashboard's own
 * DOM, and this is the one place that has to know it.
 *
 * A section is only on the page while its own tab is open, so `open()` names the
 * tab: `settings.open('ai')` then `settings.endpoint('transcription')`.
 */
export class SettingsPage extends PageObject {
  /** Open one Settings tab and wait for the tab bar to render. */
  async open(tab: SettingsTab = 'general'): Promise<void> {
    await this.page.goto(SETTINGS_TABS[tab]);
    await this.page.waitForLoadState('domcontentloaded');
    try {
      await this.tabs.waitFor({ state: 'visible', timeout: 15_000 });
    } catch {
      throw new Error(
        `the Settings page rendered no tab bar at ${this.page.url()}. ` +
          'Only an administrator sees them, and a session that is not an admin is redirected away.',
      );
    }
  }

  /** The tab bar itself. */
  get tabs(): Locator {
    return this.page.getByRole('navigation', { name: 'Settings sections' });
  }

  /** One tab by the label it shows. */
  tab(label: string): Locator {
    return this.tabs.getByRole('link', { name: label, exact: true });
  }

  /** The tab the page marks as current. */
  get activeTab(): Locator {
    return this.tabs.locator('[aria-current="page"]');
  }

  /** Switch tabs by clicking the label a person reads. */
  async openTab(label: string): Promise<void> {
    await this.tab(label).click();
    await this.tabs.waitFor({ state: 'visible', timeout: 15_000 });
  }

  /** A block by the short name the page uses in its own class, e.g. `address`. */
  section(name: string): SettingsSection {
    return new SettingsSection(this.page.locator(`.${name}-section`), name);
  }

  get address(): SettingsSection {
    return this.section('address');
  }

  get timezone(): SettingsSection {
    return this.section('timezone');
  }

  get ai(): SettingsSection {
    return this.section('ai');
  }

  get users(): SettingsSection {
    return this.section('users');
  }

  /** The endpoint pool list. */
  get endpoints(): Locator {
    return this.page.locator('[data-ai-endpoints]');
  }

  /** The add form, present only while it is open. */
  get endpointForm(): EndpointForm {
    return new EndpointForm(this.endpoints.locator('form'));
  }

  /** The control that opens the add form. */
  get addEndpoint(): Locator {
    return this.endpoints.getByRole('button', { name: 'Add endpoint' });
  }

  /** One endpoint row by the id the page writes into `data-endpoint`. */
  endpoint(id: string): EndpointRow {
    return new EndpointRow(this.page.locator(`[data-endpoint="${id}"]`), id);
  }

  /** The endpoint ids the pool lists, in page order. */
  async endpointIds(): Promise<string[]> {
    return this.endpoints
      .locator('[data-endpoint]')
      .evaluateAll((rows) => rows.map((row) => row.getAttribute('data-endpoint') ?? ''));
  }

  /** One capability row by its contract name, for example `transcription`. */
  capability(contract: string): CapabilityRow {
    return new CapabilityRow(this.page.locator(`[data-capability="${contract}"]`), contract);
  }

  /**
   * The single address field: scheme, host, and port in one string.
   */
  get addressInput(): Locator {
    return this.page.getByLabel('Public address');
  }

  /**
   * The searchable zone field.
   *
   * The listbox shares the label "Time zone", so this names the combobox role
   * rather than a bare label lookup, which matches two elements.
   */
  get zoneField(): Locator {
    return this.timezone.root.getByRole('combobox', { name: 'Time zone' });
  }

  /**
   * Type a query into the zone field and return the options it offers.
   *
   * The list is what a search test asserts against, so the caller decides what
   * a good answer looks like.
   */
  async searchZones(query: string): Promise<string[]> {
    const field = this.zoneField;
    await field.click();
    await field.fill(query);
    return (await this.timezone.root.getByRole('option').allInnerTexts())
      .map((zone) => zone.trim())
      .filter(Boolean);
  }

  /**
   * Choose a zone through the searchable field: type to filter, then pick the row.
   *
   * An empty zone is the "No zone" row, which leads the list while the field is
   * empty and disappears once a query is typed. The caller asserts the field
   * holds what it asked for; this only performs the choice.
   */
  async chooseZone(zone: string): Promise<void> {
    const field = this.zoneField;
    await field.click();
    if (!zone) {
      await field.fill('');
      await this.timezone.root.getByRole('option', { name: /No zone/ }).click();
      return;
    }
    await field.fill(zone);
    await this.timezone.root.getByRole('option', { name: zone, exact: true }).click();
  }
}
