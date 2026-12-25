<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The endpoint pool: the list, and the form that adds or edits one entry.
 *
 * Discovery runs on the server as part of the save, so this component never offers
 * a "test connection" or "list models" action. It reports what the last discovery
 * found, or why it failed, and a reload of the tab re-reads every endpoint.
 */
import { AI_CAPABILITY_LABELS, type AIEndpoint } from '$lib/clients/settingsClient';
import type { AIPool } from '$lib/store';

	interface Props {
		pool: AIPool;
	}

	let { pool }: Props = $props();

	/** Which endpoint the form edits. Empty means the form is closed. */
	let editing = $state('');
	/** True while the form adds an endpoint, so the row being edited stays listed. */
	let adding = $state(false);

	let name = $state('');
	let baseUrl = $state('');
	let apiKey = $state('');

	/** The button that opened the form, so closing it returns focus there. */
	let returnFocus: HTMLElement | null = null;
	let nameInput = $state<HTMLInputElement | undefined>(undefined);

	const open = $derived(adding || editing !== '');
	const target = $derived(pool.endpoints.find((e) => e.id === editing));

	function startAdd(event: MouseEvent): void {
		returnFocus = event.currentTarget as HTMLElement;
		adding = true;
		editing = '';
		name = '';
		baseUrl = '';
		apiKey = '';
	}

	function startEdit(endpoint: AIEndpoint, event: MouseEvent): void {
		returnFocus = event.currentTarget as HTMLElement;
		editing = endpoint.id;
		adding = false;
		name = endpoint.name;
		baseUrl = endpoint.baseUrl;
		apiKey = '';
	}

	function close(): void {
		adding = false;
		editing = '';
		returnFocus?.focus();
		returnFocus = null;
	}

	// The form opens inline, so a keyboard user lands on the first field instead
	// of tabbing past the whole list again.
	$effect(() => {
		if (open && nameInput) nameInput.focus();
	});

	async function submit(): Promise<void> {
		const input = { name: name.trim(), baseUrl: baseUrl.trim(), apiKey: apiKey };
		const result =
			editing !== ''
				? await pool.edit(
						editing,
						// An empty key field means "keep what is stored", so an edit that
						// only renames an endpoint cannot silently drop its credential.
						apiKey === '' ? { name: input.name, baseUrl: input.baseUrl } : input
					)
				: await pool.add(input);
		// A refused save keeps the form and its typed values: the toast names the
		// reason, and closing would throw the correction away.
		if (result.ok) close();
	}
</script>

