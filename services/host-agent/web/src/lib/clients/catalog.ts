// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Catalog adapter: calls the generated client and folds the per-app blocker map
 * onto each catalog entry so every consumer sees the same install answer.
 */
import type { CatalogAppWithRelations, InstallPlan, RemovePlan } from '$lib/types';
import {
	getApps,
	getAppsNameInstallPlan,
	getAppsNameMetadata,
	getAppsNameRemovePlan
} from './generated/client';

export async function fetchCatalog(): Promise<CatalogAppWithRelations[]> {
	const data = await getApps();
	const blockers = data.installBlockers ?? {};
	return (data.apps ?? [])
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

export async function fetchAppMetadata(appName: string): Promise<CatalogAppWithRelations> {
	const app = await getAppsNameMetadata(appName);
	return { ...app, usedBy: app.usedBy ?? [], worksWith: app.worksWith ?? [] };
}

export function fetchInstallPlan(appName: string): Promise<InstallPlan> {
	return getAppsNameInstallPlan(appName);
}

export function fetchRemovePlan(appName: string): Promise<RemovePlan> {
	return getAppsNameRemovePlan(appName);
}
