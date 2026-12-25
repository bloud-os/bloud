// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { CatalogAppWithRelations } from '$lib/types';
import { displayAppAddress, integrationGroups, setupItems } from '../appSheetView';

function app(
	overrides: Partial<CatalogAppWithRelations> & { catalogId: string }
): CatalogAppWithRelations {
	return {
		displayName: overrides.catalogId,
		description: '',
		category: 'media',
		usedBy: [],
		worksWith: [],
		...overrides
	};
}

describe('setupItems service and storage branches', () => {
	it('lists a cache with no database and multiple databases and caches', () => {
		const cacheOnly = app({
			catalogId: 'cache-only',
			containers: [{ name: 'cache', image: 'docker.io/redis:7-alpine' }]
		});
		expect(setupItems(cacheOnly, 'cache.localhost:8080')).toContainEqual({
			icon: 'database',
			title: 'Database',
			detail: 'Its own Redis cache'
		});

		const both = app({
			catalogId: 'both',
			containers: [
				{ name: 'db-a', image: 'docker.io/postgres:16@sha256:abc' },
				{ name: 'db-b', image: 'docker.io/mariadb:11' },
				{ name: 'cache-a', image: 'docker.io/redis:7-alpine' },
				{ name: 'cache-b', image: 'docker.io/valkey/valkey:8.1' }
			]
		});
		expect(setupItems(both, 'both.localhost:8080')).toContainEqual({
			icon: 'database',
			title: 'Database',
			detail: 'Its own Postgres and MariaDB database and Redis and Valkey cache'
		});
	});

	it('describes several containers with no known service as Services', () => {
		const custom = app({
			catalogId: 'custom',
			containers: [
				{ name: 'one', image: 'docker.io/example/one:1' },
				{ name: 'two', image: 'docker.io/example/two:1' },
				{ name: 'three', image: 'docker.io/example/three:1' }
			]
		});
		expect(setupItems(custom, 'custom.localhost:8080')).toContainEqual({
			icon: 'database',
			title: 'Services',
			detail: 'Runs 3 containers.'
		});
	});

	it('names each shared tree folder and ignores app-private mounts', () => {
		const notes = app({
			catalogId: 'notes',
			containers: [
				{
					name: 'notes',
					image: 'docker.io/example/notes:1',
					volumes: [
						{ source: '{{appDataDir}}/config', destination: '/config' },
						{ source: '{{dataDir}}/shared-trees/notes', destination: '/notes' },
						{ source: '{{dataDir}}/media/music', destination: '/music' },
						{ source: '{{dataDir}}/downloads', destination: '/downloads' },
						{ source: '{{dataDir}}/custom-data', destination: '/custom' }
					]
				}
			]
		});
		const storage = setupItems(notes, 'notes.localhost:8080').find(
			(item) => item.title === 'Storage'
		);
		expect(storage?.detail).toBe(
			'Shared workspace, music library, downloads, and custom data folders'
		);
	});

	it('uses the Bloud account copy for a native-oidc app', () => {
		const penpot = app({
			catalogId: 'penpot',
			displayName: 'Penpot',
			sso: { strategy: 'native-oidc' }
		});
		const signIn = setupItems(penpot, 'penpot.localhost:8080').find(
			(item) => item.title === 'Single sign-on'
		);
		expect(signIn?.detail).toBe('Sign in once with your Bloud account.');
	});
});

describe('integrationGroups with no app', () => {
	it('reports an honest empty list', () => {
		expect(integrationGroups(null, {})).toEqual({
			usedBy: [],
			worksWith: [],
			empty: true
		});
	});
});

describe('displayAppAddress for a malformed address', () => {
	it('strips any scheme instead of throwing', () => {
		expect(displayAppAddress('not a url')).toBe('not a url');
	});
});
