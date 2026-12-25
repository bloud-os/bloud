// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Layout saves serialize: one PUT runs at a time, the next uses the revision
 * the previous response returned, and the newest pending layout replaces older
 * ones waiting in the queue.
 */

import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import { commands } from '../commands';
import { dispatch, getState } from '../kernel';
import { homeSnapshot } from '../actions';
import { FakeServer, app, jsonResponse, resetStore } from './harness';
import type { GridElement, HomeData } from '$lib/types';

function home(data: Partial<HomeData>): HomeData {
	return { apps: [], widgets: [], launchers: [], ...data };
}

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

it('serializes rapid saves and coalesces to the latest pending layout', async () => {
	dispatch(homeSnapshot(home({ layoutRevision: 3, apps: [app('jellyfin')] })));
	const first: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 1, y: 0, w: 1, h: 1 }];
	const skipped: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 2, y: 0, w: 1, h: 1 }];
	const latest: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 3, y: 0, w: 1, h: 1 }];

	interface LayoutWriteBody {
		revision: number;
	}

	let releaseFirst: () => void = () => undefined;
	let firstStarted: () => void = () => undefined;
	const waitingForFirst = new Promise<void>((resolve) => {
		firstStarted = resolve;
	});
	server.on('PUT /api/user/layout', (body) => {
		const request = body as LayoutWriteBody;
		if (request.revision === 3) {
			firstStarted();
			return new Promise<Response>((resolve) => {
				releaseFirst = () => resolve(jsonResponse({ status: 'saved', revision: 4 }));
			});
		}
		return jsonResponse({ status: 'saved', revision: request.revision + 1 });
	});

	const savedFirst = commands.saveLayout(first);
	await waitingForFirst;
	const savedSkipped = commands.saveLayout(skipped);
	const savedLatest = commands.saveLayout(latest);

	expect(server.count('PUT /api/user/layout')).toBe(1);
	expect(await savedSkipped).toEqual({ ok: false, error: 'superseded', superseded: true });
	releaseFirst();

	expect(await savedFirst).toEqual({ ok: true, value: null });
	expect(await savedLatest).toEqual({ ok: true, value: null });
	expect(server.calls).toEqual([
		{ method: 'PUT', url: '/api/user/layout', body: { revision: 3, positions: first } },
		{ method: 'PUT', url: '/api/user/layout', body: { revision: 4, positions: latest } }
	]);
	expect(getState().layout.revision).toBe(5);
	expect(getState().layout.elements[0]).toMatchObject({ x: 3 });
});

it('drops a queued save when the active save refetches a conflict', async () => {
	dispatch(homeSnapshot(home({ layoutRevision: 2, apps: [app('jellyfin')] })));
	const first: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 4, y: 0, w: 1, h: 1 }];
	const queued: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 5, y: 0, w: 1, h: 1 }];
	let releaseFirst: () => void = () => undefined;
	let firstStarted: () => void = () => undefined;
	const waitingForFirst = new Promise<void>((resolve) => {
		firstStarted = resolve;
	});
	server.on('PUT /api/user/layout', () => {
		firstStarted();
		return new Promise<Response>((resolve) => {
			releaseFirst = () => resolve(jsonResponse({ error: 'layout revision conflict' }, 409));
		});
	});
	server.json('GET /api/user/home', home({ layoutRevision: 3, apps: [app('jellyfin')] }));

	const savedFirst = commands.saveLayout(first);
	await waitingForFirst;
	const savedQueued = commands.saveLayout(queued);
	releaseFirst();

	expect((await savedFirst).ok).toBe(false);
	expect((await savedQueued).ok).toBe(false);
	expect(server.count('PUT /api/user/layout')).toBe(1);
	expect(getState().layout.revision).toBe(3);
});
