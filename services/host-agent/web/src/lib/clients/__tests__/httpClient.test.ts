// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it, vi } from 'vitest';

import { get, type HttpError } from '../httpClient';

describe('httpClient', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
	});

	it('TestHttpErrorCarriesCode', async () => {
		vi.stubGlobal(
			'fetch',
			vi.fn(async () =>
				new Response(JSON.stringify({ error: 'app not found', code: 'not_found' }), {
					status: 404,
					headers: { 'Content-Type': 'application/json' }
				})
			)
		);

		let caught: HttpError | undefined;
		try {
			await get('/api/apps/missing');
		} catch (err) {
			caught = err as HttpError;
		}

		expect(caught).toBeDefined();
		expect(caught?.status).toBe(404);
		expect(caught?.message).toBe('app not found');
		expect(caught?.code).toBe('not_found');
	});
});
