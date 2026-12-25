// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The layout slice: membership reconciled from the snapshot, positions owned by
 * the grid and mirrored back. A snapshot changes which tiles exist, never where
 * a placed tile sits.
 */

import { afterEach, beforeEach, describe, it, expect, vi } from 'vitest';
import { layout, initialLayout } from '../reducers/layout';
import {
	homeSnapshot,
	layoutElementAdded,
	layoutElementRemoved,
	layoutPositionsSet,
	layoutReplaced
} from '../actions';
import { commands } from '../commands';
import { dispatch, getState } from '../kernel';
import { FakeServer, jsonResponse, resetStore, toastMessages } from './harness';
import type { GridElement, HomeApp, HomeData, Launcher } from '$lib/types';

function launcher(overrides: Partial<Launcher> & Pick<Launcher, 'id'>): Launcher {
	return {
		name: overrides.id,
		url: 'https://example.com',
		icon: '',
		x: null,
		y: null,
		w: 1,
		h: 1,
		...overrides
	};
}

function app(overrides: Partial<HomeApp> & Pick<HomeApp, 'catalog_id'>): HomeApp {
	return {
		id: 1,
		display_name: overrides.catalog_id,
		version: '1',
		status: 'running',
		is_system: false,
		installed_at: '2026-01-01',
		updated_at: '2026-01-01',
		x: null,
		y: null,
		w: 1,
		h: 1,
		...overrides
	};
}

function home(data: Partial<HomeData>): HomeData {
	return { apps: [], widgets: [], launchers: [], ...data };
}

function apply(...actions: ReturnType<typeof homeSnapshot>[]): ReturnType<typeof layout> {
	return actions.reduce<ReturnType<typeof layout>>((state, action) => layout(state, action), initialLayout);
}

describe('layout from a snapshot', () => {
	it('builds a launcher tile', () => {
		const state = apply(homeSnapshot(home({ launchers: [launcher({ id: 'l1', name: 'Photos' })] })));
		const expected: GridElement[] = [{ type: 'launcher', id: 'l1', x: null, y: null, w: 1, h: 1 }];
		expect(state.elements).toEqual(expected);
	});

	it('keeps launchers and app tiles in one element list, apps first', () => {
		const state = apply(
			homeSnapshot(
				home({
					apps: [
						{
							id: 1,
							catalog_id: 'jellyfin',
							display_name: 'Jellyfin',
							version: '1',
							status: 'running',
							is_system: false,
							installed_at: '2026-01-01',
							updated_at: '2026-01-01',
							x: null,
							y: null,
							w: 1,
							h: 1
						}
					],
					launchers: [launcher({ id: 'l1' })]
				})
			)
		);
		expect(state.elements.map((el) => el.type)).toEqual(['app', 'launcher']);
	});

	it('builds no tile at all when the snapshot is empty', () => {
		expect(apply(homeSnapshot(home({}))).elements).toEqual([]);
	});
});

describe('local layout edits', () => {
	it('adds an element once, so a double click cannot double the tile', () => {
		const element: GridElement = { type: 'app', id: 'jellyfin', x: null, y: null, w: 1, h: 1 };
		let state = layout(initialLayout, layoutElementAdded(element));
		state = layout(state, layoutElementAdded(element));
		expect(state.elements).toHaveLength(1);
	});

	it('removes by type and id, not by id alone', () => {
		let state = layout(initialLayout, layoutElementAdded({ type: 'widget', id: 'clock', x: 0, y: 0, w: 2, h: 2 }));
		state = layout(state, layoutElementRemoved({ type: 'app', id: 'clock' }));
		expect(state.elements).toHaveLength(1);
		state = layout(state, layoutElementRemoved({ type: 'widget', id: 'clock' }));
		expect(state.elements).toHaveLength(0);
	});
});

