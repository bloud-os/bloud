// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Actions - the only way anything enters the store.
 *
 * Reducers are the only writers, and an action is the only thing a reducer
 * reads besides its own slice. Anything that used to be `store.set(...)` from a
 * client module is an action creator here instead, so the whole set of things
 * that can change the dashboard is one readable list.
 */

import type {
	App,
	CatalogAppWithRelations,
	GridElement,
	GridElementRef,
	HomeData,
	InstallPlan,
	Launcher,
	RemovePlan,
	Role
} from '$lib/types';
import type { ActivityEvent, NodeEvent, PullEvent } from './wire';
import type { ConnectionEvent } from './machine';
import type { ToastTone } from './reducers/toasts';
import type { CommandKey, SettleKind } from './reducers/commands';
import type { SettingsField, SettingsLoadedPayload } from './reducers/settings';
import type { OptimisticPatch } from './overlay';
import type { developerGraph as DeveloperGraph } from '$lib/clients/generated/types';
import type { ExternalApp } from '$lib/clients/settingsClient';
import type { SetupStatusResponse as SetupStatus } from '$lib/clients/generated/types';
import type {
	appLogLine,
	HealthResponse,
	StorageStats,
	systemStatusResponse as SystemStatus
} from '$lib/clients/generated/types';
import type { CatalogPlanKind } from './reducers/catalog';
import type { SystemKind } from './reducers/system';

// The type strings live in `actionTypes.ts` so the known-type set below can be
// derived from them instead of transcribed. Re-exported here because every
// reducer and creator imports from this module.
export * from './actionTypes';
import * as actionTypes from './actionTypes';

export interface SessionUser {
	username: string;
	role: Role;
}

/**
 * The action shape. The index signature is not decoration: redux 5's
 * `UnknownAction` requires one, and without it every `dispatch` call site fails
 * to typecheck against the store. Payloads stay typed by the creators below.
 */
export interface Action {
	type: string;
	payload?: unknown;
	[key: string]: unknown;
}

export interface PayloadAction<P> extends Action {
	payload: P;
}

export function action<T extends string, P>(type: T, payload: P): PayloadAction<P> {
	return { type, payload };
}

export interface BootstrapLoadedPayload {
	user: SessionUser | null;
	setupRequired: boolean;
}

export interface BootstrapFailedPayload {
	message: string;
}

export interface AppStatusPatchedPayload {
	catalogId: string;
	status: App['status'];
}

export interface AppsReadFailedPayload {
	message: string;
}

export interface ToastPushedPayload {
	tone: ToastTone;
	message: string;
}

export interface ToastDismissedPayload {
	id: number;
}

export interface CommandStartedPayload {
	key: CommandKey;
	kind: SettleKind;
	at: number;
	optimistic?: OptimisticPatch;
}

export interface CommandRefinedPayload {
	key: CommandKey;
	patch: OptimisticPatch | null;
}

export interface CommandSettledPayload {
	key: CommandKey;
	at: number;
}

export interface CommandFailedPayload {
	key: CommandKey;
	error: string;
	at: number;
}

export interface CommandSupersededPayload {
	key: CommandKey;
	at: number;
}

export interface SettingsReadStartedPayload {
	field: SettingsField;
}

export interface SettingsReadFailedPayload {
	field: SettingsField;
	error: string;
}

export interface GraphLoadedPayload {
	payload: DeveloperGraph;
	at: number;
}

export interface GraphFailedPayload {
	error: string;
}

export interface CatalogLoadedPayload {
	apps: CatalogAppWithRelations[];
	at: number;
}

export interface CatalogReadFailedPayload {
	error: string;
}

export interface CatalogPlanLoadedPayload {
	catalogId: string;
	kind: CatalogPlanKind;
	plan: InstallPlan | RemovePlan;
}

export interface ExternalLoadedPayload {
	records: ExternalApp[];
	at: number;
}

export interface ExternalReadFailedPayload {
	error: string;
}

export interface SystemReadStartedPayload {
	kind: SystemKind;
}

