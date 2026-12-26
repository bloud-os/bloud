// SPDX-License-Identifier: AGPL-3.0-only
/** The apps slice and the tile rule. */

import { describe, it, expect } from 'vitest';
import { apps, initialApps, isGridApp } from '../reducers/apps';
import { homeSnapshot, layoutElementRemoved } from '../actions';
import type { App, AppStatus, HomeData } from '$lib/types';

function app(overrides: Partial<App> & Pick<App, 'catalog_id'>): App {
	return {
		id: 1,
		display_name: overrides.catalog_id,
		version: '1',
		status: 'running',
		is_system: false,
		installed_at: '2026-01-01',
		updated_at: '2026-01-01',
		...overrides
	};
}

function home(apps: HomeData['apps']): HomeData {
	return { apps, widgets: [] };
}

function homeApp(overrides: Partial<App> & Pick<App, 'catalog_id'>): HomeData['apps'][number] {
	return { ...app(overrides), x: null, y: null, w: 1, h: 1 };
}

describe('isGridApp', () => {
	it('gives a tile to an app with a UI', () => {
		expect(isGridApp(app({ catalog_id: 'jellyfin' }))).toBe(true);
	});

	it('gives no tile to a headless app', () => {
		expect(isGridApp(app({ catalog_id: 'affine-mcp', headless: true }))).toBe(false);
	});

	it('gives no tile to a system app', () => {
		expect(isGridApp(app({ catalog_id: 'traefik', is_system: true }))).toBe(false);
	});

	it('gives no tile to an app mid-uninstall', () => {
		expect(isGridApp(app({ catalog_id: 'jellyfin', status: 'uninstalling' }))).toBe(false);
	});

	it('gives no tile to a headless app even while it is installing', () => {
		expect(isGridApp(app({ catalog_id: 'affine-mcp', headless: true, status: 'installing' }))).toBe(false);
	});

	it('treats a missing headless field as having a UI', () => {
		expect(isGridApp(app({ catalog_id: 'immich' }))).toBe(true);
	});
});

describe('apps slice', () => {
	it('keys the snapshot by catalog id and keeps its order', () => {
		const state = apps(
			initialApps,
			homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' }), homeApp({ catalog_id: 'navidrome' })]))
		);
		expect(state.order).toEqual(['jellyfin', 'navidrome']);
		expect(state.byId.navidrome.display_name).toBe('navidrome');
		expect(state.loading).toBe(false);
	});

	it('keeps a headless app in the slice, so its status still flows', () => {
		const state = apps(
			initialApps,
			homeSnapshot(home([homeApp({ catalog_id: 'affine-mcp', headless: true, status: 'error' })]))
		);
		expect(Object.keys(state.byId)).toHaveLength(1);
		expect(isGridApp(state.byId['affine-mcp'])).toBe(false);
	});

	it('replaces rather than merges: an app the snapshot dropped is gone', () => {
		const withBoth = apps(
			initialApps,
			homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' }), homeApp({ catalog_id: 'navidrome' })]))
		);
		const after = apps(withBoth, homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' })])));
		expect(after.byId.navidrome).toBeUndefined();
	});

	it('records a status patch without touching the rest', () => {
		const base = apps(initialApps, homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' })])));
		const patched = apps(base, {
			type: 'apps/statusPatched',
			payload: { catalogId: 'jellyfin', status: 'uninstalling' as AppStatus }
		});
		expect(patched.byId.jellyfin.status).toBe('uninstalling');
	});
});

// The element-removed delta is how an uninstall settles: the record leaves
// the confirmed slice at once, instead of the command waiting for the next
// snapshot.
describe('element-removed delta', () => {
	it('drops the app record and its order entry', () => {
		const base = apps(
			initialApps,
			homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' }), homeApp({ catalog_id: 'navidrome' })]))
		);
		const after = apps(base, layoutElementRemoved({ type: 'app', id: 'jellyfin' }));
		expect(after.byId.jellyfin).toBeUndefined();
		expect(after.order).toEqual(['navidrome']);
	});

	it('leaves other element types and unknown ids alone', () => {
		const base = apps(initialApps, homeSnapshot(home([homeApp({ catalog_id: 'jellyfin' })])));
		expect(apps(base, layoutElementRemoved({ type: 'widget', id: 'jellyfin' }))).toBe(base);
		expect(apps(base, layoutElementRemoved({ type: 'app', id: 'sonarr' }))).toBe(base);
	});
});
