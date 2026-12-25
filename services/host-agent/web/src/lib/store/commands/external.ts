// SPDX-License-Identifier: AGPL-3.0-only
/**
 * External app commands - read the records, and write launchers and remote
 * providers. Every write rereads the list because the server assigns record ids
 * and never echoes secrets back.
 */

import {
	addExternalApp as apiAddLauncher,
	addExternalProvider as apiAddProvider,
	fetchExternalApps as apiFetchExternalApps,
	removeExternalApp as apiRemove,
	updateExternalApp as apiUpdate
} from '$lib/clients/settingsClient';
import type {
	ExternalApp,
	ExternalAppUpdate,
	LauncherInput,
	ProviderInput
} from '$lib/clients/settingsClient';
import type {
	ExternalAppAcceptedResponse,
	ExternalAppIntentAcceptedResponse
} from '$lib/clients/generated/types';
import { messageOf } from '$lib/utils/error';
import { externalLoaded, externalReadFailed, externalReadStarted } from '../actions';
import { dispatch } from '../kernel';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';
import { commandKey } from '../reducers/commands';

async function readRecords(): Promise<ExternalApp[]> {
	try {
		const records = await apiFetchExternalApps();
		dispatch(externalLoaded({ records, at: Date.now() }));
		return records;
	} catch (err) {
		const error = messageOf(err, 'Could not load external apps');
		dispatch(externalReadFailed({ error }));
		throw new Error(error);
	}
}

/** Read every external app record into the store. */
export function fetchExternalApps(): Promise<CommandResult<ExternalApp[]>> {
	return runCommand({
		key: commandKey('read', 'external-apps'),
		run: async () => {
			dispatch(externalReadStarted());
			return readRecords();
		}
	});
}

async function refreshExternalApps(): Promise<void> {
	try {
		await readRecords();
	} catch {
		// readRecords recorded the failed read. The write already succeeded.
	}
}

export function addLauncher(input: LauncherInput): Promise<CommandResult<ExternalAppAcceptedResponse>> {
	return runCommand({
		key: commandKey('external', 'add:launcher'),
		failure: 'Could not add the shortcut',
		run: () => apiAddLauncher(input),
		read: refreshExternalApps
	});
}

export function addProvider(input: ProviderInput): Promise<CommandResult<ExternalAppAcceptedResponse>> {
	return runCommand({
		key: commandKey('external', `add:provider:${input.app}`),
		failure: `Could not add ${input.name}`,
		run: () => apiAddProvider(input),
		read: refreshExternalApps
	});
}

export function updateExternalApp(
	id: string,
	patch: ExternalAppUpdate
): Promise<CommandResult<ExternalAppIntentAcceptedResponse>> {
	return runCommand({
		key: commandKey('external', `update:${id}`),
		failure: 'Could not save the change',
		run: () => apiUpdate(id, patch),
		read: refreshExternalApps
	});
}

export function removeExternalApp(id: string): Promise<CommandResult<ExternalAppIntentAcceptedResponse>> {
	return runCommand({
		key: commandKey('external', `remove:${id}`),
		failure: 'Could not remove it',
		run: () => apiRemove(id),
		read: refreshExternalApps
	});
}