describe('membership reconciliation', () => {
	it('seeds positions from the first snapshot', () => {
		const state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 2, y: 1 })] })));
		expect(state.elements).toEqual([{ type: 'app', id: 'jellyfin', x: 2, y: 1, w: 1, h: 1 }]);
	});

	it('never moves a placed tile when a later snapshot carries a different position', () => {
		// The first snapshot places the tile, and the grid mirrors a user drag
		// back to (4,3).
		let state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 2, y: 1 })] })));
		state = layout(state, layoutPositionsSet([{ type: 'app', id: 'jellyfin', x: 4, y: 3, w: 1, h: 1 }]));

		// A later snapshot still carries the stale server position (2,1). Membership
		// is unchanged, so the tile stays where the grid put it and the state is the
		// identical object.
		const before = state.elements;
		state = layout(state, homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 2, y: 1 })] })));
		expect(state.elements).toBe(before);
		expect(state.elements[0]).toMatchObject({ x: 4, y: 3 });
	});

	it('adds a tile a snapshot introduces, at the snapshot position', () => {
		let state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })] })));
		state = layout(
			state,
			homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 }), app({ catalog_id: 'immich' })] }))
		);
		expect(state.elements.map((el) => el.id)).toEqual(['jellyfin', 'immich']);
		// The new tile takes the snapshot position; null means the grid auto-places it.
		expect(state.elements[1]).toMatchObject({ id: 'immich', x: null, y: null });
	});

	it('removes a tile a snapshot no longer lists', () => {
		let state = apply(
			homeSnapshot(
				home({
					apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 }), app({ catalog_id: 'immich', x: 1, y: 0 })]
				})
			)
		);
		state = layout(state, homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })] })));
		expect(state.elements.map((el) => el.id)).toEqual(['jellyfin']);
	});

	it('returns the identical state when membership is unchanged', () => {
		const state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })] })));
		const after = layout(state, homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })] })));
		expect(after).toBe(state);
	});

	it('marks a replaced layout so the grid moves tiles to the refetched positions', () => {
		let state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })] })));
		const epoch = state.replaceEpoch;
		state = layout(state, homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin', x: 2, y: 0 })] })));
		expect(state.replaceEpoch).toBe(epoch);
		const replaced = layoutReplaced(home({ layoutRevision: 3, apps: [app({ catalog_id: 'jellyfin', x: 1 })] }));
		state = layout(state, replaced);
		expect(state.replaceEpoch).toBe(epoch + 1);
		expect(state.elements[0]).toMatchObject({ x: 1 });
		state = layout(state, replaced);
		expect(state.replaceEpoch).toBe(epoch + 2);
	});
});

describe('position mirror', () => {
	it('folds settled positions in without touching membership or order', () => {
		let state = apply(
			homeSnapshot(
				home({
					apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 }), app({ catalog_id: 'immich', x: 1, y: 0 })]
				})
			)
		);
		state = layout(
			state,
			layoutPositionsSet([
				{ type: 'app', id: 'immich', x: 5, y: 2, w: 1, h: 1 },
				{ type: 'app', id: 'jellyfin', x: 3, y: 1, w: 1, h: 1 }
			])
		);
		expect(state.elements.map((el) => el.id)).toEqual(['jellyfin', 'immich']);
		expect(state.elements[0]).toMatchObject({ x: 3, y: 1 });
		expect(state.elements[1]).toMatchObject({ x: 5, y: 2 });
	});

	it('ignores a mirror for an element that is not on the grid', () => {
		const state = apply(homeSnapshot(home({ apps: [app({ catalog_id: 'jellyfin' })] })));
		const after = layout(state, layoutPositionsSet([{ type: 'app', id: 'ghost', x: 9, y: 9, w: 1, h: 1 }]));
		expect(after.elements).toBe(state.elements);
	});
});


describe('layout revisions', () => {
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

	it('records the revision from a snapshot', () => {
		const state = layout(
			initialLayout,
			homeSnapshot(home({ layoutRevision: 4, apps: [app({ catalog_id: 'jellyfin' })] }))
		);
		expect(state.revision).toBe(4);
	});

	it('sends the stored revision and records the returned one', async () => {
		dispatch(
			homeSnapshot(
				home({
					layoutRevision: 3,
					apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })]
				})
			)
		);
		const moved: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 2, y: 1, w: 1, h: 1 }];
		server.json('PUT /api/user/layout', { status: 'saved', revision: 4 });

		const result = await commands.saveLayout(moved);

		expect(result).toEqual({ ok: true, value: null });
		expect(server.calls).toEqual([
			{ method: 'PUT', url: '/api/user/layout', body: { revision: 3, positions: moved } }
		]);
		expect(getState().layout.revision).toBe(4);
		expect(getState().layout.elements[0]).toMatchObject({ id: 'jellyfin', x: 2, y: 1 });
	});

	it('refetches and replaces the optimistic layout on a conflict', async () => {
		dispatch(
			homeSnapshot(
				home({
					layoutRevision: 2,
					apps: [app({ catalog_id: 'jellyfin', x: 0, y: 0 })]
				})
			)
		);
		const optimistic: GridElement[] = [{ type: 'app', id: 'jellyfin', x: 5, y: 5, w: 1, h: 1 }];
		server.on('PUT /api/user/layout', () => jsonResponse({ error: 'layout revision conflict', revision: 3 }, 409));
		server.json(
			'GET /api/user/home',
			home({
				layoutRevision: 3,
				apps: [app({ catalog_id: 'jellyfin', x: 1, y: 2 })]
			})
		);

		const result = await commands.saveLayout(optimistic);

		expect(result.ok).toBe(false);
		expect(server.count('GET /api/user/home')).toBe(1);
		expect(getState().layout.revision).toBe(3);
		expect(getState().layout.elements).toEqual([
			{ type: 'app', id: 'jellyfin', x: 1, y: 2, w: 1, h: 1 }
		]);
		expect(getState().commands.byKey['layout:home'].status).toBe('failed');
		expect(toastMessages()).toEqual(['The layout changed in another tab.']);
	});
});
