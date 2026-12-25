// SPDX-License-Identifier: AGPL-3.0-only
interface ErrorCarrier {
	message: unknown;
}

/** Read a message from a thrown value, using the caller's fallback when asked. */
export function messageOf(err: unknown, fallback?: string): string {
	if (err instanceof Error) return err.message || fallback || '';
	if (typeof err === 'object' && err !== null && 'message' in err) {
		return String((err as ErrorCarrier).message);
	}
	return fallback ?? String(err);
}
