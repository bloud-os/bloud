// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import {
	activityRows,
	appStatusLabel,
	appStatusTone,
	appTitle,
	attentionApps,
	formatRelativeTime,
	formatUptime,
	greetingForHour,
	greetingLine,
	healthChip,
	needsAttention,
	serverBadge,
	storageLabel
} from '../homeDashboard';

const NOW = Date.parse('2026-12-24T20:00:00Z');

describe('app attention rules', () => {
	it('treats stopped, errored, and failed apps as needing attention', () => {
		expect(needsAttention({ status: 'stopped' })).toBe(true);
		expect(needsAttention({ status: 'error' })).toBe(true);
		expect(needsAttention({ status: 'failed' })).toBe(true);
		expect(needsAttention({ status: 'running' })).toBe(false);
		expect(needsAttention({ status: 'installing' })).toBe(false);
	});

	it('keeps only the attention apps and their order', () => {
		const apps = [{ status: 'stopped' as const }, { status: 'running' as const }];
		expect(attentionApps(apps)).toEqual([apps[0]]);
	});

	it('maps statuses to dot tones and labels', () => {
		expect(appStatusTone('running')).toBe('ok');
		expect(appStatusTone('failed')).toBe('warn');
		expect(appStatusTone('starting')).toBe('neutral');
		expect(appStatusLabel('running')).toBe('Running');
		expect(appStatusLabel('installing')).toBe('Setting up');
		expect(appStatusLabel('uninstalling')).toBe('Removing');
		expect(appStatusLabel('stopped')).toBe('Stopped');
		expect(appStatusLabel('error')).toBe('Degraded');
		expect(appStatusLabel('failed')).toBe('Failed');
		expect(appStatusLabel('unknown')).toBe('');
		expect(appTitle('Jellyfin', 'stopped')).toBe('Jellyfin: Stopped');
		expect(appTitle('Jellyfin', 'unknown')).toBe('Jellyfin');
	});
});

describe('header and Server card views', () => {
	it('counts attention apps in the header chip', () => {
		expect(healthChip(0)).toEqual({ label: 'All systems healthy', tone: 'ok' });
		expect(healthChip(1)).toEqual({ label: '1 app needs attention', tone: 'warn' });
		expect(healthChip(3)).toEqual({ label: '3 apps need attention', tone: 'warn' });
	});

	it('maps the health read to the Server pill', () => {
		expect(serverBadge({ phase: 'ready', status: 'ok' })).toEqual({ label: 'Running', tone: 'ok' });
		expect(serverBadge({ phase: 'loading' })).toEqual({ label: 'Checking…', tone: 'neutral' });
		expect(serverBadge({ phase: 'error' })).toEqual({ label: 'Needs attention', tone: 'warn' });
		expect(serverBadge({ phase: 'ready', status: 'unhealthy' })).toEqual({
			label: 'Needs attention',
			tone: 'warn'
		});
	});

	it('greets by the hour and includes a username when known', () => {
		expect(greetingForHour(8)).toBe('Good morning');
		expect(greetingForHour(14)).toBe('Good afternoon');
		expect(greetingForHour(20)).toBe('Good evening');
		expect(greetingLine(new Date(2026, 0, 1, 9), 'Daniel')).toBe('Good morning, Daniel');
		expect(greetingLine(new Date(2026, 0, 1, 9), 'admin')).toBe('Good morning, Admin');
		expect(greetingLine(new Date(2026, 0, 1, 21), '  ')).toBe('Good evening');
	});
});

