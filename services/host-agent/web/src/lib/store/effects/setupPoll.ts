// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Setup poll - the first-run wait for Authentik to come up.
 *
 * The wizard used to own this timer. It runs while the wizard is mounted and the
 * tab is visible, using the same spacing and visibility rules as graphPoll.ts.
 */

import { getSetupStatus } from '$lib/clients/generated/client';
import { messageOf } from '$lib/utils/error';
import { setupLoaded, setupReadFailed, setupReadStarted } from '../actions';
import { dispatch } from '../kernel';

export const SETUP_POLL_MS = 5_000;

let timer: ReturnType<typeof setTimeout> | null = null;
let running = false;
let inflight = false;
let onVisibility: (() => void) | null = null;

function clearTimer(): void {
	if (timer !== null) {
		clearTimeout(timer);
		timer = null;
	}
}

export function startSetupPoll(): void {
	if (running) return;
	running = true;
	onVisibility = () => {
		if (document.visibilityState === 'visible') {
			clearTimer();
			void tick();
		}
	};
	document.addEventListener('visibilitychange', onVisibility);
	void tick();
}

export function stopSetupPoll(): void {
	running = false;
	clearTimer();
	if (onVisibility) {
		document.removeEventListener('visibilitychange', onVisibility);
		onVisibility = null;
	}
}

export function isSetupPolling(): boolean {
	return running;
}

async function tick(): Promise<void> {
	if (!running || inflight) return;
	if (document.visibilityState !== 'visible') {
		schedule();
		return;
	}
	inflight = true;
	dispatch(setupReadStarted());
	try {
		const status = await getSetupStatus();
		dispatch(setupLoaded({ status, at: Date.now() }));
	} catch (err) {
		dispatch(setupReadFailed({ error: messageOf(err, 'Could not load setup status') }));
	} finally {
		inflight = false;
	}
	schedule();
}

function schedule(): void {
	if (!running) return;
	clearTimer();
	timer = setTimeout(() => {
		timer = null;
		void tick();
	}, SETUP_POLL_MS);
}
