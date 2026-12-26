// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The store's public surface. A component imports from here and nowhere else
 * inside `store/`: the slices, the reducers, the kernel singleton, the runner,
 * and the effects are implementation details. Keeping them private is what stops
 * the next feature from wiring itself to a reducer, or to a raw `getState()`,
 * instead of to a selector and a command.
 *
 * Two kinds of export answer everything a component does. `select` and the views
 * cover reads. The hooks cover a form, and the action hooks cover the writes a
 * component owns. The command module itself is not exported: a component reaches
 * a write through the hook that owns it, so no component can call a command from
 * another domain by accident.
 */

export { select } from './bindings.svelte';
export {
	aiView,
	allApps,
	appStatuses,
	catalogView,
	setupStatusView,
	storageView,
	systemStatsView,
	healthView,
	appView,
	gridApps,
	graphView,
	homeLoading,
	installedApp,
	isAdmin,
	isLaunchable,
	logsView,
	opensProgressInsteadOfLaunching,
	publicUrlView,
	timezoneView,
	usersView
} from './selectors';
export {
	useAppActions,
	useDashboard,
	useAIPool,
	useCatalog,
	useClientAccess,
	useSetupWizard,
	useLogs,
	usePublicUrl,
	useTimezone,
	useUsers
} from './hooks';
export type {
	AIPool,
	AppActions,
	CatalogList,
	ClientAccess,
	SetupWizardHandle,
	LogsHandle,
	TimezoneSetting,
	UsersList
} from './hooks';
export { startGraphPoll, stopGraphPoll } from './effects/graphPoll';
export { isWidgetPolling, startWidgetPoll, stopWidgetPoll } from './effects/widgetPoll';
export type { SystemKind } from './reducers/system';
export type { Phase } from './reducers/phase';
export { PHASE_ORDER } from './wire';
export type { AppProgress, ComponentProgress, PhaseHistoryEntry } from './reducers/progress';
export type {
	AppView,
	CatalogView,
	GraphView,
	ResourceView
} from './selectors';
export type { RootState } from './reducers';
