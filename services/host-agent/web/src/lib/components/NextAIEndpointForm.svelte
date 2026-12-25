<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The form that adds or edits one AI endpoint.
 *
 * Discovery runs on the server as part of the save. A refused save keeps the
 * form and its typed values so the operator can correct them.
 */
import { onMount } from 'svelte';
import Button from './Button.svelte';
import { AI_CAPABILITY_LABELS, type AIEndpoint } from '$lib/clients/settingsClient';
import type { AIPool } from '$lib/store';

interface Props {
	pool: AIPool;
	/** The endpoint to edit. Omit to add a new one. */
	endpoint?: AIEndpoint;
	onclose: () => void;
}

let { pool, endpoint = undefined, onclose }: Props = $props();

const adding = $derived(endpoint === undefined);

let name = $state('');
let baseUrl = $state('');
let apiKey = $state('');
let nameInput = $state<HTMLInputElement | undefined>(undefined);

onMount(() => {
	name = endpoint?.name ?? '';
	baseUrl = endpoint?.baseUrl ?? '';
	nameInput?.focus();
});

async function submit(): Promise<void> {
	const input = { name: name.trim(), baseUrl: baseUrl.trim(), apiKey };
	const result =
		endpoint === undefined
			? await pool.add(input)
			: await pool.edit(
					endpoint.id,
					// An empty key field means "keep what is stored", so an edit that
					// only renames an endpoint cannot silently drop its credential.
					apiKey === '' ? { name: input.name, baseUrl: input.baseUrl } : input
				);
	if (result.ok) onclose();
}
</script>

<form
	class="ep-form"
	onsubmit={(e) => {
		e.preventDefault();
		void submit();
	}}
>
	<h3>{adding ? 'Add endpoint' : `Edit ${endpoint?.name ?? 'endpoint'}`}</h3>

	<div class="form-grid">
		<label class="field">
			<span>Name</span>
			<input type="text" bind:value={name} bind:this={nameInput} placeholder="OpenAI" required />
		</label>

		<label class="field">
			<span>Address</span>
			<input type="url" bind:value={baseUrl} placeholder="https://api.openai.com/v1" required />
		</label>

		<label class="field full">
			<span>API key</span>
			<input
				type="password"
				bind:value={apiKey}
				autocomplete="off"
				placeholder={endpoint?.hasApiKey ? 'Stored: type a new one to replace it' : 'Optional'}
			/>
		</label>
	</div>

	<p class="note">
		Bloud reads this endpoint's model list when you save. Every capability can use it:
		{AI_CAPABILITY_LABELS.inference.toLowerCase()},
		{AI_CAPABILITY_LABELS.transcription.toLowerCase()},
		{AI_CAPABILITY_LABELS.embeddings.toLowerCase()}, and
		{AI_CAPABILITY_LABELS.tts.toLowerCase()}.
	</p>

	<div class="actions">
		<Button variant="primary" size="sm" type="submit" disabled={pool.busy}>
			{adding ? 'Add' : 'Save'}
		</Button>
		<Button variant="ghost" size="sm" onclick={onclose}>Cancel</Button>
	</div>
</form>

<style>
	.ep-form {
		margin-top: 12px;
		padding: 14px;
		border: 1px solid var(--color-border);
		border-radius: 16px;
		background: var(--color-bg-elevated);
	}

	.ep-form h3 {
		margin: 0 0 10px;
		font-size: 0.79rem;
		font-weight: 600;
	}

	.form-grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 10px;
	}

	.form-grid .full {
		grid-column: 1 / -1;
	}

	.field {
		display: flex;
		flex-direction: column;
		gap: 5px;
	}

	.field > span {
		font-size: 0.71rem;
		font-weight: 600;
		color: var(--color-text-secondary);
	}

	.field input {
		width: 100%;
		height: 44px;
		min-height: 44px;
		padding: 0 13px;
		border: 1px solid var(--color-border-strong);
		border-radius: 12px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.79rem;
	}

	.field input::placeholder {
		color: var(--color-text-muted);
	}

	.note {
		margin: 10px 0 0;
		font-size: 0.71rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
		margin-top: 12px;
	}

	@media (max-width: 900px) {
		.form-grid {
			grid-template-columns: 1fr;
		}
	}
</style>
