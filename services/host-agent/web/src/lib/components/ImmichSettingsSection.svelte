<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import {
		fetchImmichAPIKeyStatus,
		saveImmichAPIKey,
		clearImmichAPIKey
	} from '$lib/clients/settingsClient';
	import type { HttpError } from '$lib/clients/httpClient';

	// The section owns its own state: one boolean and one draft key. There is
	// no platform store to plug into, because the key never leaves the server:
	// the input starts empty on every load and is never prefilled.
	let loading = true;
	let configured = false;
	let key = '';
	let saving = false;
	let error = '';

	onMount(async () => {
		try {
			const status = await fetchImmichAPIKeyStatus();
			configured = status.configured;
		} catch {
			error = 'Could not load the Immich API key status.';
		} finally {
			loading = false;
		}
	});

	function errorMessage(e: unknown, fallback: string): string {
		const err = e as HttpError;
		return err?.message || fallback;
	}

	async function save() {
		saving = true;
		error = '';
		try {
			const status = await saveImmichAPIKey(key);
			configured = status.configured;
			// The input is cleared after a save: the server keeps the key, and
			// the field never echoes it back.
			key = '';
		} catch (e) {
			error = errorMessage(e, 'Could not save the Immich API key.');
		} finally {
			saving = false;
		}
	}

	async function clear() {
		saving = true;
		error = '';
		try {
			const status = await clearImmichAPIKey();
			configured = status.configured;
		} catch (e) {
			error = errorMessage(e, 'Could not clear the Immich API key.');
		} finally {
			saving = false;
		}
	}
</script>

<section class="section immich-section">
	<h2>Immich API key</h2>
	<p class="section-description">
		A key for the Immich MCP tools, from the Immich account that owns the
		photos. Immich scopes photo reads to the account that holds the key,
		so a key from another account sees an empty library.
	</p>

	{#if loading}
		<div class="loading-state"><p>Loading key status...</p></div>
	{:else}
		<p class="helper">
			The key comes from Immich -&gt; Account Settings -&gt; API Keys.
			Create it from the account that owns the photos, then paste it here.
		</p>

		{#if configured}
			<p class="configured-state">
				An operator key is stored. The Immich MCP tools use it.
			</p>
		{/if}

		<form class="immich-form" onsubmit={(e) => { e.preventDefault(); save(); }}>
			<input
				type="password"
				class="immich-input"
				placeholder="Paste an Immich API key"
				aria-label="Immich API key"
				autocomplete="off"
				spellcheck="false"
				required
				bind:value={key}
			/>
			<button class="btn btn-primary" type="submit" disabled={saving || key.trim() === ''}>
				Save
			</button>
			{#if configured}
				<button class="btn" type="button" disabled={saving} onclick={clear}>
					Clear
				</button>
			{/if}
		</form>

		<p class="consequence">
			Clear removes the stored key. The Immich MCP tools go back to the key
			Bloud minted from its internal admin account, which owns no photos.
			To revoke the key everywhere, delete it in Immich as well.
		</p>
	{/if}

	{#if error}
		<div class="error-message" role="alert">{error}</div>
	{/if}
</section>

<style>
	/* The section shell (measure, heading) comes from `base.css`, where every
	   settings section reads the same rule. */
	.section-description {
		margin: 0 0 var(--space-md) 0;
		color: var(--color-text-secondary);
		font-size: 0.9375rem;
		line-height: 1.5;
	}

	.loading-state {
		padding: var(--space-xl);
		text-align: center;
		color: var(--color-text-muted);
	}

	.helper {
		margin: 0 0 var(--space-md) 0;
		font-size: 0.875rem;
		color: var(--color-text-secondary);
	}

	.configured-state {
		margin: 0 0 var(--space-md) 0;
		font-size: 0.875rem;
		color: var(--color-text);
	}

	.immich-form {
		display: flex;
		gap: var(--space-sm);
		max-width: 32rem;
	}

	.immich-input {
		flex: 1;
		padding: var(--space-sm) var(--space-md);
		font-family: var(--font-mono);
		font-size: 0.875rem;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		background: var(--color-bg-elevated);
		color: var(--color-text);
	}

	.immich-input:focus {
		border-color: var(--color-accent);
	}

	.immich-input::placeholder {
		color: var(--color-text-muted);
	}

	.btn {
		padding: var(--space-sm) var(--space-lg);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		border: 1px solid transparent;
		border-radius: var(--radius-md);
		cursor: pointer;
		transition: all 0.15s ease;
		align-self: flex-start;
	}

	.btn:disabled {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		border-color: var(--color-border);
		cursor: not-allowed;
		opacity: 1;
	}

	.btn-primary {
		background: var(--color-accent);
		color: var(--color-on-accent);
	}

	.btn-primary:hover:not(:disabled) {
		opacity: 0.9;
	}

	.consequence {
		margin: var(--space-md) 0 0 0;
		font-size: 0.8125rem;
		color: var(--color-text-muted);
		line-height: 1.5;
	}

	.error-message {
		margin-top: var(--space-md);
		padding: var(--space-sm) var(--space-md);
		font-size: 0.875rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		border-radius: var(--radius-md);
	}

	/* The input and the buttons are a row that does not fit a phone. Below the
	   width where they fit they stack, with the buttons stretched so they stay
	   thumb-sized targets. */
	@media (max-width: 480px) {
		.immich-form {
			flex-direction: column;
			align-items: stretch;
		}

		.immich-form .btn {
			align-self: stretch;
		}
	}
</style>
