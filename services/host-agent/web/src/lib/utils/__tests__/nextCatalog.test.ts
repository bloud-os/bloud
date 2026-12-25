// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { AppProgress } from '$lib/store';
import type { CatalogApp } from '$lib/types';
import {
	filterNextCatalogApps,
	nextCatalogCardView,
	nextCatalogEmptyState,
	nextCatalogProgressLabel
} from '../nextCatalog';

const app = (catalogId: string, over: Partial<CatalogApp> = {}): CatalogApp => ({
	catalogId,
	displayName: '',
	description: '',
	category: '',
	...over
});

const progress = (over: Partial<AppProgress> = {}): AppProgress => ({
	phase: null,
	lastPhase: null,
	phaseDetail: '',
	percent: null,
	error: '',
	components: {},
	phaseHistory: [],
	updatedAt: 0,
	...over
});

describe('filterNextCatalogApps', () => {
	const apps = [
		app('ha-mcp', { displayName: 'Home Assistant MCP', category: 'tools', description: 'Agent tools' }),
		app('immich', { displayName: 'Immich', category: 'media', description: 'Photos and videos' }),
		app('z', { displayName: 'alpha', category: 'media', description: 'Music' }),
		app('a', { displayName: 'Beta', category: 'tools', description: 'Notes' })
	];

	it('sorts by display name and keeps the classic category filter', () => {
		const result = filterNextCatalogApps(apps, { query: '', category: 'media' });
		expect(result.map((entry) => entry.catalogId)).toEqual(['z', 'immich']);
	});

	it('matches name, description, and category text case-insensitively', () => {
		expect(filterNextCatalogApps(apps, { query: 'home', category: null }).map((e) => e.catalogId)).toEqual([
			'ha-mcp'
		]);
		expect(filterNextCatalogApps(apps, { query: 'music', category: null }).map((e) => e.catalogId)).toEqual([
			'z'
		]);
		expect(filterNextCatalogApps(apps, { query: 'TOOLS', category: null }).map((e) => e.catalogId)).toEqual([
			'a',
			'ha-mcp'
		]);
	});

	it('trims the query and returns every app for an empty search', () => {
		expect(filterNextCatalogApps(apps, { query: '   ', category: null }).map((e) => e.catalogId)).toEqual([
			'z',
			'a',
			'ha-mcp',
			'immich'
		]);
		expect(filterNextCatalogApps(apps, { query: '  beta  ', category: null }).map((e) => e.catalogId)).toEqual([
			'a'
		]);
	});
});

describe('nextCatalogCardView', () => {
	it('shows Open for a running app and marks it installed', () => {
		const view = nextCatalogCardView(app('jellyfin', { displayName: 'Jellyfin' }), 'running');
		expect(view.state).toBe('installed');
		expect(view.badge).toBe('Installed');
		expect(view.badgeTone).toBe('ok');
		expect(view.action).toBe('open');
		expect(view.actionLabel).toBe('Open');
	});

	it('shows Review when the installed app is in error or failed', () => {
		for (const status of ['error', 'failed']) {
			const view = nextCatalogCardView(app('jellyfin', { displayName: 'Jellyfin' }), status);
			expect(view.state).toBe('installed');
			expect(view.action).toBe('review');
			expect(view.actionLabel).toBe('Review');
		}
	});

	it('shows install progress and no card action while installing or uninstalling', () => {
		const installing = nextCatalogCardView(app('jellyfin'), 'installing');
		expect(installing.state).toBe('installing');
		expect(installing.badge).toBe('Installing');
		expect(installing.action).toBe('none');

		const starting = nextCatalogCardView(app('jellyfin'), 'starting');
		expect(starting.state).toBe('installing');

		const removing = nextCatalogCardView(app('jellyfin'), 'uninstalling');
		expect(removing.state).toBe('uninstalling');
		expect(removing.badge).toBe('Removing');
		expect(removing.action).toBe('none');
	});

	it('shows Needs setup when an app cannot install until the operator acts', () => {
		const view = nextCatalogCardView(
			app('hindsight', { displayName: 'Hindsight', installBlockers: ['Add an embeddings endpoint'] }),
			null
		);
		expect(view.state).toBe('needs-setup');
		expect(view.badge).toBe('Needs setup');
		expect(view.badgeTone).toBe('warn');
		expect(view.action).toBe('view');
	});

	it('shows View with no badge for an app that is not installed', () => {
		const view = nextCatalogCardView(app('immich', { displayName: 'Immich' }), undefined);
		expect(view.state).toBe('available');
		expect(view.badge).toBeNull();
		expect(view.badgeTone).toBeNull();
		expect(view.action).toBe('view');
		expect(view.actionLabel).toBe('View');
		expect(view.accessibleLabel).toBe('View and install Immich');
	});
});

describe('nextCatalogProgressLabel', () => {
	it('rounds a known pull percentage and stays empty without one', () => {
		expect(nextCatalogProgressLabel(progress({ percent: 34.4 }))).toBe('34%');
		expect(nextCatalogProgressLabel(progress({ percent: 0 }))).toBe('0%');
		expect(nextCatalogProgressLabel(progress())).toBe('');
		expect(nextCatalogProgressLabel(null)).toBe('');
	});
});

describe('nextCatalogEmptyState', () => {
	it('names an empty catalog, a query, and a category', () => {
		expect(nextCatalogEmptyState('', null, 0).title).toBe('No apps to show');
		expect(nextCatalogEmptyState('  jelly  ', null, 3)).toEqual({
			title: 'No apps match "jelly"',
			description: 'Try a different search or category.'
		});
		expect(nextCatalogEmptyState('', 'media', 3).title).toBe('No apps in media');
		expect(nextCatalogEmptyState('', null, 3).title).toBe('No apps to show');
	});
});
