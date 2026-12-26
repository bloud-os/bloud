// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';

/**
 * The developer page's layout, reachability, and keyboard contracts, checked
 * against the source, in the style of drawerContract.test.ts.
 *
 * The canvas clears the NextShell top bar and the mobile tab bar, the route
 * has an admin link in the account menu, and the terminal drawer keeps the
 * same keyboard contract the navigation drawer has: focus moves in when it
 * opens, Escape closes it, and the focus goes back to the trigger. The web
 * suite has no DOM and cannot render the route; the harness probe drives the
 * same facts in a real browser.
 */

const page = readFileSync(
	new URL('../../../routes/developer/+page.svelte', import.meta.url).pathname,
	'utf8',
);
const shell = readFileSync(
	new URL('../../components/NextShell.svelte', import.meta.url).pathname,
	'utf8',
);

describe('the developer canvas clears the NextShell chrome', () => {
	it('the container subtracts the top bar and the mobile tab bar at the shell breakpoint', () => {
		expect(page).toMatch(/\.graph-container \{\s*height: calc\(100dvh - 64px\);/);
		expect(page).toMatch(
			/@media \(max-width: 900px\) \{[\s\S]*height: calc\(100dvh - 56px - 84px\);/
		);
	});
});

describe('the developer route is reachable from the shell', () => {
	it('the admin account menu links to the developer graph', () => {
		expect(shell).toContain('href={resolve(\'/developer\')}');
		expect(shell).toContain('/>Developer');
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