// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { CatalogApp } from '$lib/types';
import {
	actionForRow,
	buildSearchRows,
	enterAction,
	looksLikeQuestion,
	searchApps,
	type SearchInstalledApp
} from '../search';

const catalogApp = (
	catalogId: string,
	displayName: string,
	description: string,
	category: string
): CatalogApp => ({ catalogId, displayName, description, category });

const CATALOG: CatalogApp[] = [
	catalogApp('jellyfin', 'Jellyfin', 'Media server for films and shows', 'Media'),
	catalogApp('immich', 'Immich', 'Photo and video backup', 'Photos'),
	catalogApp('radarr', 'Radarr', 'Movie collection manager', 'Media'),
	catalogApp('sonarr', 'Sonarr', 'TV collection manager', 'Media'),
	catalogApp('navidrome', 'Navidrome', 'Music streaming server', 'Media'),
	catalogApp('vaultwarden', 'Vaultwarden', 'Password vault', 'Security')
];

const INSTALLED: SearchInstalledApp[] = [
	{ catalog_id: 'immich', display_name: 'Immich', status: 'installing' },
	{ catalog_id: 'jellyfin', display_name: 'Jellyfin', status: 'running' }
];

describe('looksLikeQuestion', () => {
	it('classifies questions by punctuation and question words', () => {
		expect(looksLikeQuestion('how do I install jellyfin?')).toBe(true);
		expect(looksLikeQuestion('why is immich starting')).toBe(true);
		expect(looksLikeQuestion('What apps use the most disk')).toBe(true);
		expect(looksLikeQuestion('show me the address')).toBe(true);
		expect(looksLikeQuestion('is radarr healthy?')).toBe(true);
	});

	it('leaves app queries as app queries', () => {
		expect(looksLikeQuestion('jellyfin')).toBe(false);
		expect(looksLikeQuestion('media server')).toBe(false);
		expect(looksLikeQuestion('   ')).toBe(false);
		expect(looksLikeQuestion('')).toBe(false);
	});
});

describe('searchApps', () => {
	it('returns nothing for an empty query', () => {
		expect(searchApps('', CATALOG, INSTALLED)).toEqual([]);
		expect(searchApps('   ', CATALOG, INSTALLED)).toEqual([]);
	});

	it('matches catalog and installed apps by name, category, id, and description', () => {
		const byName = searchApps('jellyfin', CATALOG, INSTALLED);
		expect(byName.map((app) => app.catalogId)).toEqual(['jellyfin']);
		expect(byName[0].installed).toBe(true);
		expect(byName[0].status).toBe('running');

		const byCategory = searchApps('media', CATALOG, INSTALLED);
		expect(byCategory.map((app) => app.catalogId)).toEqual([
			'jellyfin',
			'navidrome',
			'radarr',
			'sonarr'
		]);

		expect(searchApps('vault', CATALOG, INSTALLED).map((app) => app.catalogId)).toEqual([
			'vaultwarden'
		]);
		expect(searchApps('backup', CATALOG, INSTALLED).map((app) => app.catalogId)).toEqual([
			'immich'
		]);
	});

	it('finds an installed app that the catalog list does not carry', () => {
		const installed: SearchInstalledApp[] = [
			{ catalog_id: 'paperless', display_name: 'Paperless-ngx', status: 'running' }
		];
		const matches = searchApps('paperless', CATALOG, installed);
		expect(matches).toEqual([
			{
				catalogId: 'paperless',
				displayName: 'Paperless-ngx',
				description: '',
				category: '',
				estimatedSizeMB: undefined,
				installed: true,
				status: 'running'
			}
		]);
	});

	it('ranks installed apps first and ignores system and headless apps', () => {
		const installed: SearchInstalledApp[] = [
			{ catalog_id: 'radarr', display_name: 'Radarr', status: 'running' },
			{ catalog_id: 'traefik', display_name: 'Traefik', status: 'running', is_system: true },
			{ catalog_id: 'hermes', display_name: 'Hermes', status: 'running', headless: true }
		];
		const matches = searchApps('arr', CATALOG, installed);
		expect(matches.map((app) => app.catalogId)).toEqual(['radarr', 'sonarr']);
		expect(matches.some((app) => app.catalogId === 'traefik')).toBe(false);
		expect(matches.some((app) => app.catalogId === 'hermes')).toBe(false);
		expect(searchApps('traefik', CATALOG, installed)).toEqual([]);
	});

	it('caps the result list', () => {
		const matches = searchApps('a', CATALOG, INSTALLED, 2);
		expect(matches).toHaveLength(2);
	});
});

