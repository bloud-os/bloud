// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { CatalogAppWithRelations } from '$lib/types';
import {
	displayAppAddress,
	integrationGroups,
	isMcpHelper,
	sheetApp,
	sheetLifecycle,
	setupItems
} from '../appSheetView';

function app(overrides: Partial<CatalogAppWithRelations> & { catalogId: string }): CatalogAppWithRelations {
	return {
		displayName: overrides.catalogId,
		description: '',
		category: 'media',
		usedBy: [],
		worksWith: [],
		...overrides
	};
}

const jellyfin = app({
	catalogId: 'jellyfin',
	displayName: 'Jellyfin',
	category: 'media',
	estimatedSizeMB: 1150,
	usedBy: ['arr-mcp', 'seerr'],
	worksWith: [],
	sso: { strategy: 'ldap' },
	containers: [
		{
			name: 'apps-jellyfin',
			image: 'docker.io/jellyfin/jellyfin:10.11.11',
			volumes: [
				{ source: '{{appDataDir}}/config', destination: '/config' },
				{ source: '{{dataDir}}/media/movies', destination: '/movies' },
				{ source: '{{dataDir}}/media/shows', destination: '/shows' }
			]
		}
	]
});

const seerr = app({
	catalogId: 'seerr',
	displayName: 'Seerr',
	category: 'media',
	usedBy: ['arr-mcp'],
	worksWith: ['jellyfin', 'radarr', 'sonarr'],
	sso: { strategy: 'none' },
	containers: [
		{
			name: 'apps-seerr',
			image: 'ghcr.io/seerr-team/seerr:v3.5.2',
			volumes: [{ source: '{{appDataDir}}/config', destination: '/app/config' }]
		}
	]
});

const navidrome = app({
	catalogId: 'navidrome',
	displayName: 'Navidrome',
	usedBy: ['navidrome-mcp'],
	worksWith: [],
	sso: { strategy: 'forward-auth' }
});

const navidromeMcp = app({
	catalogId: 'navidrome-mcp',
	displayName: 'Navidrome MCP',
	headless: true,
	provides: { mcp: { values: { serverName: 'navidrome-mcp' } } },
	worksWith: ['navidrome'],
	usedBy: ['hermes'],
	containers: [{ name: 'apps-navidrome-mcp', image: 'ghcr.io/blakeem/navidrome-mcp:3.1.0' }]
});

const arrMcp = app({
	catalogId: 'arr-mcp',
	displayName: 'Arr MCP',
	usedBy: ['hermes'],
	worksWith: ['jellyfin', 'lidarr', 'prowlarr', 'radarr', 'seerr', 'sonarr']
});

const radarr = app({ catalogId: 'radarr', displayName: 'Radarr' });
const sonarr = app({ catalogId: 'sonarr', displayName: 'Sonarr' });
const prowlarr = app({ catalogId: 'prowlarr', displayName: 'Prowlarr' });

const traefik = app({ catalogId: 'traefik', displayName: 'Traefik', isSystem: true });
const authentik = app({ catalogId: 'authentik', displayName: 'Authentik', isSystem: true });

const byId: Record<string, CatalogAppWithRelations> = Object.fromEntries(
	[
		jellyfin,
		seerr,
		navidrome,
		navidromeMcp,
		arrMcp,
		radarr,
		sonarr,
		prowlarr,
		traefik,
		authentik
	].map((entry) => [entry.catalogId, entry])
);

