// SPDX-License-Identifier: AGPL-3.0-only
import { test, expect } from '../lib/fixtures';
import { SettingsPage, api } from '@bloud/browser-harness';

// The `data-endpoint` and `data-capability` markers are the dashboard's DOM, so
// they live in `SettingsPage`. A spec names an endpoint by its id and a row by
// its contract, and never reaches for a class.

/**
 * The AI endpoint pool, end to end.
 *
 * The pool is one list of OpenAI-compatible servers and four rows that point at
 * it. The assertions read the store through the API rather than the page, because
 * a save that rewrote what the operator typed still shows what was typed.
 *
 * Discovery runs on the server as part of the save, so there is no "list models"
 * round trip left to test. What replaced it is the failure path: an endpoint
 * nobody can reach still saves, and the page says why its model list is empty.
 */

/** Loopback port 1 answers nothing, so discovery fails the same way every run. */
const UNREACHABLE = 'http://127.0.0.1:1/v1';

test.describe('framework: ai endpoint pool (Settings -> AI)', () => {
  test('the tab loads and lists the pool the API holds', async ({
    authenticatedPage: page,
    api: apiLib,
  }) => {
    const settings = new SettingsPage(page);
    await settings.open('ai');

    await expect(settings.endpoints).toBeVisible({ timeout: 15_000 });

    const live = await apiLib.getAISettings();
    expect(await settings.endpointIds()).toEqual(live.endpoints.map((e) => e.id));
  });

  test('an unreachable endpoint still saves, and the page says why it found nothing', async ({
    authenticatedPage: page,
    api: apiLib,
  }) => {
    const settings = new SettingsPage(page);
    const before = await apiLib.getAISettings();
    try {
      await settings.open('ai');
      await settings.addEndpoint.click();
      await settings.endpointForm.create('E2E Unreachable', UNREACHABLE, 'sk-e2e-pool-key');

      // The save is the whole interaction: the server discovers on the way in, so
      // the row is on screen with its verdict, not waiting on a second button.
      const ids = await settings.endpointIds();
      expect(ids.length, 'the added endpoint never appeared').toBe(before.endpoints.length + 1);

      const row = settings.endpoint(ids[ids.length - 1]);
      await expect(row.status).toContainText('could not reach');
      await expect(row.address).toHaveText(UNREACHABLE);

      // The credential is reported as present and never handed back.
      const stored = (await apiLib.getAISettings()).endpoints.find((e) => e.id === row.id);
      expect(stored?.hasApiKey, 'the key was not stored').toBe(true);
      expect(JSON.stringify(await apiLib.getAISettings())).not.toContain('sk-e2e-pool-key');
    } finally {
      await restore(apiLib, before);
    }
  });

  test('a capability row follows the pool, and a removal clears it', async ({
    authenticatedPage: page,
    api: apiLib,
  }) => {
    const settings = new SettingsPage(page);
    const before = await apiLib.getAISettings();
    try {
      const added = await apiLib.addAIEndpoint({ name: 'E2E Chat', baseUrl: UNREACHABLE });
      await settings.open('ai');
      await expect(settings.endpoint(added.id).root).toBeVisible({ timeout: 15_000 });

      // Transcription keeps this spec off the derived Hermes install that an
      // inference selection starts, because that install pulls a large image.
      const transcription = settings.capability('transcription');
      await transcription.chooseEndpoint(added.id);
      await expect(transcription.endpoint).toHaveValue(added.id);

      // The endpoint reported no models, so the row offers a typed field. A
      // server that does not implement /models is still usable this way.
      await transcription.model.fill('e2e-model');
      await transcription.model.blur();
      await expect
        .poll(async () => (await apiLib.getAISettings()).capabilities.transcription?.model, {
          timeout: 60_000,
        })
        .toBe('e2e-model');

      await settings.page.reload();
      await settings.open('ai');
      expect(await settings.capability('transcription').selectedEndpoint()).toBe(added.id);
      expect(await settings.capability('transcription').selectedModel()).toBe('e2e-model');

      await settings.endpoint(added.id).remove.click();
      await expect
        .poll(
          async () =>
            (await apiLib.getAISettings()).capabilities.transcription?.endpointId ?? '',
          { timeout: 60_000 },
        )
        .toBe('');
      await expect(settings.capability('transcription').endpoint).toHaveValue('');
    } finally {
      await restore(apiLib, before);
    }
  });

  test('editing an endpoint keeps the row that points at it', async ({
    authenticatedPage: page,
    api: apiLib,
  }) => {
    const settings = new SettingsPage(page);
    const before = await apiLib.getAISettings();
    try {
      const added = await apiLib.addAIEndpoint({ name: 'E2E Renamed', baseUrl: UNREACHABLE });
      await apiLib.setAICapability('embeddings', { endpointId: added.id, model: 'm1' });

      await settings.open('ai');
      await expect(settings.endpoint(added.id).root).toBeVisible({ timeout: 15_000 });
      await settings.endpoint(added.id).edit.click();
      await settings.endpointForm.name.fill('E2E Renamed Twice');
      await settings.endpointForm.submit.click();

      await expect
        .poll(async () => (await apiLib.getAISettings()).endpoints.find((e) => e.id === added.id)?.name, {
          timeout: 60_000,
        })
        .toBe('E2E Renamed Twice');

      // The id is what the row holds, so a rename cannot orphan it.
      const stored = (await apiLib.getAISettings()).capabilities.embeddings;
      expect(stored?.endpointId, 'a rename dropped the row that pointed here').toBe(added.id);
      expect(stored?.model).toBe('m1');
    } finally {
      await restore(apiLib, before);
    }
  });
});

/**
 * Puts the pool back the way the suite found it.
 *
 * The e2e run is one worker over a shared instance, and the pool is
 * instance-wide state: a spec that leaves a dead endpoint behind hands the next
 * run an app configured against a host that does not exist.
 */
async function restore(apiLib: typeof api, before: api.AISettings): Promise<void> {
  const live = await apiLib.getAISettings();
  for (const endpoint of live.endpoints) {
    if (!before.endpoints.some((e) => e.id === endpoint.id)) {
      await apiLib.deleteAIEndpoint(endpoint.id);
    }
  }
  for (const [capability, selection] of Object.entries(before.capabilities)) {
    const current = live.capabilities[capability]?.endpointId ?? '';
    if (current !== (selection.endpointId ?? '')) {
      await apiLib.setAICapability(capability, {
        endpointId: selection.endpointId ?? '',
        model: selection.model ?? '',
      });
    }
  }
}
