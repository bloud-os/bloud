// SPDX-License-Identifier: AGPL-3.0-only
import { get, post, put, patch as patchRequest, del } from './httpClient';
import type { IntentResponse } from '$lib/types';

export interface PublicURLSettings {
	/** The configured address, as a bare origin: https://bloud.example.com:8443 */
	url: string;
}

export function fetchPublicURL(): Promise<PublicURLSettings> {
	return get<PublicURLSettings>('/api/settings/public-url');
}

export interface SetPublicURLResponse {
	/**
	 * The canonical origin the value was stored as. The parser fills in a
	 * missing scheme and drops a redundant one, so this is not necessarily
	 * what was typed. The read answers from the same row the save wrote, so
	 * this is what the next GET returns.
	 */
	url: string;
}

export function setPublicURL(url: string): Promise<SetPublicURLResponse> {
	return put<SetPublicURLResponse>('/api/settings/public-url', { url });
}

export interface TimezoneSettings {
	/**
	 * The IANA zone name in force, for example Europe/Berlin.
	 * Empty means Bloud states no zone and every container keeps the default its
	 * image ships with, which is UTC in practice.
	 */
	zone: string;
}

export function fetchTimezone(): Promise<TimezoneSettings> {
	return get<TimezoneSettings>('/api/settings/timezone');
}

export interface SetTimezoneResponse {
	/**
	 * The zone the save accepted, trimmed. Empty means the setting was cleared.
	 * The read answers from the row the save wrote, so the form can compare
	 * against this string without reimplementing the server's validation.
	 */
	zone: string;
}

/**
 * Set the instance clock. An empty zone clears the setting.
 *
 * The save writes the setting and asks for a convergence pass. That pass
 * recomputes every container spec, and a container whose TZ moved changes spec
 * revision, so the runtime recreates it. Nothing restarts for a save that
 * changed nothing.
 */
export function setTimezone(zone: string): Promise<SetTimezoneResponse> {
	return put<SetTimezoneResponse>('/api/settings/timezone', { zone });
}

/** The state of the operator's Immich API key. The key itself is never
 * returned, only whether one is stored. */
export interface ImmichAPIKeyStatus {
	configured: boolean;
}

export function fetchImmichAPIKeyStatus(): Promise<ImmichAPIKeyStatus> {
	return get<ImmichAPIKeyStatus>('/api/settings/immich-api-key');
}

/**
 * Save the operator's Immich API key, the one created from the account that
 * owns the photos. Immich rejects a wrong key with a 400, and the message
 * names the problem.
 */
export function saveImmichAPIKey(apiKey: string): Promise<ImmichAPIKeyStatus> {
	return put<ImmichAPIKeyStatus>('/api/settings/immich-api-key', { apiKey });
}

/**
 * Clear the stored key. This is the revocation path: the next convergence
 * pass hands the consumers the key Bloud minted from its internal admin
 * account again.
 */
export function clearImmichAPIKey(): Promise<ImmichAPIKeyStatus> {
	return del<ImmichAPIKeyStatus>('/api/settings/immich-api-key');
}

/**
 * One AI endpoint in the pool: an OpenAI-compatible server the operator added.
 *
 * The credential is never returned, only whether one is stored. A server that
 * answers `/models` is treated as able to answer every capability; the operator
 * states which model each capability uses.
 */
export interface AIEndpoint {
	id: string;
	name: string;
	baseUrl: string;
	models?: string[];
	hasApiKey: boolean;
	/** Why the last model discovery failed, empty when it succeeded. */
	modelsError?: string;
}

/** The four things an AI endpoint can be asked to do. */
export type AICapability = 'inference' | 'transcription' | 'embeddings' | 'tts';

/**
 * One capability row: which endpoint fills it, and with which model.
 *
 * `servedTo` names the installed apps the instance would hand this to, so the row
 * says who is downstream rather than leaving the operator to guess.
 */
export interface AICapabilitySetting {
	endpointId?: string;
	model?: string;
	servedTo?: string[];
}

export interface AISettings {
	endpoints: AIEndpoint[];
	capabilities: Record<AICapability, AICapabilitySetting>;
}

/** The capabilities in the order the page lists them. */
export const AI_CAPABILITIES: AICapability[] = ['inference', 'transcription', 'tts', 'embeddings'];

/** Human names for the four capability rows, keyed by the contract name. */
export const AI_CAPABILITY_LABELS: Record<AICapability, string> = {
	inference: 'Chat',
	transcription: 'Speech to text',
	embeddings: 'Embeddings',
	tts: 'Text to speech',
};

