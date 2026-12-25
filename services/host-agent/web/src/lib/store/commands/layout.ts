// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Layout commands - what is on the grid, and persisting where.
 *
 * The grid owns positions while the page is open, so `saveLayout` is the side
 * effect of grid work: it sends the settled layout with the revision it was
 * read at and mirrors it back into the store so the slice stays in step with
 * what was last sent. A stale revision is rejected by the server; the command
 * then refetches the authoritative layout and reports the conflict instead of
 * merging or retrying.
 */

import { get, put } from '$lib/clients/httpClient';
import type { GridElement, HomeData } from '$lib/types';
import { runCommand } from '../runner';
import type { CommandResult } from '../runner';
import { commandKey } from '../reducers/commands';
import {
	homeSnapshot,
	layoutElementAdded,
	layoutElementRemoved,
	layoutPositionsSet,
	layoutReplaced,
	layoutRevisionSet
} from '../actions';
import { dispatch, getState } from '../kernel';
import { widgetElement } from '../reducers/layout';

const LAYOUT_KEY = commandKey('layout', 'home');
const CONFLICT = 'layout conflict';

interface LayoutSaveResponse {
	status: string;
	revision: number;
}

function isConflict(err: unknown): boolean {
	return typeof err === 'object' && err !== null && 'status' in err && (err as { status: unknown }).status === 409;
}

async function refetchLayout(): Promise<void> {
	try {
		const data = await get<HomeData>('/api/user/home');
		dispatch(homeSnapshot(data));
		dispatch(layoutReplaced(data));
	} catch {
		// The conflict toast is still the answer; the next snapshot will heal it.
	}
}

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
export async function saveLayout(elements?: GridElement[]): Promise<CommandResult<null>> {
	const payload = elements ?? getState().layout.elements;
	const revision = getState().layout.revision;
	dispatch(layoutPositionsSet(payload));
	const result = await runCommand<LayoutSaveResponse>({
		key: LAYOUT_KEY,
		repeat: 'replace',
		run: async () => {
			try {
				return await put<LayoutSaveResponse>('/api/user/layout', { revision, positions: payload });
			} catch (err) {
				if (isConflict(err)) {
					await refetchLayout();
					throw new Error(CONFLICT);
				}
				throw err;
			}
		},
		failure: (reason) =>
			reason === CONFLICT ? 'The layout changed in another tab.' : 'Could not save the layout'
	});
	if (!result.ok) return result;
	dispatch(layoutRevisionSet(result.value.revision));
	return { ok: true, value: null };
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
