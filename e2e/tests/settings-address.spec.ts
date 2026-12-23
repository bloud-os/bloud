// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import { SettingsPage } from '@bloud/browser-harness';

// The section classes and the field labels are the dashboard's own DOM, so they
// live in `SettingsPage`. This file keeps the judgment, not the selectors.

/**
 * The Settings -> Address round trip.
 *
 * The address is one field: scheme, host, and the port the proxy is dialed on,
 * all in the string the operator types. The bug this guards is the one the old
 * multi-host UI shipped with: the save carried the hostname but not the scheme,
 * so saving an https host wrote it back as http. Every derived URL (issuer,
 * redirect URIs, launch URLs) followed it off a TLS terminator, and the UI
 * still looked correct afterwards, so the only symptom was a login that stopped
 * working.
 *
 * The assertion is therefore not "the control exists" but "the value survives a
 * save", read back from the API rather than from the widget.
 */

test.describe('address round trip (Settings -> Address)', () => {
  test('the field is populated with the live address', async ({
    authenticatedPage: page,
    api,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.addressInput).toBeVisible({ timeout: 15_000 });

    const live = await api.getPublicURL();
    await expect(settings.addressInput).toHaveValue(live.url);
  });

  test('saving keeps the scheme and port; they do not silently revert', async ({
    authenticatedPage: page,
    api,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.addressInput).toBeVisible({ timeout: 15_000 });

    const before = await api.getPublicURL();
    expect(before.url).toMatch(/^https?:\/\/[^/]+$/);

    // A case-only change is dirty in the form and canonical in the API, so this
    // is a real save that changes no origin: the UI sends the string it holds,
    // and the parser renders the same origin back. If the request dropped the
    // scheme or the port, the value read back disagrees with what was
    // submitted. Nothing is re-provisioned, because the stored origin did not
    // change.
    const address = settings.address;
    await settings.addressInput.fill(before.url.toUpperCase());
    await address.acknowledgeRestart();
    await expect(address.save).toBeEnabled({ timeout: 5_000 });
    await address.clickSave();

    const after = await api.savePublicURLAndWait(before.url);
    expect(after.url, 'saving changed the stored address').toBe(before.url);
  });

  test('the address field is the only address control on the page', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    const address = settings.address;
    await expect(address.root).toBeVisible({ timeout: 15_000 });

    // One input, one copy control, and one save button: no host list, no
    // primary radio, no scheme select, and no read-only alias line. The setting
    // is a single URL, and the built-in local aliases are not surfaced as
    // anything to look at or touch. Their reachability is covered by the
    // hostset unit tests, which assert AllBaseURLs still registers localhost
    // and bloud.local.
    await expect(address.root.locator('input')).toHaveCount(1);
    await expect(address.root.locator('select')).toHaveCount(0);
    await expect(address.root.locator('button')).toHaveCount(2);
  });

  test('copying the address writes the shown value and announces it', async ({
    authenticatedPage: page,
    context,
  }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write']);
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.addressInput).toBeVisible({ timeout: 15_000 });
    const shown = await settings.addressInput.inputValue();
    const copy = settings.address.root.getByRole('button', { name: 'Copy address' });
    await expect(copy).toBeVisible();

    await copy.focus();
    await expect(copy).toBeFocused();
    await copy.click();

    await expect(settings.address.root.getByRole('status')).toHaveText(
      'Public address copied to the clipboard.'
    );
    await expect.poll(() => page.evaluate(() => navigator.clipboard.readText())).toBe(shown);
  });

  test('the save button is disabled until the field actually changes', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.addressInput).toBeVisible({ timeout: 15_000 });
    const original = await settings.addressInput.inputValue();

    const address = settings.address;
    await expect(address.save).toBeDisabled();

    // A changed address restarts every app, so it is gated the same way the
    // time zone is: the warning appears, and Save waits for the operator to
    // accept it.
    await settings.addressInput.fill('https://changed.example.test');
    await expect(address.restartWarning).toContainText('This restarts your apps');
    await expect(address.save).toBeDisabled();

    await address.acknowledgeRestart();
    await expect(address.save).toBeEnabled();

    // Back to the stored value and the change is gone: dirty tracking compares
    // against what is saved, not against whether the field was ever touched.
    // The warning goes with it, and a checked box is not consent for nothing.
    await settings.addressInput.fill(original);
    await expect(address.restartWarning).toHaveCount(0);
    await expect(address.save).toBeDisabled();
  });

  test('an empty field cannot be submitted', async ({ authenticatedPage: page }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.addressInput).toBeVisible({ timeout: 15_000 });

    await settings.addressInput.fill('   ');
    await expect(settings.address.save).toBeDisabled();
  });
});
