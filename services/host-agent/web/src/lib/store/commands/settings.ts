// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Settings operations - read a setting, or change it and wait for the instance
 * to agree.
 *
 * A save writes the setting and asks the orchestrator for a convergence pass, so
 * the API answers with what it stored. The change reaches the apps inside that
 * pass: a container spec that moved is recreated, and a configurator that reads
 * the setting again writes the app from it. So the operation does three things
 * the forms used to do by hand:
 *
 *  - shows the requested value at once, through an overlay, so the field is not
 *    waiting on a container restart;
 *  - replaces that claim with what the server stored, because the parser
 *    canonicalizes an address and trims a zone;
 *  - polls the read until confirmed state matches, with backoff, so "saved" is a
 *    statement about the instance rather than about the socket.
 *
 * The poll window stays long on purpose. The write is visible on the first read,
 * so a save normally settles at once, but a setting that recreates every
 * container is not finished when the row is written, and the components this
 * replaces gave up after 20 and 60 seconds while the work was still running.
 */

import {
	createAIEndpoint,
	deleteAIEndpoint,
	discoverAIModels,
	fetchAISettings,
	fetchPublicURL,
	fetchTimezone,
	setAICapability,
	setPublicURL,
	setTimezone,
	updateAIEndpoint,
	type AICapability,
	type AICapabilitySetting,
	type AIEndpoint,
	type AIEndpointRequest,
	type AISettings,
	type PublicURLSettings,
	type SetAICapabilityRequest,
	type SetPublicURLResponse,
	type SetTimezoneResponse,
	type TimezoneSettings
} from '$lib/clients/settingsClient';
import { settingsLoaded, settingsReadFailed, settingsReadStarted } from '../actions';
import type { SettingsField, SettingsLoadedPayload } from '../reducers/settings';
import { dispatch, getState } from '../kernel';
import { INSTANCE_KEY, pendingOverlay, project } from '../overlay';
import type { AIWriteKind } from '../overlay';
import { commandKey } from '../reducers/commands';
import { messageOf, runCommand } from '../runner';
import type { CommandResult } from '../runner';

/** Read a setting and record it as confirmed. A quiet read on failure: no state. */
async function readInto<T>(read: () => Promise<T>, loaded: (value: T) => SettingsLoadedPayload): Promise<T> {
	const value = await read();
	dispatch(settingsLoaded(loaded(value)));
	return value;
}

/** Read a setting for a form: a failure is visible, and the last value is kept. */
async function loadInto<T>(
	field: SettingsField,
	read: () => Promise<T>,
	loaded: (value: T) => SettingsLoadedPayload
): Promise<T> {
	dispatch(settingsReadStarted({ field }));
	try {
		return await readInto(read, loaded);
	} catch (err) {
		dispatch(settingsReadFailed({ field, error: messageOf(err) }));
		throw err;
	}
}

const publicUrlLoaded = (res: { url: string }): SettingsLoadedPayload => ({
	field: 'publicUrl',
	value: res.url,
	at: Date.now()
});

const timezoneLoaded = (res: { zone: string }): SettingsLoadedPayload => ({
	field: 'timezone',
	value: res.zone,
	at: Date.now()
});

const aiLoaded = (res: AISettings): SettingsLoadedPayload => ({
	field: 'ai',
	value: res,
	at: Date.now()
});

/** The read a form calls on mount. A second call inside a save uses `refresh`. */
export function loadPublicURL(): Promise<CommandResult<PublicURLSettings>> {
	return runCommand({
		key: commandKey('read', 'settings:publicUrl'),
		run: () => loadInto('publicUrl', fetchPublicURL, publicUrlLoaded)
	});
}

export function loadTimezone(): Promise<CommandResult<TimezoneSettings>> {
	return runCommand({
		key: commandKey('read', 'settings:timezone'),
		run: () => loadInto('timezone', fetchTimezone, timezoneLoaded)
	});
}

const refreshPublicUrl = (): Promise<void> =>
	readInto(fetchPublicURL, publicUrlLoaded).then(() => undefined);

const refreshTimezone = (): Promise<void> => readInto(fetchTimezone, timezoneLoaded).then(() => undefined);