export interface AIEndpointRequest {
	name: string;
	baseUrl: string;
	/**
	 * Omit to keep the stored credential. Send an empty string to clear it.
	 * The API never returns the key, only `hasApiKey`.
	 */
	apiKey?: string;
}

/** What the save stored, with the model list discovery produced. */
export type AIEndpointResponse = AIEndpoint;

export function fetchAISettings(): Promise<AISettings> {
	return get<AISettings>('/api/settings/ai');
}

export function createAIEndpoint(input: AIEndpointRequest): Promise<AIEndpointResponse> {
	return post<AIEndpointResponse>('/api/settings/ai/endpoints', input);
}

export function updateAIEndpoint(id: string, input: AIEndpointRequest): Promise<AIEndpointResponse> {
	return put<AIEndpointResponse>(`/api/settings/ai/endpoints/${id}`, input);
}

export function deleteAIEndpoint(id: string): Promise<void> {
	return del<void>(`/api/settings/ai/endpoints/${id}`);
}

/**
 * Re-read every endpoint's model list.
 *
 * The page calls this when the tab opens, so a server that gained a model since
 * the last visit shows it without the operator asking. Nothing is pruned from the
 * result and convergence never consults it.
 */
export function discoverAIModels(): Promise<void> {
	return post<void>('/api/settings/ai/discover', {});
}

export interface SetAICapabilityRequest {
	/** Empty switches the capability off and leaves the endpoint in the pool. */
	endpointId: string;
	/** Empty leaves the endpoint's own default model in force. */
	model: string;
}

export function setAICapability(
	capability: AICapability,
	data: SetAICapabilityRequest
): Promise<SetAICapabilityRequest> {
	return put<SetAICapabilityRequest>(`/api/settings/ai/capabilities/${capability}`, data);
}

// External apps. A launcher is a tile that opens a URL; a provider stands in
// for something Bloud does not run and wires into the integration graph.
export interface ExternalApp {
	id: string;
	kind: 'launcher' | 'provider';
	source: string;
	app?: string;
	name: string;
	url: string;
	icon: string;
	values?: Record<string, Record<string, string>>;
	secretContracts?: string[];
}

export interface ExternalProviderField {
	key: string;
	label: string;
	kind: 'value' | 'secret';
	required: boolean;
	/** Value the provider's catalog entry already declares; prefilled. */
	default?: string;
	help?: string;
}

export interface ExternalProviderContract {
	name: string;
	fields: ExternalProviderField[];
}

export interface ExternalProviderOption {
	app: string;
	displayName: string;
	description: string;
	installed: boolean;
	contracts: ExternalProviderContract[];
}

export function fetchExternalApps(): Promise<ExternalApp[]> {
	return get<ExternalApp[]>('/api/external-apps');
}

export function fetchExternalProviders(): Promise<ExternalProviderOption[]> {
	return get<ExternalProviderOption[]>('/api/external-apps/providers');
}

export function addExternalApp(input: {
	name: string;
	url: string;
	icon: string;
}): Promise<IntentResponse> {
	return post<IntentResponse>('/api/external-apps', { kind: 'launcher', ...input });
}

export function addExternalProvider(input: {
	app: string;
	name: string;
	url: string;
	icon?: string;
	values: Record<string, Record<string, string>>;
	secrets: Record<string, string>;
}): Promise<IntentResponse> {
	return post<IntentResponse>('/api/external-apps', {
		kind: 'provider',
		source: `app:${input.app}`,
		name: input.name,
		url: input.url,
		icon: input.icon ?? '',
		values: input.values,
		secrets: input.secrets,
	});
}

export function removeExternalApp(id: string): Promise<IntentResponse> {
	return del<IntentResponse>(`/api/external-apps/${id}`);
}

/**
 * One field group a PATCH may carry for an existing external app. Every key is
 * optional: the server merges the patch onto the stored record, so a field left
 * out keeps what it has rather than being blanked.
 *
 * `secrets` follows the same rule with sharper consequences. Omitting a
 * contract's credential means "keep the one on file", not "this provider has
 * none", because the list response never echoes a secret back and a form that
 * had to resend what it cannot read could only ever wipe it.
 */
export interface ExternalAppUpdate {
	name?: string;
	url?: string;
	icon?: string;
	values?: Record<string, Record<string, string>>;
	secrets?: Record<string, string>;
}

export function updateExternalApp(id: string, patch: ExternalAppUpdate): Promise<IntentResponse> {
	return patchRequest<IntentResponse>(`/api/external-apps/${id}`, patch);
}
