// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it, vi } from 'vitest';

import { postAppsNameUninstall } from '../generated/client';

/**
 * The uninstall client must carry the operator's data choice to the API.
 *
 * The endpoint reads `{"clearData":bool}` from the request body, so a client
 * that posts no body silently uninstalls with the data kept, whatever the
 * dialog showed. The stub below captures the request the way the real fetch
 * receives it: URL, method, and the serialized body.
 */

interface CapturedRequest {
	url: string;
	method?: string;
	body?: string;
}

function stubFetch(captured: CapturedRequest[]): void {
	vi.stubGlobal(
		'fetch',
		vi.fn(async (url: string, init?: RequestInit) => {
			captured.push({ url, method: init?.method, body: init?.body as string | undefined });
			return new Response(JSON.stringify({ intentId: '1' }), {
				status: 200,
				headers: { 'Content-Type': 'application/json' }
			});
		})
	);
}

describe('generated postAppsNameUninstall', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it('TestUninstallSendsClearDataChoice', async () => {
		const captured: CapturedRequest[] = [];
		stubFetch(captured);

		await postAppsNameUninstall('jellyfin', { clearData: true });
		expect(captured).toHaveLength(1);
		expect(captured[0].url).toBe('/api/apps/jellyfin/uninstall');
		expect(captured[0].method).toBe('POST');
		expect(JSON.parse(captured[0].body ?? '{}')).toEqual({ clearData: true });

		await postAppsNameUninstall('jellyfin', { clearData: false });
		expect(captured).toHaveLength(2);
		expect(JSON.parse(captured[1].body ?? '{}')).toEqual({ clearData: false });
	});
});