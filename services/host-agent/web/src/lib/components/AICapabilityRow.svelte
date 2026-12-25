<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * One capability row: which endpoint fills it, and with which model.
 *
 * The row saves on change rather than behind a Save button. Both controls are
 * selects over a list the server produced, so there is no half-typed value to
 * protect, and a row that needs a second click reads as an unsaved form.
 */
import type { AICapability, AICapabilitySetting, AIEndpoint } from '$lib/clients/settingsClient';

	interface Props {
		capability: AICapability;
		label: string;
		description: string;
		endpoints: AIEndpoint[];
		selection: AICapabilitySetting;
		onchoose: (capability: AICapability, endpointId: string, model: string) => void;
	}

	let { capability, label, description, endpoints, selection, onchoose }: Props = $props();

	const endpointId = $derived(selection.endpointId ?? '');
	const models = $derived(
		endpoints.find((e) => e.id === endpointId)?.models ?? []
	);
	const served = $derived(selection.servedTo ?? []);

	/**
	 * True when the chosen endpoint reported no models to choose from.
	 *
	 * `/models` is optional in the OpenAI-compatible world, and a server that
	 * answers `/chat/completions` perfectly can still 404 it. Without a typed
	 * fallback the operator could add such a server and never name a model for
	 * it, so the row swaps the select for a text field instead of going dead.
	 */
	const typed = $derived(endpointId !== '' && models.length === 0);

	/**
	 * A model list is a display convenience, so a stored model that is not in it
	 * stays selectable rather than vanishing from the row.
	 */
	const modelOptions = $derived(
		selection.model && !models.includes(selection.model) ? [selection.model, ...models] : models
	);

	function pickEndpoint(next: string): void {
		// A new endpoint has no reason to keep the old endpoint's model, so the row
		// drops it and the operator picks from the list that endpoint reported.
		onchoose(capability, next, '');
	}
</script>

<div class="capability" data-capability={capability}>
	<div class="heading">
		<label for={`endpoint-${capability}`}>{label}</label>
		<p class="description">{description}</p>
	</div>

	<div class="controls">
		<select
			id={`endpoint-${capability}`}
			value={endpointId}
			onchange={(e) => pickEndpoint(e.currentTarget.value)}
			disabled={endpoints.length === 0}
		>
			<option value="">Not used</option>
			{#each endpoints as endpoint (endpoint.id)}
				<option value={endpoint.id}>{endpoint.name}</option>
			{/each}
		</select>

		{#if typed}
			<input
				id={`model-${capability}`}
				type="text"
				value={selection.model ?? ''}
				placeholder="model name the server accepts"
				onchange={(e) => onchoose(capability, endpointId, e.currentTarget.value.trim())}
				aria-label={`${label} model`}
			/>
		{:else}
			<select
				id={`model-${capability}`}
				value={selection.model ?? ''}
				onchange={(e) => onchoose(capability, endpointId, e.currentTarget.value)}
				disabled={endpointId === '' || modelOptions.length === 0}
				aria-label={`${label} model`}
			>
				<option value="">Endpoint default</option>
				{#each modelOptions as model (model)}
					<option value={model}>{model}</option>
				{/each}
			</select>
		{/if}
	</div>

	<p class="served">
		{#if endpointId === ''}
			Nothing fills this yet.
		{:else if served.length > 0}
			Used by {served.join(', ')}
		{:else}
			No installed app asks for it.
		{/if}
	</p>
</div>

<style>
	.capability {
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
		padding: var(--space-md) 0;
		border-top: 1px solid var(--color-border);
	}

	.heading {
		margin: 0;
	}

	.heading label {
		display: block;
		font-weight: 600;
	}

	.description {
		margin: var(--space-xs) 0 0;
		font-size: 0.8125rem;
		color: var(--color-text-secondary);
	}

	/* Two selects side by side, each naming one half of the choice: which server,
	   and which of its models. They share the row's width rather than the label's
	   column, because a select holding a model id needs the room. */
	.controls {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(min(100%, 220px), 1fr));
		gap: var(--space-sm);
	}

	.controls select,
	.controls input {
		min-width: 0;
		padding: var(--space-sm) var(--space-md);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.controls select:focus-visible,
	.controls input:focus-visible {
		outline: 2px solid var(--color-accent);
		outline-offset: 1px;
	}

	.controls select:disabled {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		cursor: not-allowed;
	}

	.served {
		margin: 0;
		font-size: 0.75rem;
		color: var(--color-text-secondary);
	}
</style>
