// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The experience choice, bound to the document and to the control that changes it.
 *
 * The decision itself lives in `uiMode.ts`. This file only reads the browser
 * state, writes the root attribute, and remembers a manual choice.
 */

import {
	extractUiModeFlag,
	isUiMode,
	readStoredUiMode,
	resolveUiMode,
	toggleUiMode,
	writeStoredUiMode,
	type UiMode,
	type UiModeStorage
} from './uiMode';

function browserStorage(): UiModeStorage | null {
	try {
		return typeof window === 'undefined' ? null : window.localStorage;
	} catch {
		return null;
	}
}

function urlMode(): UiMode | null {
	if (typeof window === 'undefined') return null;
	return extractUiModeFlag(window.location).flag;
}

function initialMode(): UiMode {
	if (typeof document !== 'undefined' && isUiMode(document.documentElement.dataset.ui)) {
		return document.documentElement.dataset.ui;
	}
	return resolveUiMode(urlMode(), readStoredUiMode(browserStorage()));
}

let current = $state<UiMode>(initialMode());

export function applyUiMode(mode: UiMode): void {
	if (typeof document === 'undefined') return;
	document.documentElement.dataset.ui = mode;
}

export const uiMode = {
	get current(): UiMode {
		return current;
	},
	choose(next: UiMode): void {
		current = next;
		writeStoredUiMode(browserStorage(), next);
		applyUiMode(next);
	},
	toggle(): void {
		uiMode.choose(toggleUiMode(current));
	}
};
