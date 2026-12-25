// SPDX-License-Identifier: AGPL-3.0-only
/** The setup poll's cadence and visibility gating. */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { getState } from '../kernel';
import { resetStore } from './harness';
import { SETUP_POLL_MS, isSetupPolling, startSetupPoll, stopSetupPoll } from '../effects/setupPoll';

let fetched = 0;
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

beforeEach(() => {
	resetStore();
	vi.useFakeTimers();
	vi.stubGlobal('document', dom);
	fetched = 0;
	visibility = 'visible';
	vi.stubGlobal(
		'fetch',
		vi.fn(async () => {
			fetched += 1;
			return jsonResponse({ setupRequired: true, authentikReady: true });
		})
	);
});

afterEach(() => {
	stopSetupPoll();
	listeners.clear();
	vi.useRealTimers();
	vi.restoreAllMocks();
});

describe('setup poll', () => {
	it('reads immediately and then on the cadence', async () => {
		startSetupPoll();
		expect(fetched).toBe(1);
		await vi.advanceTimersByTimeAsync(0);
		expect(getState().setup.value?.authentikReady).toBe(true);

		await vi.advanceTimersByTimeAsync(SETUP_POLL_MS);
		expect(fetched).toBe(2);
		stopSetupPoll();
		expect(isSetupPolling()).toBe(false);
	});

	it('keeps one poll chain when the tab returns mid-interval', async () => {
		startSetupPoll();
		await vi.advanceTimersByTimeAsync(0);
		expect(fetched).toBe(1);

		await vi.advanceTimersByTimeAsync(2_000);
		visibility = 'hidden';
		document.dispatchEvent(new Event('visibilitychange'));
		await vi.advanceTimersByTimeAsync(1_000);
		visibility = 'visible';
		document.dispatchEvent(new Event('visibilitychange'));
		expect(fetched).toBe(2);
		await vi.advanceTimersByTimeAsync(0);

		await vi.advanceTimersByTimeAsync(SETUP_POLL_MS - 1_000);
		expect(fetched).toBe(2);
		await vi.advanceTimersByTimeAsync(1_000);
		expect(fetched).toBe(3);
	});
});
