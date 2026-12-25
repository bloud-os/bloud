// SPDX-License-Identifier: AGPL-3.0-only
import type { CatalogApp } from '$lib/types';

/** Case- and punctuation-insensitive, so "qBittorrent" sorts under Q. */
const NAME_COLLATOR = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });

/** The categories the catalog lists, each once, in sorted order. */
export function catalogCategories(apps: CatalogApp[]): string[] {
	const cats = new Set<string>();
	for (const app of apps) {
		if (app.category) cats.add(app.category);
	}
	return [...cats].sort();
}

/** Filter the catalog by category and query, then sort by display name. */
export interface CatalogFilter {
	query: string;
	category: string | null;
}

export function filterCatalogApps(apps: CatalogApp[], filter: CatalogFilter): CatalogApp[] {
	let result = apps;
	if (filter.category) {
		result = result.filter((app) => app.category === filter.category);
	}
	if (filter.query) {
		const query = filter.query.toLowerCase();
		result = result.filter(
			(app) =>
				app.catalogId.toLowerCase().includes(query) ||
				app.displayName?.toLowerCase().includes(query) ||
				app.description?.toLowerCase().includes(query)
		);
	}
	return [...result].sort((a, b) =>
		NAME_COLLATOR.compare(a.displayName ?? a.catalogId, b.displayName ?? b.catalogId)
	);
}
