// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Catalog slice - the installable apps and their plans.
 *
 * The catalog changes only when the server refreshes it, so it is replaced whole
 * by each read instead of merged with the old list. Plans are keyed under the
 * catalog entry they describe.
 */

import type { CatalogAppWithRelations, InstallPlan, RemovePlan } from '$lib/types';
import {
	CATALOG_LOADED,
	CATALOG_PLAN_LOADED,
	CATALOG_READ_FAILED,
	CATALOG_READ_STARTED,
	CATALOG_RESET
} from '../actions';
import type {
	Action,
	CatalogLoadedPayload,
	CatalogPlanLoadedPayload,
	CatalogReadFailedPayload
} from '../actions';
import type { Phase } from './phase';
import { readPayload } from './readPayload';

export interface CatalogPlan {
	install?: InstallPlan;
	remove?: RemovePlan;
}

export type CatalogPlanKind = 'install' | 'remove';

export interface CatalogState {
	phase: Phase;
	byId: Record<string, CatalogAppWithRelations>;
	order: string[];
	fetchedAt: number;
	plans: Record<string, CatalogPlan>;
	error: string;
}

export const initialCatalog: CatalogState = {
	phase: 'idle',
	byId: {},
	order: [],
	fetchedAt: 0,
	plans: {},
	error: ''
};

export function catalog(state = initialCatalog, action: Action): CatalogState {
	switch (action.type) {
		case CATALOG_READ_STARTED:
			return { ...state, phase: 'loading', error: '' };
		case CATALOG_LOADED: {
			const { apps, at } = readPayload<CatalogLoadedPayload>(action);
			return fromCatalog(state, apps, at);
		}
		case CATALOG_READ_FAILED: {
			const { error } = readPayload<CatalogReadFailedPayload>(action);
			return failedCatalog(state, error);
		}
		case CATALOG_PLAN_LOADED: {
			const payload = readPayload<CatalogPlanLoadedPayload>(action);
			return withPlan(state, payload.catalogId, payload.kind, payload.plan);
		}
		case CATALOG_RESET:
			return initialCatalog;
		default:
			return state;
	}
}

function fromCatalog(state: CatalogState, apps: CatalogAppWithRelations[], at: number): CatalogState {
	const byId: Record<string, CatalogAppWithRelations> = {};
	const order: string[] = [];
	for (const app of apps) {
		byId[app.catalogId] = app;
		order.push(app.catalogId);
	}
	return { ...state, phase: 'ready', byId, order, fetchedAt: at, error: '' };
}

function failedCatalog(state: CatalogState, error: string): CatalogState {
	return { ...state, phase: state.order.length > 0 ? 'stale' : 'error', error };
}

function withPlan(
	state: CatalogState,
	catalogId: string,
	kind: CatalogPlanKind,
	plan: InstallPlan | RemovePlan
): CatalogState {
	const current = state.plans[catalogId] ?? {};
	return {
		...state,
		plans: { ...state.plans, [catalogId]: { ...current, [kind]: plan } as CatalogPlan }
	};
}
