// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Session commands - find out who is looking, then open the stream.
 *
 * Replaces the `onMount` body in `+layout.svelte`, which held four local
 * booleans (`loading`, `setupRequired`, `user`, plus an implicit "we gave up")
 * and swallowed every error as "dev mode". The same three outcomes are state
 * now, and the redirect is one branch instead of a comment.
 */

import { get } from '$lib/clients/httpClient';
import type { Role } from '$lib/types';
import { runCommand } from '../runner';
import { commandKey } from '../reducers/commands';
import { bootstrapLoaded, bootstrapStarted, connectionEvent, signedOut } from '../actions';
import { dispatch } from '../kernel';
import { startTransport, stopTransport } from '../effects/connection';

interface SetupStatus {
	setupRequired: boolean;
	authentikReady: boolean;
}

interface AuthMe {
	id: number;
	username: string;
	role: Role;
}

const BOOTSTRAP_KEY = commandKey('bootstrap', 'session');

/**
 * Read setup state and identity, then let the connection machine open the
 * stream. Safe to call twice: the command layer dedupes on the key.
 */
export function bootstrapSession(): Promise<void> {
	return runCommand({ key: BOOTSTRAP_KEY, run: readSession }).then(() => undefined);
}

async function readSession(): Promise<void> {
	dispatch(bootstrapStarted());
	// Started together. The two reads answer different questions - does this
	// instance still need its first admin, and who is asking - and neither is a
	// condition for the other. Read one after the other they cost two round trips
	// of nothing on screen, and the second one is the only thing that says whether
	// there is a dashboard to show at all.
	const [setup, me] = await Promise.all([readSetupStatus(), readIdentity()]);

	if (setup.setupRequired) {
		dispatch(bootstrapLoaded({ user: null, setupRequired: true }));
		return;
	}

	if (me === null) {
		// Anonymous, and the only way forward is the identity provider.
		dispatch(bootstrapLoaded({ user: null, setupRequired: false }));
		window.location.href = '/auth/login';
		return;
	}

	dispatch(bootstrapLoaded({ user: { username: me.username, role: me.role ?? 'admin' }, setupRequired: false }));
	// The session is what the stream is authenticated against: no session, no stream.
	dispatch(connectionEvent({ type: 'boot.done' }));
}

function readSetupStatus(): Promise<SetupStatus> {
	return get<SetupStatus>('/api/setup/status');
}

/** Null is an answer, not a failure: it means nobody is signed in. */
async function readIdentity(): Promise<AuthMe | null> {
	const res = await fetch('/api/auth/me', { headers: { Accept: 'application/json' } });
	if (!res.ok) return null;
	return (await res.json()) as AuthMe;
}

/** Tear the transport down before handing the browser to the logout route. */
export function signOut(): void {
	dispatch(signedOut());
	stopTransport();
}

/** Boot the dashboard: watch the phase, then read the session. */
export function startDashboard(): void {
	startTransport();
	void bootstrapSession();
}