const refreshAI = (): Promise<void> => readInto(fetchAISettings, aiLoaded).then(() => undefined);

/**
 * The pool as it will look before the server answers.
 *
 * A write returns one endpoint or one capability, not the whole pool, so the claim
 * is the pool with that one piece replaced. `models` and `modelsError` come from
 * discovery, so a claim carries them only from the response that discovery
 * produced.
 *
 * The base is the pool the screen shows, not the last confirmed read: a write's
 * read lands after the response, and a second write dispatched before that read
 * would otherwise claim a pool the operator never saw and empty the list under
 * them. The newest pending patch is exactly what the selector projects.
 */
function displayedPool(): AISettings {
	const state = getState();
	const patch = pendingOverlay(state.commands, 'settings.ai', INSTANCE_KEY);
	const confirmed = state.settings.ai.value;
	const shown = patch ? project('settings.ai', patch.value, confirmed) : confirmed;
	return (
		shown ?? { endpoints: [], capabilities: { inference: {}, transcription: {}, embeddings: {}, tts: {} } }
	);
}

function withEndpoint(pool: AISettings, endpoint: AIEndpoint): AISettings {
	const others = pool.endpoints.filter((e) => e.id !== endpoint.id);
	const ordered = pool.endpoints.some((e) => e.id === endpoint.id)
		? pool.endpoints.map((e) => (e.id === endpoint.id ? endpoint : e))
		: [...others, endpoint];
	return { ...pool, endpoints: ordered };
}

/** Drop an endpoint and clear every capability that pointed at it. */
function withoutEndpoint(pool: AISettings, id: string): AISettings {
	const capabilities = { ...pool.capabilities };
	for (const capability of Object.keys(capabilities) as AICapability[]) {
		if (capabilities[capability].endpointId === id) capabilities[capability] = {};
	}
	return { ...pool, endpoints: pool.endpoints.filter((e) => e.id !== id), capabilities };
}

/**
 * One capability row as the server renders it on read: an empty id, an empty
 * model, and an empty served list are omitted fields. A claim that kept the
 * empty strings would never JSON-equal the read that confirms it, and the
 * settle poll would run to its cap.
 */
function capabilitySetting(endpointId: string, model: string, servedTo?: string[]): AICapabilitySetting {
	const setting: AICapabilitySetting = {};
	if (endpointId !== '') setting.endpointId = endpointId;
	if (model !== '') setting.model = model;
	if (servedTo && servedTo.length > 0) setting.servedTo = servedTo;
	return setting;
}

function withCapability(
	pool: AISettings,
	capability: AICapability,
	value: SetAICapabilityRequest
): AISettings {
	// `servedTo` is the server's answer about which apps declare the contract, so
	// a write that changes the endpoint does not change it. Dropping it made the
	// row announce "no installed app asks for it" for the second after the pick.
	const servedTo = pool.capabilities[capability]?.servedTo;
	return {
		...pool,
		capabilities: {
			...pool.capabilities,
			[capability]: capabilitySetting(value.endpointId, value.model, servedTo)
		}
	};
}

/** One AI write, shown at once and confirmed by a full pool read. */
function runAIWrite<T>(
	name: string,
	write: AIWriteKind,
	claim: AISettings,
	failure: string,
	run: () => Promise<T>,
	refine: (res: T, claim: AISettings) => AISettings
): Promise<CommandResult<T>> {
	return runCommand({
		key: commandKey('settings', `ai:${name}`),
		repeat: 'replace',
		optimistic: { kind: 'settings.ai', key: INSTANCE_KEY, value: { settings: claim, write } },
		failure,
		unconfirmed: 'The AI settings are not live yet',
		run,
		refine: (res) => ({
			kind: 'settings.ai',
			key: INSTANCE_KEY,
			value: { settings: refine(res, claim), write }
		}),
		read: refreshAI
	});
}

export function loadAISettings(): Promise<CommandResult<AISettings>> {
	return runCommand({
		key: commandKey('read', 'settings:ai'),
		run: () => loadInto('ai', fetchAISettings, aiLoaded)
	});
}

