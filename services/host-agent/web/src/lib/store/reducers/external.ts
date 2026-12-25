// SPDX-License-Identifier: AGPL-3.0-only
/**
 * External slice - launcher and remote-provider records.
 *
 * The records are read from the server and replaced whole by each read. Writes
 * trigger a reread because the server assigns the record id and omits secrets
 * from the response.
 */

import type { ExternalApp } from '$lib/clients/settingsClient';
import {
	EXTERNAL_LOADED,
	EXTERNAL_READ_FAILED,
	EXTERNAL_READ_STARTED,
	EXTERNAL_RESET
} from '../actions';
import type { Action, ExternalLoadedPayload, ExternalReadFailedPayload } from '../actions';
import type { Phase } from './phase';
import { readPayload } from './readPayload';

export interface ExternalState {
	phase: Phase;
	byId: Record<string, ExternalApp>;
	order: string[];
	error: string;
}

export const initialExternal: ExternalState = {
	phase: 'idle',
	byId: {},
	order: [],
	error: ''
};

export function external(state = initialExternal, action: Action): ExternalState {
	switch (action.type) {
		case EXTERNAL_READ_STARTED:
			return { ...state, phase: 'loading', error: '' };
		case EXTERNAL_LOADED: {
			const { records } = readPayload<ExternalLoadedPayload>(action);
			const byId: Record<string, ExternalApp> = {};
			const order: string[] = [];
			for (const record of records) {
				byId[record.id] = record;
				order.push(record.id);
			}
			return { ...state, phase: 'ready', byId, order, error: '' };
		}
		case EXTERNAL_READ_FAILED: {
			const { error } = readPayload<ExternalReadFailedPayload>(action);
			return {
				...state,
				phase: state.order.length > 0 ? 'stale' : 'error',
				error
			};
		}
		case EXTERNAL_RESET:
			return initialExternal;
		default:
			return state;
	}
}
