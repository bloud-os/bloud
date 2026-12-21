// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The uninstall request carries the operator's data-deletion choice.
 *
 * The choice decides whether the app's data directory survives the removal,
 * so it has to leave the browser on the request body. A client that dropped
 * it would silently uninstall every app as "keep data", whatever the dialog
 * offered, and the orchestrator would have nothing to retry with.
 */
import { afterEach, describe, expect, it, vi } from 'vitest';
import { uninstallApp } from '../appClient';

interface FetchCall {
	url: string;
	method: string | undefined;
	body: unknown;
}

function stubFetch(calls: FetchCall[]): void {
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string, init: RequestInit) => {
			calls.push({ url, method: init.method, body: init.body });
			return {
				ok: true,
				status: 202,
				headers: { get: (name: string) => (name === 'content-type' ? 'application/json' : null) },
				text: async () => '{"intentId":"intent-1"}'
			};
		})
	);
}

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('uninstallApp', () => {
	it('posts the uninstall to the app endpoint', async () => {
		const calls: FetchCall[] = [];
		stubFetch(calls);

		await uninstallApp('jellyfin', false);

		expect(calls).toHaveLength(1);
		expect(calls[0].url).toBe('/api/apps/jellyfin/uninstall');
		expect(calls[0].method).toBe('POST');
	});

	it('sends clearData=true when the operator chose to delete the data', async () => {
		const calls: FetchCall[] = [];
		stubFetch(calls);

		await uninstallApp('jellyfin', true);

		expect(calls).toHaveLength(1);
		expect(JSON.parse(calls[0].body as string)).toEqual({ clearData: true });
	});

	it('sends clearData=false when the operator chose to keep the data', async () => {
		const calls: FetchCall[] = [];
		stubFetch(calls);

		await uninstallApp('jellyfin', false);

		expect(calls).toHaveLength(1);
		expect(JSON.parse(calls[0].body as string)).toEqual({ clearData: false });
	});
});