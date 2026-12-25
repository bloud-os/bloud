// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { AIEndpoint } from '$lib/clients/settingsClient';
import { chatSetupNotice } from '../chatSetupNotice';

function endpoint(id: string): AIEndpoint {
	return {
		id,
		name: id,
		baseUrl: `http://${id}/v1`,
		models: [],
		hasApiKey: false
	};
}

describe('Chat setup notice', () => {
	it('is hidden while the pool is loading or failed', () => {
		expect(
			chatSetupNotice({ loading: true, error: '', endpoints: [], inference: {} })
		).toBeNull();
		expect(
			chatSetupNotice({
				loading: false,
				error: 'offline',
				endpoints: [],
				inference: {}
			})
		).toBeNull();
	});

	it('asks for an endpoint on an empty pool', () => {
		expect(
			chatSetupNotice({
				loading: false,
				error: '',
				endpoints: [],
				inference: { endpointId: 'ep-1', model: 'm1' }
			})
		).toEqual({
			title: 'No AI endpoint yet',
			body: 'Add an OpenAI-compatible server in Settings to give your apps a model.'
		});
	});

	it('asks for a Chat model once endpoints exist but none is assigned', () => {
		expect(
			chatSetupNotice({
				loading: false,
				error: '',
				endpoints: [endpoint('ep-1')],
				inference: {}
			})
		).toEqual({
			title: 'Chat has no model yet',
			body: 'Pick an endpoint and a model for Chat in Settings.'
		});
		expect(
			chatSetupNotice({
				loading: false,
				error: '',
				endpoints: [endpoint('ep-1')],
				inference: { endpointId: 'ep-missing' }
			})
		).toEqual({
			title: 'Chat has no model yet',
			body: 'Pick an endpoint and a model for Chat in Settings.'
		});
	});

	it('is hidden when the Chat assignment points at a live endpoint', () => {
		expect(
			chatSetupNotice({
				loading: false,
				error: '',
				endpoints: [endpoint('ep-1')],
				inference: { endpointId: 'ep-1', model: 'm1' }
			})
		).toBeNull();
	});
});
