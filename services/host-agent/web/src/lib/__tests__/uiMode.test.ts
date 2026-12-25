// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import {
	DEFAULT_UI_MODE,
	UI_MODE_QUERY_PARAM,
	UI_MODE_STORAGE_KEY,
	extractUiModeFlag,
	parseStoredUiMode,
	readStoredUiMode,
	resolveUiMode,
	screenUiMode,
	toggleUiMode,
	uiModeToggleLabel,
	writeStoredUiMode
} from '../uiMode';

const SRC = new URL('../..', import.meta.url).pathname;

function fakeStorage(initial: Record<string, string> = {}) {
	const map = new Map(Object.entries(initial));
	return {
		map,
		getItem: (key: string) => map.get(key) ?? null,
		setItem: (key: string, value: string) => void map.set(key, value)
	};
}

const throwingStorage = {
	getItem(): string | null {
		throw new Error('storage is blocked');
	},
	setItem(): void {
		throw new Error('storage is blocked');
	}
};

describe('resolveUiMode', () => {
	it('defaults to next when nothing was chosen', () => {
		expect(resolveUiMode(null, null)).toBe('next');
	});

	it('uses a stored choice when the URL has no flag', () => {
		expect(resolveUiMode(null, 'next')).toBe('next');
		expect(resolveUiMode(null, 'classic')).toBe('classic');
	});

	it('lets the URL flag outrank the stored choice', () => {
		expect(resolveUiMode('classic', 'next')).toBe('classic');
		expect(resolveUiMode('next', 'classic')).toBe('next');
	});
});

describe('parseStoredUiMode', () => {
	it.each(['classic', 'next'])('accepts %s', (value) => {
		expect(parseStoredUiMode(value)).toBe(value);
	});

	it.each(['auto', 'NEXT', '', 'system', null, undefined, 7, { mode: 'next' }])(
		'treats %s as no choice',
		(value) => {
			expect(parseStoredUiMode(value)).toBeNull();
		}
	);
});

describe('toggleUiMode and label', () => {
	it('switches both ways', () => {
		expect(toggleUiMode('classic')).toBe('next');
		expect(toggleUiMode('next')).toBe('classic');
	});

	it('names the look the control offers', () => {
		expect(uiModeToggleLabel('classic')).toBe('Try the new look');
		expect(uiModeToggleLabel('next')).toBe('Back to classic');
	});
});

describe('readStoredUiMode and writeStoredUiMode', () => {
	it('reads the choice back from storage', () => {
		expect(readStoredUiMode(fakeStorage({ [UI_MODE_STORAGE_KEY]: 'next' }))).toBe('next');
	});

	it('ignores a value it cannot act on', () => {
		expect(readStoredUiMode(fakeStorage({ [UI_MODE_STORAGE_KEY]: 'future' }))).toBeNull();
	});

	it('treats a storage that throws as empty', () => {
		expect(readStoredUiMode(throwingStorage)).toBeNull();
		expect(readStoredUiMode(null)).toBeNull();
	});

	it('stores under the one key and ignores a refusal', () => {
		const storage = fakeStorage();
		writeStoredUiMode(storage, 'next');
		expect(storage.map.get(UI_MODE_STORAGE_KEY)).toBe('next');
		expect(() => writeStoredUiMode(throwingStorage, 'next')).not.toThrow();
	});
});

describe('extractUiModeFlag', () => {
	it('reads a valid flag and removes it from the address', () => {
		const result = extractUiModeFlag({
			pathname: '/settings',
			search: `?${UI_MODE_QUERY_PARAM}=next`,
			hash: '#ai'
		});
		expect(result.flag).toBe('next');
		expect(result.url).toBe('/settings#ai');
	});

	it('keeps the other query parameters in place', () => {
		const result = extractUiModeFlag({
			pathname: '/catalog',
			search: `?q=arr&${UI_MODE_QUERY_PARAM}=classic`,
			hash: ''
		});
		expect(result.flag).toBe('classic');
		expect(result.url).toBe('/catalog?q=arr');
	});

	it('leaves an absent or unknown flag alone', () => {
		expect(extractUiModeFlag({ pathname: '/', search: '', hash: '' })).toEqual({
			flag: null,
			url: '/'
		});
		expect(extractUiModeFlag({ pathname: '/', search: '?ui=future', hash: '' })).toEqual({
			flag: null,
			url: '/?ui=future'
		});
	});
});

describe('screenUiMode', () => {
	it('keeps every screen classic when the experience is classic', () => {
		expect(screenUiMode('home', 'classic', new Set(['home']))).toBe('classic');
	});

	it('lets one migrated screen use next while the rest stay classic', () => {
		const migrated = new Set(['home']);
		expect(screenUiMode('home', 'next', migrated)).toBe('next');
		expect(screenUiMode('settings', 'next', migrated)).toBe('classic');
	});

	it('defaults to classic until a screen migrates', () => {
		expect(screenUiMode('unmigrated', 'next')).toBe('classic');
	});

	it('lets the current screens opt into the next shell', () => {
		for (const key of ['home', 'catalog', 'chat', 'settings', 'advanced', 'terminal', 'logs']) {
			expect(screenUiMode(key, 'next')).toBe('next');
		}
	});

	it('keeps the classic developer graph classic-only', () => {
		expect(screenUiMode('developer', 'next')).toBe('classic');
	});
});

describe('the classic sidebar look switch', () => {
	const sidebar = readFileSync(join(SRC, 'lib/components/Sidebar.svelte'), 'utf8');

	it('hides the switch on a screen that cannot render the next look', () => {
		expect(sidebar).toContain("screenUiMode(screenKey, 'next') === 'next'");
		expect(sidebar).toMatch(/\{#if nextCapable\}[\s\S]*?ui-mode-btn[\s\S]*?\{\/if\}/);
	});
});

describe('the pre-paint script in app.html', () => {
	const html = readFileSync(join(SRC, 'app.html'), 'utf8');
	const scripts = [...html.matchAll(/<script>([\s\S]*?)<\/script>/g)].map((m) => m[1]);
	const script = scripts.find((s) => s.includes(UI_MODE_STORAGE_KEY)) ?? '';

	it('reads the same storage key and query flag the module uses', () => {
		expect(script).toContain(`'${UI_MODE_STORAGE_KEY}'`);
		expect(script).toContain(`'${UI_MODE_QUERY_PARAM}'`);
	});

	it('accepts only the two modes it knows, defaulting to the module default', () => {
		expect(script).toContain("'classic'");
		expect(script).toContain("'next'");
		expect(script).toContain(`if (mode === null) mode = '${DEFAULT_UI_MODE}';`);
	});

	it('removes the flag from the address bar and persists the choice', () => {
		expect(script).toContain('searchParams.delete');
		expect(script).toContain('replaceState');
		expect(script).toContain('localStorage.setItem');
	});

	it('writes the attribute the module reads on first render', () => {
		expect(script).toContain('data-ui');
		expect(script).toContain('setAttribute');
	});
});
