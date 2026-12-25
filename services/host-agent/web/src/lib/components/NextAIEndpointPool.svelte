<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The next-look endpoint pool: the empty state, the list, and the inline form.
 *
 * The pool stores each save and reports the discovery result. This component
 * only opens the form for the row the operator picks and shows what the pool
 * holds.
 */
import Button from './Button.svelte';
import Icon from './Icon.svelte';
import NextAIEndpointForm from './NextAIEndpointForm.svelte';
import StatusDot from '$lib/next/StatusDot.svelte';
import type { AIEndpoint } from '$lib/clients/settingsClient';
import type { AIPool } from '$lib/store';
import { endpointStatus } from '$lib/utils/nextAiSettings';

interface Props {
	pool: AIPool;
}

let { pool }: Props = $props();

/** Which endpoint the form edits. Empty means the form edits nothing. */
let editing = $state('');
/** True while the form adds an endpoint. */
let adding = $state(false);
let returnFocus: HTMLElement | null = null;

const open = $derived(adding || editing !== '');
const target = $derived(pool.endpoints.find((endpoint) => endpoint.id === editing));

function rememberFocus(): void {
	returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
}

function startAdd(): void {
	rememberFocus();
	adding = true;
	editing = '';
}

function startEdit(endpoint: AIEndpoint): void {
	rememberFocus();
	adding = false;
	editing = endpoint.id;
}

function close(): void {
	adding = false;
	editing = '';
	returnFocus?.focus();
	returnFocus = null;
}

function removeEndpoint(endpoint: AIEndpoint): void {
	if (editing === endpoint.id) close();
	pool.remove(endpoint.id);
}
</script>

<section class="endpoints" data-ai-endpoints>
	{#if pool.endpoints.length === 0}
		<div class="ai-empty">
			<span class="eicon"><Icon name="plug" size={18} /></span>
			<div class="etxt">
				<b>No endpoints yet.</b>
				<span>Add an OpenAI-compatible server to give your apps a model.</span>
			</div>
			<span class="empty-action">
				<Button variant="ghost" size="sm" onclick={startAdd} disabled={pool.busy}>
					Add endpoint
				</Button>
			</span>
		</div>
	{:else}
		<ul class="ep-list">
			{#each pool.endpoints as endpoint (endpoint.id)}
				{@const status = endpointStatus(endpoint)}
				<li class="ep-row" data-endpoint={endpoint.id}>
					<StatusDot tone={status.tone} size={8} />
					<div class="ep-info">
						<b>{endpoint.name}</b>
						<code class="epu">{endpoint.baseUrl}</code>
						{#if endpoint.modelsError}
							<span class="status error" role="status">{endpoint.modelsError}</span>
						{/if}
					</div>
					<span class="badge {status.tone}" title={status.detail}>{status.label}</span>
					<div class="ep-actions">
						<Button variant="ghost" size="sm" onclick={() => startEdit(endpoint)}>Edit</Button>
						<Button variant="danger" size="sm" onclick={() => removeEndpoint(endpoint)}>
							Remove
						</Button>
					</div>
				</li>
			{/each}
		</ul>
		<div class="ep-add">
			<Button variant="ghost" size="sm" onclick={startAdd} disabled={pool.busy}>
				Add another endpoint
			</Button>
		</div>
	{/if}

	{#if open}
		{#key adding ? 'add' : editing}
			<NextAIEndpointForm {pool} endpoint={target} onclose={close} />
		{/key}
	{/if}
</section>

<style>
	.endpoints {
		display: flex;
		flex-direction: column;
	}

	.ai-empty {
		display: flex;
		align-items: center;
		gap: 12px;
		padding: 13px 14px;
		border: 1px dashed var(--color-border-strong);
		border-radius: 16px;
		background: var(--color-bg-elevated);
	}

	.eicon {
		display: grid;
		place-items: center;
		flex: none;
		width: 38px;
		height: 38px;
		border-radius: 12px;
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.etxt {
		flex: 1;
		min-width: 0;
	}

	.etxt b {
		display: block;
		font-size: 0.79rem;
		font-weight: 600;
	}

	.etxt span {
		display: block;
		margin-top: 1px;
		font-size: 0.74rem;
		line-height: 1.4;
		color: var(--color-text-secondary);
	}

	.empty-action {
		flex: none;
	}

	.ep-list {
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.ep-row {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 10px 12px;
		border: 1px solid var(--color-border);
		border-radius: 14px;
		background: var(--color-bg-elevated);
	}

	.ep-info {
		flex: 1;
		min-width: 0;
	}

	.ep-info b {
		display: block;
		font-size: 0.79rem;
		font-weight: 600;
	}

	.epu {
		display: block;
		padding: 0;
		border-radius: 0;
		background: transparent;
		font-family: var(--font-sans);
		font-size: 0.71rem;
		color: var(--color-text-muted);
		overflow-wrap: anywhere;
	}

	.status {
		display: block;
		margin-top: 2px;
		font-size: 0.71rem;
		color: var(--color-text-secondary);
		overflow-wrap: anywhere;
	}

	.status.error {
		color: var(--color-error);
	}

	.badge {
		display: inline-flex;
		align-items: center;
		flex: none;
		padding: 2px 8px;
		border-radius: 999px;
		font-size: 0.65rem;
		font-weight: 600;
		letter-spacing: 0.01em;
	}

	.badge.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.badge.bad {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.ep-actions {
		display: flex;
		flex: none;
		gap: 6px;
	}

	.ep-add {
		margin-top: 8px;
	}

	@media (max-width: 520px) {
		.ai-empty {
			flex-direction: column;
			align-items: flex-start;
		}

		.ep-row {
			flex-wrap: wrap;
		}

		.ep-info {
			flex-basis: calc(100% - 18px);
		}

		.ep-actions {
			width: 100%;
			justify-content: flex-end;
		}
	}
</style>
