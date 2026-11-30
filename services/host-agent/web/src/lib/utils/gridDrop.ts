// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Which tiles have to move when a drag ends.
 *
 * In free mode GridStack pushes any tile the pointer crosses down out of the way
 * and never packs it back, so one drag leaves a staircase. The push is right for
 * a drop on a held cell; a drop on a free cell needed nothing to move. That
 * decision is a pure function so it is testable away from the browser. See
 * docs/features/dashboard.md.
 */

import type { GridNodeState } from './gridDiff';

/** Do two grid rectangles share at least one cell? */
export function overlaps(a: GridNodeState, b: GridNodeState): boolean {
	return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}

/**
 * Every tile to put back where it was, by id, after `dropped` was let go.
 *
 * Empty means "the drop needed nothing to move": either it landed on a cell
 * another tile already held (that tile gives way, and the engine's result
 * stands), or nothing had been shoved in the first place. The dragged tile is
 * never in the answer; it is the one tile whose new place is the point.
 */
export function restorationsForFreeDrop(
	start: GridNodeState[],
	dropped: GridNodeState
): Map<string, { x: number; y: number }> {
	const others = start.filter((node) => node.id !== dropped.id);
	const resting: Map<string, { x: number; y: number }> = new Map();

	// A drop onto an occupied cell is a collision, not a pass-through.
	if (others.some((node) => overlaps(node, dropped))) return resting;

	for (const node of others) resting.set(node.id, { x: node.x, y: node.y });
	return resting;
}