describe('buildSearchRows', () => {
	it('puts the Ask Bloud row at the end of matching apps', () => {
		const rows = buildSearchRows('  jell  ', CATALOG, INSTALLED);
		expect(rows[0]).toEqual({
			kind: 'app',
			app: expect.objectContaining({ catalogId: 'jellyfin' })
		});
		expect(rows.at(-1)).toEqual({ kind: 'ask', query: 'jell' });
		expect(rows.filter((row) => row.kind === 'ask')).toHaveLength(1);
	});

	it('keeps the Ask Bloud row when no app matches', () => {
		const rows = buildSearchRows('what is using all my ram?', CATALOG, INSTALLED);
		expect(rows).toEqual([{ kind: 'ask', query: 'what is using all my ram?' }]);
	});

	it('has no rows for an empty query', () => {
		expect(buildSearchRows('   ', CATALOG, INSTALLED)).toEqual([]);
	});
});

describe('actionForRow', () => {
	it('opens an app row and asks from the Ask Bloud row', () => {
		const rows = buildSearchRows('jellyfin', CATALOG, INSTALLED);
		expect(actionForRow(rows[0])).toEqual({ kind: 'open-app', appId: 'jellyfin' });
		expect(actionForRow(rows.at(-1))).toEqual({ kind: 'ask', query: 'jellyfin' });
		expect(actionForRow(undefined)).toEqual({ kind: 'none' });
	});
});

describe('enterAction', () => {
	it('does nothing on an empty query', () => {
		expect(enterAction('  ', [])).toEqual({ kind: 'none' });
	});

	it('opens the first matching app for an app query', () => {
		const rows = buildSearchRows('media', CATALOG, INSTALLED);
		expect(enterAction('media', rows)).toEqual({ kind: 'open-app', appId: 'jellyfin' });
	});

	it('asks Bloud when the query is a question even if apps match', () => {
		const query = 'how is media doing?';
		const rows = buildSearchRows(query, CATALOG, INSTALLED);
		expect(enterAction(query, rows)).toEqual({ kind: 'ask', query });
	});

	it('asks Bloud when no app matches', () => {
		const rows = buildSearchRows('paperless', CATALOG, INSTALLED);
		expect(enterAction('paperless', rows)).toEqual({ kind: 'ask', query: 'paperless' });
	});

	it('runs the active row when the keyboard selected one', () => {
		const rows = buildSearchRows('media', CATALOG, INSTALLED);
		const askIndex = rows.length - 1;
		expect(enterAction('media', rows, askIndex)).toEqual({ kind: 'ask', query: 'media' });
		expect(enterAction('media', rows, 1)).toEqual({ kind: 'open-app', appId: 'navidrome' });
	});
});

describe('search fallbacks and limits', () => {
	it('formats a catalog id when the catalog entry has no display name', () => {
		const matches = searchApps(
			'media',
			[{ catalogId: 'media-tools', displayName: '', description: '', category: 'Media' }],
			[]
		);
		expect(matches[0]?.displayName).toBe('Media-tools');
	});

	it('caps the app rows and keeps the Ask Bloud row after them', () => {
		const rows = buildSearchRows('a', CATALOG, INSTALLED, 2);
		expect(rows.filter((row) => row.kind === 'app')).toHaveLength(2);
		expect(rows.at(-1)).toEqual({ kind: 'ask', query: 'a' });
	});

	it('ignores an active row index that is off the list', () => {
		const rows = buildSearchRows('media', CATALOG, INSTALLED);
		expect(enterAction('media', rows, 99)).toEqual({ kind: 'open-app', appId: 'jellyfin' });
	});
});

describe('searchApps derived apps', () => {
	it('hides installed derived apps from search', () => {
		const rows = searchApps(
			'hermes',
			[],
			[
				{
					catalog_id: 'hermes',
					display_name: 'Hermes',
					status: 'running',
					derived: true
				}
			]
		);
		expect(rows).toEqual([]);
	});
});
