// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Settings API adapters: generated request functions plus the AI capability
 * constants and domain aliases the settings forms import.
 */
import {
	delSettingsAiEndpointsId,
	getExternalApps,
	getExternalAppsProviders,
	getSettingsAi,
	getSettingsPublicUrl,
	getSettingsTimezone,
	patchExternalAppsId,
	postExternalApps,
	postSettingsAiDiscover,
	postSettingsAiEndpoints,
	putSettingsAiCapabilitiesCapability,
	putSettingsAiEndpointsId,
	putSettingsPublicUrl,
	putSettingsTimezone,
	delExternalAppsId
} from './generated/client';
import type {
	aiCapabilityResponse,
	aiEndpointResponse,
	aiSettingsResponse,
	capabilityWriteRequest,
	endpointWriteRequest,
	externalAppResponse,
	externalProviderContract,
	externalProviderField,
	externalProviderOption,
	ExternalAppAcceptedResponse,
	ExternalAppIntentAcceptedResponse,
	publicURLResponse,
	setExternalAppRequest,
	timezoneResponse
} from './generated/types';

export type PublicURLSettings = publicURLResponse;
export type SetPublicURLResponse = publicURLResponse;
export type TimezoneSettings = timezoneResponse;
export type SetTimezoneResponse = timezoneResponse;
export type AIEndpoint = aiEndpointResponse;
export type AICapabilitySetting = aiCapabilityResponse;
export type AISettings = aiSettingsResponse;
export type AIEndpointRequest = endpointWriteRequest;
export type AIEndpointResponse = AIEndpoint;
export type SetAICapabilityRequest = capabilityWriteRequest;
export type ExternalApp = externalAppResponse;
export type ExternalProviderField = externalProviderField;
export type ExternalProviderContract = externalProviderContract;
export type ExternalProviderOption = externalProviderOption;
export type ExternalAppUpdate = Partial<setExternalAppRequest>;

/** The four things an AI endpoint can be asked to do. */
export type AICapability = 'inference' | 'transcription' | 'embeddings' | 'tts';

/** The capabilities in the order the page lists them. */
export const AI_CAPABILITIES: AICapability[] = ['inference', 'transcription', 'tts', 'embeddings'];

/** Human names for the four capability rows, keyed by the contract name. */
export const AI_CAPABILITY_LABELS: Record<AICapability, string> = {
	inference: 'Chat',
	transcription: 'Speech to text',
	embeddings: 'Embeddings',
	tts: 'Text to speech'
};

export function fetchPublicURL(): Promise<PublicURLSettings> {
	return getSettingsPublicUrl();
}

export function setPublicURL(url: string): Promise<SetPublicURLResponse> {
	return putSettingsPublicUrl({ url });
}

export function fetchTimezone(): Promise<TimezoneSettings> {
	return getSettingsTimezone();
}

export function setTimezone(zone: string): Promise<SetTimezoneResponse> {
	return putSettingsTimezone({ zone });
}

export function fetchAISettings(): Promise<AISettings> {
	return getSettingsAi();
}

export function createAIEndpoint(input: AIEndpointRequest): Promise<AIEndpointResponse> {
	return postSettingsAiEndpoints(input);
}

export function updateAIEndpoint(id: string, input: AIEndpointRequest): Promise<AIEndpointResponse> {
	return putSettingsAiEndpointsId(id, input);
}

export async function deleteAIEndpoint(id: string): Promise<void> {
	await delSettingsAiEndpointsId(id);
}

export function discoverAIModels(): Promise<void> {
	return postSettingsAiDiscover();
}

export function setAICapability(
	capability: AICapability,
	data: SetAICapabilityRequest
): Promise<SetAICapabilityRequest> {
	return putSettingsAiCapabilitiesCapability(capability, data);
}

export interface LauncherInput {
	name: string;
	url: string;
	icon: string;
}

export interface ProviderInput {
	app: string;
	name: string;
	url: string;
	icon?: string;
	values: Record<string, Record<string, string>>;
	secrets: Record<string, string>;
}

export function fetchExternalApps(): Promise<ExternalApp[]> {
	return getExternalApps();
}

export function fetchExternalProviders(): Promise<ExternalProviderOption[]> {
	return getExternalAppsProviders();
}

export function addExternalApp(input: LauncherInput): Promise<ExternalAppAcceptedResponse> {
	return postExternalApps({
		kind: 'launcher',
		source: '',
		name: input.name,
		url: input.url,
		icon: input.icon,
		values: {},
		secrets: {}
	});
}

export function addExternalProvider(input: ProviderInput): Promise<ExternalAppAcceptedResponse> {
	return postExternalApps({
		kind: 'provider',
		source: `app:${input.app}`,
		name: input.name,
		url: input.url,
		icon: input.icon ?? '',
		values: input.values,
		secrets: input.secrets
	});
}

export function removeExternalApp(id: string): Promise<ExternalAppIntentAcceptedResponse> {
	return delExternalAppsId(id);
}

export function updateExternalApp(
	id: string,
	patch: ExternalAppUpdate
): Promise<ExternalAppIntentAcceptedResponse> {
	// The server merges this partial patch onto the stored record before it
	// validates the complete spec, so the full request type is only a shape hint.
	return patchExternalAppsId(id, patch as setExternalAppRequest);
}
