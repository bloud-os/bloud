// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Widget poll - the timers the SystemStats and Storage widgets used to own.
 *
 * The shape follows graphPoll.ts: setTimeout so a slow response spaces the next
 * read, gated on the widget being mounted and the tab being visible. Each kind
 * has one shared loop while at least one widget of that kind is mounted.
 */

import { getSystemStatus, getSystemStorage } from '$lib/clients/generated/client';
import { messageOf } from '$lib/utils/error';
import { systemLoaded, systemReadFailed, systemReadStarted } from '../actions';
import { dispatch } from '../kernel';
import type { SystemKind } from '../reducers/system';

export const WIDGET_POLL_MS: Record<SystemKind, number> = {
	status: 10_000,
	storage: 30_000
};

interface Poller {
	subscribers: number;
	stop: () => void;
}

const pollers = new Map<SystemKind, Poller>();

function cancelTimeout(timer: ReturnType<typeof setTimeout> | null): null {
	if (timer !== null) clearTimeout(timer);
	return null;
}

function createPoller(kind: SystemKind): Poller {
	let running = true;
	let timer: ReturnType<typeof setTimeout> | null = null;
	let inflight = false;

	const onVisibility = () => {
		if (document.visibilityState === 'visible') {
			timer = cancelTimeout(timer);
			void tick();
		}
	};

	const schedule = () => {
		if (!running) return;
		timer = cancelTimeout(timer);
		timer = setTimeout(() => {
			timer = null;
			void tick();
		}, WIDGET_POLL_MS[kind]);
	};

	const tick = async (): Promise<void> => {
		if (!running || inflight) return;
		if (document.visibilityState !== 'visible') {
			schedule();
			return;
		}
		inflight = true;
		dispatch(systemReadStarted({ kind }));
		try {
			const value = kind === 'status' ? await getSystemStatus() : await getSystemStorage();
			dispatch(systemLoaded({ kind, value, at: Date.now() }));
		} catch (err) {
			const fallback =
				kind === 'status' ? 'Host metrics unavailable' : 'Storage metrics unavailable';
			dispatch(systemReadFailed({ kind, error: messageOf(err, fallback) }));
		} finally {
			inflight = false;
		}
		schedule();
	};

	document.addEventListener('visibilitychange', onVisibility);
	void tick();

	return {
		subscribers: 0,
		stop: () => {
			running = false;
			timer = cancelTimeout(timer);
			document.removeEventListener('visibilitychange', onVisibility);
		}
	};
}

/** Subscribe one mounted widget. The returned function tears that subscription down. */
export function startWidgetPoll(kind: SystemKind): () => void {
	let poller = pollers.get(kind);
	if (!poller) {
		poller = createPoller(kind);
		pollers.set(kind, poller);
	}
	poller.subscribers += 1;
	let stopped = false;
	return () => {
		if (stopped) return;
		stopped = true;
		const current = pollers.get(kind);
		if (!current) return;
		current.subscribers -= 1;
		if (current.subscribers <= 0) {
			current.stop();
			pollers.delete(kind);
		}
	};
}

/** Stop every subscription for one kind, or every kind. For tests and teardown. */
export function stopWidgetPoll(kind?: SystemKind): void {
	const kinds = kind ? [kind] : [...pollers.keys()];
	for (const current of kinds) {
		const poller = pollers.get(current);
		if (!poller) continue;
		poller.stop();
		pollers.delete(current);
	}
}

export function isWidgetPolling(kind: SystemKind): boolean {
	return pollers.has(kind);
}