export interface SystemLoadedPayload {
	kind: SystemKind;
	value: SystemStatus | StorageStats | HealthResponse;
	at: number;
}

export interface SystemReadFailedPayload {
	kind: SystemKind;
	error: string;
}

export interface SetupLoadedPayload {
	status: SetupStatus;
	at: number;
}

export interface SetupReadFailedPayload {
	error: string;
}

export interface LogsReadStartedPayload {
	app: string;
}

export interface LogsLoadedPayload {
	app: string;
	lines: appLogLine[];
	at: number;
}

export interface LogsReadFailedPayload {
	app: string;
	error: string;
}

/**
 * Every action type the store accepts, derived from the module that defines
 * them. Nothing to keep in sync, because there is only one list.
 *
 * `Action` is structurally `{ type: string }`, so the action union is a
 * convention rather than something the compiler enforces: a typo'd
 * `'apss/upserted'` compiles, falls through every reducer's `default`, and
 * changes nothing. That is the worst kind of typo to chase, because the symptom
 * is a UI that quietly never updates. So the store refuses a type that is not
 * here.
 */
export const KNOWN_ACTION_TYPES: readonly string[] = Object.freeze(
	Object.values(actionTypes)
);

const KNOWN = new Set(KNOWN_ACTION_TYPES);

/** Is this a type the store has a reducer for? */
export function isKnownAction(type: string): boolean {
	return KNOWN.has(type);
}

export const bootstrapStarted = () => action(actionTypes.SESSION_BOOTSTRAP_STARTED, null);

export const bootstrapLoaded = (payload: BootstrapLoadedPayload) =>
	action(actionTypes.SESSION_BOOTSTRAP_LOADED, payload);

export const bootstrapFailed = (payload: BootstrapFailedPayload) =>
	action(actionTypes.SESSION_BOOTSTRAP_FAILED, payload);

export const signedOut = () => action(actionTypes.SESSION_SIGNED_OUT, null);

export const connectionEvent = (payload: ConnectionEvent) => action(actionTypes.CONNECTION_EVENT, payload);
export const connectionReset = () => action(actionTypes.CONNECTION_RESET, null);

export const homeSnapshot = (payload: HomeData) => action(actionTypes.HOME_SNAPSHOT, payload);

export const appsUpserted = (payload: App) => action(actionTypes.APPS_UPSERTED, payload);
export const appsStatusPatched = (payload: AppStatusPatchedPayload) =>
	action(actionTypes.APPS_STATUS_PATCHED, payload);
export const appsReadFailed = (payload: AppsReadFailedPayload) =>
	action(actionTypes.APPS_READ_FAILED, payload);

export const layoutElementAdded = (payload: GridElement) => action(actionTypes.LAYOUT_ELEMENT_ADDED, payload);
export const layoutElementRemoved = (payload: GridElementRef) =>
	action(actionTypes.LAYOUT_ELEMENT_REMOVED, payload);
export const layoutPositionsSet = (payload: GridElement[]) => action(actionTypes.LAYOUT_POSITIONS_SET, payload);
export const layoutRevisionSet = (payload: number) => action(actionTypes.LAYOUT_REVISION_SET, payload);
export const layoutReplaced = (payload: HomeData) => action(actionTypes.LAYOUT_REPLACED, payload);

export const progressNode = (payload: NodeEvent) => action(actionTypes.PROGRESS_NODE, payload);
export const progressPull = (payload: PullEvent) => action(actionTypes.PROGRESS_PULL, payload);
export const progressActivity = (payload: ActivityEvent) => action(actionTypes.PROGRESS_ACTIVITY, payload);

export const toastPushed = (payload: ToastPushedPayload) => action(actionTypes.TOAST_PUSHED, payload);
export const toastDismissed = (payload: ToastDismissedPayload) =>
	action(actionTypes.TOAST_DISMISSED, payload);

export const commandStarted = (payload: CommandStartedPayload) =>
	action(actionTypes.COMMAND_STARTED, payload);
export const commandRefined = (payload: CommandRefinedPayload) =>
	action(actionTypes.COMMAND_REFINED, payload);
