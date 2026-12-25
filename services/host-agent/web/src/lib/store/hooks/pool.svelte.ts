// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The AI endpoint pool, as the settings tab uses it.
 *
 * The pool and the four capability rows are one read and one write each, so one
 * hook carries both. What lives here is the payload shape and the "omitted key
 * means keep it" rule, so the component only has to draw a list and four selects.
 */

import { onMount } from 'svelte';
import type {
	AICapability,
	AICapabilitySetting,
	AIEndpoint,
	AIEndpointRequest,
	AISettings
} from '$lib/clients/settingsClient';
import { select } from '../bindings.svelte';
import type { Readable } from '../bindings.svelte';
import type { CommandResult } from '../runner';
import { commands } from '../commands';
import { isLoading, readError } from '../field.svelte';
import { aiView } from '../selectors';
import type { ResourceView } from '../selectors';

const EMPTY: AICapabilitySetting = {};

export interface AIPool {
	readonly endpoints: AIEndpoint[];
	readonly loading: boolean;
	/** True while any pool write is in flight, so the form cannot stack two. */
	readonly busy: boolean;
	readonly error: string;
	capability(capability: AICapability): AICapabilitySetting;
	/** The save, so a form can keep its typed values when the server refuses. */
	add(input: AIEndpointRequest): Promise<CommandResult<AIEndpoint>>;
	edit(id: string, input: AIEndpointRequest): Promise<CommandResult<AIEndpoint>>;
	remove(id: string): void;
	/** Point a capability at an endpoint and model. An empty id switches it off. */
	choose(capability: AICapability, endpointId: string, model: string): void;
	/** Re-read every endpoint's model list. The tab calls this on open. */
	refreshModels(): void;
}

class Pool implements AIPool {
	constructor(private readonly view: Readable<ResourceView<AISettings>>) {}

	get endpoints(): AIEndpoint[] {
		return this.view.current.value?.endpoints ?? [];
	}
	get loading(): boolean {
		return isLoading(this.view.current);
	}
	get busy(): boolean {
		return this.view.current.pending;
	}
	get error(): string {
		return readError(this.view.current);
	}

	capability(capability: AICapability): AICapabilitySetting {
		return this.view.current.value?.capabilities[capability] ?? EMPTY;
	}

	add(input: AIEndpointRequest): Promise<CommandResult<AIEndpoint>> {
		return commands.addAIEndpoint(input);
	}

	edit(id: string, input: AIEndpointRequest): Promise<CommandResult<AIEndpoint>> {
		return commands.editAIEndpoint(id, input);
	}

	remove(id: string): void {
		commands.removeAIEndpoint(id);
	}

	choose(capability: AICapability, endpointId: string, model: string): void {
		commands.selectAICapability(capability, { endpointId, model: model.trim() });
	}

	refreshModels(): void {
		commands.refreshAIModels();
	}
}

export interface AIPoolOptions {
	/**
	 * Re-read every endpoint's model list on mount. The settings tab needs the
	 * discovery; a screen that only needs the configured endpoint reads the pool.
	 */
	refreshModels?: boolean;
}

/** The pool, loaded on mount and its model lists re-read once when asked. */
export function useAIPool(options: AIPoolOptions = {}): AIPool {
	const view = select(aiView);
	const pool = new Pool(view);
	onMount(() => {
		commands.loadAISettings();
		if (options.refreshModels !== false) commands.refreshAIModels();
	});
	return pool;
}
