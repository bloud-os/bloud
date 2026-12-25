// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Display formatting shared by the dashboard widgets.
 *
 * Kept free of DOM and framework concerns so the boundary cases (unit
 * rollover, out-of-range percentages) are unit-testable.
 */

/** Capitalize the first letter of a catalog id for display. */
export function formatAppName(name: string): string {
	return name.charAt(0).toUpperCase() + name.slice(1);
}

/** Binary size units, in ascending order. */
const SIZE_UNITS = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'] as const;

/**
 * Format a byte count for display: whole bytes below 1 KiB, one decimal place
 * above it so sizes read consistently ("900 B", "1.0 KB", "13.5 GB").
 */
export function formatBytes(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes <= 0) return '0 B';

	const exponent = Math.min(
		Math.floor(Math.log(bytes) / Math.log(1024)),
		SIZE_UNITS.length - 1
	);
	const value = bytes / 1024 ** exponent;

	return `${value.toFixed(exponent === 0 ? 0 : 1)} ${SIZE_UNITS[exponent]}`;
}

/**
 * Clamp a percentage into 0-100. Values are written straight into CSS widths,
 * so an out-of-range or missing reading must not break the layout.
 */
export function clampPercent(value: number): number {
	if (!Number.isFinite(value)) return 0;
	return Math.min(100, Math.max(0, value));
}

/** Format a 0-100 reading as a whole-number percentage label. */
export function formatPercent(value: number): string {
	return `${Math.round(clampPercent(value))}%`;
}

/**
 * The catalog's download estimate: `~1.1 GB`, `~350 MB`, or empty when the app
 * declares nothing. The tilde is the point: the figure is an estimate of image
 * bytes, not a reservation. Both the card and the detail modal say it this way,
 * so the number a person compares between the two is one number.
 */
export function formatSizeMB(mb?: number): string {
	if (!mb || mb <= 0) return '';
	if (mb >= 1024) return `~${(mb / 1024).toFixed(1)} GB`;
	return `~${mb} MB`;
}

/** Format host uptime in seconds as the compact "3d 4h" the Server card shows. */
export function formatUptime(seconds: number): string {
	if (!Number.isFinite(seconds) || seconds < 0) return 'Unavailable';
	const total = Math.floor(seconds);
	const days = Math.floor(total / 86400);
	const hours = Math.floor((total % 86400) / 3600);
	const minutes = Math.floor((total % 3600) / 60);
	if (days > 0) return `${days}d ${hours}h`;
	if (hours > 0) return `${hours}h ${minutes}m`;
	return `${minutes}m`;
}

/** Format an ISO timestamp as the Home activity and Server card time word. */
export function formatRelativeTime(iso: string | undefined, now: number): string {
	const at = Date.parse(iso ?? '');
	if (Number.isNaN(at)) return 'Never';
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

/** Greeting for the current hour, naming the signed-in person when it is known. */
export function formatGreeting(hour: number, username?: string): string {
	const hourOfDay = ((Math.floor(hour) % 24) + 24) % 24;
	const part = hourOfDay < 12 ? 'morning' : hourOfDay < 18 ? 'afternoon' : 'evening';
	const name = username?.trim();
	return name ? `Good ${part}, ${name}` : `Good ${part}`;
}

/** Turn one orchestrator activity event into a short readable line. */
export function formatActivity(event: string, detail = ''): string {
	const trimmed = detail.trim();
	if (event === 'intent_enqueued') {
		if (/uninstall/i.test(trimmed)) return 'Removal requested';
		if (/install/i.test(trimmed)) return 'Install requested';
		if (/reconcile/i.test(trimmed)) return 'Check requested';
	}
	const labels: Record<string, string> = {
		converge_start: 'Check started',
		converge_complete: 'Check finished',
		converge_step: 'Check step',
		drain_complete: 'Queued work finished',
		resync_restart_watch: 'An app restarted during a check',
		resync_cost_watch: 'A check took longer than expected'
	};
	const label = labels[event] ?? event.replaceAll('_', ' ').trim();
	const base = label || 'Activity';
	return trimmed ? `${base}: ${trimmed}` : base;
}