describe('integrationGroups', () => {
	it('shows the actual API relations for Jellyfin', () => {
		const groups = integrationGroups(jellyfin, byId);
		expect(groups.empty).toBe(false);
		expect(groups.usedBy.map((chip) => chip.id)).toEqual(['arr-mcp', 'seerr']);
		expect(groups.usedBy.map((chip) => chip.displayName)).toEqual(['Arr MCP', 'Seerr']);
		expect(groups.worksWith).toEqual([]);
	});

	it('shows the actual API relations for Seerr', () => {
		const groups = integrationGroups(seerr, byId);
		expect(groups.usedBy.map((chip) => chip.id)).toEqual(['arr-mcp']);
		expect(groups.worksWith.map((chip) => chip.id)).toEqual(['jellyfin', 'radarr', 'sonarr']);
	});

	it('excludes Traefik and Authentik even when the payload names them', () => {
		const withPlumbing = app({
			catalogId: 'jellyfin',
			usedBy: ['traefik', 'authentik', 'seerr'],
			worksWith: ['traefik']
		});
		const groups = integrationGroups(withPlumbing, byId);
		expect(groups.usedBy.map((chip) => chip.id)).toEqual(['seerr']);
		expect(groups.worksWith).toEqual([]);
	});

	it('excludes any app marked as a system app', () => {
		const hidden = app({ catalogId: 'internal-proxy', displayName: 'Internal', isSystem: true });
		const withSystem = app({ catalogId: 'jellyfin', usedBy: ['internal-proxy', 'seerr'] });
		const groups = integrationGroups(withSystem, { ...byId, 'internal-proxy': hidden });
		expect(groups.usedBy.map((chip) => chip.id)).toEqual(['seerr']);
	});

	it('reports an honest empty list when the app has no relationships', () => {
		const groups = integrationGroups(app({ catalogId: 'solo' }), byId);
		expect(groups.empty).toBe(true);
		expect(groups.usedBy).toEqual([]);
		expect(groups.worksWith).toEqual([]);
	});

	it('deduplicates repeated ids and falls back to a formatted id for unknown apps', () => {
		const grouped = app({ catalogId: 'jellyfin', usedBy: ['seerr', 'seerr', 'ghost-app'] });
		const groups = integrationGroups(grouped, byId);
		expect(groups.usedBy).toEqual([
			{ id: 'seerr', displayName: 'Seerr' },
			{ id: 'ghost-app', displayName: 'Ghost-app' }
		]);
	});
});

describe('setupItems', () => {
	it('derives Jellyfin wiring from catalog metadata', () => {
		expect(setupItems(jellyfin, 'jellyfin.localhost:8080')).toEqual([
			{ icon: 'globe', title: 'HTTPS address', detail: 'jellyfin.localhost:8080' },
			{
				icon: 'key',
				title: 'Single sign-on',
				detail: 'Single sign-on through Authentik (LDAP)'
			},
			{ icon: 'folder', title: 'Storage', detail: 'Shared media library folder' }
		]);
	});

	it('does not claim single sign-on for an app whose metadata says none', () => {
		expect(setupItems(seerr, 'seerr.localhost:8080')).toEqual([
			{ icon: 'globe', title: 'HTTPS address', detail: 'seerr.localhost:8080' },
			{
				icon: 'plug',
				title: 'Local network link',
				detail: 'Works alongside your other apps on this instance.'
			},
			{
				icon: 'folder',
				title: 'Storage',
				detail: "App data stays in Bloud's data folder."
			}
		]);
	});

	it('derives databases and caches from the container images', () => {
		const immich = app({
			catalogId: 'immich',
			sso: { strategy: 'native-oidc' },
			containers: [
				{ name: 'immich-db', image: 'docker.io/pgvector/pgvector:0.8.7-pg16' },
				{ name: 'immich-redis', image: 'docker.io/redis:7-alpine' },
				{ name: 'immich-server', image: 'ghcr.io/immich-app/immich-server:v3.4.2' },
				{
					name: 'immich-ml',
					image: 'ghcr.io/immich-app/immich-machine-learning:v3.4.2'
				}
			]
		});
		const items = setupItems(immich, 'immich.localhost:8080');
		expect(items).toContainEqual({
			icon: 'database',
			title: 'Database',
			detail: 'Its own Postgres database and Redis cache'
		});
	});
});

