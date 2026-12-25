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
