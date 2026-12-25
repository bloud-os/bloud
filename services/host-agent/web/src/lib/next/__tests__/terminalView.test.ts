// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { graphNode as GraphNode } from '$lib/clients/generated/types';
import {
	resolveTerminalApp,
	terminalAppQuery,
	terminalAppsFromGraph,
	terminalBufferText,
	terminalTabReleasesFocus,
	toolbarState,
	type TerminalApp
} from '../terminalView';

function node(id: string, overrides: Partial<GraphNode> = {}): GraphNode {
	return {
		id,
		displayName: id,
		status: 'running',
		isSystem: false,
		nodeType: 'app',
		...overrides
	};
}

function container(parentId: string, id = `apps-${parentId}`): GraphNode {
	return node(id, { nodeType: 'container', parentId, isSystem: false });
}

const APPS: TerminalApp[] = [
	{ catalog_id: 'immich', display_name: 'Immich' },
	{ catalog_id: 'jellyfin', display_name: 'Jellyfin' }
];

describe('terminalAppsFromGraph', () => {
	it('offers installed user apps that own a container', () => {
		const apps = terminalAppsFromGraph({
			nodes: [
				node('immich', { displayName: 'Immich' }),
				container('immich'),
				node('radicale', { displayName: 'Radicale' }),
				node('traefik', { displayName: 'Traefik', isSystem: true }),
				container('traefik', 'apps-traefik')
			]
		});
		expect(apps).toEqual([{ catalog_id: 'immich', display_name: 'Immich' }]);
	});

	it('returns nothing for an empty or missing graph', () => {
		expect(terminalAppsFromGraph({ nodes: [] })).toEqual([]);
		expect(terminalAppsFromGraph(null)).toEqual([]);
	});
});

describe('resolveTerminalApp', () => {
	it('keeps a requested app the list offers', () => {
		expect(resolveTerminalApp('jellyfin', APPS)).toBe('jellyfin');
	});

	it('falls back to the first app when the request is missing or unknown', () => {
		expect(resolveTerminalApp('', APPS)).toBe('immich');
		expect(resolveTerminalApp('ghost', APPS)).toBe('immich');
		expect(resolveTerminalApp('immich', [])).toBe('');
	});
});

describe('terminalAppQuery', () => {
	it('builds the app query and leaves an empty selection blank', () => {
		expect(terminalAppQuery('immich')).toBe('?app=immich');
		expect(terminalAppQuery('paperless ngx')).toBe('?app=paperless%20ngx');
		expect(terminalAppQuery('')).toBe('');
	});
});

describe('toolbarState', () => {
	it('shows Connected and the session actions while the shell is open', () => {
		const state = toolbarState({ phase: 'connected' });
		expect(state).toMatchObject({
			connected: true,
			chipLabel: 'Connected',
			chipTone: 'ok',
			restartLabel: 'Restart shell',
			showEnd: true,
			showNotice: false
		});
	});

	it('shows Disconnected and the New session notice after the session ends', () => {
		const state = toolbarState({ phase: 'ended', exitCode: 0 });
		expect(state).toMatchObject({
			connected: false,
			chipLabel: 'Disconnected',
			chipTone: 'bad',
			restartLabel: 'New session',
			showEnd: false,
			showNotice: true,
			notice: 'Session ended. Start a new session to continue.'
		});
	});

	it('names a nonzero exit code and a server error in the notice', () => {
		expect(toolbarState({ phase: 'ended', exitCode: 2 }).notice).toBe(
			'Session ended with exit code 2. Start a new session to continue.'
		);
		expect(toolbarState({ phase: 'error', error: 'container not running' }).notice).toBe(
			'container not running'
		);
		expect(toolbarState({ phase: 'error' }).notice).toBe(
			'The terminal connection failed. Start a new session to continue.'
		);
	});

	it('reads as Disconnected while the socket is still connecting', () => {
		const state = toolbarState({ phase: 'connecting' });
		expect(state.connected).toBe(false);
		expect(state.chipLabel).toBe('Disconnected');
		expect(state.showNotice).toBe(false);
	});
});

describe('terminalTabReleasesFocus', () => {
	const key = (overrides: Partial<Parameters<typeof terminalTabReleasesFocus>[0]> = {}) => ({
		key: 'Tab',
		ctrlKey: false,
		altKey: false,
		metaKey: false,
		...overrides
	});

	it('lets plain Tab and Shift+Tab move browser focus', () => {
		expect(terminalTabReleasesFocus(key())).toBe(true);
	});

	it('leaves modified keys and every other key to the terminal', () => {
		expect(terminalTabReleasesFocus(key({ ctrlKey: true }))).toBe(false);
		expect(terminalTabReleasesFocus(key({ altKey: true }))).toBe(false);
		expect(terminalTabReleasesFocus(key({ metaKey: true }))).toBe(false);
		expect(terminalTabReleasesFocus(key({ key: 'a' }))).toBe(false);
	});
});

describe('terminalBufferText', () => {
	it('joins the buffer lines and drops trailing blank rows', () => {
		const lines = ['root@apps-immich:/root# ls', 'library/  upload/', '', ''];
		const buffer = {
			length: lines.length,
			getLine: (index: number) => ({ translateToString: () => lines[index] })
		};
		expect(terminalBufferText(buffer)).toBe('root@apps-immich:/root# ls\nlibrary/  upload/');
	});

	it('returns an empty string for an empty buffer', () => {
		expect(terminalBufferText({ length: 0, getLine: () => undefined })).toBe('');
	});
});
