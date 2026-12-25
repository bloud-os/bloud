// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure view rules for the next-look terminal page.
 *
 * The page reads the developer graph, picks the app from the URL, and renders
 * the toolbar from the session state. Keeping these rules here lets the unit
 * suite cover them without a DOM or a WebSocket.
 */

import type { developerGraph as DeveloperGraph } from '$lib/clients/generated/types';

export interface TerminalApp {
	catalog_id: string;
	display_name: string;
}

export type TerminalPhase = 'connecting' | 'connected' | 'ended' | 'error';

export interface TerminalSessionStatus {
	phase: TerminalPhase;
	error?: string;
	exitCode?: number | null;
}

export interface TerminalToolbarState {
	connected: boolean;
	chipLabel: 'Connected' | 'Disconnected';
	chipTone: 'ok' | 'bad';
	restartLabel: 'Restart shell' | 'New session';
	showEnd: boolean;
	showNotice: boolean;
	notice: string;
}

export interface TerminalBufferLike {
	length: number;
	getLine(index: number): { translateToString(trimRight?: boolean): string } | undefined;
}

/** The picker's apps: installed user apps that own at least one container. */
export function terminalAppsFromGraph(
	graph: Pick<DeveloperGraph, 'nodes'> | null | undefined
): TerminalApp[] {
	const nodes = graph?.nodes ?? [];
	const owners = new Set(
		nodes
			.filter((node) => node.nodeType === 'container' && node.parentId)
			.map((node) => node.parentId as string)
	);
	return nodes
		.filter((node) => node.nodeType === 'app' && !node.isSystem && owners.has(node.id))
		.map((node) => ({ catalog_id: node.id, display_name: node.displayName || node.id }));
}

/** The requested app when the list offers it, otherwise the first app. */
export function resolveTerminalApp(requested: string, apps: TerminalApp[]): string {
	if (requested && apps.some((app) => app.catalog_id === requested)) return requested;
	return apps[0]?.catalog_id ?? '';
}

/** The URL query that names the selected app. */
export function terminalAppQuery(appId: string): string {
	return appId ? `?app=${encodeURIComponent(appId)}` : '';
}

/** The toolbar and notice copy for the session state. */
export function toolbarState(status: TerminalSessionStatus): TerminalToolbarState {
	const connected = status.phase === 'connected';
	const showNotice = status.phase === 'ended' || status.phase === 'error';
	let notice = '';
	if (status.phase === 'error') {
		notice = status.error || 'The terminal connection failed. Start a new session to continue.';
	} else if (status.phase === 'ended') {
		notice =
			status.exitCode && status.exitCode !== 0
				? `Session ended with exit code ${status.exitCode}. Start a new session to continue.`
				: 'Session ended. Start a new session to continue.';
	}
	return {
		connected,
		chipLabel: connected ? 'Connected' : 'Disconnected',
		chipTone: connected ? 'ok' : 'bad',
		restartLabel: connected ? 'Restart shell' : 'New session',
		showEnd: connected,
		showNotice,
		notice
	};
}

/**
 * True when Tab must move browser focus instead of reaching the shell.
 *
 * xterm sends Tab and Shift+Tab to the shell and cancels the event, which
 * leaves the keyboard unable to reach the rest of the page (WCAG 2.1.2).
 * Plain Tab and Shift+Tab leave; Ctrl+I still sends a tab to the shell.
 */
export function terminalTabReleasesFocus(event: {
	key: string;
	ctrlKey: boolean;
	altKey: boolean;
	metaKey: boolean;
}): boolean {
	return event.key === 'Tab' && !event.ctrlKey && !event.altKey && !event.metaKey;
}

/** All visible lines of an xterm buffer, without trailing blank rows. */
export function terminalBufferText(buffer: TerminalBufferLike): string {
	const lines: string[] = [];
	for (let index = 0; index < buffer.length; index += 1) {
		lines.push(buffer.getLine(index)?.translateToString(true) ?? '');
	}
	while (lines.length > 0 && lines[lines.length - 1] === '') lines.pop();
	return lines.join('\n');
}
