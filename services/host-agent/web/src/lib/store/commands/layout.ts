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

import { getUserHome, putUserLayout } from '$lib/clients/generated/client';
import type { SetLayoutResponse } from '$lib/clients/generated/types';
import type { GridElement } from '$lib/types';
import { homeDataFromWire } from '$lib/utils/homeMapping';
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

interface StatusCarrier {
	status: unknown;
}

function isConflict(err: unknown): boolean {
	return typeof err === 'object' && err !== null && 'status' in err && (err as StatusCarrier).status === 409;
}

async function refetchLayout(): Promise<void> {
	try {
		const data = homeDataFromWire(await getUserHome());
		dispatch(homeSnapshot(data));
		dispatch(layoutReplaced(data));
	} catch {
		// The conflict toast is still the answer; the next snapshot will heal it.
	}
}

const SUPERSEDED: CommandResult<null> = { ok: false, error: 'superseded', superseded: true };

interface QueuedSave {
	elements: GridElement[];
	finish: (result: CommandResult<null>) => void;
}

let queuedSave: QueuedSave | null = null;
let draining = false;

/**
 * Persist the settled layout, and mirror it into the store.
 *
 * The caller normally passes the grid's current geometry, because the grid is
 * the source of truth for positions. Mirroring it back keeps the layout slice
 * in step with what was last sent, which is what a later no-arg save and the
 * narrow-viewport preview read. Writes run one at a time so the next save uses
 * the revision the previous response returned; while one is pending, only the
 * latest settled layout stays queued.
 */
export function saveLayout(elements?: GridElement[]): Promise<CommandResult<null>> {
	const payload = elements ?? getState().layout.elements;
	dispatch(layoutPositionsSet(payload));
	return new Promise((resolve) => {
		if (queuedSave) queuedSave.finish(SUPERSEDED);
		queuedSave = { elements: payload, finish: resolve };
		if (!draining) {
			draining = true;
			void drainLayoutSaves();
		}
	});
}

function takeQueuedSave(): QueuedSave | null {
	const save = queuedSave;
	queuedSave = null;
	return save;
}

async function drainLayoutSaves(): Promise<void> {
	try {
		for (let save = takeQueuedSave(); save; save = takeQueuedSave()) {
			const result = await writeLayout(save.elements);
			save.finish(result);
			// A conflict refetched the authoritative layout. Do not retry a save
			// queued behind it with the fresh revision.
			if (!result.ok && result.error === CONFLICT) takeQueuedSave()?.finish(result);
		}
	} finally {
		draining = false;
	}
}

async function writeLayout(elements: GridElement[]): Promise<CommandResult<null>> {
	const revision = getState().layout.revision;
	const result = await runCommand<SetLayoutResponse>({
		key: LAYOUT_KEY,
		repeat: 'replace',
		run: async () => {
			try {
				const positions = elements.map(({ type, id, x, y, w, h }) => ({
					type,
					id,
					w,
					h,
					...(x !== null ? { x } : {}),
					...(y !== null ? { y } : {})
				}));
				return await putUserLayout({ revision, positions });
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
