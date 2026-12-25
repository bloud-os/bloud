<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Button from './Button.svelte';
	import Callout from './Callout.svelte';
	import Icon from './Icon.svelte';
	import TimeZonePicker from './TimeZonePicker.svelte';
	import { usePublicUrl, useTimezone } from '$lib/store';

	// The platform owns the draft, the read state and the consent gate. This
	// component owns the next-look markup only.
	const url = usePublicUrl();
	const zone = useTimezone();
	let copied = $state(false);

	async function copyAddress() {
		if (!url.edit) return;
		try {
			await navigator.clipboard.writeText(url.edit);
			copied = true;
		} catch {
			// Clipboard unavailable; the address stays on screen to copy by hand.
		}
	}
</script>

<div class="settings-groups">
	<section class="sgroup" aria-labelledby="settings-host">
		<h2 id="settings-host">Host address</h2>
		<div class="card">
			{#if url.loading}
				<p class="loading" role="status">Loading address...</p>
			{:else}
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

				<form
					class="address-form"
					onsubmit={(e) => {
						e.preventDefault();
						url.save();
					}}
				>
					<div class="field">
						<label for="next-public-address">Public address</label>
						<div class="inline">
							<input
								id="next-public-address"
								type="text"
								class="input"
								placeholder="https://bloud.example.com"
								aria-describedby={url.dirty
									? 'host-help address-warning-title'
									: 'host-help'}
								inputmode="url"
								autocomplete="off"
								autocapitalize="none"
								spellcheck="false"
								required
								bind:value={url.edit}
								oninput={() => (copied = false)}
							/>
							<Button
								variant="ghost"
								aria-label={copied ? 'Copied' : 'Copy address'}
								title={copied ? 'Copied' : 'Copy address'}
								onclick={() => void copyAddress()}
							>
								<Icon name={copied ? 'check-circle' : 'copy'} size={16} />
							</Button>
						</div>
						<p class="helper" id="host-help">
							The scheme and port belong to your proxy. Use the address you type in the
							browser, including <code>:8080</code> on this local setup.
						</p>
					</div>
					<div class="actions">
						<Button
							variant="primary"
							size="sm"
							type="submit"
							disabled={!url.dirty || !url.edit.trim() || url.blocked}
						>
							Save
						</Button>
					</div>
				</form>
				{#if copied}
					<span class="visually-hidden" role="status">
						Public address copied to the clipboard.
					</span>
				{/if}
			{/if}

			{#if url.error}
				<div class="error-message" role="alert">{url.error}</div>
			{/if}

			<div class="divider" aria-hidden="true"></div>
			<div class="field">
				<span class="field-label">Also reachable</span>
				<div class="chips-read">
					<span class="read-chip">localhost</span>
					<span class="read-chip">bloud.local</span>
				</div>
				<p class="helper">These built-in names always work and are not editable.</p>
			</div>
		</div>
	</section>

	<section class="sgroup" aria-labelledby="settings-timezone">
		<h2 id="settings-timezone">Time zone</h2>
		<div class="card">
			{#if zone.loading}
				<p class="loading" role="status">Loading time zone...</p>
			{:else}
				<p class="helper lead" id="timezone-help">
					{#if zone.localZone}
						Your browser is in <code>{zone.localZone}</code>. Apps that support a time
						zone use the one you save here.
					{:else}
						Apps that support a time zone use the one you save here.
					{/if}
				</p>

				{#if zone.dirty}
					<Callout titleId="timezone-warning-title" title="This restarts your apps">
						<p>
							A container's environment is fixed when it is created, so a new zone
							means Bloud recreates every container it manages, in dependency order.
							Expect a few seconds per app, and longer for a stack with a database in
							it. Nothing is deleted and nobody is signed out.
						</p>
						<label class="acknowledge">
							<input type="checkbox" bind:checked={zone.acknowledged} />
							I understand my apps will briefly restart.
						</label>
					</Callout>
				{/if}

				<form
					class="timezone-form"
					onsubmit={(e) => {
						e.preventDefault();
						zone.save();
					}}
				>
					<div class="field">
						<span class="field-label">Instance time zone</span>
						<div class="inline">
							<TimeZonePicker
								zones={zone.options}
								value={zone.edit}
								label="Instance time zone"
								describedby={`timezone-help${zone.dirty ? ' timezone-warning-title' : ''}`}
								onchange={(picked) => (zone.edit = picked)}
							/>
							<Button
								variant="ghost"
								disabled={!zone.suggestion}
								onclick={() => zone.useSuggestion()}
							>
								Use it
							</Button>
						</div>
						{#if zone.offset}
							<p class="helper">
								Right now that zone is <strong>{zone.offset}</strong> from UTC.
							</p>
						{/if}
					</div>
					<div class="actions">
						<Button variant="primary" size="sm" type="submit" disabled={!zone.dirty || zone.blocked}>
							Save
						</Button>
					</div>
				</form>
			{/if}

			{#if zone.error}
				<div class="error-message" role="alert">{zone.error}</div>
			{/if}
		</div>
	</section>
</div>

<style>
	.settings-groups {
		display: flex;
		flex-direction: column;
		gap: 20px;
		font-family: var(--font-sans);
		font-size: 13.5px;
		line-height: 1.45;
		color: var(--color-text);
	}

	.sgroup > h2 {
		margin: 0 0 6px 6px;
		font-family: var(--font-sans);
		font-size: 0.74rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.card {
		padding: 4px 16px 18px;
		background: var(--color-accent-softer);
		border: 1px solid var(--color-border);
		border-radius: 22px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.card :global(.callout) {
		margin-top: 10px;
		margin-bottom: 4px;
		border-radius: 14px;
	}

	.field {
		margin-top: 12px;
	}

	.field > label,
	.field-label {
		display: block;
		margin-bottom: 5px;
		font-size: 12px;
		font-weight: 600;
		color: var(--color-text-secondary);
	}

	.inline {
		display: flex;
		align-items: center;
		gap: 8px;
	}

	.inline .input {
		flex: 1;
		min-width: 0;
	}

	.input {
		height: 44px;
		width: 100%;
		padding: 0 13px;
		border: 1px solid var(--color-border-strong);
		border-radius: 12px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 13.5px;
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.input:focus {
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent-solid) 16%, transparent);
	}

	.input::placeholder {
		color: var(--color-text-muted);
	}

	.inline :global(.timezone-picker .timezone-input) {
		height: 44px;
		padding: 0 13px;
		border: 1px solid var(--color-border-strong);
		border-radius: 12px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 13.5px;
	}

	.inline :global(.timezone-picker .timezone-input:focus) {
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 4px color-mix(in srgb, var(--color-accent-solid) 16%, transparent);
	}

	.inline :global(.timezone-picker .timezone-list) {
		top: calc(100% + 4px);
		padding: 4px;
		border-color: var(--color-border-strong);
		border-radius: 14px;
	}

	.inline :global(.timezone-picker .timezone-option) {
		border-radius: 10px;
		font-family: var(--font-sans);
		font-size: 13px;
	}

	.actions {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 12px;
	}

	.helper {
		margin: 7px 0 0;
		font-size: 12px;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.helper.lead {
		margin-top: 12px;
	}

	.chips-read {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}

	.read-chip {
		padding: 5px 11px;
		border-radius: 999px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		font-size: 12px;
		color: var(--color-text-secondary);
	}

	.divider {
		height: 1px;
		margin: 16px 0;
		background: var(--color-border);
	}

	.loading {
		margin: 12px 0 0;
		padding: 20px 0;
		text-align: center;
		font-size: 13px;
		color: var(--color-text-muted);
	}

	.acknowledge {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-top: 4px;
		font-size: 12.5px;
		cursor: pointer;
	}

	.acknowledge input {
		width: 18px;
		height: 18px;
		accent-color: var(--color-warning);
	}

	.error-message {
		margin-top: 12px;
		padding: 10px 12px;
		border-radius: 14px;
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 25%, transparent);
		font-size: 12.5px;
		line-height: 1.45;
		color: var(--color-error);
	}

	@media (max-width: 900px) {
		.card {
			padding: 4px 13px 16px;
		}
	}
</style>
