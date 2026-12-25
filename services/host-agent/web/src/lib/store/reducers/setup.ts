// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Setup slice - the first-run status the wizard polls.
 *
 * The wizard used to own this read and its five-second timer. The status is a
 * server read like any other, so it lives here with the same read-state shape.
 */

import type { SetupStatusResponse as SetupStatus } from '$lib/clients/generated/types';
import {
	SETUP_INVALIDATED,
	SETUP_LOADED,
	SETUP_READ_FAILED,
	SETUP_READ_STARTED,
	SETUP_RESET
} from '../actions';
import type { Action, SetupLoadedPayload, SetupReadFailedPayload } from '../actions';
import { idleRead, readFailed, readLoaded, readStarted } from './readState';
import type { ReadState } from './readState';
import { readPayload } from './readPayload';

export type SetupState = ReadState<SetupStatus>;

export const initialSetup: SetupState = idleRead<SetupStatus>();

export function setup(state = initialSetup, action: Action): SetupState {
	switch (action.type) {
		case SETUP_READ_STARTED:
			return readStarted(state);
		case SETUP_LOADED: {
			const { status, at } = readPayload<SetupLoadedPayload>(action);
			return readLoaded(status, at);
		}
		case SETUP_READ_FAILED: {
			const { error } = readPayload<SetupReadFailedPayload>(action);
			return readFailed(state, error);
		}
		case SETUP_INVALIDATED:
			return {
				...state,
				phase: 'stale',
				value: state.value ? { ...state.value, authentikReady: false } : null
			};
		case SETUP_RESET:
			return initialSetup;
		default:
			return state;
	}
}
