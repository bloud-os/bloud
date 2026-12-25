// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { appLogLine } from '$lib/clients/generated/types';
import {
	ALL_APPS,
	classifyLogLine,
	filterLogLines,
	highlightSegments,
	logAppChoices,
	mergeLogLines,
	selectedLogApp,
	visibleLogText
} from '../logs';

function line(app: string, raw: string, ts = '2026-12-24T14:00:00Z'): appLogLine {
	return { app, line: raw, ts };
}

function appRecord(
	catalog_id: string,
	overrides: Partial<{
		display_name: string;
		is_system: boolean;
		status: string;
		headless: boolean;
	}> = {}
) {
	return {
		catalog_id,
		display_name: overrides.display_name ?? catalog_id,
		is_system: overrides.is_system ?? false,
		status: (overrides.status ?? 'running') as 'running',
		headless: overrides.headless ?? false
	};
}

describe('logAppChoices', () => {
	it('lists installed user apps in store order, including headless ones', () => {
		const choices = logAppChoices([
			appRecord('jellyfin', { display_name: 'Jellyfin' }),
			appRecord('traefik', { is_system: true }),
			appRecord('hermes-mcp', { display_name: 'Hermes MCP', headless: true }),
			appRecord('immich', { status: 'uninstalling' }),
			appRecord('navidrome')
		]);

		expect(choices).toEqual([
			{ id: 'jellyfin', label: 'Jellyfin' },
			{ id: 'hermes-mcp', label: 'Hermes MCP' },
			{ id: 'navidrome', label: 'navidrome' }
		]);
	});
});

describe('selectedLogApp', () => {
	const choices = [{ id: 'jellyfin' }, { id: 'navidrome' }];

	it('reads the app query parameter when it names an installed app', () => {
		expect(selectedLogApp('jellyfin', choices)).toBe('jellyfin');
		expect(selectedLogApp(' navidrome ', choices)).toBe('navidrome');
	});

	it('falls back to All apps for an absent, unknown, or all value', () => {
		expect(selectedLogApp(null, choices)).toBe(ALL_APPS);
		expect(selectedLogApp('', choices)).toBe(ALL_APPS);
		expect(selectedLogApp('missing', choices)).toBe(ALL_APPS);
		expect(selectedLogApp(ALL_APPS, choices)).toBe(ALL_APPS);
	});
});

describe('mergeLogLines', () => {
	it('orders merged app lines by timestamp with the newest at the bottom', () => {
		const merged = mergeLogLines([
			[line('jellyfin', 'jelly late', '2026-12-24T14:03:00Z')],
			[
				line('immich', 'immich early', '2026-12-24T14:01:00Z'),
				line('immich', 'immich middle', '2026-12-24T14:02:00Z')
			]
		]);

		expect(merged.map((entry) => entry.line)).toEqual(['immich early', 'immich middle', 'jelly late']);
	});

	it('keeps group and source order when timestamps are equal', () => {
		const merged = mergeLogLines([
			[
				line('jellyfin', 'jelly one', '2026-12-24T14:00:00Z'),
				line('jellyfin', 'jelly two', '2026-12-24T14:00:00Z')
			],
			[line('immich', 'immich one', '2026-12-24T14:00:00Z')]
		]);

		expect(merged.map((entry) => entry.line)).toEqual(['jelly one', 'jelly two', 'immich one']);
		expect(mergeLogLines([])).toEqual([]);
	});

	it('strips terminal colour escapes from the displayed lines', () => {
		const merged = mergeLogLines([
			[line('jellyfin', '\u001b[95m[Nest][39m \u001b[38;5;3mready\u001b[39m')]
		]);

		expect(merged[0].line).toBe('[Nest] ready');
		const plain = line('jellyfin', 'plain line');
		expect(mergeLogLines([[plain]])[0].line).toBe('plain line');
	});
});

describe('filterLogLines and highlightSegments', () => {
	const lines = [line('jellyfin', '[INF] Application startup complete'), line('jellyfin', '[ERR] Transcode failed')];

	it('filters lines without regard to case and trims the query', () => {
		expect(filterLogLines(lines, '  startup ').map((entry) => entry.line)).toEqual([
			'[INF] Application startup complete'
		]);
		expect(filterLogLines(lines, 'missing')).toEqual([]);
		expect(filterLogLines(lines, '')).toHaveLength(2);
	});

	it('splits a line into original-case match segments', () => {
		expect(highlightSegments('Startup complete, startup ok', 'STARTUP')).toEqual([
			{ text: 'Startup', hit: true },
			{ text: ' complete, ', hit: false },
			{ text: 'startup', hit: true },
			{ text: ' ok', hit: false }
		]);
		expect(highlightSegments('plain line', '')).toEqual([{ text: 'plain line', hit: false }]);
		expect(highlightSegments('', 'x')).toEqual([{ text: '', hit: false }]);
		expect(highlightSegments('aaaa', 'aa')).toHaveLength(2);
	});
});

describe('visibleLogText', () => {
	it('joins the visible raw lines with newlines', () => {
		const lines = [line('jellyfin', 'first raw'), line('jellyfin', 'second raw')];
		expect(visibleLogText(lines)).toBe('first raw\nsecond raw');
		expect(visibleLogText([])).toBe('');
	});
});

describe('classifyLogLine', () => {
	it.each([
		['[ERR] MediaEncoding: Transcode job failed', 'error'],
		['level=error msg="request failed"', 'error'],
		['ExceptionMiddleware: Error processing request', 'error'],
		['2026-12-24 14:03:27 WARNING (MainThread) Reconnecting to broker', 'warn'],
		['[WARN] Thumbnail queue is above 50 items', 'warn'],
		['2026/12/24 14:04:01 [W] Mirror sync delayed', 'warn'],
		['[E] Fatal startup failure', 'error'],
		['[INF] [1] Jellyfin.Server: Application startup complete', 'normal'],
		['[Nest] 1 - LOG [MediaService] API server listening', 'normal']
	])('maps %s to %s', (raw, tone) => {
		expect(classifyLogLine(raw)).toBe(tone);
	});
});

describe('log fallbacks and edge cases', () => {
	it('falls back to the catalog id when an app has no display name', () => {
		const choices = logAppChoices([appRecord('navidrome', { display_name: '' })]);
		expect(choices).toEqual([{ id: 'navidrome', label: 'navidrome' }]);
	});

	it('sorts a line with an unreadable timestamp before dated lines', () => {
		const merged = mergeLogLines([
			[line('jellyfin', 'dated', '2026-12-24T14:00:00Z')],
			[line('immich', 'undated', 'not a date')]
		]);
		expect(merged.map((entry) => entry.line)).toEqual(['undated', 'dated']);
	});

	it.each(['[CRITICAL] Disk full', 'panic: nil pointer', 'Traceback (most recent call last):'])(
		'maps %s to an error',
		(raw) => {
			expect(classifyLogLine(raw)).toBe('error');
		}
	);

	it('trims the query before highlighting matches', () => {
		expect(highlightSegments('Startup complete', '  STARTUP ')).toEqual([
			{ text: 'Startup', hit: true },
			{ text: ' complete', hit: false }
		]);
	});
});
