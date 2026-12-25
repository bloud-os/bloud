// SPDX-License-Identifier: AGPL-3.0-only
/** Client-access commands - list, reveal, rotate, and revoke one app's credentials. */
import {
	fetchClientCredentials as apiList,
	revealClientCredential as apiReveal,
	revokeClientSessions as apiRevoke,
	rotateClientCredential as apiRotate
} from '$lib/clients/clientAccessClient';
import type { RevealResult, RotateResult } from '$lib/clients/clientAccessClient';
import type { Descriptor } from '$lib/clientAccess';
import { commandKey } from '../reducers/commands';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';

export function fetchClientCredentials(appName: string): Promise<CommandResult<Descriptor[]>> {
	return runCommand({
		key: commandKey('read', `client-access:${appName}`),
		run: () => apiList(appName)
	});
}

export function revealClientCredential(appName: string, name: string): Promise<CommandResult<RevealResult>> {
	return runCommand({
		key: commandKey('client-access', `reveal:${appName}:${name}`),
		run: () => apiReveal(appName, name)
	});
}

export function rotateClientCredential(appName: string, name: string): Promise<CommandResult<RotateResult>> {
	return runCommand({
		key: commandKey('client-access', `rotate:${appName}:${name}`),
		run: () => apiRotate(appName, name)
	});
}

export function revokeClientSessions(appName: string, name: string): Promise<CommandResult<unknown>> {
	return runCommand({
		key: commandKey('client-access', `revoke:${appName}:${name}`),
		run: () => apiRevoke(appName, name)
	});
}
