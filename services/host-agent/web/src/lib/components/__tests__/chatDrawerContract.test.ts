// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

/**
 * The chat conversations drawer's keyboard contract, checked against the
 * source, in the style of drawerContract.test.ts.
 *
 * The drawer is the same shape as the mobile navigation drawer: a closed
 * drawer leaves no focus stops, opening moves focus into it, Escape closes
 * it, and closing gives focus back to the toggle that opened it. The e2e
 * spec (e2e/tests/chat.spec.ts) drives the same facts in a real browser;
 * this contract keeps the components from quietly losing them.
 */

const sessions = readFileSync(
	new URL('../ChatSessions.svelte', import.meta.url).pathname,
	'utf8'
);
const page = readFileSync(
	new URL('../../../routes/chat/[[sessionId]]/+page.svelte', import.meta.url).pathname,
	'utf8'
);

describe('the chat conversations drawer owns the keyboard', () => {
	it('the closed drawer is hidden from the tab order', () => {
		expect(sessions).toMatch(/visibility: hidden;/);
		expect(sessions).toMatch(/\.sessions\.open[\s\S]*visibility: visible;/);
	});

	it('the drawer focuses its first control when it opens', () => {
		expect(sessions).toMatch(/newChatEl\?\.focus\(\)/);
		expect(sessions).toMatch(/bind:this=\{newChatEl\}/);
	});

	it('the chat page closes the drawer on Escape', () => {
		expect(page).toMatch(/addEventListener\('keydown'/);
		expect(page).toMatch(/key === 'Escape'/);
	});

	it('the chat page returns focus to the toggle when the drawer closes', () => {
		expect(page).toMatch(/toggleEl\?\.focus\(\)/);
		expect(page).toMatch(/bind:this=\{toggleEl\}/);
	});
});