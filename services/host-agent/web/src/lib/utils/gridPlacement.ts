// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Grid placement: where a newly added element goes. Pure (no GridStack
 * instance), so the free-slot scan is unit-testable.
 */

import type { GridElement } from '$lib/types';
import type { GridDiff, GridNodeState } from './gridDiff';

export interface GridSlot {
	x: number;
	y: number;
}

export interface GridSize {
	w: number;
	h: number;
}

export interface GridRect {
	x: number;
	y: number;
	w: number;
	h: number;
}

export interface AutoPlacement {
	autoPosition: true;
}

/**
 * First free slot for a `w`×`h` element at or below `fromY`, scanning rows
 * top-to-bottom and each row left-to-right.
 *
 * The scan is bounded by the row below the lowest placed item. At `y = limit`
 * every item satisfies `o.y + o.h <= y`, so the overlap test cannot fire and
 * that row is free by construction: the bound is always enough, and a scan that
 * reaches its end without returning means the grid itself is degenerate. Bounded
 * this way, a wrong overlap test is a wrong slot, but an impossible request is a
 * thrown Error rather than a browser that stops responding.
 *
 * @throws if `columns` is less than 1, which leaves no cell to place anything in.
 */
export function firstFreeSlot(
	occupied: GridNodeState[],
	w: number,
	h: number,
	fromY: number,
	columns: number
): GridSlot {
	// The caller's width comes from the widget registry, which is authored at
	// desktop width; the viewport can be narrower than that, so never scan for a
	// slot wider than the grid has.
	const width = Math.max(1, Math.min(w, columns));
	const limit = occupied.reduce((bottom, o) => Math.max(bottom, o.y + o.h), fromY);
	for (let y = fromY; y <= limit; y++) {
		for (let x = 0; x + width <= columns; x++) {
			// Reject a slot that shares any cell with a placed item.
			const free = !occupied.some(
				(o) => o.x < x + width && o.x + o.w > x && o.y < y + h && o.y + o.h > y
			);
			if (free) return { x, y };
		}
	}
	throw new Error(`no ${width}-wide slot in a ${columns}-column grid`);
}


/** Where a new element goes, or `autoPosition` when GridStack picks the cell. */
export type Placement = GridSlot | AutoPlacement;

/** Bottom row of the app and launcher block, so widgets start below it. */
export function appBlockBottom(elements: GridElement[], occupied: GridNodeState[]): number {
	const appIds = new Set(
		elements
			.filter((el) => el.type === 'app' || el.type === 'launcher')
			.map((el) => el.id)
	);
	return occupied
		.filter((node) => appIds.has(node.id))
		.reduce((bottom, node) => Math.max(bottom, node.y + node.h), 0);
}

/** Place a new element: stored position, auto-position, or the widget block. */
export function placementFor(
	element: GridElement,
	size: GridSize,
	elements: GridElement[],
	occupied: GridNodeState[],
	columns: number
): Placement {
	if (element.x !== null && element.y !== null) {
		return { x: element.x, y: element.y };
	}
	if (element.type === 'app' || element.type === 'launcher') return { autoPosition: true };
	const slot = firstFreeSlot(occupied, size.w, size.h, appBlockBottom(elements, occupied), columns);
	return { x: slot.x, y: slot.y };
}

/** Fit a stored position into the columns on screen. */
export function fitToColumns(element: GridElement, columns: number): GridRect {
	const maxX = Math.max(0, columns - Math.min(element.w, columns));
	return {
		x: Math.min(Math.max(element.x ?? 0, 0), maxX),
		y: element.y ?? 0,
		w: Math.min(element.w, columns),
		h: element.h
	};
}

/** Dense reading-order layout for a narrow preview, never saved back. */
export function previewElements(elements: GridElement[], columns: number): GridElement[] {
	const readingOrder = (el: GridElement) => (el.y ?? Number.MAX_SAFE_INTEGER) * 1000 + (el.x ?? 0);
	const placed: GridNodeState[] = [];
	return [...elements]
		.sort((a, b) => readingOrder(a) - readingOrder(b))
		.map((element) => {
			const w = Math.min(element.w, columns);
			const slot = firstFreeSlot(placed, w, element.h, 0, columns);
			placed.push({ id: element.id, x: slot.x, y: slot.y, w, h: element.h });
			return { ...element, x: slot.x, y: slot.y, w };
		});
}

/** Whether a diff is the first draw of a fully positioned stored layout. */
export function isReplayingStoredLayout(diff: GridDiff, elements: GridElement[]): boolean {
	if (diff.remove.length > 0 || diff.add.length !== elements.length) return false;
	return elements.every((el) => el.x !== null && el.y !== null);
}

/** Turn the grid's current nodes into the layout payload the store saves. */
export function persistableLayout(nodes: GridNodeState[], elements: GridElement[]): GridElement[] {
	const storeMap = new Map(elements.map((e) => [e.id, e]));
	return nodes.map((node) => {
		const existing = storeMap.get(node.id);
		return {
			type: existing?.type ?? 'app',
			id: node.id,
			x: node.x,
			y: node.y,
			w: node.w,
			h: node.h
		} satisfies GridElement;
	});
}
