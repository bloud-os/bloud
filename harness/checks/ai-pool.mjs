// SPDX-License-Identifier: AGPL-3.0-only
//
// The AI endpoint pool, driven through the dashboard.
//
//   node harness/bin/browser.mjs run ai-pool
//
// This walks the loop a person performs: add a server, read what the page found,
// point a capability at it, then remove it and watch the row fall back to
// "Not used".
//
// The endpoint is unreachable on purpose: a save that cannot reach a server still
// stores it and records why the model list is empty.

export const name = 'ai endpoint pool';
export const description =
  'add an endpoint, point a capability at it, remove it, and prove the row follows';
export const options = { open: false, timeoutMs: 5 * 60_000 };

/** Loopback port 1 answers nothing, so discovery fails the same way every run. */
const UNREACHABLE = 'http://127.0.0.1:1/v1';

export default async function ({ api, check, open, settings, note }) {
  await open('settings-ai');

  const before = await api.getAISettings();
  for (const id of before.endpoints.map((e) => e.id)) {
    await api.deleteAIEndpoint(id);
  }

  check.eq(
    (await api.getAISettings()).endpoints.length,
    0,
    'the pool starts empty so the check owns what it adds',
  );

  const added = await api.addAIEndpoint({ name: 'Harness', baseUrl: UNREACHABLE });
  note(`added endpoint ${added.id} pointing at ${UNREACHABLE}`);

  await settings.page.reload();
  await settings.open('ai');
  check.ok(
    (await settings.endpointIds()).includes(added.id),
    'the dashboard lists the endpoint the API stored',
  );
  const row = settings.endpoint(added.id);
  check.ok(
    (await row.status.textContent())?.includes('could not reach'),
    'the row says discovery failed instead of showing an empty list as a success',
  );

  // Transcription keeps this check off the derived install that an inference
  // selection starts, which pulls a large image.
  const transcription = settings.capability('transcription');
  await transcription.chooseEndpoint(added.id);
  check.eq(
    await transcription.selectedEndpoint(),
    added.id,
    'the transcription row holds the endpoint the operator chose',
  );

  const stored = (await api.getAISettings()).capabilities.transcription;
  check.eq(stored?.endpointId, added.id, 'the choice reached the store, not just the page');

  await settings.page.reload();
  await settings.open('ai');
  check.eq(
    await settings.capability('transcription').selectedEndpoint(),
    added.id,
    'the choice survives a reload, so it was written and not just painted',
  );

  await settings.endpoint(added.id).remove.click();
  await settings.page.waitForFunction(() => !document.querySelector('[data-endpoint]'));

  const after = await api.getAISettings();
  check.eq(after.endpoints.length, 0, 'removing the endpoint empties the pool');
  check.ok(
    !after.capabilities.transcription?.endpointId,
    'removing the endpoint clears the transcription row that pointed at it',
  );
  check.eq(
    await settings.capability('transcription').selectedEndpoint(),
    '',
    'the transcription row reads "Not used" once nothing fills it',
  );

  const health = await api.getHealth();
  check.eq(health.status, 'ok', 'the instance still reports health after the pool changed');
}
