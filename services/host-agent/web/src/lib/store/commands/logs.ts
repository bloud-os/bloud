// SPDX-License-Identifier: AGPL-3.0-only
/** Logs commands - read one app's container log lines into the logs slice. */
import { getAppsNameLogs } from '$lib/clients/generated/client';
import type { appLogLine } from '$lib/clients/generated/types';
import { messageOf } from '$lib/utils/error';
import { logsLoaded, logsReadFailed, logsReadStarted } from '../actions';
import { dispatch } from '../kernel';
import { commandKey } from '../reducers/commands';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';

/** Read one app's recent log lines. The page merges multiple reads for All apps. */
export function fetchAppLogs(appName: string): Promise<CommandResult<appLogLine[]>> {
	return runCommand({
		key: commandKey('read', `logs:${appName}`),
		run: async () => {
			dispatch(logsReadStarted({ app: appName }));
			try {
				const lines = await getAppsNameLogs(appName);
				dispatch(logsLoaded({ app: appName, lines, at: Date.now() }));
				return lines;
			} catch (err) {
				const error = messageOf(err, `Could not load logs for ${appName}`);
				dispatch(logsReadFailed({ app: appName, error }));
				throw new Error(error);
			}
		}
	});
}