describe('setupItems for services and helpers', () => {
	it('uses the agent connection for an MCP helper', () => {
		expect(setupItems(navidromeMcp, 'navidrome-mcp.localhost:8080')).toEqual([
			{ icon: 'globe', title: 'HTTPS address', detail: 'navidrome-mcp.localhost:8080' },
			{
				icon: 'plug',
				title: 'Agent connection',
				detail: 'Ready for your agent to reach Navidrome MCP.'
			}
		]);
	});

	it('lists shared download and media folders from volume declarations', () => {
		const lidarr = app({
			catalogId: 'lidarr',
			sso: { strategy: 'forward-auth' },
			containers: [
				{
					name: 'apps-lidarr',
					image: 'lscr.io/linuxserver/lidarr:3.1.6.5079-ls52',
					volumes: [
						{ source: '{{appDataDir}}/config', destination: '/config' },
						{ source: '{{dataDir}}/media/music', destination: '/music' },
						{ source: '{{dataDir}}/downloads', destination: '/downloads' }
					]
				}
			]
		});
		const storage = setupItems(lidarr, 'lidarr.localhost:8080').find(
			(item) => item.title === 'Storage'
		);
		expect(storage?.detail).toBe('Shared music library and downloads folders');
	});

	it('keeps a full app that offers MCP on its normal setup list', () => {
		const penpot = app({
			catalogId: 'penpot',
			displayName: 'Penpot',
			provides: { mcp: { values: { serverName: 'penpot' } } },
			sso: { strategy: 'native-oidc' },
			containers: [
				{ name: 'penpot-db', image: 'docker.io/library/postgres:15' },
				{ name: 'penpot-cache', image: 'docker.io/valkey/valkey:8.1' },
				{ name: 'penpot-web', image: 'docker.io/penpotapp/backend:2.20.0' }
			]
		});
		expect(isMcpHelper(penpot)).toBe(false);
		expect(isMcpHelper(navidromeMcp)).toBe(true);
		const titles = setupItems(penpot, 'penpot.localhost:8080').map((item) => item.title);
		expect(titles).toEqual(['HTTPS address', 'Single sign-on', 'Database', 'Storage']);
	});
});

describe('sheetLifecycle', () => {
	it('maps every installed status', () => {
		expect(sheetLifecycle(undefined)).toBe('available');
		expect(sheetLifecycle('running')).toBe('running');
		expect(sheetLifecycle('installing')).toBe('installing');
		expect(sheetLifecycle('starting')).toBe('installing');
		expect(sheetLifecycle('uninstalling')).toBe('uninstalling');
		expect(sheetLifecycle('stopped')).toBe('stopped');
		expect(sheetLifecycle('error')).toBe('attention');
		expect(sheetLifecycle('failed')).toBe('attention');
	});
});

describe('displayAppAddress', () => {
	it('keeps the host and port a person reads', () => {
		expect(displayAppAddress('http://jellyfin.localhost:8080')).toBe('jellyfin.localhost:8080');
		expect(displayAppAddress('https://seerr.example.com')).toBe('seerr.example.com');
		expect(displayAppAddress('')).toBe('');
	});
});

describe('sheetApp', () => {
	const hermes = app({ catalogId: 'hermes', displayName: 'Hermes', agentRuntime: true });

	it('shows an installed derived app from metadata missing from the catalog', () => {
		expect(sheetApp('hermes', {}, hermes)).toBe(hermes);
	});

	it('prefers the catalog entry when the catalog carries the app', () => {
		const listed = app({ catalogId: 'hermes', displayName: 'Listed Hermes' });
		expect(sheetApp('hermes', { hermes: listed }, hermes)).toBe(listed);
	});

	it('ignores metadata fetched for another app', () => {
		expect(sheetApp('hermes', {}, app({ catalogId: 'immich' }))).toBeUndefined();
	});
});
