// SPDX-License-Identifier: AGPL-3.0-only
import { describe, it, expect } from 'vitest';
import {
	appBlockBottom,
	fitToColumns,
	firstFreeSlot,
	isReplayingStoredLayout,
	persistableLayout,
	placementFor,
	previewElements
} from '../gridPlacement';
import { diffGrid, type GridNodeState } from '../gridDiff';
import type { GridElement } from '$lib/types';

/** Build a placed item from `x,y,w,h` shorthand. */
function at(id: string, x: number, y: number, w: number, h: number): GridNodeState {
	return { id, x, y, w, h };
}

describe('firstFreeSlot', () => {
	it('uses the first cell of an empty grid', () => {
		expect(firstFreeSlot([], 1, 1, 0, 6)).toEqual({ x: 0, y: 0 });
	});

	it('starts scanning at fromY', () => {
		expect(firstFreeSlot([], 2, 2, 4, 6)).toEqual({ x: 0, y: 4 });
	});

	it('skips past a cell that is already taken', () => {
		expect(firstFreeSlot([at('a', 0, 0, 1, 1)], 1, 1, 0, 6)).toEqual({ x: 1, y: 0 });
	});

	it('wraps to the next row when the current one is full', () => {
		const full = [0, 1, 2, 3, 4, 5].map((x) => at(`a${x}`, x, 0, 1, 1));
		expect(firstFreeSlot(full, 1, 1, 0, 6)).toEqual({ x: 0, y: 1 });
	});

	it('wraps an item that does not fit in the remaining columns', () => {
		expect(firstFreeSlot([at('a', 0, 0, 4, 1)], 4, 2, 0, 6)).toEqual({ x: 0, y: 1 });
	});

	it('honors the height of items it is placing beside', () => {
		expect(firstFreeSlot([at('a', 0, 0, 1, 2)], 1, 2, 0, 6)).toEqual({ x: 1, y: 0 });
	});

	it('ignores items that start below fromY', () => {
		expect(firstFreeSlot([at('a', 0, 5, 6, 1)], 2, 2, 0, 6)).toEqual({ x: 0, y: 0 });
	});

	it('finds a gap left in an upper row rather than starting a new one', () => {
		const occupied = [at('a', 0, 0, 2, 1), at('b', 4, 0, 2, 1)];
		expect(firstFreeSlot(occupied, 2, 1, 0, 6)).toEqual({ x: 2, y: 0 });
	});

	it('falls to the row below the lowest item when every upper row is full', () => {
		const full = [0, 1, 2, 3, 4, 5].map((x) => at(`a${x}`, x, 0, 1, 3));
		expect(firstFreeSlot(full, 6, 3, 0, 6)).toEqual({ x: 0, y: 3 });
	});

	it('clamps an element wider than the grid instead of hanging', () => {
		// The registry authors sizes at desktop width; a narrow viewport can be
		// narrower than that. The old `for (;;)` never came back on this input.
		expect(firstFreeSlot([at('a', 0, 0, 2, 1)], 7, 1, 0, 6)).toEqual({ x: 0, y: 1 });
	});

	it('throws rather than spinning on a grid with no columns', () => {
		// The one case the row-below-the-lowest-item bound cannot cover.
		expect(() => firstFreeSlot([], 2, 1, 0, 0)).toThrow(
			'no 1-wide slot in a 0-column grid'
		);
	});
});


const element = (id: string, over: Partial<GridElement> = {}): GridElement => ({
	type: 'app',
	id,
	x: null,
	y: null,
	w: 1,
	h: 1,
	...over
});

describe('appBlockBottom', () => {
	it('counts app and launcher tiles only', () => {
		const elements = [element('app'), element('launcher', { type: 'launcher' }), element('w', { type: 'widget' })];
		const occupied = [
			at('app', 0, 0, 1, 2),
			at('launcher', 1, 0, 1, 3),
			at('w', 2, 0, 1, 9),
			at('other', 3, 0, 1, 10)
		];
		expect(appBlockBottom(elements, occupied)).toBe(3);
	});

	it('is zero when there are no tiles', () => {
		expect(appBlockBottom([], [at('w', 0, 0, 1, 4)])).toBe(0);
	});
});

describe('placementFor', () => {
	const size = { w: 2, h: 2 };

	it('prefers a stored position', () => {
		expect(placementFor(element('a', { x: 3, y: 4, w: 2, h: 2 }), size, [], [], 6)).toEqual({ x: 3, y: 4 });
	});

	it('auto-positions apps and launchers', () => {
		expect(placementFor(element('a'), size, [], [], 6)).toEqual({ autoPosition: true });
		expect(placementFor(element('l', { type: 'launcher' }), size, [], [], 6)).toEqual({
			autoPosition: true
		});
	});

	it('puts a widget in the first free slot below the app block', () => {
		const elements = [element('app'), element('w', { type: 'widget', w: 2, h: 2 })];
		const occupied = [at('app', 0, 0, 1, 3)];
		expect(placementFor(elements[1], size, elements, occupied, 6)).toEqual({ x: 0, y: 3 });
	});
});

describe('fitToColumns', () => {
	it('clamps an element into the available columns', () => {
		expect(fitToColumns(element('a', { x: 5, y: 2, w: 4, h: 2 }), 4)).toEqual({
			x: 0,
			y: 2,
			w: 4,
			h: 2
		});
	});

	it('treats absent coordinates as zero', () => {
		expect(fitToColumns(element('a', { w: 2, h: 1 }), 6)).toEqual({ x: 0, y: 0, w: 2, h: 1 });
	});
});

describe('previewElements', () => {
	it('lays elements out in reading order using only the preview columns', () => {
		const elements = [
			element('later', { x: 0, y: 5, w: 2, h: 1 }),
			element('first', { x: 2, y: 0, w: 2, h: 1 })
		];
		expect(previewElements(elements, 2)).toEqual([
			{ ...elements[1], x: 0, y: 0, w: 2 },
			{ ...elements[0], x: 0, y: 1, w: 2 }
		]);
		expect(elements[0].x).toBe(0);
	});
});

describe('isReplayingStoredLayout', () => {
	const elements = [element('a', { x: 0, y: 0 }), element('b', { x: 1, y: 0 })];

	it('is true only when every store element is positioned and added', () => {
		const diff = diffGrid([], elements, false);
		expect(isReplayingStoredLayout(diff, elements)).toBe(true);
	});

	it('is false when an element has no position or the grid already holds one', () => {
		const unpositioned = [element('a', { x: 0, y: 0 }), element('b')];
		expect(isReplayingStoredLayout(diffGrid([], unpositioned, false), unpositioned)).toBe(false);
		expect(isReplayingStoredLayout(diffGrid([at('a', 0, 0, 1, 1)], elements, false), elements)).toBe(false);
		expect(
			isReplayingStoredLayout(diffGrid([at('gone', 0, 0, 1, 1)], elements, false), elements)
		).toBe(false);
	});
});

describe('persistableLayout', () => {
	it('keeps the stored type and defaults an unknown id to app', () => {
		const elements = [element('w', { type: 'widget', x: 0, y: 0, w: 2, h: 1 })];
		expect(persistableLayout([at('w', 0, 2, 2, 1), at('new', 1, 3, 1, 1)], elements)).toEqual([
			{ type: 'widget', id: 'w', x: 0, y: 2, w: 2, h: 1 },
			{ type: 'app', id: 'new', x: 1, y: 3, w: 1, h: 1 }
		]);
	});
});
