// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure logic for the next-look catalog page: filtering, card state, progress
 * text, and the empty-state copy.
 */
import type { CatalogApp } from '$lib/types';
import type { AppProgress } from '$lib/store';
import { filterCatalogApps } from './catalogBrowse';
import { catalogCardLabel, catalogCardState } from './catalogCard';
import { formatAppName } from './format';

export interface NextCatalogFilter {
	query: string;
	category: string | null;
}

/**
 * Filter the catalog by category, then by search text across the name, the
 * description, and the category. Sorting comes from the classic helper.
 */
export function filterNextCatalogApps(apps: CatalogApp[], filter: NextCatalogFilter): CatalogApp[] {
	const list = filterCatalogApps(apps, { query: '', category: filter.category });
	const query = filter.query.trim().toLowerCase();
	if (!query) return list;
	return list.filter((app) =>
		[app.displayName, app.catalogId, app.description, app.category].some((field) =>
			field?.toLowerCase().includes(query)
		)
	);
}

export type NextCatalogState =
	| 'installed'
	| 'installing'
	| 'uninstalling'
	| 'needs-setup'
	| 'available';

export type NextCatalogBadgeTone = 'ok' | 'warn' | 'neutral';

export type NextCatalogAction = 'open' | 'review' | 'view' | 'none';

export interface NextCatalogCardView {
	state: NextCatalogState;
	badge: string | null;
	badgeTone: NextCatalogBadgeTone | null;
	action: NextCatalogAction;
	actionLabel: string;
	accessibleLabel: string;
}

function busyView(
	state: 'installing' | 'uninstalling',
	badge: string,
	accessibleLabel: string
): NextCatalogCardView {
	return {
		state,
		badge,
		badgeTone: 'neutral',
		action: 'none',
		actionLabel: badge,
		accessibleLabel
	};
}

function installedView(status: string | null | undefined, accessibleLabel: string): NextCatalogCardView {
	const attention = status === 'error' || status === 'failed';
	return {
		state: 'installed',
		badge: 'Installed',
		badgeTone: 'ok',
		action: attention ? 'review' : 'open',
		actionLabel: attention ? 'Review' : 'Open',
		accessibleLabel
	};
}

function availableView(app: CatalogApp, accessibleLabel: string): NextCatalogCardView {
	if ((app.installBlockers?.length ?? 0) > 0) {
		return {
			state: 'needs-setup',
			badge: 'Needs setup',
			badgeTone: 'warn',
			action: 'view',
			actionLabel: 'View',
			accessibleLabel
		};
	}
	return {
		state: 'available',
		badge: null,
		badgeTone: null,
		action: 'view',
		actionLabel: 'View',
		accessibleLabel
	};
}

/** The badge, action, and accessible name one catalog card shows. */
export function nextCatalogCardView(app: CatalogApp, status?: string | null): NextCatalogCardView {
	const cardState = catalogCardState(status);
	const displayName = app.displayName || formatAppName(app.catalogId);
	const accessibleLabel = catalogCardLabel(displayName, cardState);

	switch (cardState) {
		case 'installing':
			return busyView('installing', 'Installing', accessibleLabel);
		case 'uninstalling':
			return busyView('uninstalling', 'Removing', accessibleLabel);
		case 'installed':
			return installedView(status, accessibleLabel);
		default:
			return availableView(app, accessibleLabel);
	}
}

/** The pull percentage shown beside the Installing badge, or an empty string. */
export function nextCatalogProgressLabel(progress: AppProgress | null | undefined): string {
	if (!progress || progress.percent === null) return '';
	return `${Math.round(progress.percent)}%`;
}

export interface NextCatalogEmptyState {
	title: string;
	description: string;
}

/** The copy the page shows when the filters match no app. */
export function nextCatalogEmptyState(
	query: string,
	category: string | null,
	total: number
): NextCatalogEmptyState {
	const trimmed = query.trim();
	if (total === 0) {
		return { title: 'No apps to show', description: 'The catalog directory holds no apps.' };
	}
	if (trimmed) {
		return {
			title: `No apps match "${trimmed}"`,
			description: 'Try a different search or category.'
		};
	}
	if (category) {
		return { title: `No apps in ${category}`, description: 'Try a different search or category.' };
	}
	return { title: 'No apps to show', description: 'Try a different search or category.' };
}
