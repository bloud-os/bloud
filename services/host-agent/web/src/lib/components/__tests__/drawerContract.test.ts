// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

/**
 * The mobile navigation drawer's keyboard contract, checked against the
 * source, in the style of modalContract.test.ts.
 *
 * The drawer is a disclosure, not a dialog: it takes focus when it opens,
 * Escape gives it back, and a closed drawer must leave no focus stops. The
 * e2e spec (e2e/tests/mobile-nav.spec.ts) drives the same three facts in a
 * real browser; this contract keeps the component from quietly losing them,
 * because the web suite has no DOM and cannot render the drawer.
 */

const sidebar = readFileSync(
	new URL('../Sidebar.svelte', import.meta.url).pathname,
	'utf8',
);
const layout = readFileSync(new URL('../../../routes/+layout.svelte', import.meta.url).pathname, 'utf8');

describe('the mobile drawer takes and returns focus', () => {
	it('Sidebar focuses the close button when the drawer opens', () => {
		expect(sidebar).toMatch(/closeBtnEl\?\.focus\(\)/);
		expect(sidebar).toMatch(/bind:this=\{closeBtnEl\}/);
	});

	it('the closed drawer is hidden from the tab order', () => {
		expect(sidebar).toMatch(/visibility: hidden;/);
		expect(sidebar).toMatch(/\.sidebar\.open[\s\S]*visibility: visible;/);
	});

	it('the layout closes the drawer on Escape', () => {
		expect(layout).toMatch(/addEventListener\('keydown'/);
		expect(layout).toMatch(/event\.key === 'Escape'/);
	});

	it('the layout returns focus to the trigger when the drawer closes', () => {
		expect(layout).toMatch(/menuBtnEl\?\.focus\(\)/);
		expect(layout).toMatch(/bind:this=\{menuBtnEl\}/);
	});
});
