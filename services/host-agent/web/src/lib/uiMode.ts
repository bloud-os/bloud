// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The experience switch, with no DOM in it.
 *
 * A URL flag outranks the stored choice, the stored choice outranks the default,
 * and the default is the next look. `?ui=classic` keeps the classic shell
 * reachable for one release. The inline script in app.html makes the same
 * decision before the first paint; this module repeats it for the toggle and for
 * tests that keep the two copies from drifting.
 */

export type UiMode = 'classic' | 'next';

export const UI_MODE_STORAGE_KEY = 'bloud-ui-mode';
export const UI_MODE_QUERY_PARAM = 'ui';
export const DEFAULT_UI_MODE: UiMode = 'next';

export function isUiMode(value: unknown): value is UiMode {
	return value === 'classic' || value === 'next';
}

export function parseStoredUiMode(raw: unknown): UiMode | null {
	return isUiMode(raw) ? raw : null;
}

export function resolveUiMode(flag: UiMode | null, stored: UiMode | null): UiMode {
	return flag ?? stored ?? DEFAULT_UI_MODE;
}

export function toggleUiMode(current: UiMode): UiMode {
	return current === 'next' ? 'classic' : 'next';
}

export function uiModeToggleLabel(current: UiMode): string {
	return current === 'next' ? 'Back to classic' : 'Try the new look';
}

export interface UiModeStorage {
	getItem(key: string): string | null;
	setItem(key: string, value: string): void;
}

export function readStoredUiMode(storage: UiModeStorage | null | undefined): UiMode | null {
	if (!storage) return null;
	try {
		return parseStoredUiMode(storage.getItem(UI_MODE_STORAGE_KEY));
	} catch {
		return null;
	}
}

export function writeStoredUiMode(storage: UiModeStorage | null | undefined, mode: UiMode): void {
	if (!storage) return;
	try {
		storage.setItem(UI_MODE_STORAGE_KEY, mode);
	} catch {
		// Nothing to report: the mode still applies for this visit.
	}
}

export interface UiModeLocation {
	pathname: string;
	search: string;
	hash?: string;
}

export interface UiModeUrlResult {
	flag: UiMode | null;
	url: string;
}

export function extractUiModeFlag(location: UiModeLocation): UiModeUrlResult {
	const params = new URLSearchParams(location.search);
	const raw = params.get(UI_MODE_QUERY_PARAM);
	const flag = isUiMode(raw) ? raw : null;
	const hash = location.hash ?? '';
	if (!flag) {
		return { flag: null, url: `${location.pathname}${location.search}${hash}` };
	}
	params.delete(UI_MODE_QUERY_PARAM);
	const query = params.toString();
	return { flag, url: `${location.pathname}${query ? `?${query}` : ''}${hash}` };
}

// Screens that use the next look when the experience is next. A screen that is
// not listed stays classic, so one screen can migrate without changing the rest.
const NEXT_SCREENS: ReadonlySet<string> = new Set([
	'home',
	'catalog',
	'chat',
	'settings',
	'advanced',
	'terminal',
	'logs'
]);

export function screenUiMode(
	screenKey: string,
	mode: UiMode,
	nextScreens: ReadonlySet<string> = NEXT_SCREENS
): UiMode {
	if (mode !== 'next') return 'classic';
	return nextScreens.has(screenKey) ? 'next' : 'classic';
}
