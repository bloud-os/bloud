// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import { SettingsPage } from '@bloud/browser-harness';

// The picker's DOM (a combobox that shares its label with its own listbox, and a
// searchable list) lives in `SettingsPage`. This file keeps the decisions.

/**
 * The Settings -> Time zone round trip.
 *
 * The zone is the one setting that reaches every container, and it is only real
 * once the containers are recreated: a container's environment is fixed when the
 * runtime creates it. The failure this guards is the quiet one. The value gets
 * stored, the form agrees with itself, and every app keeps running on UTC.
 *
 * So the write test re-saves the zone that is already in force. The orchestrator
 * refuses a change that would change nothing, so this costs no restart, and it
 * still proves the request carries the zone the control shows. A save that
 * dropped the value on the way through reads back as a different zone and fails.
 *
 * The gating test never saves. A real zone change recreates every container on
 * the instance, which is not something a spec should do to a shared runtime to
 * check a checkbox.
 */

test.describe('time zone round trip (Settings -> Time zone)', () => {
  test('the field shows the live zone', async ({ authenticatedPage: page, api }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.zoneField).toBeVisible({ timeout: 15_000 });

    const live = await api.getTimezone();
    await expect(settings.zoneField).toHaveValue(live.zone);
  });

  // The search is the reason the control exists: a browser offers about 400
  // zones, and a city name is what an operator knows. Typing a city has to bring
  // the zone up and choosing it has to put that zone in the field.
  test('typing a city finds the zone and choosing it fills the field', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.zoneField).toBeVisible({ timeout: 15_000 });

    expect(await settings.searchZones('tokyo')).toContain('Asia/Tokyo');
    await settings.chooseZone('Asia/Tokyo');
    await expect(settings.zoneField).toHaveValue('Asia/Tokyo');
  });

  test('the stored zone survives a save that changes nothing', async ({
    authenticatedPage: page,
    api,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();
    await expect(settings.zoneField).toBeVisible({ timeout: 15_000 });

    // The form cannot submit an unchanged zone: Save stays disabled until the
    // selection differs. This is the API-level round trip, and it is what shows
    // the intent path applies a zone instead of dropping it, including the empty
    // zone a fresh instance carries.
    const before = await api.getTimezone();
    const after = await api.saveTimezoneAndWait(before.zone);
    expect(after.zone, 'saving the same zone changed it').toBe(before.zone);
  });

  test('a changed zone cannot be saved until the restart is acknowledged', async ({
    authenticatedPage: page,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();

    await expect(settings.zoneField).toBeVisible({ timeout: 15_000 });
    const timezone = settings.timezone;
    await expect(timezone.save).toBeDisabled();

    const before = await settings.zoneField.inputValue();
    // A zone every browser lists and the instance is certainly not on.
    const other = before === 'Asia/Tokyo' ? 'Europe/London' : 'Asia/Tokyo';
    await settings.chooseZone(other);

    // The change is dirty, and dirty is not enough: the warning names what the
    // save does, and Save stays gated until the operator agrees to it.
    await expect(timezone.restartWarning).toContainText(/recreates every container it manages/);
    await expect(timezone.save).toBeDisabled();

    await timezone.acknowledgeRestart();
    await expect(timezone.save).toBeEnabled();

    // Withdrawing the agreement gates Save again. An operator who agreed to
    // restart on one choice has not agreed to the next one.
    await timezone.withdrawRestart();
    await expect(timezone.save).toBeDisabled();

    // Leave the page with the stored zone selected, so a later spec in the same
    // run reads the value it expects.
    await settings.chooseZone(before);
    await expect(timezone.save).toBeDisabled();
  });

  test('a form that matches the stored zone shows no restart warning', async ({
    authenticatedPage: page,
    api,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open();
    await expect(settings.zoneField).toBeVisible({ timeout: 15_000 });

    // The warning is about a change that has not been made. On a clean form it
    // is noise, and noise here trains the operator to click through it.
    await expect(settings.timezone.restartWarning).toHaveCount(0);

    // One Save for this section, and the field carries the stored value rather
    // than the browser's guess at it.
    await expect(settings.timezone.save).toHaveCount(1);
    const live = await api.getTimezone();
    await expect(settings.zoneField).toHaveValue(live.zone);
  });
});
