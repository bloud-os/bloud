// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { catalogCategories, filterCatalogApps } from '../catalogBrowse';
import type { CatalogApp } from '$lib/types';

const app = (catalogId: string, over: Partial<CatalogApp> = {}): CatalogApp => ({
	catalogId,
	displayName: '',
	description: '',
	category: '',
	...over
});

describe('catalogCategories', () => {
	it('lists each category once in sorted order', () => {
		const apps = [
			app('one', { category: 'media' }),
			app('two', { category: 'tools' }),
			app('three', { category: 'media' }),
			app('four')
		];
		expect(catalogCategories(apps)).toEqual(['media', 'tools']);
	});
});

describe('filterCatalogApps', () => {
	const apps = [
		app('ha-mcp', { displayName: 'Home Assistant MCP', category: 'tools', description: 'Agent tools' }),
		app('immich', { displayName: 'Immich', category: 'media', description: 'Photos and videos' }),
		app('z', { displayName: 'alpha', category: 'media', description: 'Music' }),
		app('a', { displayName: 'Beta', category: 'tools', description: 'Notes' })
	];

	it('sorts by display name, falling back to the catalog id', () => {
		expect(filterCatalogApps(apps, { query: '', category: null }).map((entry) => entry.catalogId)).toEqual([
			'z',
			'a',
			'ha-mcp',
			'immich'
		]);
	});

	it('filters by category and query without mutating the input', () => {
		const copy = [...apps];
		const result = filterCatalogApps(apps, { query: 'photos', category: 'media' });
		expect(result.map((entry) => entry.catalogId)).toEqual(['immich']);
		expect(apps).toEqual(copy);
	});

	it('matches the catalog id, display name, and description case-insensitively', () => {
		expect(filterCatalogApps(apps, { query: 'HA-MCP', category: null }).map((e) => e.catalogId)).toEqual([
			'ha-mcp'
		]);
		expect(filterCatalogApps(apps, { query: 'beta', category: null }).map((e) => e.catalogId)).toEqual([
			'a'
		]);
		expect(filterCatalogApps(apps, { query: 'music', category: null }).map((e) => e.catalogId)).toEqual([
			'z'
		]);
	});

	it('returns a new array even when nothing filters out', () => {
		const result = filterCatalogApps(apps, { query: '', category: null });
		expect(result).not.toBe(apps);
	});
});
