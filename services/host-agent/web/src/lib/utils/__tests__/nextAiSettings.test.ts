// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type { AIEndpoint } from '$lib/clients/settingsClient';
import {
	AI_ROLE_DESCRIPTIONS,
	AI_ROLE_ICONS,
	endpointModels,
	endpointStatus,
	modelOptions,
	roleEndpointId,
	roleState,
	usesTypedModel
} from '../nextAiSettings';

function endpoint(overrides: Partial<AIEndpoint> = {}): AIEndpoint {
	return {
		id: 'ep-1',
		name: 'Local',
		baseUrl: 'http://localhost:11434/v1',
		models: ['llama3.1'],
		hasApiKey: false,
		...overrides
	};
}

describe('AI role copy', () => {
	it('explains all four roles in plain words', () => {
		expect(Object.keys(AI_ROLE_DESCRIPTIONS).sort()).toEqual([
			'embeddings',
			'inference',
			'transcription',
			'tts'
		]);
		expect(AI_ROLE_DESCRIPTIONS.inference).toContain('Chat');
		expect(AI_ROLE_DESCRIPTIONS.transcription).toContain('voice');
		expect(AI_ROLE_DESCRIPTIONS.tts).toContain('out loud');
		expect(AI_ROLE_DESCRIPTIONS.embeddings).toContain('search');
		expect(Object.keys(AI_ROLE_ICONS).sort()).toEqual(Object.keys(AI_ROLE_DESCRIPTIONS).sort());
	});
});

describe('role selection state', () => {
	it('reads the stored endpoint id and marks an empty choice as unassigned', () => {
		expect(roleState(roleEndpointId({}))).toBe('not-assigned');
		expect(roleState(roleEndpointId({ endpointId: 'ep-1' }))).toBe('assigned');
	});
});

describe('model options', () => {
	it('lists the models of the chosen endpoint and nothing for a missing one', () => {
		const endpoints = [endpoint()];
		expect(endpointModels(endpoints, 'ep-1')).toEqual(['llama3.1']);
		expect(endpointModels(endpoints, 'missing')).toEqual([]);
		expect(endpointModels([], 'ep-1')).toEqual([]);
	});

	it('keeps a stored model that the endpoint no longer lists', () => {
		expect(modelOptions('old-model', ['llama3.1'])).toEqual(['old-model', 'llama3.1']);
		expect(modelOptions('llama3.1', ['llama3.1'])).toEqual(['llama3.1']);
		expect(modelOptions('', ['llama3.1'])).toEqual(['llama3.1']);
	});

	it('uses a typed model field only when an endpoint has no model list', () => {
		expect(usesTypedModel('ep-1', [])).toBe(true);
		expect(usesTypedModel('ep-1', ['llama3.1'])).toBe(false);
		expect(usesTypedModel('', [])).toBe(false);
	});
});

describe('endpoint status', () => {
	it('reports a healthy endpoint with its model count', () => {
		expect(endpointStatus(endpoint())).toEqual({
			label: 'Connected',
			tone: 'ok',
			detail: '1 model · no key'
		});
		expect(endpointStatus(endpoint({ models: ['a', 'b'], hasApiKey: true }))).toEqual({
			label: 'Connected',
			tone: 'ok',
			detail: '2 models'
		});
	});

	it('reports discovery failure as unavailable and keeps the reason', () => {
		expect(endpointStatus(endpoint({ modelsError: 'could not reach server' }))).toEqual({
			label: 'Unavailable',
			tone: 'bad',
			detail: 'could not reach server'
		});
	});
});

describe('endpoint status edge cases', () => {
	it('prints zero models as a plural count and handles a missing model list', () => {
		expect(endpointStatus(endpoint({ models: [], hasApiKey: true }))).toEqual({
			label: 'Connected',
			tone: 'ok',
			detail: '0 models'
		});
		expect(endpointStatus(endpoint({ models: undefined }))).toEqual({
			label: 'Connected',
			tone: 'ok',
			detail: '0 models · no key'
		});
	});
});
