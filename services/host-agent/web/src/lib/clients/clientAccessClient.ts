// SPDX-License-Identifier: AGPL-3.0-only
/** Client credentials API - descriptors and admin actions for one app. */
import { get, post } from './httpClient';
import type { Descriptor } from '$lib/clientAccess';

export interface RevealResult {
	secret: string;
	value: string;
	snippet?: string;
}

export interface RotateResult {
	secret: string;
	value: string;
	snippet?: string;
	endsAllSessions?: boolean;
}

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

function base(appName: string): string {
	return `/api/apps/${encodeURIComponent(appName)}/client-credentials`;
}

export async function fetchClientCredentials(appName: string): Promise<Descriptor[]> {
	try {
		const data = await get<{ credentials: Descriptor[] }>(base(appName));
		return data.credentials ?? [];
	} catch (err) {
		throw failure(err, 'Could not load client credentials');
	}
}

export async function revealClientCredential(appName: string, name: string): Promise<RevealResult> {
	try {
		return await post<RevealResult>(`${base(appName)}/${encodeURIComponent(name)}/reveal`);
	} catch (err) {
		throw failure(err, 'Could not reveal the credential');
	}
}

export async function rotateClientCredential(appName: string, name: string): Promise<RotateResult> {
	try {
		return await post<RotateResult>(`${base(appName)}/${encodeURIComponent(name)}/rotate`);
	} catch (err) {
		throw failure(err, 'Could not rotate the credential');
	}
}

export async function revokeClientSessions(appName: string, name: string): Promise<unknown> {
	try {
		return await post<unknown>(`${base(appName)}/${encodeURIComponent(name)}/revoke`);
	} catch (err) {
		throw failure(err, 'Could not revoke sessions');
	}
}
