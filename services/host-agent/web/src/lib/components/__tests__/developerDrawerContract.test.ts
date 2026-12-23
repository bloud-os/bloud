// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

/**
 * The developer page's two layout and keyboard contracts, checked against the
 * source, in the style of drawerContract.test.ts.
 *
 * The canvas clears the fixed mobile bar the way the chat route does, and the
 * terminal drawer keeps the same keyboard contract the navigation drawer has:
 * focus moves in when it opens, Escape closes it, and the focus goes back to
 * the trigger. The web suite has no DOM and cannot render the route; the
 * harness probe (the mobile geometry and the Escape behaviour) drives the
 * same facts in a real browser.
 */

const page = readFileSync(
	new URL('../../../routes/developer/+page.svelte', import.meta.url).pathname,
	'utf8',
);

describe('the developer canvas clears the mobile bar', () => {
	it('the container fills the viewport and the media query subtracts the bar', () => {
		expect(page).toMatch(/\.graph-container \{\s*height: 100dvh;/);
		expect(page).toMatch(/@media \(max-width: 768px\) \{[\s\S]*height: calc\(100dvh - 56px\);/);
	});
});

describe('the terminal drawer keeps the navigation drawer keyboard contract', () => {
	it('the drawer takes focus when it opens', () => {
		expect(page).toMatch(/tabindex="-1" bind:this=\{drawerEl\}/);
		expect(page).toMatch(/drawerEl\?\.focus\(\)/);
	});

	it('the page closes the drawer on Escape', () => {
		expect(page).toMatch(/addEventListener\('keydown'/);
		expect(page).toMatch(/event\.key !== 'Escape'/);
	});

	it('the page returns focus to the trigger when the drawer closes', () => {
		expect(page).toMatch(/toggleEl\?\.focus\(\)/);
		expect(page).toMatch(/bind:this=\{toggleEl\}/);
	});
});