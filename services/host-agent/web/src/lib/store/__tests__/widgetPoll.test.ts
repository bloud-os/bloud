// SPDX-License-Identifier: AGPL-3.0-only
/** The widget poll's cadence and visibility gating, in the shape of graphPoll. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getState } from '../kernel';
import { resetStore } from './harness';
import {
	WIDGET_POLL_MS,
	isWidgetPolling,
	startWidgetPoll,
	stopWidgetPoll
} from '../effects/widgetPoll';

let fetched = 0;
let mode: 'ok' | 'fail' = 'ok';
const listeners = new Map<string, () => void>();
let visibility: 'visible' | 'hidden' = 'visible';
const dom = {
	get visibilityState() {
		return visibility;
	},
	addEventListener(type: string, fn: () => void) {
		listeners.set(type, fn);
	},
	removeEventListener(type: string) {
		listeners.delete(type);
	},
	dispatchEvent(event: Event): boolean {
		listeners.get(event.type)?.();
		return true;
	}
} as unknown as Document;

function jsonResponse(body: unknown): Response {
	return {
		ok: true,
		status: 200,
		text: async () => JSON.stringify(body),
		json: async () => body,
		headers: new Headers({ 'content-type': 'application/json' })
	} as Response;
}

function errorResponse(status: number, message: string): Response {
	return {
		ok: false,
		status,
		json: async () => ({ error: message }),
		headers: new Headers()
	} as Response;
}

beforeEach(() => {
	resetStore();
	vi.useFakeTimers();
	vi.stubGlobal('document', dom);
	fetched = 0;
	mode = 'ok';
	visibility = 'visible';
	vi.stubGlobal(
		'fetch',
		vi.fn(async (input: RequestInfo | URL) => {
			fetched += 1;
			if (mode === 'fail') return errorResponse(500, 'metrics down');
			const url = String(input);
			if (url.endsWith('/storage')) {
				return jsonResponse({ used: 1, total: 2, free: 1, percentage: 50, path: '/' });
			}
			if (url.endsWith('/health')) {
				return jsonResponse({ status: 'ok' });
			}
			return jsonResponse({ cpu: 10, memory: 20, disk: 30, uptime: 60, recentActivity: [] });
		})
	);
});

afterEach(() => {
	stopWidgetPoll();
	listeners.clear();
	vi.useRealTimers();
	vi.restoreAllMocks();
});

describe('widget poll', () => {
	it('reads immediately and then on the cadence', async () => {
		const stop = startWidgetPoll('status');
		expect(fetched).toBe(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(getState().system.status.phase).toBe('ready');
		expect(getState().system.status.value?.cpu).toBe(10);

		await vi.advanceTimersByTimeAsync(WIDGET_POLL_MS.status);
		expect(fetched).toBe(2);
		stop();
		expect(isWidgetPolling('status')).toBe(false);
	});

	it('stops while the tab is hidden and reads at once when it returns', async () => {
		startWidgetPoll('storage');
		visibility = 'hidden';
		await vi.advanceTimersByTimeAsync(WIDGET_POLL_MS.storage * 3);
		expect(fetched).toBe(1);

		visibility = 'visible';
		document.dispatchEvent(new Event('visibilitychange'));
		expect(fetched).toBe(2);
		await vi.advanceTimersByTimeAsync(0);
		expect(getState().system.storage.value?.percentage).toBe(50);
	});

	it('keeps one poll chain when the tab returns mid-interval', async () => {
		const stop = startWidgetPoll('status');
		await vi.advanceTimersByTimeAsync(0);
		expect(fetched).toBe(1);

		await vi.advanceTimersByTimeAsync(4_000);
		visibility = 'hidden';
		document.dispatchEvent(new Event('visibilitychange'));
		await vi.advanceTimersByTimeAsync(1_000);
		visibility = 'visible';
		document.dispatchEvent(new Event('visibilitychange'));
		expect(fetched).toBe(2);
		await vi.advanceTimersByTimeAsync(0);

		await vi.advanceTimersByTimeAsync(5_000);
		expect(fetched).toBe(2);
		await vi.advanceTimersByTimeAsync(5_000);
		expect(fetched).toBe(3);
		stop();
	});

	it('stops when every subscriber unmounts', async () => {
		const first = startWidgetPoll('status');
		const second = startWidgetPoll('status');
		first();
		expect(isWidgetPolling('status')).toBe(true);
		second();
		expect(isWidgetPolling('status')).toBe(false);
		await vi.advanceTimersByTimeAsync(WIDGET_POLL_MS.status * 3);
		expect(fetched).toBe(1);
	});

	it('reads server health and records an unavailable answer as stale', async () => {
		const stop = startWidgetPoll('health');
		expect(fetched).toBe(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(getState().system.health.phase).toBe('ready');
		expect(getState().system.health.value?.status).toBe('ok');

		mode = 'fail';
		await vi.advanceTimersByTimeAsync(WIDGET_POLL_MS.health);
		expect(getState().system.health.phase).toBe('stale');
		expect(getState().system.health.error).toBe('metrics down');
		stop();
	});

	it('records a failed read and keeps the previous phase semantics', async () => {
		startWidgetPoll('status');
		await vi.advanceTimersByTimeAsync(0);
		mode = 'fail';
		await vi.advanceTimersByTimeAsync(WIDGET_POLL_MS.status);
		expect(getState().system.status.phase).toBe('stale');
		expect(getState().system.status.error).toBe('metrics down');
		expect(getState().system.status.value?.cpu).toBe(10);
	});
});
