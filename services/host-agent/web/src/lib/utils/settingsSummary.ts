// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The one-line summaries on the Settings landing rows.
 *
 * The page passes the loaded values; these functions state what a row shows
 * before the read answers and when the browser has no zone.
 */

export function hostAddressSummary(url: string | null): string {
	return url || 'Your Bloud address';
}

export function timeZoneSummary(browserZone: string, savedZone: string | null): string {
	if (browserZone) return `Browser: ${browserZone}`;
	return savedZone || 'Instance time zone';
}

export function accountsSummary(users: { is_admin: boolean }[]): string {
	if (users.length === 0) return 'Accounts and roles';
	const admins = users.filter((user) => user.is_admin).length;
	const accounts = `${users.length} account${users.length === 1 ? '' : 's'}`;
	if (admins === 0) return accounts;
	return `${accounts} · ${admins === 1 ? 'admin' : `${admins} admins`}`;
}

export function aiEndpointsSummary(endpoints: unknown[]): string {
	if (endpoints.length === 0) return 'Not configured';
	return `${endpoints.length} endpoint${endpoints.length === 1 ? '' : 's'} configured`;
}
