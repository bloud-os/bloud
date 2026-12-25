<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * One AI role card: what the role does, the endpoint that fills it, and the model.
 *
 * Both selects save on change. A role with no endpoint writes the empty choice,
 * which clears the model at the same time.
 */
import Icon from './Icon.svelte';
import type { AICapability, AICapabilitySetting, AIEndpoint } from '$lib/clients/settingsClient';
import {
	endpointModels,
	modelOptions,
	roleEndpointId,
	roleState,
	usesTypedModel
} from '$lib/utils/nextAiSettings';

interface Props {
	capability: AICapability;
	label: string;
	description: string;
	icon: string;
	endpoints: AIEndpoint[];
	selection: AICapabilitySetting;
	onchoose: (capability: AICapability, endpointId: string, model: string) => void;
}

let { capability, label, description, icon, endpoints, selection, onchoose }: Props = $props();

const endpointId = $derived(roleEndpointId(selection));
const models = $derived(endpointModels(endpoints, endpointId));
const typed = $derived(usesTypedModel(endpointId, models));
const options = $derived(modelOptions(selection.model ?? '', models));

function pickEndpoint(next: string): void {
	onchoose(capability, next, '');
}

function pickModel(model: string): void {
	onchoose(capability, endpointId, model);
}
</script>

<div class="role-card" data-capability={capability} data-state={roleState(endpointId)}>
	<span class="role-ic"><Icon name={icon} size={18} /></span>
	<div class="role-info">
		<b>{label}</b>
		<span>{description}</span>
		{#if endpointId === ''}
			<span class="visually-hidden">Not assigned</span>
		{/if}
	</div>
	<div class="role-controls">
		<select
			class="rsel"
			id={`endpoint-${capability}`}
			aria-label={`${label} endpoint`}
			value={endpointId}
			onchange={(e) => pickEndpoint(e.currentTarget.value)}
			disabled={endpoints.length === 0}
		>
			<option value="">No endpoint</option>
			{#each endpoints as endpoint (endpoint.id)}
				<option value={endpoint.id}>{endpoint.name}</option>
			{/each}
		</select>

		{#if typed}
			<input
				class="rsel typed"
				id={`model-${capability}`}
				type="text"
				value={selection.model ?? ''}
				placeholder="Model name"
				aria-label={`${label} model`}
				onchange={(e) => pickModel(e.currentTarget.value.trim())}
			/>
		{:else}
			<select
				class="rsel"
				id={`model-${capability}`}
				aria-label={`${label} model`}
				value={selection.model ?? ''}
				onchange={(e) => pickModel(e.currentTarget.value)}
				disabled={endpointId === '' || options.length === 0}
			>
				<option value="">No model</option>
				{#each options as model (model)}
					<option value={model}>{model}</option>
				{/each}
			</select>
		{/if}
	</div>
</div>

<style>
	.role-card {
		display: flex;
		align-items: center;
		gap: 11px;
		padding: 10px 11px;
		border-radius: 16px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
	}

	.role-ic {
		display: grid;
		place-items: center;
		flex: none;
		width: 36px;
		height: 36px;
		border-radius: 12px;
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
	}

	.role-info {
		flex: 1;
		min-width: 0;
	}

	.role-info > b {
		display: block;
		font-size: 0.79rem;
		font-weight: 600;
		line-height: 1.4;
	}

	.role-info > span {
		display: block;
		margin-top: 1px;
		font-size: 0.71rem;
		line-height: 1.4;
		color: var(--color-text-secondary);
	}

	.role-controls {
		display: flex;
		gap: 6px;
		flex: none;
	}

	.rsel {
		width: 126px;
		height: 38px;
		min-height: 38px;
		padding: 0 25px 0 9px;
		border: 1px solid var(--color-border-strong);
		border-radius: 11px;
		background-color: var(--color-bg-elevated);
		background-image: linear-gradient(45deg, transparent 50%, var(--color-text-muted) 50%),
			linear-gradient(135deg, var(--color-text-muted) 50%, transparent 50%);
		background-position:
			calc(100% - 14px) 16px,
			calc(100% - 9px) 16px;
		background-size: 5px 5px, 5px 5px;
		background-repeat: no-repeat;
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.74rem;
		appearance: none;
	}

	.rsel.typed {
		padding-right: 9px;
		background-image: none;
	}

	.rsel:disabled {
		opacity: 0.6;
		background-color: var(--color-bg-subtle);
		cursor: not-allowed;
	}

	.rsel::placeholder {
		color: var(--color-text-muted);
	}

	@media (max-width: 900px) {
		.role-card {
			flex-wrap: wrap;
		}

		.role-controls {
			width: 100%;
		}

		.role-controls .rsel {
			flex: 1;
			width: auto;
		}

		.rsel {
			height: 44px;
			min-height: 44px;
		}
	}
</style>
