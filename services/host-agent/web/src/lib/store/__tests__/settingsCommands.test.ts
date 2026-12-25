// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Settings operations, end to end through the public `commands` object.
 *
 * The engine is tested on its own in `commandLifecycle.test.ts`. This file tests
 * the wiring: which route is called, what the claim looks like, and whether the
 * confirmed read that ends the wait is the one the operation declared. The HTTP
 * boundary is `fetch`, so the real clients and `httpClient` run.
 */

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { commands } from '../commands';
import { dispatch, getState, store } from '../kernel';
import { aiView, gridApps, publicUrlView, usersView } from '../selectors';
import { settingsLoaded } from '../actions';
import type { AISettings } from '$lib/clients/settingsClient';
import type { ManagedUserInfo as ManagedUser } from '$lib/clients/generated/types';
import { FakeServer, app, resetStore, snapshot, toastMessages } from './harness';

let server: FakeServer;

beforeEach(() => {
	resetStore();
	vi.useFakeTimers();
	server = new FakeServer().install();
});

afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('the address', () => {
	it('loads the confirmed value into the slice', async () => {
		server.json('GET /api/settings/public-url', { url: 'https://bloud.example.com' });

		await commands.loadPublicURL();

		expect(getState().settings.publicUrl.value).toBe('https://bloud.example.com');
		expect(getState().settings.publicUrl.phase).toBe('ready');
	});

	it('shows the typed address, then the canonical one the server stored', async () => {
		server.json('PUT /api/settings/public-url', { url: 'http://bloud.example.com' });
		server.json('GET /api/settings/public-url', { url: 'http://bloud.example.com' });

		const promise = commands.savePublicURL('bloud.example.com');
		expect(publicUrlView(getState()).value).toBe('bloud.example.com');

		await vi.advanceTimersByTimeAsync(0);
		expect(publicUrlView(getState()).value).toBe('http://bloud.example.com');
		expect(server.calls[0]).toEqual({
			method: 'PUT',
			url: '/api/settings/public-url',
			body: { url: 'bloud.example.com' }
		});

		await vi.advanceTimersByTimeAsync(500);
		expect(await promise).toEqual({ ok: true, value: { url: 'http://bloud.example.com' } });
		expect(publicUrlView(getState()).pending).toBe(false);
		expect(publicUrlView(getState()).value).toBe('http://bloud.example.com');
	});

	it('keeps the claim while the instance has not applied the change, then reports the cap', async () => {
		server.json('PUT /api/settings/public-url', { url: 'https://never.example' });
		server.json('GET /api/settings/public-url', { url: 'https://old.example' });

		const promise = commands.savePublicURL('https://never.example');
		await vi.advanceTimersByTimeAsync(0);
		expect(publicUrlView(getState()).value).toBe('https://never.example');

		// The poll keeps the claim for the whole window rather than snapping back.
		await vi.advanceTimersByTimeAsync(30_000);
		expect(publicUrlView(getState()).value).toBe('https://never.example');

		// Collect toasts as they arrive: a toast lives 5s, and the advance past the
		// cap also runs that dismissal timer.
		const seen: string[] = [];
		const stop = store.subscribe(() => {
			for (const message of toastMessages()) if (!seen.includes(message)) seen.push(message);
		});

		await vi.advanceTimersByTimeAsync(600_000);
		stop();
		const result = await promise;

		expect(result.ok).toBe(false);
		expect(publicUrlView(getState()).value).toBe('https://old.example');
		expect(seen).toEqual(['The new address is not live yet']);
	});
});

describe('the time zone', () => {
	it('treats an empty zone as a value rather than a missing one', async () => {
		dispatch(settingsLoaded({ field: 'timezone', value: 'Europe/Berlin', at: 1 }));
		server.json('PUT /api/settings/timezone', { zone: '' });
		server.json('GET /api/settings/timezone', { zone: '' });

		const promise = commands.saveTimezone('');
		await vi.advanceTimersByTimeAsync(0);
		expect(server.calls[0].body).toEqual({ zone: '' });

		await vi.advanceTimersByTimeAsync(500);
		expect(await promise).toEqual({ ok: true, value: { zone: '' } });
		expect(getState().settings.timezone.value).toBe('');
	});
});

const stored: AISettings = {
	endpoints: [
		{ id: 'ep-1', name: 'Main', baseUrl: 'https://ai.example/v1', hasApiKey: true, models: ['gpt'] }
	],
	capabilities: {
		inference: { endpointId: 'ep-1', model: 'gpt', servedTo: ['hermes'] },
		transcription: {},
		embeddings: {},
		tts: {}
	}
};

