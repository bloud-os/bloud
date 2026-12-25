// SPDX-License-Identifier: AGPL-3.0-only
/** The logs slice and its per-app read command. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { commands } from '../commands';
import { getState } from '../kernel';
import { logsLoaded, logsReadFailed, logsReadStarted, logsReset } from '../actions';
import { initialLogs, logs } from '../reducers/logs';
import { logsView } from '../selectors';
import { FakeServer, resetStore } from './harness';
import type { appLogLine } from '$lib/clients/generated/types';

function line(app: string, raw: string, ts = '2026-12-24T14:00:00Z'): appLogLine {
	return { app, line: raw, ts };
}

beforeEach(() => {
	resetStore();
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('the logs slice', () => {
	it('keeps the last good lines while a read runs and when it fails', () => {
		let state = logs(initialLogs, logsReadStarted({ app: 'jellyfin' }));
		expect(state.byApp.jellyfin.phase).toBe('loading');
		expect(state.byApp.jellyfin.value).toBeNull();

		state = logs(state, logsLoaded({ app: 'jellyfin', lines: [line('jellyfin', 'boot')], at: 10 }));
		expect(state.byApp.jellyfin.phase).toBe('ready');
		expect(state.byApp.jellyfin.value?.[0].line).toBe('boot');

		state = logs(state, logsReadStarted({ app: 'jellyfin' }));
		expect(state.byApp.jellyfin.value?.[0].line).toBe('boot');

		state = logs(state, logsReadFailed({ app: 'jellyfin', error: 'network down' }));
		expect(state.byApp.jellyfin.phase).toBe('stale');
		expect(state.byApp.jellyfin.value?.[0].line).toBe('boot');
	});

	it('marks a first failed read as an error and resets every app', () => {
		let state = logs(initialLogs, logsReadFailed({ app: 'immich', error: 'container is not running' }));
		expect(state.byApp.immich.phase).toBe('error');
		expect(state.byApp.immich.value).toBeNull();

		state = logs(state, logsReset());
		expect(state).toEqual(initialLogs);
	});
});

describe('fetchAppLogs', () => {
	it('reads one app and stores its lines in the logs view', async () => {
		const body = [line('jellyfin', 'server started')];
		const server = new FakeServer().json('GET /api/apps/jellyfin/logs', body).install();

		const result = await commands.fetchAppLogs('jellyfin');

		expect(result).toEqual({ ok: true, value: body });
		expect(server.count('GET /api/apps/jellyfin/logs')).toBe(1);
		expect(logsView(getState()).jellyfin.phase).toBe('ready');
		expect(logsView(getState()).jellyfin.value).toEqual(body);
	});

	it('records a failed read with the server message', async () => {
		new FakeServer().fail('GET /api/apps/jellyfin/logs', 409, 'container is not running').install();

		const result = await commands.fetchAppLogs('jellyfin');

		expect(result.ok).toBe(false);
		expect(getState().logs.byApp.jellyfin.phase).toBe('error');
		expect(getState().logs.byApp.jellyfin.error).toBe('container is not running');
	});

	it('keeps each app in its own entry for the All apps merge', async () => {
		const jellyfin = [line('jellyfin', 'jelly line', '2026-12-24T14:02:00Z')];
		const immich = [line('immich', 'immich line', '2026-12-24T14:01:00Z')];
		new FakeServer()
			.json('GET /api/apps/jellyfin/logs', jellyfin)
			.json('GET /api/apps/immich/logs', immich)
			.install();

		await Promise.all([commands.fetchAppLogs('jellyfin'), commands.fetchAppLogs('immich')]);

		expect(Object.keys(getState().logs.byApp).sort()).toEqual(['immich', 'jellyfin']);
		expect(logsView(getState()).immich.value).toEqual(immich);
		expect(logsView(getState()).jellyfin.value).toEqual(jellyfin);
	});
});
