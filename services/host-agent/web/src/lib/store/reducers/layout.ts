// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Layout slice - which tiles are on the home grid, and their last known
 * positions.
 *
 * Membership (which tiles exist) is server-driven: a home snapshot reconciles
 * it, adding and removing tiles but never moving one that is already placed.
 * Positions (x/y/w/h) are grid-driven: GridStack owns them while the page is
 * open, mirrors each settled position back through `LAYOUT_POSITIONS_SET`, and
 * persists the layout as a side effect. So a snapshot landing mid-drag cannot
 * snap a tile back to a stale place.
 */

import type { GridElement, HomeData, HomeWidget, Launcher } from '$lib/types';
import { widgetMetaById } from '$lib/widgets/definitions';
import {
	HOME_SNAPSHOT,
	LAYOUT_ELEMENT_ADDED,
	LAYOUT_ELEMENT_REMOVED,
	LAYOUT_POSITIONS_SET,
	LAYOUT_REPLACED,
	LAYOUT_REVISION_SET
} from '../actions';
import type { Action } from '../actions';
import { readPayload } from './readPayload';

export type { GridElement };

/** App tiles and launcher tiles are uniform: one cell, not resizable. */
const APP_SIZE = 1;

export interface LayoutState {
	elements: GridElement[];
	revision: number;
	/** Bumped only when a refetch replaces the layout, so the grid moves tiles there. */
	replaceEpoch: number;
}

export const initialLayout: LayoutState = { elements: [], revision: 0, replaceEpoch: 0 };

export function layout(state = initialLayout, action: Action): LayoutState {
	switch (action.type) {
		case HOME_SNAPSHOT:
			return applySnapshot(state, readPayload<HomeData>(action));
		case LAYOUT_ELEMENT_ADDED:
			return addElement(state, readPayload<GridElement>(action));
		case LAYOUT_ELEMENT_REMOVED:
			return removeElement(state, readPayload<{ type: GridElement['type']; id: string }>(action));
		case LAYOUT_POSITIONS_SET:
			return mergePositions(state, readPayload<GridElement[]>(action));
		case LAYOUT_REVISION_SET:
			return setRevision(state, readPayload<number>(action));
		case LAYOUT_REPLACED:
			return replaceFromHome(state, readPayload<HomeData>(action));
		default:
			return state;
	}
}

function applySnapshot(state: LayoutState, data: HomeData): LayoutState {
	const elements = reconcileMembership(state.elements, elementsFromHome(data));
	const revision = data.layoutRevision ?? 0;
	// Same element array and revision means nothing changed: return the prior
	// state object so a status-only snapshot notifies nobody.
	return elements === state.elements && revision === state.revision
		? state
		: { ...state, elements, revision };
}

function addElement(state: LayoutState, el: GridElement): LayoutState {
	if (state.elements.some((e) => e.type === el.type && e.id === el.id)) return state;
	return { ...state, elements: [...state.elements, el] };
}

function removeElement(state: LayoutState, removed: { type: GridElement['type']; id: string }): LayoutState {
	const { type, id } = removed;
	return { ...state, elements: state.elements.filter((e) => !(e.type === type && e.id === id)) };
}

function setRevision(state: LayoutState, revision: number): LayoutState {
	return revision === state.revision ? state : { ...state, revision };
}

function replaceFromHome(state: LayoutState, data: HomeData): LayoutState {
	return {
		elements: elementsFromHome(data),
		revision: data.layoutRevision ?? 0,
		replaceEpoch: state.replaceEpoch + 1
	};
}

/** Stable identity for a grid element. Grid ids are unique per type. */
function elementKey(el: { type: GridElement['type']; id: string }): string {
	return `${el.type}:${el.id}`;
}