describe('the AI endpoint pool', () => {
	it('shows an added endpoint once the server names it', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		const added = { id: 'ep-2', name: 'Local', baseUrl: 'http://lan:1234/v1', hasApiKey: false };
		server.json('POST /api/settings/ai/endpoints', added);
		server.json('GET /api/settings/ai', { ...stored, endpoints: [...stored.endpoints, added] });

		const promise = commands.addAIEndpoint({ name: 'Local', baseUrl: 'http://lan:1234/v1' });

		// The id is the server's to mint, so the row cannot appear before the
		// response. It appears the moment the response lands, not on the next poll.
		expect(aiView(getState()).value?.endpoints).toHaveLength(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(aiView(getState()).value?.endpoints.map((e) => e.id)).toEqual(['ep-1', 'ep-2']);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
		expect(getState().settings.ai.value?.endpoints).toHaveLength(2);
	});

	it('drops a removed endpoint and clears the row that pointed at it', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		server.json('DELETE /api/settings/ai/endpoints/ep-1', {});
		server.json('GET /api/settings/ai', {
			endpoints: [],
			capabilities: { inference: {}, transcription: {}, embeddings: {}, tts: {} }
		});

		const promise = commands.removeAIEndpoint('ep-1');

		const claim = aiView(getState()).value;
		expect(claim?.endpoints).toEqual([]);
		expect(claim?.capabilities.inference).toEqual({});

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
	});

	it('points a capability at an endpoint and model', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		const chosen = { endpointId: 'ep-1', model: 'gpt-mini' };
		server.json('PUT /api/settings/ai/capabilities/transcription', chosen);
		server.json('GET /api/settings/ai', {
			...stored,
			capabilities: { ...stored.capabilities, transcription: chosen }
		});

		const promise = commands.selectAICapability('transcription', chosen);

		expect(aiView(getState()).value?.capabilities.transcription).toEqual(chosen);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
		expect(getState().settings.ai.value?.capabilities.transcription.model).toBe('gpt-mini');
	});

	it('keeps the endpoint list when an edit changes only a name', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		const edited = { ...stored.endpoints[0], name: 'Renamed' };
		server.json('PUT /api/settings/ai/endpoints/ep-1', edited);
		server.json('GET /api/settings/ai', { ...stored, endpoints: [edited] });

		const promise = commands.editAIEndpoint('ep-1', {
			name: 'Renamed',
			baseUrl: 'https://ai.example/v1'
		});
		await vi.advanceTimersByTimeAsync(0);

		expect(aiView(getState()).value?.endpoints[0].name).toBe('Renamed');
		expect(aiView(getState()).value?.endpoints[0].hasApiKey).toBe(true);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
	});
});

describe('the AI pool claims', () => {
	it('settles a capability pick the server reads back without the empty model', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		// The read renders an empty model as an omitted field while the write
		// response carries the empty string. A claim that keeps the empty string
		// never matches the read, and the settle poll runs to its cap.
		server.json('PUT /api/settings/ai/capabilities/transcription', { endpointId: 'ep-1', model: '' });
		server.json('GET /api/settings/ai', {
			...stored,
			capabilities: { ...stored.capabilities, transcription: { endpointId: 'ep-1' } }
		});

		const promise = commands.selectAICapability('transcription', { endpointId: 'ep-1', model: '' });
		await vi.advanceTimersByTimeAsync(0);
		await vi.advanceTimersByTimeAsync(500);

		expect((await promise).ok).toBe(true);
		expect(aiView(getState()).pending).toBe(false);
	});

	it('builds the claim on the pool the screen shows while a read lags', async () => {
		dispatch(settingsLoaded({ field: 'ai', value: stored, at: 1 }));
		const added = { id: 'ep-2', name: 'Local', baseUrl: 'http://lan:1234/v1', hasApiKey: false };
		server.json('POST /api/settings/ai/endpoints', added);
		server.json('PUT /api/settings/ai/capabilities/inference', { endpointId: 'ep-2', model: '' });
		server.json('GET /api/settings/ai', {
			...stored,
			endpoints: [...stored.endpoints, added],
			capabilities: { ...stored.capabilities, inference: { endpointId: 'ep-2', servedTo: ['hermes'] } }
		});

		const add = commands.addAIEndpoint({ name: 'Local', baseUrl: 'http://lan:1234/v1' });
		await vi.advanceTimersByTimeAsync(0);
		expect(aiView(getState()).value?.endpoints).toHaveLength(2);

		// The confirmed pool still lacks the new endpoint: the add's read has not
		// run. The pick must claim the pool the screen shows, or it empties the
		// list the operator is looking at.
		const pick = commands.selectAICapability('inference', { endpointId: 'ep-2', model: '' });
		await vi.advanceTimersByTimeAsync(0);
		expect(aiView(getState()).value?.endpoints.map((e) => e.id)).toEqual(['ep-1', 'ep-2']);

		await vi.advanceTimersByTimeAsync(500);
		expect((await pick).ok).toBe(true);
		expect((await add).ok).toBe(true);
	});
});

