// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure rules for the next-look Home dashboard.
 *
 * Every label and state the dashboard derives from the store lives here, so
 * the branches can be unit tested without a DOM or a store round trip.
 */

import type { StorageStats } from '$lib/clients/generated/types';
import type { App } from '$lib/types';
import { formatBytes, formatTitle } from './format';

export type Tone = 'ok' | 'warn' | 'neutral';

export interface ChipView {
	label: string;
	tone: Tone;
}

export interface HomeActivityEntry {
	time: string;
	event: string;
	detail: string;
}

export interface ActivityRow {
	key: string;
	text: string;
	time: string;
	tone: Tone;
}

interface ActivityCopy {
	text: string;
	tone: Tone;
}

const ATTENTION_STATUSES: ReadonlySet<string> = new Set(['stopped', 'error', 'failed']);

/** An app needs attention when it stopped or failed. */
export function needsAttention(app: Pick<App, 'status'>): boolean {
	return ATTENTION_STATUSES.has(app.status);
}

export function attentionApps<T extends Pick<App, 'status'>>(apps: T[]): T[] {
	return apps.filter((app) => needsAttention(app));
}

/** Status dot tone for a launcher tile. */
export function appStatusTone(status: string): Tone {
	if (status === 'running') return 'ok';
	if (ATTENTION_STATUSES.has(status)) return 'warn';
	return 'neutral';
}

/** The word after an app name in the tile title. */
export function appStatusLabel(status: string): string {
	if (status === 'running') return 'Running';
	if (status === 'installing' || status === 'starting') return 'Setting up';
	if (status === 'uninstalling') return 'Removing';
	if (status === 'stopped') return 'Stopped';
	if (status === 'error') return 'Degraded';
	if (status === 'failed') return 'Failed';
	return '';
}

export function appTitle(name: string, status: string): string {
	const label = appStatusLabel(status);
	return label ? `${name}: ${label}` : name;
}

/** The header chip: app health, counted from the installed app statuses. */
export function healthChip(attentionCount: number): ChipView {
	if (attentionCount <= 0) return { label: 'All systems healthy', tone: 'ok' };
	if (attentionCount === 1) return { label: '1 app needs attention', tone: 'warn' };
	return { label: `${attentionCount} apps need attention`, tone: 'warn' };
}

/** The Server card's health pill, read from GET /api/health. */
export function serverBadge(reading: { phase: string; status?: string }): ChipView {
	if (reading.phase === 'ready' && reading.status === 'ok') {
		return { label: 'Running', tone: 'ok' };
	}
	if (reading.phase === 'idle' || reading.phase === 'loading') {
		return { label: 'Checking…', tone: 'neutral' };
	}
	return { label: 'Needs attention', tone: 'warn' };
}

export function greetingForHour(hour: number): string {
	if (hour < 12) return 'Good morning';
	if (hour < 18) return 'Good afternoon';
	return 'Good evening';
}

export function greetingLine(now: Date, username: string): string {
	const salutation = greetingForHour(now.getHours());
	const name = username.trim();
	return name ? `${salutation}, ${formatTitle(name)}` : salutation;
}

/** Host uptime in seconds, as the Server card prints it. */
export function formatUptime(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds <= 0) return '0m';
	const totalMinutes = Math.floor(seconds / 60);
	if (totalMinutes < 1) return '<1m';
	const days = Math.floor(totalMinutes / 1440);
	const hours = Math.floor((totalMinutes % 1440) / 60);
	const minutes = totalMinutes % 60;
	if (days > 0) return hours > 0 ? `${days}d ${hours}h` : `${days}d`;
	if (hours > 0) return minutes > 0 ? `${hours}h ${minutes}m` : `${hours}h`;
	return `${minutes}m`;
}

/** A timestamp as the Server card and Activity list print it. */
export function formatRelativeTime(iso: string | undefined, now: number): string {
	const at = iso ? Date.parse(iso) : Number.NaN;
	if (Number.isNaN(at)) return 'Not yet';
	const seconds = Math.max(0, Math.floor((now - at) / 1000));
	if (seconds < 60) return 'Just now';
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `${minutes} min ago`;
	const hours = Math.floor(minutes / 60);
	if (hours < 24) return `${hours} hr ago`;
	const days = Math.floor(hours / 24);
	if (days === 1) return 'Yesterday';
	return `${days} days ago`;
}

