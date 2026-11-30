// SPDX-License-Identifier: AGPL-3.0-only
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest';
import { debounce } from '../debounce';

describe('debounce', () => {
	beforeEach(() => {
		vi.useFakeTimers();
	});

	afterEach(() => {
		vi.useRealTimers();
	});

	it('runs once, after the last call in a burst', () => {
		const fn = vi.fn();
		const debounced = debounce(fn, 150);

		for (const word of ['j', 'je', 'jel', 'jell']) debounced(word);
		expect(fn).not.toHaveBeenCalled();

		vi.advanceTimersByTime(149);
		expect(fn).not.toHaveBeenCalled();

		vi.advanceTimersByTime(1);
		expect(fn).toHaveBeenCalledTimes(1);
		// The burst collapses to the newest argument, which is the whole point:
		// the grid filters on the word typed, not on its first letter.
		expect(fn).toHaveBeenCalledWith('jell');
	});

	it('runs again when a later burst arrives', () => {
		const fn = vi.fn();
		const debounced = debounce(fn, 150);

		debounced('a');
		vi.advanceTimersByTime(200);
		debounced('b');
		vi.advanceTimersByTime(200);

		expect(fn.mock.calls).toEqual([['a'], ['b']]);
	});

	it('drops a pending call on cancel', () => {
		const fn = vi.fn();
		const debounced = debounce(fn, 150);

		debounced('a');
		debounced.cancel();
		vi.advanceTimersByTime(1000);

		expect(fn).not.toHaveBeenCalled();
	});

	it('cancelling with nothing pending is harmless', () => {
		const fn = vi.fn();
		const debounced = debounce(fn, 150);

		expect(() => debounced.cancel()).not.toThrow();
		expect(fn).not.toHaveBeenCalled();
	});
});
