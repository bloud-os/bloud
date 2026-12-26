// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure view data for the next-look app sheet.
 *
 * The sheet reads relationships and wiring from the catalog payload. System
 * plumbing never appears in the integration chips; it stays in the setup list.
 * The metadata relations do not include the design's transitive groupings, so
 * the sheet shows exactly what /api/apps returns.
 */

import type { CatalogApp, CatalogAppWithRelations } from '$lib/types';
import { formatAppName } from '$lib/utils/format';

const SYSTEM_APP_IDS: ReadonlySet<string> = new Set(['traefik', 'authentik']);

export interface IntegrationChip {
	id: string;
	displayName: string;
}

export interface IntegrationGroups {
	usedBy: IntegrationChip[];
	worksWith: IntegrationChip[];
	empty: boolean;
}

export function isSystemPlumbing(app: { catalogId: string; isSystem?: boolean }): boolean {
	return app.isSystem === true || SYSTEM_APP_IDS.has(app.catalogId);
}

export function isMcpHelper(app: Pick<CatalogApp, 'headless' | 'provides'>): boolean {
	return app.headless === true && Boolean(app.provides?.mcp);
}

function toChips(
	ids: string[] | undefined,
	byId: Record<string, CatalogApp | undefined>
): IntegrationChip[] {
	const seen = new Set<string>();
	const chips: IntegrationChip[] = [];
	for (const id of ids ?? []) {
		if (seen.has(id) || SYSTEM_APP_IDS.has(id)) continue;
		const app = byId[id];
		if (app && isSystemPlumbing(app)) continue;
		seen.add(id);
		chips.push({ id, displayName: app?.displayName || formatAppName(id) });
	}
	return chips;
}

export function integrationGroups(
	app: Pick<CatalogAppWithRelations, 'usedBy' | 'worksWith'> | null | undefined,
	byId: Record<string, CatalogApp | undefined>
): IntegrationGroups {
	const usedBy = toChips(app?.usedBy, byId);
	const worksWith = toChips(app?.worksWith, byId);
	return { usedBy, worksWith, empty: usedBy.length === 0 && worksWith.length === 0 };
}

/**
 * The catalog entry the sheet shows: the catalog list when it has the app,
 * otherwise metadata fetched for an installed app that the list hides.
 */
export function sheetApp(
	appId: string | null,
	byId: Record<string, CatalogAppWithRelations | undefined>,
	fetched?: CatalogAppWithRelations | null
): CatalogAppWithRelations | undefined {
	if (!appId) return undefined;
	return byId[appId] ?? (fetched?.catalogId === appId ? fetched : undefined);
}

export type SetupIcon = 'globe' | 'key' | 'database' | 'folder' | 'plug';

export interface SetupItem {
	icon: SetupIcon;
	title: string;
	detail: string;
}

export type SheetLifecycle =
	| 'available'
	| 'installing'
	| 'uninstalling'
	| 'running'
	| 'stopped'
	| 'attention';

export function sheetLifecycle(status?: string | null): SheetLifecycle {
	switch (status) {
		case 'running':
			return 'running';
		case 'installing':
		case 'starting':
			return 'installing';
		case 'uninstalling':
			return 'uninstalling';
		case 'stopped':
			return 'stopped';
		case 'error':
		case 'failed':
			return 'attention';
		default:
			return 'available';
	}
}

