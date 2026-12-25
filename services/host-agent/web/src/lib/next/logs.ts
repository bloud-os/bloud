// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure rules for the next-look logs page.
 *
 * The page reads per-app log lines from the store and merges them for All apps.
 * Filtering, highlighting, line tone, and visible text live here so the markup
 * carries no parsing rules of its own.
 */
import type { appLogLine } from '$lib/clients/generated/types';
import type { App } from '$lib/types';

export const ALL_APPS = 'all';

export interface LogAppChoice {
	id: string;
	label: string;
}

/** Installed apps that can appear in the logs selector, in store order. */
export function logAppChoices(
	apps: Array<Pick<App, 'catalog_id' | 'display_name' | 'is_system' | 'status'>>
): LogAppChoice[] {
	return apps
		.filter((app) => !app.is_system && app.status !== 'uninstalling')
		.map((app) => ({
			id: app.catalog_id,
			label: app.display_name || app.catalog_id
		}));
}

/** The app query parameter, or All apps when it names no installed app. */
export function selectedLogApp(
	requested: string | null | undefined,
	choices: Array<Pick<LogAppChoice, 'id'>>
): string {
	const value = requested?.trim() ?? '';
	if (!value || value === ALL_APPS) return ALL_APPS;
	return choices.some((choice) => choice.id === value) ? value : ALL_APPS;
}

function timestampOf(line: appLogLine): number {
	const at = Date.parse(line.ts);
	return Number.isNaN(at) ? 0 : at;
}

const ANSI_ESCAPE = /\u001b(?:\[[0-?]*[ -/]*[@-~]|\][^\u0007]*(?:\u0007|\u001b\\)|[@-_])/g;

/** Remove terminal colour and control escapes so a raw log line reads as text. */
export function cleanLogLine(text: string): string {
	return text.replace(ANSI_ESCAPE, '').replace(/\r$/, '');
}

/**
 * Merge per-app results into one timeline, oldest first so the newest line sits
 * at the bottom. Equal timestamps keep their input order, which keeps each
 * app's source order when the endpoint falls back to the read time.
 */
export function mergeLogLines(groups: appLogLine[][]): appLogLine[] {
	const indexed = groups.flatMap((group) => group).map((line, index) => ({ line, index }));
	indexed.sort((a, b) => timestampOf(a.line) - timestampOf(b.line) || a.index - b.index);
	return indexed.map((entry) => ({ ...entry.line, line: cleanLogLine(entry.line.line) }));
}

/** Keep the lines whose raw text contains the trimmed query, ignoring case. */
export function filterLogLines(lines: appLogLine[], query: string): appLogLine[] {
	const needle = query.trim().toLowerCase();
	if (!needle) return lines;
	return lines.filter((line) => line.line.toLowerCase().includes(needle));
}

export interface HighlightSegment {
	text: string;
	hit: boolean;
}

/** Split one raw line into plain and matching segments, without changing its text. */
export function highlightSegments(text: string, query: string): HighlightSegment[] {
	const needle = query.trim().toLowerCase();
	if (!needle) return [{ text, hit: false }];

	const lower = text.toLowerCase();
	const segments: HighlightSegment[] = [];
	let from = 0;
	let index = lower.indexOf(needle);
	while (index !== -1) {
		if (index > from) segments.push({ text: text.slice(from, index), hit: false });
		segments.push({ text: text.slice(index, index + needle.length), hit: true });
		from = index + needle.length;
		index = lower.indexOf(needle, from);
	}
	if (from < text.length) segments.push({ text: text.slice(from), hit: false });
	return segments.length > 0 ? segments : [{ text: '', hit: false }];
}

/** The visible lines as plain text, one raw line per row. */
export function visibleLogText(lines: appLogLine[]): string {
	return lines.map((line) => line.line).join('\n');
}

export type LogLineTone = 'error' | 'warn' | 'normal';

const ERROR_TOKEN = /\b(?:error|err|fatal|critical|panic|exception|traceback)/i;
const ERROR_BRACKET = /\[\s*E\s*\]/;
const WARN_TOKEN = /\b(?:warn|warning|wrn)/i;
const WARN_BRACKET = /\[\s*W\s*\]/;

/** Classify a raw log line from its text, since the endpoint has no level field. */
export function classifyLogLine(line: string): LogLineTone {
	if (ERROR_TOKEN.test(line) || ERROR_BRACKET.test(line)) return 'error';
	if (WARN_TOKEN.test(line) || WARN_BRACKET.test(line)) return 'warn';
	return 'normal';
}