export function storageLabel(storage: Pick<StorageStats, 'used' | 'total'>): string {
	return `${formatBytes(storage.used)} of ${formatBytes(storage.total)}`;
}

function splitOnce(text: string, separator: string): [string, string] {
	const index = text.indexOf(separator);
	if (index === -1) return [text, ''];
	return [text.slice(0, index), text.slice(index + separator.length)];
}

function detailField(detail: string, key: string): string {
	const prefix = `${key}=`;
	const part = detail.split(' ').find((token) => token.startsWith(prefix));
	return part ? part.slice(prefix.length) : '';
}

const INTENT_COPY: Record<string, string> = {
	InstallApp: 'Install requested',
	UninstallApp: 'Removal requested',
	RenameApp: 'Rename requested',
	RevokeClientSessions: 'App sessions signed out',
	AddExternalApp: 'External app added',
	UpdateExternalApp: 'External app updated',
	RemoveExternalApp: 'External app removed'
};

function intentActivity(detail: string): ActivityCopy | null {
	if (detail === 'Reconcile') return null;
	const base = INTENT_COPY[detail];
	if (!base) return { text: `Request queued: ${detail}.`, tone: 'neutral' };
	return { text: `${base}.`, tone: 'ok' };
}

function mcpActivity(detail: string): ActivityCopy {
	const [tool, target] = splitOnce(detail, ' ');
	const on = target ? ` on ${target}` : '';
	return { text: `An agent called ${tool}${on}.`, tone: 'neutral' };
}

function terminalActivity(verb: string): (detail: string) => ActivityCopy {
	return (detail) => {
		const app = detailField(detail, 'app');
		const suffix = app ? ` for ${app}` : '';
		return { text: `Terminal session ${verb}${suffix}.`, tone: 'neutral' };
	};
}

function watchActivity(label: string): (detail: string) => ActivityCopy {
	return (detail) => {
		const [app, rest] = splitOnce(detail, ':');
		const text = rest ? `${app} ${label}: ${rest.trim()}.` : `${detail}.`;
		return { text, tone: 'warn' };
	};
}

const IGNORED_EVENTS: ReadonlySet<string> = new Set([
	'converge_start',
	'converge_step',
	'converge_complete',
	'drain_complete'
]);

const EVENT_COPY: Record<string, (detail: string) => ActivityCopy | null> = {
	intent_enqueued: intentActivity,
	mcp_tool: mcpActivity,
	terminal_start: terminalActivity('started'),
	terminal_end: terminalActivity('ended'),
	resync_cost_watch: watchActivity('resynced slowly'),
	resync_restart_watch: watchActivity('restarted repeatedly')
};

function describeActivity(event: string, detail: string): ActivityCopy | null {
	if (IGNORED_EVENTS.has(event)) return null;
	const handler = EVENT_COPY[event];
	if (handler) return handler(detail);
	const label = event.replaceAll('_', ' ');
	return { text: detail ? `${label}: ${detail}` : label, tone: 'neutral' };
}

function sortAt(time: string): number {
	const at = Date.parse(time);
	return Number.isNaN(at) ? 0 : at;
}

/**
 * Merge the status read's activity ring with the live event stream, drop
 * duplicates, and format the newest entries for the Activity card.
 */
export function activityRows(
	history: HomeActivityEntry[],
	live: HomeActivityEntry[],
	now: number,
	limit = 5
): ActivityRow[] {
	const seen = new Set<string>();
	const rows: (ActivityRow & { at: number })[] = [];
	for (const entry of [...history, ...live]) {
		const key = `${entry.time}|${entry.event}|${entry.detail}`;
		if (seen.has(key)) continue;
		seen.add(key);
		const copy = describeActivity(entry.event, entry.detail);
		if (!copy) continue;
		rows.push({
			key,
			text: copy.text,
			tone: copy.tone,
			time: formatRelativeTime(entry.time, now),
			at: sortAt(entry.time)
		});
	}
	rows.sort((a, b) => b.at - a.at);
	return rows.slice(0, limit).map(({ key, text, tone, time }) => ({ key, text, tone, time }));
}
