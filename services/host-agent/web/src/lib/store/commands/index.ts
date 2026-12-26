// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The command module's public surface: every write the dashboard can make.
 *
 * A component imports this object and calls a named operation. It never imports
 * the runner, a client module, or a settle kind. That is the depth of the module:
 * one list of operations, and all the orchestration knowledge (dedupe keys,
 * settle kinds, overlays, poll windows, toast wording) is behind it.
 *
 * `scripts/no-component-writes.mjs` enforces the other half of the claim: a
 * mutating client call outside `store/commands/` fails the fast tier.
 */

import { bootstrapSession, signOut, startDashboard } from './session';
import { installApp, renameApp, uninstallApp } from './apps';
import {
	addAIEndpoint,
	editAIEndpoint,
	loadAISettings,
	loadPublicURL,
	loadTimezone,
	refreshAIModels,
	removeAIEndpoint,
	savePublicURL,
	saveTimezone,
	selectAICapability
} from './settings';
import { createUser, deleteUser, loadUsers, setUserRole } from './users';
import { fetchCatalog, fetchInstallPlan, fetchRemovePlan } from './catalog';
import { fetchAppLogs } from './logs';
import { createFirstUser } from './setup';
import {
	fetchClientCredentials,
	revealClientCredential,
	revokeClientSessions,
	rotateClientCredential
} from './clientAccess';

export const commands = {
	// Session
	bootstrapSession,
	signOut,
	startDashboard,

	// Catalog
	fetchCatalog,
	fetchInstallPlan,
	fetchRemovePlan,

	// Logs
	fetchAppLogs,

	// Setup
	createFirstUser,

	// Client access
	fetchClientCredentials,
	revealClientCredential,
	rotateClientCredential,
	revokeClientSessions,

	// Apps
	installApp,
	uninstallApp,
	renameApp,

	// Settings
	loadPublicURL,
	savePublicURL,
	loadTimezone,
	saveTimezone,
	loadAISettings,
	addAIEndpoint,
	editAIEndpoint,
	removeAIEndpoint,
	selectAICapability,
	refreshAIModels,

	// Users
	loadUsers,
	createUser,
	deleteUser,
	setUserRole
} as const;

export type Commands = typeof commands;