export const commandSettled = (payload: CommandSettledPayload) =>
	action(actionTypes.COMMAND_SETTLED, payload);
export const commandFailed = (payload: CommandFailedPayload) =>
	action(actionTypes.COMMAND_FAILED, payload);
export const commandSuperseded = (payload: CommandSupersededPayload) =>
	action(actionTypes.COMMAND_SUPERSEDED, payload);
export const commandsAbandoned = () => action(actionTypes.COMMANDS_ABANDONED, null);

export const settingsReadStarted = (payload: SettingsReadStartedPayload) =>
	action(actionTypes.SETTINGS_READ_STARTED, payload);
export const settingsLoaded = (payload: SettingsLoadedPayload) =>
	action(actionTypes.SETTINGS_LOADED, payload);
export const settingsReadFailed = (payload: SettingsReadFailedPayload) =>
	action(actionTypes.SETTINGS_READ_FAILED, payload);

export const launchersReplaced = (payload: Launcher[]) => action(actionTypes.LAUNCHERS_REPLACED, payload);

/** A developer-graph read landed. Carries the clock so the reducer stays pure. */
export const graphLoaded = (payload: DeveloperGraph, at: number) =>
	action(actionTypes.GRAPH_LOADED, { payload, at } satisfies GraphLoadedPayload);
export const graphFailed = (error: string) =>
	action(actionTypes.GRAPH_FAILED, { error } satisfies GraphFailedPayload);
export const graphReset = () => action(actionTypes.GRAPH_RESET, null);

export const catalogReadStarted = () => action(actionTypes.CATALOG_READ_STARTED, null);
export const catalogLoaded = (payload: CatalogLoadedPayload) =>
	action(actionTypes.CATALOG_LOADED, payload);
export const catalogReadFailed = (payload: CatalogReadFailedPayload) =>
	action(actionTypes.CATALOG_READ_FAILED, payload);
export const catalogPlanLoaded = (payload: CatalogPlanLoadedPayload) =>
	action(actionTypes.CATALOG_PLAN_LOADED, payload);
export const catalogReset = () => action(actionTypes.CATALOG_RESET, null);

export const externalReadStarted = () => action(actionTypes.EXTERNAL_READ_STARTED, null);
export const externalLoaded = (payload: ExternalLoadedPayload) =>
	action(actionTypes.EXTERNAL_LOADED, payload);
export const externalReadFailed = (payload: ExternalReadFailedPayload) =>
	action(actionTypes.EXTERNAL_READ_FAILED, payload);
export const externalReset = () => action(actionTypes.EXTERNAL_RESET, null);

export const systemReadStarted = (payload: SystemReadStartedPayload) =>
	action(actionTypes.SYSTEM_READ_STARTED, payload);
export const systemLoaded = (payload: SystemLoadedPayload) =>
	action(actionTypes.SYSTEM_LOADED, payload);
export const systemReadFailed = (payload: SystemReadFailedPayload) =>
	action(actionTypes.SYSTEM_READ_FAILED, payload);
export const systemReset = () => action(actionTypes.SYSTEM_RESET, null);

export const setupReadStarted = () => action(actionTypes.SETUP_READ_STARTED, null);
export const setupLoaded = (payload: SetupLoadedPayload) =>
	action(actionTypes.SETUP_LOADED, payload);
export const setupReadFailed = (payload: SetupReadFailedPayload) =>
	action(actionTypes.SETUP_READ_FAILED, payload);
export const setupInvalidated = () => action(actionTypes.SETUP_INVALIDATED, null);
export const setupReset = () => action(actionTypes.SETUP_RESET, null);

export const logsReadStarted = (payload: LogsReadStartedPayload) =>
	action(actionTypes.LOGS_READ_STARTED, payload);
export const logsLoaded = (payload: LogsLoadedPayload) =>
	action(actionTypes.LOGS_LOADED, payload);
export const logsReadFailed = (payload: LogsReadFailedPayload) =>
	action(actionTypes.LOGS_READ_FAILED, payload);
export const logsReset = () => action(actionTypes.LOGS_RESET, null);
