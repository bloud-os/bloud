<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Callout from './Callout.svelte';
	import IconButton from './IconButton.svelte';
	import { usePublicUrl } from '$lib/store';

	// The platform owns the store, the draft, the read state and the consent gate.
	// This component owns the markup.
	const url = usePublicUrl();
	let copied = $state(false);

	async function copyAddress() {
		if (!url.edit) return;
		try {
			await navigator.clipboard.writeText(url.edit);
			copied = true;
		} catch {
			// Clipboard unavailable; the address stays on screen to select by hand.
		}
	}
</script>

<section class="section address-section">
	<h2>Host</h2>
	<p class="section-description">
		Where you reach this Bloud from outside. The scheme and the port belong
		to the proxy: set them to whatever answers there, not to what Bloud
		listens on internally.
	</p>

	{#if url.loading}
		<div class="loading-state"><p>Loading address...</p></div>
	{:else}
		<!-- The consequence used to be the last sentence of the paragraph above,
		     in the same type and colour as the explanation, and a user could save
		     without ever meeting it. Saving this field restarts every app on the
		     instance, so it is now a callout that only appears when the value has
		     actually changed, states the blast radius, and has to be acknowledged
		     before Save works. The input is described by it, so the warning is read
		     with the field rather than hoping the user scrolled past it. -->
		{#if url.dirty}
			<Callout titleId="address-warning-title" title="This restarts your apps">
				<p>
					A new address means new SSO URLs. Bloud re-registers the redirect URIs
					and the issuer baked into every app, and restarts each one so they pick
					the new values up. Expect a few seconds per app, in dependency order.
					Nothing is deleted and nobody is signed out.
				</p>
				<label class="acknowledge">
					<input type="checkbox" bind:checked={url.acknowledged} />
					I understand my apps will briefly restart.
				</label>
			</Callout>
		{/if}

		<form class="address-form" onsubmit={(e) => { e.preventDefault(); url.save(); }}>
			<input
				type="text"
				class="address-input"
				placeholder="https://bloud.example.com"
				aria-label="Public address"
				aria-describedby={url.dirty ? 'address-warning-title' : undefined}
				inputmode="url"
				autocomplete="off"
				autocapitalize="none"
				spellcheck="false"
				required
				bind:value={url.edit}
				oninput={() => (copied = false)}
			/>
			<IconButton
				icon={copied ? 'check-circle' : 'copy'}
				title={copied ? 'Copied' : 'Copy address'}
				onclick={() => void copyAddress()}
			/>
			<button
				class="btn btn-primary"
				type="submit"
				disabled={!url.dirty || !url.edit.trim() || url.blocked}
			>
				Save
			</button>
		</form>
		{#if copied}
			<span class="visually-hidden" role="status">Public address copied to the clipboard.</span>
		{/if}
	{/if}

	{#if url.error}
		<div class="error-message" role="alert">{url.error}</div>
	{/if}
</section>

<style>
	/* The section shell (measure, heading) comes from `base.css`, where every
	   settings section reads the same rule. Address is the first section, so it
	   has no separator above it. */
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

	.address-form {
		display: flex;
		gap: var(--space-sm);
		max-width: 32rem;
	}

	/* The acknowledgement lives here; the plate, the icon, and the wording style
	   come from `Callout`, which both restart-the-world settings share. */
	.acknowledge {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		margin-top: var(--space-xs);
		font-size: 0.875rem;
		cursor: pointer;
	}

	.acknowledge input {
		width: 18px;
		height: 18px;
		accent-color: var(--color-warning);
	}

	.address-input {
		flex: 1;
		padding: var(--space-sm) var(--space-md);
		font-family: var(--font-mono);
		font-size: 0.875rem;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		background: var(--color-bg-elevated);
		color: var(--color-text);
	}

	.address-input:focus {
				border-color: var(--color-accent);
	}

	.address-input::placeholder {
		color: var(--color-text-muted);
	}

	.address-input:disabled {
		opacity: 0.6;
		cursor: not-allowed;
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

	/* Matches Button.svelte's disabled treatment: the absence of a fill, not the
	   accent at 60% opacity (which composites to a mid-grey and reads as an
	   enabled grey button). */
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

	.error-message {
		margin-top: var(--space-md);
		padding: var(--space-sm) var(--space-md);
		font-size: 0.875rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		border-radius: var(--radius-md);
	}

	/* The address row is an input and a button side by side, which is 32rem of
	   intent in a 390px viewport. Below the width where they fit they stack, with
	   the button stretched so it stays a thumb-sized target. */
	@media (max-width: 480px) {
		.address-form {
			flex-direction: column;
			align-items: stretch;
		}

		.address-form :global(.icon-btn) {
			align-self: flex-start;
		}

		.address-form .btn {
			align-self: stretch;
		}
	}
</style>