/**
 * Reconcile grid membership against a fresh snapshot without moving tiles.
 *
 * The grid owns tile geometry while the page is open, so a snapshot only
 * changes *what* is on the grid, never *where* the tiles already sit: an
 * element already present keeps its geometry, a brand-new element joins with
 * the geometry the snapshot carries, and one the snapshot no longer lists
 * leaves. When membership is unchanged the current array is returned as-is,
 * so a status-only snapshot does not re-run the grid's reconcile.
 */
function reconcileMembership(current: GridElement[], incoming: GridElement[]): GridElement[] {
	const currentKeys = new Set(current.map(elementKey));
	const incomingKeys = new Set(incoming.map(elementKey));

	const kept = current.filter((el) => incomingKeys.has(elementKey(el)));
	const added = incoming.filter((el) => !currentKeys.has(elementKey(el)));

	if (added.length === 0 && kept.length === current.length) return current;
	return [...kept, ...added];
}

/**
 * Fold the grid's settled positions into the element list, by identity.
 *
 * This is the grid mirroring its geometry back into the store. It updates the
 * position of elements that are present and leaves membership and order
 * untouched, so a mirror can never add or drop a tile. When nothing moved the
 * same state is returned, so the mirror does not re-trigger a reconcile.
 */
function mergePositions(state: LayoutState, positions: GridElement[]): LayoutState {
	const byKey = new Map(positions.map((p) => [elementKey(p), p]));
	let changed = false;
	const elements = state.elements.map((el) => {
		const p = byKey.get(elementKey(el));
		if (!p) return el;
		if (el.x === p.x && el.y === p.y && el.w === p.w && el.h === p.h) return el;
		changed = true;
		return { ...el, x: p.x, y: p.y, w: p.w, h: p.h };
	});
	return changed ? { ...state, elements } : state;
}

/** App tiles, skipping system apps and the headless ones with no UI to open. */
function appElements(data: HomeData): GridElement[] {
	const elements: GridElement[] = [];
	for (const app of data.apps) {
		if (app.is_system || app.headless) continue;
		elements.push({
			type: 'app',
			id: app.catalog_id,
			x: app.x,
			y: app.y,
			w: app.w || APP_SIZE,
			h: app.h || APP_SIZE
		});
	}
	return elements;
}

/**
 * Widget tiles. The registry size is the default and the stored size is the
 * user's own resize, which has to win or the next snapshot would undo it.
 */
function widgetElements(widgets: HomeWidget[]): GridElement[] {
	const elements: GridElement[] = [];
	for (const widget of widgets) {
		const def = widgetMetaById(widget.id);
		if (!def) continue;
		elements.push({
			type: 'widget',
			id: widget.id,
			x: widget.x,
			y: widget.y,
			w: Math.max(widget.w || 0, def.size.cols),
			h: Math.max(widget.h || 0, def.size.rows)
		});
	}
	return elements;
}

/** Launcher tiles: fixed one-cell like apps, but they open a URL. */
export function launcherElements(launchers: Launcher[]): GridElement[] {
	return launchers.map((launcher) => ({
		type: 'launcher' as const,
		id: launcher.id,
		x: launcher.x,
		y: launcher.y,
		w: launcher.w || APP_SIZE,
		h: launcher.h || APP_SIZE
	}));
}

/** Rebuild the whole element list from one home payload. */
export function elementsFromHome(data: HomeData): GridElement[] {
	return [
		...appElements(data),
		...launcherElements(data.launchers ?? []),
		...widgetElements(data.widgets)
	];
}

/** The tile an install 202 promises exists, before the snapshot confirms it. */
export function appElement(appId: string): GridElement {
	return { type: 'app', id: appId, x: null, y: null, w: APP_SIZE, h: APP_SIZE };
}

/** Turn a widget on at its registry default size, or off. */
export function widgetElement(widgetId: string): GridElement | null {
	const def = widgetMetaById(widgetId);
	if (!def) return null;
	return { type: 'widget', id: widgetId, x: null, y: null, w: def.size.cols, h: def.size.rows };
}
