// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Catalog API - Raw HTTP calls for app catalog
 */

import type { CatalogApp, InstallPlan, RemovePlan } from '$lib/types';
import { get } from '$lib/clients/httpClient';

/**
 * Fetch all apps from the catalog
 *
 * The response carries a per-app blocker map beside the list, because whether an
 * app can be installed depends on instance state the catalog metadata does not
 * hold. It is folded onto each app here so every consumer of a CatalogApp sees
 * the same answer the install endpoint will give.
 */
export async function fetchCatalog(): Promise<
	(CatalogApp & { usedBy: string[]; worksWith: string[] })[]
> {
	const data = await get<{
		apps: (CatalogApp & { usedBy: string[]; worksWith: string[] })[];
		installBlockers?: Record<string, string[]>;
	}>('/api/apps');
	const blockers = data?.installBlockers ?? {};
	return (data?.apps ?? [])
		.filter((app) => !app.isSystem)
		.map((app) => {
			const reasons = blockers[app.catalogId];
			const withRelations = {
				...app,
				usedBy: app.usedBy ?? [],
				worksWith: app.worksWith ?? []
			};
			return reasons && reasons.length > 0
				? { ...withRelations, installBlockers: reasons }
				: withRelations;
		});
}

/**
 * Fetch metadata for a specific app
 */
export async function fetchAppMetadata(
	appName: string
): Promise<CatalogApp & { usedBy: string[]; worksWith: string[] }> {
	const app = await get<CatalogApp & { usedBy?: string[]; worksWith?: string[] }>(
		`/api/apps/${appName}/metadata`
	);
	return { ...app, usedBy: app.usedBy ?? [], worksWith: app.worksWith ?? [] };
}

/** Fetch what installing an app would do, before the operator commits. */
export function fetchInstallPlan(appName: string): Promise<InstallPlan> {
	return get<InstallPlan>(`/api/apps/${encodeURIComponent(appName)}/install-plan`);
}

/** Fetch what removing an app would do, before the operator commits. */
export function fetchRemovePlan(appName: string): Promise<RemovePlan> {
	return get<RemovePlan>(`/api/apps/${encodeURIComponent(appName)}/remove-plan`);
}