/**
 * Add an endpoint. Discovery runs on the server before the response lands, so the
 * returned record already carries the model list or the reason it has none.
 */
export function addAIEndpoint(
	input: AIEndpointRequest
): Promise<CommandResult<AIEndpoint>> {
	const pool = displayedPool();
	return runAIWrite(
		'add',
		'endpoints',
		pool,
		'Could not add the AI endpoint',
		() => createAIEndpoint(input),
		(res) => withEndpoint(pool, res)
	);
}

export function editAIEndpoint(
	id: string,
	input: AIEndpointRequest
): Promise<CommandResult<AIEndpoint>> {
	const pool = displayedPool();
	return runAIWrite(
		`edit:${id}`,
		'endpoints',
		pool,
		'Could not save the AI endpoint',
		() => updateAIEndpoint(id, input),
		(res) => withEndpoint(pool, res)
	);
}

/**
 * Remove an endpoint.
 *
 * The server clears every capability that pointed at it in the same call, so the
 * claim does the same. A capability left naming a deleted endpoint would show a
 * selection that resolves to nothing.
 */
export function removeAIEndpoint(id: string): Promise<CommandResult<void>> {
	const pool = withoutEndpoint(displayedPool(), id);
	return runAIWrite(
		`remove:${id}`,
		'endpoints',
		pool,
		'Could not remove the AI endpoint',
		() => deleteAIEndpoint(id),
		() => pool
	);
}

/** Point one capability at an endpoint and model. An empty endpoint clears it. */
export function selectAICapability(
	capability: AICapability,
	input: SetAICapabilityRequest
): Promise<CommandResult<SetAICapabilityRequest>> {
	const pool = withCapability(displayedPool(), capability, input);
	return runAIWrite(
		`capability:${capability}`,
		'capabilities',
		pool,
		'Could not save that capability',
		() => setAICapability(capability, input),
		(res) => withCapability(pool, capability, res)
	);
}

/**
 * Re-read every endpoint's model list, then the pool that now carries it.
 *
 * The tab calls this on open. The discover call answers 204 with no payload, so
 * the models arrive on the read that follows it.
 */
export function refreshAIModels(): Promise<CommandResult<AISettings>> {
	return runCommand({
		key: commandKey('settings', 'ai:discover'),
		repeat: 'replace',
		failure: 'Could not re-read the model lists',
		run: async () => {
			await discoverAIModels();
			return readInto(fetchAISettings, aiLoaded);
		},
		read: refreshAI
	});
}

/**
 * Save the public address.
 *
 * The claim starts as the typed string and is replaced by the canonical origin
 * the PUT returned. Without that step the typed string "bloud.example.com" never
 * matches the stored "http://bloud.example.com", and the wait runs to its cap
 * over a save that already landed.
 */
export function savePublicURL(url: string): Promise<CommandResult<SetPublicURLResponse>> {
	const typed = url.trim();
	return runCommand({
		key: commandKey('settings', 'publicUrl'),
		repeat: 'replace',
		optimistic: { kind: 'settings.publicUrl', key: INSTANCE_KEY, value: { url: typed } },
		failure: 'Could not save the address',
		unconfirmed: 'The new address is not live yet',
		run: () => setPublicURL(typed),
		refine: (res) => ({ kind: 'settings.publicUrl', key: INSTANCE_KEY, value: { url: res.url } }),
		read: refreshPublicUrl,
	});
}

/** Save the instance clock. An empty zone clears the setting. */
export function saveTimezone(zone: string): Promise<CommandResult<SetTimezoneResponse>> {
	const trimmed = zone.trim();
	return runCommand({
		key: commandKey('settings', 'timezone'),
		repeat: 'replace',
		optimistic: { kind: 'settings.timezone', key: INSTANCE_KEY, value: { zone: trimmed } },
		failure: 'Could not save the time zone',
		unconfirmed: 'The new time zone is not live yet',
		run: () => setTimezone(trimmed),
		refine: (res) => ({ kind: 'settings.timezone', key: INSTANCE_KEY, value: { zone: res.zone } }),
		read: refreshTimezone,
	});
}

