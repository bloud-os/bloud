// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The real-link contract for #125, checked against the source in the same style
 * as `contextMenuContract.test.ts`: a tile that calls `window.open` looks
 * identical to a link until a visitor middle-clicks it or tries to copy its
 * address, and neither shows up in a render without a pointer. The contract is
 * asserted on the template text the components literally write.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, 'lib/components', path), 'utf8');

describe('TileShell renders a real link when it has an href', () => {
	const source = read('TileShell.svelte');

	it('branches on the href prop', () => {
		expect(source).toContain('{#if href}');
		expect(source).toContain('{:else}');
	});

	it('writes an anchor with the href, a new-tab target, and a referrer guard', () => {
		expect(source).toMatch(/<a[\s\S]*?href=\{href\}[\s\S]*?target="_blank"[\s\S]*?rel="noopener noreferrer"/);
	});

	it('keeps the div and the custom handlers for the tiles without a link', () => {
		expect(source).toMatch(/role="button"[\s\S]*?onclick=\{onactivate\}[\s\S]*?onkeydown=\{onactivate\}/);
	});
});

describe('AppTile hands the app URL to TileShell', () => {
	const source = read('AppTile.svelte');

	it('derives the href from getAppUrl', () => {
		expect(source).toMatch(/import\s+\{\s*getAppUrl\s*\}\s+from\s+['"]\$lib\/utils\/appUrl['"]/);
		expect(source).toMatch(/getAppUrl\(app\.catalog_id\)/);
	});

	it('drops the link for the states that open the install view instead', () => {
		expect(source).toMatch(/href = \$derived\(browser && isLaunchable\(app\)/);
	});

	it('passes the href into TileShell', () => {
		expect(source).toMatch(/<TileShell[^>]*\{href\}/);
	});
});

describe('a launchable app is never opened through window.open', () => {
	const source = read('HomeView.svelte');

	it('keeps only the install-view branch in handleAppClick', () => {
		expect(source).not.toContain('window.open');
		expect(source).toMatch(/handleAppClick[\s\S]*?opensProgressInsteadOfLaunching\(app\)[\s\S]*?installModalApp = app/);
	});
});

describe('LauncherTile gets the same fix where it is trivial', () => {
	const source = read('LauncherTile.svelte');

	it('passes the launcher URL into TileShell as the href', () => {
		expect(source).toMatch(/href = \$derived\(url \|\| undefined\)/);
		expect(source).toMatch(/<TileShell[^>]*\{href\}/);
	});
});