describe('the user list', () => {
	const ada: ManagedUser = {
		id: 1,
		username: 'ada',
		name: 'Ada',
		email: 'ada@example.com',
		is_admin: true,
		is_active: true
	};
	const bob: ManagedUser = {
		id: 2,
		username: 'bob',
		name: 'Bob',
		email: 'bob@example.com',
		is_admin: false,
		is_active: true
	};

	it('keeps the previous list and records the error when a read fails', async () => {
		dispatch(settingsLoaded({ field: 'users', value: [ada], at: 1 }));
		server.fail('GET /api/admin/users', 503, 'identity provider unavailable');

		const result = await commands.loadUsers();

		expect(result.ok).toBe(false);
		expect(getState().settings.users.phase).toBe('error');
		expect(getState().settings.users.error).toBe('identity provider unavailable');
		expect(getState().settings.users.value).toEqual([ada]);
	});

	it('shows a created member before the list is re-read', async () => {
		dispatch(settingsLoaded({ field: 'users', value: [ada], at: 1 }));
		server.json('POST /api/admin/users', null);
		server.json('GET /api/admin/users', { users: [ada, bob] });

		const promise = commands.createUser({ username: 'bob', password: 'secret', role: 'member' });

		expect(usersView(getState()).value?.map((user) => user.username)).toEqual(['ada', 'bob']);
		expect(usersView(getState()).value?.[1].is_admin).toBe(false);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
		expect(usersView(getState()).pending).toBe(false);
	});

	it('drops a deleted member at once', async () => {
		dispatch(settingsLoaded({ field: 'users', value: [ada, bob], at: 1 }));
		server.json('DELETE /api/admin/users/bob', null);
		server.json('GET /api/admin/users', { users: [ada] });

		const promise = commands.deleteUser('bob');
		expect(usersView(getState()).value?.map((user) => user.username)).toEqual(['ada']);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
	});

	it('reports the reason the server refused a create with', async () => {
		dispatch(settingsLoaded({ field: 'users', value: [ada], at: 1 }));
		server.fail('POST /api/admin/users', 409, 'a user with that name already exists');

		const promise = commands.createUser({ username: 'bob', password: 'secret', role: 'member' });
		await vi.advanceTimersByTimeAsync(500);

		expect((await promise).ok).toBe(false);
		expect(toastMessages()).toContain('Could not create bob: a user with that name already exists');
	});

	it('flips a role at once and confirms it', async () => {
		dispatch(settingsLoaded({ field: 'users', value: [ada, bob], at: 1 }));
		server.json('PUT /api/admin/users/bob/role', null);
		server.json('GET /api/admin/users', {
			users: [ada, { ...bob, is_admin: true }]
		});

		const promise = commands.setUserRole('bob', 'admin');
		expect(usersView(getState()).value?.[1].is_admin).toBe(true);

		await vi.advanceTimersByTimeAsync(500);
		expect((await promise).ok).toBe(true);
		expect(getState().settings.users.value?.[1].is_admin).toBe(true);
	});
});

describe('the app commands', () => {
	it('keeps an installed tile past the 202 until the snapshot carries it', async () => {
		server.json('POST /api/apps/jellyfin/install', {
			intentId: '12',
			app: app('jellyfin', 'installing')
		});

		const promise = commands.installApp('jellyfin');
		await vi.advanceTimersByTimeAsync(0);
		expect(gridApps(getState()).map((entry) => entry.catalog_id)).toEqual(['jellyfin']);

		// A snapshot that has not caught up must not remove the tile the user just got.
		snapshot([]);
		expect(gridApps(getState()).map((entry) => entry.catalog_id)).toEqual(['jellyfin']);

		snapshot([app('jellyfin', 'installing')]);
		await vi.advanceTimersByTimeAsync(1_000);

		expect((await promise).ok).toBe(true);
		expect(getState().commands.byKey['install:jellyfin'].status).toBe('settled');
		expect(gridApps(getState()).map((entry) => entry.catalog_id)).toEqual(['jellyfin']);
	});

	it('removes an uninstalled tile at once and settles when the app is gone', async () => {
		snapshot([app('immich', 'running')]);
		server.json('POST /api/apps/immich/uninstall', { intentId: '13' });

		const promise = commands.uninstallApp('immich', true);
		await vi.advanceTimersByTimeAsync(0);
		expect(gridApps(getState())).toEqual([]);
		// The record is still confirmed; only the grid rule hides it.
		expect(getState().apps.byId['immich']).toBeDefined();

		snapshot([]);
		await vi.advanceTimersByTimeAsync(1_000);

		expect((await promise).ok).toBe(true);
		expect(getState().apps.byId['immich']).toBeUndefined();
	});

	it('renames before the pass that stores it', async () => {
		snapshot([app('immich', 'running')]);
		server.json('PATCH /api/apps/immich/rename', { intentId: '14' });

		const promise = commands.renameApp('immich', 'Photos');
		await vi.advanceTimersByTimeAsync(0);
		expect(gridApps(getState())[0].display_name).toBe('Photos');

		snapshot([{ ...app('immich', 'running'), display_name: 'Photos' }]);
		await vi.advanceTimersByTimeAsync(1_000);

		expect((await promise).ok).toBe(true);
		expect(getState().commands.byKey['rename:immich'].status).toBe('settled');
	});

	it('raises the operation words when the server refuses', async () => {
		server.fail('POST /api/apps/jellyfin/install', 500, 'catalog is stale');

		await commands.installApp('jellyfin');

		expect(toastMessages()).toEqual(['Could not install jellyfin']);
		expect(gridApps(getState())).toEqual([]);
	});
});