<section class="endpoints" data-ai-endpoints>
	<div class="list-head">
		<h3>Endpoints</h3>
		<button class="btn btn-secondary" type="button" onclick={startAdd} disabled={pool.busy}>
			Add endpoint
		</button>
	</div>

	{#if pool.endpoints.length === 0 && !adding}
		<p class="empty">
			No endpoints yet. Add an OpenAI-compatible server to give your apps a model.
		</p>
	{:else}
		<ul class="list">
			{#each pool.endpoints as endpoint (endpoint.id)}
				<li class="row" data-endpoint={endpoint.id}>
					<div class="identity">
						<span class="name">{endpoint.name}</span>
						<code class="url">{endpoint.baseUrl}</code>
						{#if endpoint.modelsError}
							<span class="status error" role="status">{endpoint.modelsError}</span>
						{:else}
							<span class="status">
								{endpoint.models?.length ?? 0} models
								{#if !endpoint.hasApiKey}
									<span class="muted"> · no key</span>
								{/if}
							</span>
						{/if}
					</div>
					<div class="actions">
						<button class="btn btn-secondary btn-sm" type="button" onclick={(e) => startEdit(endpoint, e)}>
							Edit
						</button>
						<button class="btn btn-danger btn-sm" type="button" onclick={() => pool.remove(endpoint.id)}>
							Remove
						</button>
					</div>
				</li>
			{/each}
		</ul>
	{/if}

	{#if open}
		<form class="form" onsubmit={(e) => { e.preventDefault(); submit(); }}>
			<h4>{editing === '' ? 'Add endpoint' : `Edit ${target?.name ?? 'endpoint'}`}</h4>

			<label>
				Name
				<input type="text" bind:value={name} bind:this={nameInput} placeholder="OpenAI" required />
			</label>

			<label>
				Address
				<input type="url" bind:value={baseUrl} placeholder="https://api.openai.com/v1" required />
			</label>

			<label>
				API key
				<input
					type="password"
					bind:value={apiKey}
					autocomplete="off"
					placeholder={target?.hasApiKey ? 'Stored: type a new one to replace it' : 'Optional'}
				/>
			</label>

			<p class="note">
				Bloud reads this endpoint's model list when you save. Every capability can
				use it: {AI_CAPABILITY_LABELS.inference.toLowerCase()},
				{AI_CAPABILITY_LABELS.transcription.toLowerCase()},
				{AI_CAPABILITY_LABELS.embeddings.toLowerCase()}, and
				{AI_CAPABILITY_LABELS.tts.toLowerCase()}.
			</p>

			<div class="form-actions">
				<button class="btn btn-primary" type="submit" disabled={pool.busy}>
					{editing === '' ? 'Add' : 'Save'}
				</button>
				<button class="btn btn-secondary" type="button" onclick={close}>Cancel</button>
			</div>
		</form>
	{/if}
</section>

<style>
	.endpoints {
		display: flex;
		flex-direction: column;
		gap: var(--space-xs);
	}

	.list-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-md);
	}

	.list-head h3 {
		margin: 0;
		font-size: 1rem;
	}

	.btn {
		padding: var(--space-sm) var(--space-lg);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		border: 1px solid transparent;
		border-radius: var(--radius-md);
		cursor: pointer;
		transition: all 0.15s ease;
	}

	/* The absence of a fill, not the accent at 60% opacity, which composites to a
	   mid-grey and reads as an enabled grey button. */
	.btn:disabled {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		border-color: var(--color-border);
		cursor: not-allowed;
		opacity: 1;
	}

	.btn-sm {
		padding: var(--space-xs) var(--space-sm);
		font-size: 0.8125rem;
	}

	.btn-primary {
		background: var(--color-accent);
		color: var(--color-on-accent);
	}

	.btn-secondary {
		background: var(--color-bg-elevated);
		color: var(--color-text);
		border-color: var(--color-border);
	}

	.btn-danger {
		background: var(--color-bg-elevated);
		color: var(--color-error);
		border-color: color-mix(in srgb, var(--color-error) 40%, transparent);
	}

	.btn-primary:hover:not(:disabled),
	.btn-secondary:hover:not(:disabled),
	.btn-danger:hover:not(:disabled) {
		opacity: 0.9;
	}

	/* The empty state stands in for a row, so it carries a row's padding. The
	   rule below it belongs to the first capability row, which puts its own space
	   above the line and none below: text with no bottom padding here lands on
	   the rule. */
	.empty {
		margin: var(--space-sm) 0 0;
		padding: 0 0 var(--space-sm);
		color: var(--color-text-secondary);
		font-size: 0.875rem;
	}

	.list {
		list-style: none;
		margin: var(--space-sm) 0 0;
		padding: 0;
		display: flex;
		flex-direction: column;
	}

	.row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: var(--space-md);
		align-items: center;
		padding: var(--space-sm) 0;
		border-top: 1px solid var(--color-border);
	}

	/* Name, address, and what discovery found stack in one column. The error text
	   is a whole Go error, and giving it its own middle column squeezed the
	   buttons off the row. */
	.identity {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-width: 0;
	}

	.name {
		font-weight: 600;
	}

	.url {
		/* A flex child would stretch the code chip to the row's width, and the
		   global `code` background would then read as a disabled text field. */
		align-self: flex-start;
		font-size: 0.75rem;
		color: var(--color-text-secondary);
		overflow-wrap: anywhere;
	}

	.status {
		font-size: 0.75rem;
		color: var(--color-text-secondary);
		overflow-wrap: anywhere;
	}

	.status.error {
		color: var(--color-error);
	}

	.muted {
		color: var(--color-text-secondary);
	}

	.actions {
		display: flex;
		gap: var(--space-xs);
	}

	.form {
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
		margin-top: var(--space-md);
		padding: var(--space-md);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.form h4 {
		margin: 0;
		font-size: 0.9375rem;
	}

	.form label {
		display: flex;
		flex-direction: column;
		gap: var(--space-xs);
		font-size: 0.875rem;
	}

	.form input {
		padding: var(--space-sm) var(--space-md);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.form input:focus-visible {
		outline: 2px solid var(--color-accent);
		outline-offset: 1px;
	}

	.form input::placeholder {
		color: var(--color-text-muted);
	}

	.note {
		margin: 0;
		font-size: 0.75rem;
		color: var(--color-text-secondary);
	}

	.form-actions {
		display: flex;
		gap: var(--space-xs);
	}

	@media (max-width: 640px) {
		.row {
			grid-template-columns: minmax(0, 1fr);
			gap: var(--space-xs);
		}
	}
</style>
