// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Logs slice - one read per app, keyed by catalog id.
 *
 * The logs page reads one app or every installed app. Each endpoint answers
 * one app, so the store keeps one entry per app and the page merges them for
 * the All apps view. A failed read keeps the last good lines.
 */

import type { appLogLine } from '$lib/clients/generated/types';
import {
	LOGS_LOADED,
	LOGS_READ_FAILED,
	LOGS_READ_STARTED,
	LOGS_RESET
} from '../actions';
import type {
	Action,
	LogsLoadedPayload,
	LogsReadFailedPayload,
	LogsReadStartedPayload
} from '../actions';
import { idleRead, readFailed, readLoaded, readStarted } from './readState';
import type { ReadState } from './readState';
import { readPayload } from './readPayload';

export type LogsEntry = ReadState<appLogLine[]>;

export interface LogsState {
	byApp: Record<string, LogsEntry>;
}

export const initialLogs: LogsState = { byApp: {} };

function entryOf(state: LogsState, app: string): LogsEntry {
	return state.byApp[app] ?? idleRead<appLogLine[]>();
}

export function logs(state = initialLogs, action: Action): LogsState {
	switch (action.type) {
		case LOGS_READ_STARTED: {
			const { app } = readPayload<LogsReadStartedPayload>(action);
			return { ...state, byApp: { ...state.byApp, [app]: readStarted(entryOf(state, app)) } };
		}
		case LOGS_LOADED: {
			const { app, lines, at } = readPayload<LogsLoadedPayload>(action);
			return { ...state, byApp: { ...state.byApp, [app]: readLoaded(lines, at) } };
		}
		case LOGS_READ_FAILED: {
			const { app, error } = readPayload<LogsReadFailedPayload>(action);
			return { ...state, byApp: { ...state.byApp, [app]: readFailed(entryOf(state, app), error) } };
		}
		case LOGS_RESET:
			return initialLogs;
		default:
			return state;
	}
}
