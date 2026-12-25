// SPDX-License-Identifier: AGPL-3.0-only
/** Catalog commands - read the app catalog and its install and remove plans. */
import {
	fetchCatalog as apiFetchCatalog,
	fetchInstallPlan as apiInstallPlan,
	fetchRemovePlan as apiRemovePlan
} from '$lib/clients/catalog';
import type { CatalogAppWithRelations, InstallPlan, RemovePlan } from '$lib/types';
import { messageOf } from '$lib/utils/error';
import { catalogLoaded, catalogPlanLoaded, catalogReadFailed, catalogReadStarted } from '../actions';
import { dispatch } from '../kernel';
import { commandKey } from '../reducers/commands';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';

export function fetchCatalog(): Promise<CommandResult<CatalogAppWithRelations[]>> {
	return runCommand({
		key: commandKey('read', 'catalog'),
		run: async () => {
			dispatch(catalogReadStarted());
			try {
				const apps = await apiFetchCatalog();
				dispatch(catalogLoaded({ apps, at: Date.now() }));
				return apps;
			} catch (err) {
				const error = messageOf(err, 'Failed to load apps');
				dispatch(catalogReadFailed({ error }));
				throw new Error(error);
			}
		}
	});
}

export function fetchInstallPlan(appName: string): Promise<CommandResult<InstallPlan>> {
	return runCommand({
		key: commandKey('read', `catalog:install-plan:${appName}`),
		run: async () => {
			const plan = await apiInstallPlan(appName);
			dispatch(catalogPlanLoaded({ catalogId: appName, kind: 'install', plan }));
			return plan;
		}
	});
}

export function fetchRemovePlan(appName: string): Promise<CommandResult<RemovePlan>> {
	return runCommand({
		key: commandKey('read', `catalog:remove-plan:${appName}`),
		run: async () => {
			const plan = await apiRemovePlan(appName);
			dispatch(catalogPlanLoaded({ catalogId: appName, kind: 'remove', plan }));
			return plan;
		}
	});
}
