// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The visible actions contract for #94.
 *
 * External app records (launchers and remote installs of catalog apps) could
 * only be configured or removed through `oncontextmenu`, which needs a
 * right-click: no visible affordance and no touch path. The tile now carries
 * the same `more-vertical` control AppTile has, and that control routes into
 * the same callback the right-click uses, so the menu is one menu for both
 * paths. The contract is asserted against the source, the way the loading
 * contract is.
 */

const SRC = new URL('../../..', import.meta.url).pathname;
const read = (path: string) => readFileSync(join(SRC, path), 'utf8');

const tile = read('lib/components/LauncherTile.svelte');

describe('a launcher tile has a visible actions control', () => {
	it('imports IconButton', () => {
		expect(tile).toMatch(/import\s+IconButton\s+from\s+['"]\$lib\/components\/IconButton\.svelte['"]/);
	});

	it('passes a menu snippet to TileShell', () => {
		expect(tile).toContain('{#snippet menu()}');
		expect(tile).toContain('</TileShell>');
	});

	it('draws the more-vertical control with the app name in its title', () => {
		expect(tile).toContain('icon="more-vertical"');
		expect(tile).toMatch(/title="\{displayName\}\s*actions"/);
	});

	it('routes the click into the context-menu callback and stops it there', () => {
		// The click must not reach the tile activation: clicking the control opens
		// the menu, it does not open the launcher URL.
		expect(tile).toMatch(/function\s+openMenu\([\s\S]*?event\.stopPropagation\(\)[\s\S]*?onContextMenu\?\.\(event,\s*itemId\)/);
		expect(tile).toMatch(/<IconButton[\s\S]*?onclick=\{openMenu\}/);
	});

	it('keeps the right-click path', () => {
		expect(tile).toContain('oncontextmenu={handleContextMenu}');
		expect(tile).toMatch(/function\s+handleContextMenu\([\s\S]*?onContextMenu\?\.\(event,\s*itemId\)/);
	});
});