// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Layout commands - what is on the grid, and persisting where.
 *
 * The grid owns positions while the page is open, so `saveLayout` is the side
 * effect of grid work: it sends the settled layout and mirrors it back into the
 * store so the slice stays in step with what was last sent. It used to be a
 * bare `fetch` in `GridStackGrid.svelte` with a `catch {}` that called the
 * failure "best-effort"; a layout the server never took would look saved
 * forever. As a command, a failure is at least a fact in the store.
 */

import { put } from '$lib/clients/httpClient';
import type { GridElement } from '$lib/types';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';
import { commandKey } from '../reducers/commands';
import { layoutElementAdded, layoutElementRemoved, layoutPositionsSet } from '../actions';
import { dispatch, getState } from '../kernel';
import { widgetElement } from '../reducers/layout';

const LAYOUT_KEY = commandKey('layout', 'home');

/**
 * Persist the settled layout, and mirror it into the store.
 *
 * The caller normally passes the grid's current geometry, because the grid is
 * the source of truth for positions. Mirroring it back keeps the layout slice
 * in step with what was last sent, which is what a later no-arg save and the
 * narrow-viewport preview read. `repeat: 'replace'` so a fast second drag
 * supersedes the first: the newest settled layout must win, and joining would
 * silently drop it.
 */
export function saveLayout(elements?: GridElement[]): Promise<CommandResult<null>> {
	const payload = elements ?? getState().layout.elements;
	dispatch(layoutPositionsSet(payload));
	return runCommand<null>({
		key: LAYOUT_KEY,
		repeat: 'replace',
		run: async () => {
			await put('/api/user/layout', payload);
			return null;
		}
	});
}

/** Turn a widget on at its registry default size, or off. */
export function toggleWidget(widgetId: string): void {
	const existing = getState().layout.elements.some((el) => el.type === 'widget' && el.id === widgetId);
	if (existing) {
		dispatch(layoutElementRemoved({ type: 'widget', id: widgetId }));
	} else {
		const element = widgetElement(widgetId);
		if (!element) return;
		dispatch(layoutElementAdded(element));
	}
	void saveLayout();
}

/** Drop a widget from the grid, from inside the widget itself. */
export function removeWidget(widgetId: string): void {
	dispatch(layoutElementRemoved({ type: 'widget', id: widgetId }));
	void saveLayout();
}
