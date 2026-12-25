// SPDX-License-Identifier: AGPL-3.0-only
/** The logs hook: read per-app log lines from the store and request them on demand. */
import { select } from '../bindings.svelte';
import { commands } from '../commands';
import type { LogsEntry } from '../reducers/logs';
import { logsView } from '../selectors';

export interface LogsHandle {
	readonly byApp: Record<string, LogsEntry>;
	/** Fetch the listed apps once per distinct target set. */
	load(targets: string[]): void;
	/** Fetch the current target set again after an error or a retry. */
	reload(): void;
}

export function useLogs(): LogsHandle {
	const view = select(logsView);
	let loadedKey: string | null = null;
	let currentTargets: string[] = [];

	function fetchTargets(targets: string[]): void {
		for (const app of targets) void commands.fetchAppLogs(app);
	}

	return {
		get byApp(): Record<string, LogsEntry> {
			return view.current;
		},
		load(targets: string[]): void {
			const key = targets.join('\n');
			if (key === loadedKey) return;
			loadedKey = key;
			currentTargets = [...targets];
			fetchTargets(targets);
		},
		reload(): void {
			if (currentTargets.length > 0) fetchTargets(currentTargets);
		}
	};
}
