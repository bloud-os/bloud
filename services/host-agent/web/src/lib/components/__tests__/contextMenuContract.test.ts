// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

/**
 * The keyboard contract for the tile context menus, checked against the
 * source rather than a rendered DOM, in the same style as
 * `modalContract.test.ts`: a menu that forgets its semantics looks identical
 * in review, and the missing roles only show up for a screen-reader user or
 * a keyboard-only visitor. The suite has no DOM, so the contract is asserted
 * on the source text the template literally writes.
 */

const SRC = new URL('../../..', import.meta.url).pathname;

const REQUIRED = [
	'role="menuitem"',
	'role="separator"',
	'aria-label',
	'onkeydown={handleKeydown}',
	"event.key === 'Escape'",
	"event.key !== 'ArrowDown'",
	'.context-item',
	'focus()'
] as const;

for (const name of ['AppContextMenu.svelte', 'ExternalAppContextMenu.svelte']) {
	describe(name, () => {
		const source = readFileSync(join(SRC, 'lib/components', name), 'utf8');

		it.each(REQUIRED)('exposes %s', (needle) => {
			expect(source, `${name} must contain ${needle}`).toContain(needle);
		});
	});
}
