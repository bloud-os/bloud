// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Pure rules for the next-look AI settings screen.
 *
 * The four roles, their plain-language copy, and the model and endpoint states
 * live here so a component only draws what these functions return.
 */
import type { AICapability, AICapabilitySetting, AIEndpoint } from '$lib/clients/settingsClient';

/** One-line descriptions a non-technical reader can use to pick a model. */
export const AI_ROLE_DESCRIPTIONS: Record<AICapability, string> = {
	inference: 'Answers your questions in Chat and gives apps like Hermes a brain.',
	transcription: 'Turns voice recordings and voice messages into written text.',
	tts: 'Reads written replies and answers out loud.',
	embeddings: 'Finds related pages and notes, so search and memory can match them.'
};

/** Icon names for the four role cards. */
export const AI_ROLE_ICONS: Record<AICapability, string> = {
	inference: 'chat',
	transcription: 'microphone',
	tts: 'speaker',
	embeddings: 'layers'
};

export type RoleState = 'assigned' | 'not-assigned';

export function roleState(endpointId: string): RoleState {
	return endpointId === '' ? 'not-assigned' : 'assigned';
}

export function endpointModels(endpoints: AIEndpoint[], endpointId: string): string[] {
	return endpoints.find((endpoint) => endpoint.id === endpointId)?.models ?? [];
}

/**
 * True when the chosen endpoint reported no models.
 *
 * `/models` is optional, so the row swaps the select for a typed field instead
 * of leaving the operator unable to name a model.
 */
export function usesTypedModel(endpointId: string, models: string[]): boolean {
	return endpointId !== '' && models.length === 0;
}

/** A stored model stays selectable even when the endpoint no longer lists it. */
export function modelOptions(selectionModel: string, models: string[]): string[] {
	if (selectionModel === '' || models.includes(selectionModel)) return models;
	return [selectionModel, ...models];
}

export interface EndpointStatus {
	label: string;
	tone: 'ok' | 'bad';
	detail: string;
}

export function endpointStatus(endpoint: AIEndpoint): EndpointStatus {
	if (endpoint.modelsError) {
		return { label: 'Unavailable', tone: 'bad', detail: endpoint.modelsError };
	}
	const count = endpoint.models?.length ?? 0;
	const models = `${count} ${count === 1 ? 'model' : 'models'}`;
	return {
		label: 'Connected',
		tone: 'ok',
		detail: endpoint.hasApiKey ? models : `${models} · no key`
	};
}

export function roleEndpointId(selection: AICapabilitySetting): string {
	return selection.endpointId ?? '';
}