describe('Server card formatting', () => {
	it('prints host uptime in a short duration', () => {
		expect(formatUptime(0)).toBe('0m');
		expect(formatUptime(Number.NaN)).toBe('0m');
		expect(formatUptime(30)).toBe('<1m');
		expect(formatUptime(59 * 60)).toBe('59m');
		expect(formatUptime(2 * 3600 + 5 * 60)).toBe('2h 5m');
		expect(formatUptime(2 * 3600)).toBe('2h');
		expect(formatUptime(3 * 86400 + 4 * 3600)).toBe('3d 4h');
		expect(formatUptime(2 * 86400 + 30)).toBe('2d');
	});

	it('prints relative times for last check and activity', () => {
		expect(formatRelativeTime(undefined, NOW)).toBe('Not yet');
		expect(formatRelativeTime('not a date', NOW)).toBe('Not yet');
		expect(formatRelativeTime(new Date(NOW - 10_000).toISOString(), NOW)).toBe('Just now');
		expect(formatRelativeTime(new Date(NOW - 2 * 60_000).toISOString(), NOW)).toBe('2 min ago');
		expect(formatRelativeTime(new Date(NOW - 3_600_000).toISOString(), NOW)).toBe('1 hr ago');
		expect(formatRelativeTime(new Date(NOW - 3 * 3_600_000).toISOString(), NOW)).toBe('3 hr ago');
		expect(formatRelativeTime(new Date(NOW - 30 * 3_600_000).toISOString(), NOW)).toBe('Yesterday');
		expect(formatRelativeTime(new Date(NOW - 48 * 3_600_000).toISOString(), NOW)).toBe('2 days ago');
		expect(formatRelativeTime(new Date(NOW + 60_000).toISOString(), NOW)).toBe('Just now');
	});

	it('prints storage as used of total', () => {
		expect(storageLabel({ used: 1024 ** 3, total: 64 * 1024 ** 3 })).toBe('1.0 GB of 64.0 GB');
	});
});

describe('activity rows', () => {
	const at = (minutes: number) => new Date(NOW - minutes * 60_000).toISOString();

	it('formats install, external, tool, terminal, and watch events', () => {
		const rows = activityRows(
			[
				{ time: at(1), event: 'intent_enqueued', detail: 'InstallApp' },
				{ time: at(2), event: 'intent_enqueued', detail: 'UninstallApp' },
				{ time: at(3), event: 'intent_enqueued', detail: 'AddExternalApp' },
				{ time: at(4), event: 'intent_enqueued', detail: 'Custom' },
				{ time: at(5), event: 'mcp_tool', detail: 'bloud_set_app_config notes' },
				{ time: at(6), event: 'terminal_start', detail: 'app=immich container=apps-immich' },
				{ time: at(7), event: 'terminal_end', detail: 'user=daniel' },
				{ time: at(8), event: 'resync_cost_watch', detail: 'immich: 5 consecutive resyncs' },
				{ time: at(9), event: 'resync_restart_watch', detail: 'immich: 3 restarts' },
				{ time: at(10), event: 'custom_event', detail: 'extra' }
			],
			[],
			NOW,
			20
		);
		expect(rows.map((row) => row.text)).toEqual([
			'Install requested.',
			'Removal requested.',
			'External app added.',
			'Request queued: Custom.',
			'An agent called bloud_set_app_config on notes.',
			'Terminal session started for immich.',
			'Terminal session ended.',
			'immich resynced slowly: 5 consecutive resyncs.',
			'immich restarted repeatedly: 3 restarts.',
			'custom event: extra'
		]);
		expect(rows[7].tone).toBe('warn');
		expect(rows[0].tone).toBe('ok');
	});

	it('drops background pass noise and reconcile intents', () => {
		const rows = activityRows(
			[
				{ time: at(1), event: 'converge_start', detail: '0 intents' },
				{ time: at(2), event: 'converge_step', detail: 'reconcile' },
				{ time: at(3), event: 'drain_complete', detail: '1' },
				{ time: at(4), event: 'converge_complete', detail: '0 intents, 3ms' },
				{ time: at(5), event: 'intent_enqueued', detail: 'Reconcile' }
			],
			[],
			NOW
		);
		expect(rows).toEqual([]);
	});

	it('deduplicates the status ring against the live stream and keeps the newest', () => {
		const duplicate = { time: at(2), event: 'intent_enqueued', detail: 'InstallApp' };
		const rows = activityRows(
			[
				duplicate,
				{ time: at(5), event: 'intent_enqueued', detail: 'RenameApp' },
				{ time: at(20), event: 'intent_enqueued', detail: 'RemoveExternalApp' }
			],
			[{ time: at(1), event: 'terminal_start', detail: 'app=immich' }],
			NOW,
			2
		);
		expect(rows).toHaveLength(2);
		expect(rows[0].text).toBe('Terminal session started for immich.');
		expect(rows[0].time).toBe('1 min ago');
		expect(rows[1].text).toBe('Install requested.');
	});

	it('hides entries with an unreadable timestamp from the sort order', () => {
		const rows = activityRows(
			[{ time: 'bad', event: 'terminal_end', detail: '' }],
			[],
			NOW
		);
		expect(rows).toEqual([
			{ key: 'bad|terminal_end|', text: 'Terminal session ended.', tone: 'neutral', time: 'Not yet' }
		]);
	});
});
