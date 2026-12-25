// SPDX-License-Identifier: AGPL-3.0-only
/** The catalog, external, system, and setup slices: request phases and reads. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { dispatch, getState } from '../kernel';
import { commands } from '../commands';
import {
	catalogLoaded,
	catalogReadFailed,
	catalogReadStarted,
	externalLoaded,
	externalReadFailed,
	systemLoaded,
	systemReadFailed,
	setupLoaded,
	setupInvalidated,
	setupReadFailed
} from '../actions';
import { initialCatalog, catalog } from '../reducers/catalog';
import { initialExternal, external } from '../reducers/external';
import { initialSystem, system } from '../reducers/system';
import { initialSetup, setup } from '../reducers/setup';
import { FakeServer, resetStore, toastMessages } from './harness';
import type { CatalogAppWithRelations } from '$lib/types';

const app: CatalogAppWithRelations = {
	catalogId: 'jellyfin',
	displayName: 'Jellyfin',
	description: 'Media',
	category: 'media',
	usedBy: [],
	worksWith: []
};

beforeEach(() => {
	resetStore();
});

afterEach(() => {
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

describe('the catalog slice', () => {
	it('replaces the list whole and marks a failed refresh stale', () => {
		let state = catalog(initialCatalog, catalogReadStarted());
		expect(state.phase).toBe('loading');
		state = catalog(
			state,
			catalogLoaded({ apps: [app], at: 10 })
		);
		expect(state.phase).toBe('ready');
		expect(state.order).toEqual(['jellyfin']);
		expect(state.byId.jellyfin.displayName).toBe('Jellyfin');

		state = catalog(state, catalogReadFailed({ error: 'offline' }));
		expect(state.phase).toBe('stale');
		expect(state.byId.jellyfin.displayName).toBe('Jellyfin');
		expect(initialCatalog.phase).toBe('idle');
	});

	it('reads the catalog and plans through commands', async () => {
		const server = new FakeServer()
			.json('GET /api/apps', {
				apps: [app, { ...app, catalogId: 'traefik', isSystem: true }],
				installBlockers: { jellyfin: ['needs AI'] }
			})
			.json('GET /api/apps/jellyfin/install-plan', { app: 'jellyfin', canInstall: true })
			.json('GET /api/apps/jellyfin/remove-plan', { app: 'jellyfin', canRemove: false })
			.install();

		await commands.fetchCatalog();
		expect(getState().catalog.phase).toBe('ready');
		expect(getState().catalog.order).toEqual(['jellyfin']);
		expect(getState().catalog.byId.jellyfin.installBlockers).toEqual(['needs AI']);

		await commands.fetchInstallPlan('jellyfin');
		await commands.fetchRemovePlan('jellyfin');
		expect(getState().catalog.plans.jellyfin.install?.canInstall).toBe(true);
		expect(getState().catalog.plans.jellyfin.remove?.canRemove).toBe(false);
		expect(server.count('GET /api/apps')).toBe(1);
	});

	it('keeps the previous catalog and records the error when a read fails', async () => {
		dispatch(catalogLoaded({ apps: [app], at: 1 }));
		new FakeServer().fail('GET /api/apps', 500, 'catalog unavailable').install();
		const result = await commands.fetchCatalog();
		expect(result.ok).toBe(false);
		expect(getState().catalog.phase).toBe('stale');
		expect(getState().catalog.error).toBe('catalog unavailable');
	});
});

describe('the external slice', () => {
	const record = {
		id: 'ext-1',
		kind: 'launcher' as const,
		source: 'launcher',
		name: 'NAS',
		url: 'https://nas.example',
		icon: ''
	};

	it('replaces records whole and marks a failed refresh stale', () => {
		let state = external(initialExternal, externalLoaded({ records: [record], at: 1 }));
		expect(state.phase).toBe('ready');
		expect(state.order).toEqual(['ext-1']);
		state = external(state, externalReadFailed({ error: 'offline' }));
		expect(state.phase).toBe('stale');
		expect(state.byId['ext-1'].name).toBe('NAS');
	});

	it('rereads the list after a write resolves', async () => {
		const server = new FakeServer()
			.json('POST /api/external-apps', { intentId: '1' })
			.json('GET /api/external-apps', [record])
			.install();

		const result = await commands.addLauncher({
			name: 'NAS',
			url: 'https://nas.example',
			icon: ''
		});
		expect(result.ok).toBe(true);
		expect(getState().external.phase).toBe('ready');
		expect(getState().external.order).toEqual(['ext-1']);
		expect(server.count('GET /api/external-apps')).toBe(1);
	});

	it('keeps a successful write when the reread fails, and records the read failure', async () => {
		new FakeServer()
			.json('POST /api/external-apps', { intentId: '1' })
			.fail('GET /api/external-apps', 503, 'starting')
			.install();

		const result = await commands.addLauncher({
			name: 'NAS',
			url: 'https://nas.example',
			icon: ''
		});
		expect(result.ok).toBe(true);
		expect(getState().external.phase).toBe('error');
		expect(getState().external.error).toBe('starting');
		expect(toastMessages()).toEqual([]);
	});

	it('reads the list and reports a failure', async () => {
		new FakeServer().fail('GET /api/external-apps', 503, 'starting').install();
		const result = await commands.fetchExternalApps();
		expect(result.ok).toBe(false);
		expect(getState().external.phase).toBe('error');
	});
});

describe('the system slice', () => {
	it('records status and storage resources independently', () => {
		let state = system(initialSystem, systemLoaded({
			kind: 'status',
			value: { cpu: 10, memory: 20, disk: 30, uptime: 60, recentActivity: [] },
			at: 1
		}));
		expect(state.status.phase).toBe('ready');
		expect(state.storage.phase).toBe('idle');
		expect(state.health.phase).toBe('idle');

		state = system(state, systemLoaded({
			kind: 'health',
			value: { status: 'ok' },
			at: 2
		}));
		expect(state.health.phase).toBe('ready');
		expect(state.health.value?.status).toBe('ok');

		state = system(state, systemReadFailed({ kind: 'status', error: 'down' }));
		expect(state.status.phase).toBe('stale');
		expect(state.status.value?.cpu).toBe(10);

		state = system(state, systemReadFailed({ kind: 'storage', error: 'down' }));
		expect(state.storage.phase).toBe('error');
	});
});

describe('the setup slice', () => {
	it('tracks status, invalidation, and failure', () => {
		let state = setup(initialSetup, setupLoaded({
			status: { setupRequired: true, authentikReady: true, authReady: true, systemReady: true },
			at: 1
		}));
		expect(state.phase).toBe('ready');
		expect(state.value?.authentikReady).toBe(true);

		state = setup(state, setupInvalidated());
		expect(state.value?.authentikReady).toBe(false);

		state = setup(state, setupReadFailed({ error: 'offline' }));
		expect(state.phase).toBe('stale');
	});

	it('creates the first admin through the command and reports server refusals', async () => {
		new FakeServer()
			.json('POST /api/setup/create-user', { success: true, adoptedUrl: 'http://bloud.example' })
			.install();
		dispatch(setupLoaded({
			status: { setupRequired: true, authentikReady: true, authReady: true, systemReady: true },
			at: 1
		}));

		const result = await commands.createFirstUser({ username: 'admin', password: 'password123' });
		expect(result).toEqual({
			ok: true,
			value: { success: true, adoptedUrl: 'http://bloud.example' }
		});
		expect(getState().setup.value?.authentikReady).toBe(false);

		vi.unstubAllGlobals();
		new FakeServer()
			.json('POST /api/setup/create-user', { success: false, error: 'bad password' })
			.install();
		const refused = await commands.createFirstUser({ username: 'admin', password: 'short' });
		expect(refused).toEqual({ ok: false, error: 'bad password' });
	});
});
