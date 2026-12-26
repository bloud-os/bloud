// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The top search rules, with no DOM in them.
 *
 * One query serves installed apps, catalog apps, and a Chat question. The
 * component renders the rows this module returns and executes the action the
 * Enter or click branch chooses.
 */

import type { AppStatus, CatalogApp } from '$lib/types';
import { formatAppName } from '$lib/utils/format';

export interface SearchInstalledApp {
	catalog_id: string;
	display_name: string;
	status: AppStatus;
	is_system?: boolean;
	headless?: boolean;
	derived?: boolean;
}

export interface SearchApp {
	catalogId: string;
	displayName: string;
	description: string;
	category: string;
	estimatedSizeMB?: number;
	installed: boolean;
	status?: AppStatus;
}

export type SearchRow =
	| { kind: 'app'; app: SearchApp }
	| { kind: 'ask'; query: string };

export type SearchAction =
	| { kind: 'open-app'; appId: string }
	| { kind: 'ask'; query: string }
	| { kind: 'none' };

export const SEARCH_LIMIT = 5;

const QUESTION_END = /\?\s*$/;
const QUESTION_START =
	/^(what|why|how|which|who|where|when|is|are|can|could|should|do|does|did|tell me|show me|list)\b/i;

const NAME_COLLATOR = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });

/** A question routes to Chat, unless the operator picks an app row. */
export function looksLikeQuestion(query: string): boolean {
	const trimmed = query.trim();
	if (!trimmed) return false;
	return QUESTION_END.test(trimmed) || QUESTION_START.test(trimmed);
}

function installedIndex(installedApps: SearchInstalledApp[]): Map<string, SearchInstalledApp> {
	const byId = new Map<string, SearchInstalledApp>();
	for (const app of installedApps) {
		if (app.is_system || app.headless || app.derived) continue;
		byId.set(app.catalog_id, app);
	}
	return byId;
}

function displayNameOf(
	id: string,
	catalog: CatalogApp | undefined,
	installed: SearchInstalledApp | undefined
): string {
	if (installed?.display_name) return installed.display_name;
	if (catalog?.displayName) return catalog.displayName;
	return formatAppName(id);
}

function toSearchApp(
	id: string,
	catalog: CatalogApp | undefined,
	installed: SearchInstalledApp | undefined
): SearchApp {
	return {
		catalogId: id,
		displayName: displayNameOf(id, catalog, installed),
		description: catalog ? catalog.description : '',
		category: catalog ? catalog.category : '',
		estimatedSizeMB: catalog?.estimatedSizeMB,
		installed: installed !== undefined,
		status: installed?.status
	};
}

function matchesQuery(app: SearchApp, id: string, needle: string): boolean {
	return `${app.displayName} ${id} ${app.description} ${app.category}`
		.toLowerCase()
		.includes(needle);
}

function compareSearchApps(a: SearchApp, b: SearchApp): number {
	if (a.installed !== b.installed) return a.installed ? -1 : 1;
	return NAME_COLLATOR.compare(a.displayName, b.displayName);
}

/** Match installed and catalog apps, with installed apps first. */
export function searchApps(
	query: string,
	catalogApps: CatalogApp[],
	installedApps: SearchInstalledApp[],
	limit = SEARCH_LIMIT
): SearchApp[] {
	const needle = query.trim().toLowerCase();
	if (!needle) return [];

	const catalogById = new Map(catalogApps.map((app) => [app.catalogId, app]));
	const installedById = installedIndex(installedApps);
	const ids = new Set<string>([
		...catalogApps.map((app) => app.catalogId),
		...installedById.keys()
	]);

	const matches: SearchApp[] = [];
	for (const id of ids) {
		const app = toSearchApp(id, catalogById.get(id), installedById.get(id));
		if (matchesQuery(app, id, needle)) matches.push(app);
	}
	matches.sort(compareSearchApps);
	return matches.slice(0, limit);
}

/** The dropdown rows: matched apps, then the Ask Bloud row. */
export function buildSearchRows(
	query: string,
	catalogApps: CatalogApp[],
	installedApps: SearchInstalledApp[],
	limit = SEARCH_LIMIT
): SearchRow[] {
	const trimmed = query.trim();
	if (!trimmed) return [];
	const apps = searchApps(trimmed, catalogApps, installedApps, limit);
	return [
		...apps.map((app): SearchRow => ({ kind: 'app', app })),
		{ kind: 'ask', query: trimmed }
	];
}

/** The action a row runs when clicked or chosen with Enter. */
export function actionForRow(row: SearchRow | undefined): SearchAction {
	if (!row) return { kind: 'none' };
	if (row.kind === 'app') return { kind: 'open-app', appId: row.app.catalogId };
	return { kind: 'ask', query: row.query };
}

/**
 * Enter opens the active row, or falls back to the query itself: a question or
 * a query with no match asks Bloud, and a matching app query opens the first.
 */
export function enterAction(query: string, rows: SearchRow[], activeIndex = -1): SearchAction {
	const trimmed = query.trim();
	if (!trimmed) return { kind: 'none' };
	if (activeIndex >= 0 && rows[activeIndex]) return actionForRow(rows[activeIndex]);
	if (looksLikeQuestion(trimmed)) return { kind: 'ask', query: trimmed };
	const firstApp = rows.find((row) => row.kind === 'app');
	if (!firstApp) return { kind: 'ask', query: trimmed };
	return { kind: 'open-app', appId: firstApp.app.catalogId };
}
