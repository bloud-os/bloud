// SPDX-License-Identifier: AGPL-3.0-only

/**
 * Coalesce a burst of calls into one, `ms` after the last.
 *
 * A component that starts its own `setTimeout` is a component that owns a clock,
 * which is what `check:no-component-timers` refuses. The timer lives here, so a
 * component says only what to delay and for how long, and the delay is testable
 * without mounting anything.
 */
export interface Debounced<A extends unknown[]> {
	(...args: A): void;
	/** Drop a pending call. Call it on teardown so a late fire cannot write state. */
	cancel(): void;
}

export function debounce<A extends unknown[]>(
	fn: (...args: A) => void,
	ms: number
): Debounced<A> {
	let timer: ReturnType<typeof setTimeout> | undefined;

	const wrapped = (...args: A): void => {
		clearTimeout(timer);
		timer = setTimeout(() => {
			timer = undefined;
			fn(...args);
		}, ms);
	};

	wrapped.cancel = (): void => clearTimeout(timer);
	return wrapped;
}
