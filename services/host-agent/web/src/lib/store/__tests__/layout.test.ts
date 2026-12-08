// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The layout slice: membership reconciled from the snapshot, positions owned by
 * the grid and mirrored back. A snapshot changes which tiles exist, never where
 * a placed tile sits.
 */

import { describe, it, expect } from 'vitest';
import { layout, initialLayout } from '../reducers/layout';
import { homeSnapshot, layoutElementAdded, layoutElementRemoved, layoutPositionsSet } from '../actions';
import type { GridElement, HomeApp, HomeData, Launcher } from '$lib/types';

function launcher(overrides: Partial<Launcher> & { id: string }): Launcher {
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

function app(overrides: Partial<HomeApp> & { catalog_id: string }): HomeApp {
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
