// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The setup notice Chat shows while it cannot answer yet.
 *
 * The wording follows the pool: an empty pool asks for an endpoint, and a pool
 * without a Chat assignment asks for a model. A live assignment shows nothing.
 */
import type { AICapabilitySetting, AIEndpoint } from '$lib/clients/settingsClient';

export interface ChatSetupNotice {
	title: string;
	body: string;
}

export interface ChatSetupInput {
	loading: boolean;
	error: string;
	endpoints: AIEndpoint[];
	inference: AICapabilitySetting;
}

export function chatSetupNotice({
	loading,
	error,
	endpoints,
	inference
}: ChatSetupInput): ChatSetupNotice | null {
	if (loading || error) return null;
	if (endpoints.length === 0) {
		return {
			title: 'No AI endpoint yet',
			body: 'Add an OpenAI-compatible server in Settings to give your apps a model.'
		};
	}
	const endpointId = inference.endpointId ?? '';
	if (endpointId === '' || !endpoints.some((endpoint) => endpoint.id === endpointId)) {
		return {
			title: 'Chat has no model yet',
			body: 'Pick an endpoint and a model for Chat in Settings.'
		};
	}
	return null;
}
