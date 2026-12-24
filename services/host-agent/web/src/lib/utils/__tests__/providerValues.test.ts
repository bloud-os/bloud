// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { cloneProviderValues, mergeProviderValues } from '../providerInputs';

describe('cloneProviderValues', () => {
	it('copies each contract map without sharing the nested object', () => {
		const stored = { appApi: { username: 'op' }, mediaServer: { path: '/x' } };
		const copy = cloneProviderValues(stored);
		copy.appApi.username = 'changed';
		expect(stored.appApi.username).toBe('op');
		expect(copy.mediaServer).toEqual({ path: '/x' });
	});

	it('returns an empty map for an absent record', () => {
		expect(cloneProviderValues(undefined)).toEqual({});
	});
});

describe('mergeProviderValues', () => {
	it('keeps stored keys the form did not send', () => {
		const stored = { appApi: { username: 'op', workspaceId: 'old' } };
		const merged = mergeProviderValues(stored, { appApi: { username: 'new' } });
		expect(merged).toEqual({ appApi: { username: 'new', workspaceId: 'old' } });
		expect(stored.appApi).toEqual({ username: 'op', workspaceId: 'old' });
	});

	it('adds a contract the record did not have', () => {
		expect(mergeProviderValues({}, { pvr: { apiKey: 'k' } })).toEqual({ pvr: { apiKey: 'k' } });
	});
});
