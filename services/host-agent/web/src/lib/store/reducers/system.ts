// SPDX-License-Identifier: AGPL-3.0-only
/**
 * System slice - host status and storage, polled by the dashboard widgets.
 *
 * Both were component-local state with their own intervals. They share the same
 * shape here so the widget poll effect owns the cadence and the widgets read one
 * resource each.
 */

import type { systemStatusResponse as SystemStats, StorageStats } from '$lib/clients/generated/types';
import {
	SYSTEM_LOADED,
	SYSTEM_READ_FAILED,
	SYSTEM_READ_STARTED,
	SYSTEM_RESET
} from '../actions';
import type {
	Action,
	SystemLoadedPayload,
	SystemReadFailedPayload,
	SystemReadStartedPayload
} from '../actions';
import { idleRead, readFailed, readLoaded, readStarted } from './readState';
import type { ReadState } from './readState';
import { readPayload } from './readPayload';

export type SystemKind = 'status' | 'storage';

export interface SystemState {
	status: ReadState<SystemStats>;
	storage: ReadState<StorageStats>;
}

export const initialSystem: SystemState = {
	status: idleRead<SystemStats>(),
	storage: idleRead<StorageStats>()
};

export function system(state = initialSystem, action: Action): SystemState {
	switch (action.type) {
		case SYSTEM_READ_STARTED: {
			const { kind } = readPayload<SystemReadStartedPayload>(action);
			if (kind === 'status') return { ...state, status: readStarted(state.status) };
			return { ...state, storage: readStarted(state.storage) };
		}
		case SYSTEM_LOADED: {
			const payload = readPayload<SystemLoadedPayload>(action);
			if (payload.kind === 'status') {
				return { ...state, status: readLoaded(payload.value as SystemStats, payload.at) };
			}
			return { ...state, storage: readLoaded(payload.value as StorageStats, payload.at) };
		}
		case SYSTEM_READ_FAILED: {
			const { kind, error } = readPayload<SystemReadFailedPayload>(action);
			if (kind === 'status') {
				return { ...state, status: readFailed(state.status, error) };
			}
			return { ...state, storage: readFailed(state.storage, error) };
		}
		case SYSTEM_RESET:
			return initialSystem;
		default:
			return state;
	}
}
