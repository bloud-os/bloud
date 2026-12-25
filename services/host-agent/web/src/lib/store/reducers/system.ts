// SPDX-License-Identifier: AGPL-3.0-only
/**
 * System slice - host status and storage, polled by the dashboard widgets.
 *
 * Both were component-local state with their own intervals. They share the same
 * shape here so the widget poll effect owns the cadence and the widgets read one
 * resource each.
 */

import type {
	HealthResponse,
	StorageStats,
	systemStatusResponse as SystemStatus
} from '$lib/clients/generated/types';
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

export type SystemKind = 'status' | 'storage' | 'health';

export interface SystemState {
	status: ReadState<SystemStatus>;
	storage: ReadState<StorageStats>;
	health: ReadState<HealthResponse>;
}

export const initialSystem: SystemState = {
	status: idleRead<SystemStatus>(),
	storage: idleRead<StorageStats>(),
	health: idleRead<HealthResponse>()
};

function readOf(state: SystemState, kind: SystemKind): ReadState<unknown> {
	if (kind === 'status') return state.status;
	if (kind === 'storage') return state.storage;
	return state.health;
}

function withRead(state: SystemState, kind: SystemKind, next: ReadState<unknown>): SystemState {
	if (kind === 'status') return { ...state, status: next as ReadState<SystemStatus> };
	if (kind === 'storage') return { ...state, storage: next as ReadState<StorageStats> };
	return { ...state, health: next as ReadState<HealthResponse> };
}

export function system(state = initialSystem, action: Action): SystemState {
	switch (action.type) {
		case SYSTEM_READ_STARTED: {
			const { kind } = readPayload<SystemReadStartedPayload>(action);
			return withRead(state, kind, readStarted(readOf(state, kind)));
		}
		case SYSTEM_LOADED: {
			const payload = readPayload<SystemLoadedPayload>(action);
			return withRead(
				state,
				payload.kind,
				readLoaded(payload.value as SystemStatus | StorageStats | HealthResponse, payload.at)
			);
		}
		case SYSTEM_READ_FAILED: {
			const { kind, error } = readPayload<SystemReadFailedPayload>(action);
			return withRead(state, kind, readFailed(readOf(state, kind), error));
		}
		case SYSTEM_RESET:
			return initialSystem;
		default:
			return state;
	}
}
