// SPDX-License-Identifier: AGPL-3.0-only
/** Client credentials API - descriptors and admin actions for one app. */
import {
	postAppsNameClientCredentialsSecretReveal,
	postAppsNameClientCredentialsSecretRevoke,
	postAppsNameClientCredentialsSecretRotate,
	getAppsNameClientCredentials
} from './generated/client';
import type {
	CredentialRevealResponse,
	CredentialRevokeResponse,
	CredentialRotateResponse
} from './generated/types';
import type { Descriptor } from '$lib/clientAccess';

export type RevealResult = CredentialRevealResponse;
export type RotateResult = CredentialRotateResponse;

interface HttpFailure {
	status?: number;
	message?: string;
}

function failure(err: unknown, fallback: string): Error {
	if (typeof err === 'object' && err !== null && 'status' in err) {
		const http = err as HttpFailure;
		const message = http.message ?? '';
		if (message && !message.startsWith('Request failed:')) return new Error(message);
		return new Error(`${fallback} (${http.status ?? 0})`);
	}
	return new Error('Could not reach the host agent.');
}

export async function fetchClientCredentials(appName: string): Promise<Descriptor[]> {
	try {
		const data = await getAppsNameClientCredentials(appName);
		return data.credentials ?? [];
	} catch (err) {
		throw failure(err, 'Could not load client credentials');
	}
}

export async function revealClientCredential(appName: string, name: string): Promise<RevealResult> {
	try {
		return await postAppsNameClientCredentialsSecretReveal(appName, name);
	} catch (err) {
		throw failure(err, 'Could not reveal the credential');
	}
}

export async function rotateClientCredential(appName: string, name: string): Promise<RotateResult> {
	try {
		return await postAppsNameClientCredentialsSecretRotate(appName, name);
	} catch (err) {
		throw failure(err, 'Could not rotate the credential');
	}
}

export async function revokeClientSessions(
	appName: string,
	name: string
): Promise<CredentialRevokeResponse> {
	try {
		return await postAppsNameClientCredentialsSecretRevoke(appName, name);
	} catch (err) {
		throw failure(err, 'Could not revoke sessions');
	}
}