export function displayAppAddress(url: string): string {
	if (!url) return '';
	try {
		return new URL(url).host;
	} catch {
		return url.replace(/^[a-z]+:\/\//i, '');
	}
}

function joinNames(names: string[]): string {
	if (names.length <= 1) return names[0] ?? '';
	if (names.length === 2) return `${names[0]} and ${names[1]}`;
	return `${names.slice(0, -1).join(', ')}, and ${names[names.length - 1]}`;
}

function imageLabel(image: string | undefined): string {
	if (!image) return '';
	const withoutDigest = image.split('@')[0] ?? '';
	const last = withoutDigest.split('/').pop() ?? '';
	return last.toLowerCase();
}

interface ServiceImage {
	kind: 'database' | 'cache';
	label: string;
	pattern: RegExp;
}

const SERVICE_IMAGES: ServiceImage[] = [
	{ kind: 'database', label: 'Postgres', pattern: /pgvector|postgres/ },
	{ kind: 'database', label: 'MariaDB', pattern: /mariadb/ },
	{ kind: 'database', label: 'MySQL', pattern: /mysql/ },
	{ kind: 'database', label: 'MongoDB', pattern: /mongo/ },
	{ kind: 'cache', label: 'Redis', pattern: /redis/ },
	{ kind: 'cache', label: 'Valkey', pattern: /valkey/ }
];

function serviceKind(image: string | undefined): ServiceImage | undefined {
	const name = imageLabel(image);
	return SERVICE_IMAGES.find((entry) => entry.pattern.test(name));
}

function describeServices(containers: NonNullable<CatalogApp['containers']>): {
	title: string;
	detail: string;
} | null {
	const databases = new Set<string>();
	const caches = new Set<string>();
	for (const container of containers) {
		const service = serviceKind(container.image);
		if (!service) continue;
		(service.kind === 'database' ? databases : caches).add(service.label);
	}
	const dbList = [...databases];
	const cacheList = [...caches];
	if (dbList.length > 0 && cacheList.length > 0) {
		return {
			title: 'Database',
			detail: `Its own ${joinNames(dbList)} database and ${joinNames(cacheList)} cache`
		};
	}
	if (dbList.length > 0) {
		return { title: 'Database', detail: `Its own ${joinNames(dbList)} database` };
	}
	if (cacheList.length > 0) {
		return { title: 'Database', detail: `Its own ${joinNames(cacheList)} cache` };
	}
	if (containers.length > 1) {
		return { title: 'Services', detail: `Runs ${containers.length} containers.` };
	}
	return null;
}

function volumeLabel(path: string): string {
	if (path.startsWith('shared-trees/')) return 'workspace';
	if (path.startsWith('media/')) {
		const kind = path.slice('media/'.length).split('/')[0];
		return kind === 'music' ? 'music library' : 'media library';
	}
	if (path.startsWith('downloads')) return 'downloads';
	return (path.split('/')[0] ?? '').replace(/[-_]/g, ' ');
}

function sharedVolumeLabels(app: CatalogApp): Set<string> {
	const labels = new Set<string>();
	for (const container of app.containers ?? []) {
		for (const volume of container.volumes ?? []) {
			const source = volume.source?.trim() ?? '';
			if (!source.startsWith('{{dataDir}}/')) continue;
			const label = volumeLabel(source.slice('{{dataDir}}/'.length));
			if (label) labels.add(label);
		}
	}
	return labels;
}

function storageDetail(app: CatalogApp): string {
	const labels = sharedVolumeLabels(app);
	if (labels.size === 0) return "App data stays in Bloud's data folder.";
	const folders = labels.size === 1 ? 'folder' : 'folders';
	return `Shared ${joinNames([...labels])} ${folders}`;
}

function signInItem(app: CatalogApp): SetupItem {
	const strategy = app.sso?.strategy ?? 'none';
	if (strategy === 'none' || strategy === '') {
		return {
			icon: 'plug',
			title: 'Local network link',
			detail: 'Works alongside your other apps on this instance.'
		};
	}
	if (strategy === 'ldap') {
		return {
			icon: 'key',
			title: 'Single sign-on',
			detail: 'Single sign-on through Authentik (LDAP)'
		};
	}
	return { icon: 'key', title: 'Single sign-on', detail: 'Sign in once with your Bloud account.' };
}

export function setupItems(app: CatalogApp, address: string): SetupItem[] {
	const items: SetupItem[] = [{ icon: 'globe', title: 'HTTPS address', detail: address }];
	if (isMcpHelper(app)) {
		const name = app.displayName || formatAppName(app.catalogId);
		items.push({
			icon: 'plug',
			title: 'Agent connection',
			detail: `Ready for your agent to reach ${name}.`
		});
		return items;
	}
	items.push(signInItem(app));
	const services = describeServices(app.containers ?? []);
	if (services) items.push({ icon: 'database', ...services });
	items.push({ icon: 'folder', title: 'Storage', detail: storageDetail(app) });
	return items;
}
