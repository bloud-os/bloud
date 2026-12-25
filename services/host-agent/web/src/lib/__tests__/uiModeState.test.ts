// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it, vi } from 'vitest';
import { applyUiMode, uiMode } from '../uiMode.svelte';
import { UI_MODE_STORAGE_KEY } from '../uiMode';

function withDocument() {
	const storage = new Map<string, string>();
	const root = { dataset: {} as Record<string, string> };
	vi.stubGlobal('document', { documentElement: root });
	vi.stubGlobal('window', {
		location: { search: '', href: 'http://localhost:8080/' },
		localStorage: {
			getItem: (key: string) => storage.get(key) ?? null,
			setItem: (key: string, value: string) => void storage.set(key, value)
		}
	});
	return { storage, root };
}

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('the experience switch', () => {
	it('starts on the next look when nothing was chosen', () => {
		expect(uiMode.current).toBe('next');
	});

	it('writes the choice to the document and to storage', () => {
		const { storage, root } = withDocument();
		uiMode.choose('classic');

		expect(uiMode.current).toBe('classic');
		expect(root.dataset.ui).toBe('classic');
		expect(storage.get(UI_MODE_STORAGE_KEY)).toBe('classic');
	});

	it('toggles between the two looks', () => {
		withDocument();
		uiMode.choose('classic');
		uiMode.toggle();
		expect(uiMode.current).toBe('next');

		uiMode.toggle();
		expect(uiMode.current).toBe('classic');
	});

	it('applies the mode to the root element', () => {
		const { root } = withDocument();
		applyUiMode('next');
		expect(root.dataset.ui).toBe('next');
	});
});
