// SPDX-License-Identifier: AGPL-3.0-only
/** The catalog list hook: read the catalog slice and refresh it. */
import { onMount } from 'svelte';
import type { CatalogAppWithRelations } from '$lib/types';
import { select } from '../bindings.svelte';
import { commands } from '../commands';
import { catalogView } from '../selectors';

export interface CatalogList {
	readonly apps: CatalogAppWithRelations[];
	readonly loading: boolean;
	readonly error: string;
	refresh(): Promise<void>;
}

export function useCatalog(): CatalogList {
	const view = select(catalogView);
	onMount(() => {
		void commands.fetchCatalog();
	});

	return {
		get apps(): CatalogAppWithRelations[] {
			return view.current.apps;
		},
		get loading(): boolean {
			return view.current.loading;
		},
		get error(): string {
			return view.current.error;
		},
		async refresh(): Promise<void> {
			await commands.fetchCatalog();
		}
	};
}
