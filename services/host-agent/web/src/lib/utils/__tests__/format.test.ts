// SPDX-License-Identifier: AGPL-3.0-only
import { describe, it, expect } from 'vitest';
import {
	clampPercent,
	formatActivity,
	formatAppName,
	formatBytes,
	formatGreeting,
	formatPercent,
	formatRelativeTime,
	formatSizeMB,
	formatUptime
} from '../format';

describe('formatBytes', () => {
	it('keeps whole bytes unitless of a decimal', () => {
		expect(formatBytes(512)).toBe('512 B');
		expect(formatBytes(1023)).toBe('1023 B');
	});

	it('rolls over at each 1024 step', () => {
		expect(formatBytes(1024)).toBe('1.0 KB');
		expect(formatBytes(1536)).toBe('1.5 KB');
		expect(formatBytes(1024 ** 2)).toBe('1.0 MB');
		expect(formatBytes(1024 ** 3)).toBe('1.0 GB');
		expect(formatBytes(1024 ** 4)).toBe('1.0 TB');
	});

	it('uses whole bytes and one decimal for larger units', () => {
		expect(formatBytes(900)).toBe('900 B');
		expect(formatBytes(1024 * 123.4)).toBe('123.4 KB');
	});

	it('treats absent or invalid sizes as zero rather than rendering NaN', () => {
		expect(formatBytes(0)).toBe('0 B');
		expect(formatBytes(-1)).toBe('0 B');
		expect(formatBytes(Number.NaN)).toBe('0 B');
	});

	it('clamps to the largest known unit instead of inventing one', () => {
		expect(formatBytes(1024 ** 7)).toMatch(/ PB$/);
	});
});

describe('clampPercent', () => {
	it('passes through in-range readings', () => {
		expect(clampPercent(0)).toBe(0);
		expect(clampPercent(42.6)).toBe(42.6);
		expect(clampPercent(100)).toBe(100);
	});

	it('bounds readings that would break a CSS width', () => {
		expect(clampPercent(-5)).toBe(0);
		expect(clampPercent(140)).toBe(100);
		expect(clampPercent(Number.NaN)).toBe(0);
	});
});

describe('formatPercent', () => {
	it('renders a whole-number percentage', () => {
		expect(formatPercent(42.6)).toBe('43%');
		expect(formatPercent(140)).toBe('100%');
	});
});

describe('formatSizeMB', () => {
	it('rolls over to GB at the same threshold the card uses', () => {
		expect(formatSizeMB(1024)).toBe('~1.0 GB');
		expect(formatSizeMB(1500)).toBe('~1.5 GB');
		expect(formatSizeMB(400)).toBe('~400 MB');
	});

	it('says nothing when the app declares no estimate', () => {
		expect(formatSizeMB(undefined)).toBe('');
		expect(formatSizeMB(0)).toBe('');
	});
});


describe('formatAppName', () => {
	it('capitalizes the first letter and keeps the rest', () => {
		expect(formatAppName('jellyfin')).toBe('Jellyfin');
		expect(formatAppName('aFFiNE')).toBe('AFFiNE');
		expect(formatAppName('')).toBe('');
	});
});


describe('formatUptime', () => {
	it('shows days and hours, then hours and minutes, then minutes', () => {
		expect(formatUptime(3 * 86400 + 4 * 3600 + 25 * 60)).toBe('3d 4h');
		expect(formatUptime(4 * 3600 + 25 * 60)).toBe('4h 25m');
		expect(formatUptime(25 * 60)).toBe('25m');
	});

	it('handles a missing or invalid reading without inventing a value', () => {
		expect(formatUptime(Number.NaN)).toBe('Unavailable');
		expect(formatUptime(-1)).toBe('Unavailable');
		expect(formatUptime(0)).toBe('0m');
	});
});

describe('formatRelativeTime', () => {
	const NOW = Date.parse('2026-12-25T12:00:00Z');
	const ago = (seconds: number) => new Date(NOW - seconds * 1000).toISOString();

	it('steps from just now through minutes, hours, and days', () => {
		expect(formatRelativeTime(ago(12), NOW)).toBe('Just now');
		expect(formatRelativeTime(ago(120), NOW)).toBe('2 min ago');
		expect(formatRelativeTime(ago(3600), NOW)).toBe('1 hr ago');
		expect(formatRelativeTime(ago(86400), NOW)).toBe('Yesterday');
		expect(formatRelativeTime(ago(2 * 86400), NOW)).toBe('2 days ago');
	});

	it('reports an unreadable time as never', () => {
		expect(formatRelativeTime('', NOW)).toBe('Never');
		expect(formatRelativeTime('not-a-date', NOW)).toBe('Never');
	});
});

describe('formatGreeting', () => {
	it('uses the hour for the greeting and names the person when known', () => {
		expect(formatGreeting(8, 'Daniel')).toBe('Good morning, Daniel');
		expect(formatGreeting(14, 'Daniel')).toBe('Good afternoon, Daniel');
		expect(formatGreeting(20, 'Daniel')).toBe('Good evening, Daniel');
		expect(formatGreeting(20, '  ')).toBe('Good evening');
	});
});

describe('formatActivity', () => {
	it('turns the known lifecycle events into short readable lines', () => {
		expect(formatActivity('intent_enqueued', 'InstallAppIntent')).toBe('Install requested');
		expect(formatActivity('converge_complete', '1 intent(s)')).toBe('Check finished: 1 intent(s)');
		expect(formatActivity('resync_cost_watch', '')).toBe('A check took longer than expected');
	});

	it('keeps an unknown event readable instead of dropping it', () => {
		expect(formatActivity('catalog_refreshed', '3 apps')).toBe('catalog refreshed: 3 apps');
	});
});
