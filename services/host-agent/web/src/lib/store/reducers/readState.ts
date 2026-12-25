// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Read state - one resource, and the three transitions every read shares.
 *
 * A failed read keeps the last good value. When there is one, the phase is
 * `stale`; when there is nothing to show, it is `error`. That distinction is
 * what lets a poll say the picture stopped moving instead of blanking it.
 */

import type { Phase } from './phase';

export interface ReadState<T> {
	phase: Phase;
	value: T | null;
	error: string;
	readAt: number;
}

export function idleRead<T>(): ReadState<T> {
	return { phase: 'idle', value: null, error: '', readAt: 0 };
}

export function readStarted<T>(state: ReadState<T>): ReadState<T> {
	return { ...state, phase: 'loading', error: '' };
}

export function readLoaded<T>(value: T, at: number): ReadState<T> {
	return { phase: 'ready', value, error: '', readAt: at };
}

export function readFailed<T>(state: ReadState<T>, error: string): ReadState<T> {
	return {
		...state,
		phase: state.value !== null ? 'stale' : 'error',
		error
	};
}
