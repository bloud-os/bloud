// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import { SettingsPage, type SettingsTab } from '@bloud/browser-harness';

// The tab labels, the `aria-current` marker, and which block sits on which tab
// are the dashboard's own DOM, so they live in `SettingsPage`. This file keeps
// the judgment.

/**
 * Settings is a tab bar over three routes, not one long scroll.
 *
 * The page used to stack every section in one column, so the setting you wanted
 * lived below the four you did not. Splitting it only helps if the tabs behave
 * like pages, so that is the property under test: each tab is its own URL, the
 * page says which one you are on, and each shows its own blocks and none of
 * another tab's.
 */
interface SettingsTabExpectation {
  label: string;
  tab: SettingsTab;
  url: RegExp;
  own: string;
  absent: string[];
}

const TABS: SettingsTabExpectation[] = [
  { label: 'General', tab: 'general', url: /\/settings$/, own: 'address', absent: ['users', 'ai'] },
  { label: 'Users', tab: 'users', url: /\/settings\/users$/, own: 'users', absent: ['address', 'ai'] },
  { label: 'AI', tab: 'ai', url: /\/settings\/ai$/, own: 'ai', absent: ['address', 'users'] },
];

test.describe('settings tabs (Settings)', () => {
  test('each tab is its own route and paints only its own blocks', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);

    for (const entry of TABS) {
      await settings.open(entry.tab);

      await expect(page).toHaveURL(entry.url);
      await expect(settings.activeTab).toHaveText(entry.label);
      await expect(settings.section(entry.own).root).toBeVisible({ timeout: 15_000 });
      for (const other of entry.absent) {
        await expect(settings.section(other).root).toHaveCount(0);
      }

      // The bar is the only way between tabs, so it has to survive the trip.
      for (const tab of TABS) {
        await expect(settings.tab(tab.label)).toBeVisible();
      }
    }
  });

  test('clicking a tab navigates, and the back button returns to the tab before', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();
    await expect(settings.activeTab).toHaveText('General');

    await settings.openTab('AI');
    await expect(page).toHaveURL(/\/settings\/ai$/);
    await expect(settings.ai.root).toBeVisible();

    // A tab is a route, so history is the browser's, not a flag the page keeps.
    await page.goBack();
    await expect(page).toHaveURL(/\/settings$/);
    await expect(settings.activeTab).toHaveText('General');
    await expect(settings.address.root).toBeVisible();
  });
});
