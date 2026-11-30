// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { overlaps, restorationsForFreeDrop } from '../gridDrop';
import type { GridNodeState } from '../gridDiff';

const tile = (id: string, x: number, y: number, w = 1, h = 1): GridNodeState => ({ id, x, y, w, h });

describe('overlaps', () => {
	it('is false for tiles side by side', () => {
		expect(overlaps(tile('a', 0, 0), tile('b', 1, 0))).toBe(false);
	});

	it('is true for a tile inside another', () => {
		expect(overlaps(tile('a', 0, 0, 2, 2), tile('b', 1, 1))).toBe(true);
	});

	it('is false when only the edges touch', () => {
		expect(overlaps(tile('a', 0, 0), tile('b', 0, 1))).toBe(false);
	});
});

describe('restorationsForFreeDrop', () => {
	// A row of four, and the widget block under it: the layout a person builds.
	const start = [tile('a', 0, 0), tile('b', 1, 0), tile('c', 2, 0), tile('d', 0, 1, 2, 2)];

	it('puts back every tile the pointer crossed on the way to a free cell', () => {
		const dropped = tile('a', 4, 0);
		const restored = restorationsForFreeDrop(start, dropped);

		expect([...restored.entries()]).toEqual([
			['b', { x: 1, y: 0 }],
			['c', { x: 2, y: 0 }],
			['d', { x: 0, y: 1 }],
		]);
		expect(restored.has('a')).toBe(false);
	});

	it('leaves the collision alone when the drop lands on a held cell', () => {
		// `a` was let go on `c`: one of them has to give way, and the engine
		// already decided which. Restoring anything here would undo a real move.
		expect(restorationsForFreeDrop(start, tile('a', 2, 0)).size).toBe(0);
	});

	it('leaves the collision alone when the drop lands on the widget block', () => {
		expect(restorationsForFreeDrop(start, tile('a', 0, 1)).size).toBe(0);
	});

	it('leaves the drop alone when it landed where it started', () => {
		// `a` at 0,0 overlaps nothing, so every other tile is restored to the
		// place it already holds. The caller skips the no-op writes.
		expect(restorationsForFreeDrop(start, tile('a', 0, 0)).size).toBe(3);
	});

	it('answers nothing for a one-tile grid', () => {
		expect(restorationsForFreeDrop([tile('a', 0, 0)], tile('a', 3, 0)).size).toBe(0);
	});
});
