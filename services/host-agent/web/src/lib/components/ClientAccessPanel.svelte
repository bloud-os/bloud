<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ClientAccessPanel renders the credentials an installed app publishes for a
	// client a human holds, entirely from the descriptor the backend returns.
	//
	// There is no per-app code here by design. The panel asks the generic
	// client-credentials endpoint what the app declared and renders that, so a
	// second app adopting the pattern needs no frontend change. If the app
	// declares nothing, the panel renders nothing.
	import Button from './Button.svelte';
	import { canReveal, rotateAllowed, type Descriptor } from '$lib/clientAccess';
	import { isAdmin, select, useClientAccess } from '$lib/store';

	const admin = select(isAdmin);
	const access = useClientAccess();

	interface Props {
		appName: string;
	}

	let { appName }: Props = $props();

	let descriptors = $derived(access.descriptors);
	let loading = $derived(access.loading);
	let busy = $derived(access.busy);
	let error = $derived(access.error);
	let revealed = $derived(access.revealed);
	let copied = $state<string | null>(null);

	// The panel only ever shows for an admin, and only after the app is
	// installed, so a non-admin never triggers a request that would 403.
	$effect(() => {
		if (!appName || !admin.current) return;
		void access.load(appName);
	});

	function reveal(name: string) {
		void access.reveal(appName, name);
	}

	function rotate(name: string) {
		void access.rotate(appName, name);
	}

	function revoke(name: string) {
		void access.revoke(appName, name);
	}

	async function copy(name: string) {
		const value = revealed[name];
		if (!value) return;
		try {
			await navigator.clipboard.writeText(value);
			copied = name;
			setTimeout(() => (copied = null), 2000);
		} catch {
			access.setError('Could not copy to the clipboard.');
		}
	}

	function confirmRevoke(name: string): boolean {
		const label = labelFor(name);
		return window.confirm(
			`End every active session for ${label}?\n\n` +
				'Every device signed in to this app will be logged out, including yours.'
		);
	}

	function confirmRotate(cred: Descriptor): boolean {
		const consequence = cred.revokesSessions
			? 'Every device signed in to this app will be logged out. You will get a new one to sign in with.'
			: "Bloud cannot end this app's sessions, so this rotate does not revoke " +
				'them. Give the new value to whatever uses this credential. The old ' +
				'one stops working.';
		return window.confirm(`Rotate ${cred.label || cred.secret}?\n\n${consequence}`);
	}

	function labelFor(name: string): string {
		return descriptors.find((d) => d.secret === name)?.label || name;
	}
</script>

{#if admin.current}
	{#if error}
		<div class="error-message" role="alert">{error}</div>
	{/if}

	{#if loading}
		<p class="loading-state">Loading client access...</p>
	{:else if descriptors.length > 0}
		{#each descriptors as cred (cred.secret)}
		<div class="credential">
			<div class="credential-head">
				<span class="credential-label">{cred.label}</span>
				{#if cred.reveal === 'once' && cred.revealed}
					<span class="pill pill-muted">shown once</span>
				{:else if cred.reveal === 'never'}
					<span class="pill pill-muted">not shown</span>
				{/if}
			</div>

			{#if cred.reaches}
				<p class="credential-reaches">{cred.reaches}</p>
			{/if}

			<div class="credential-actions">
				{#if !revealed[cred.secret] && canReveal(cred)}
					<Button variant="primary" size="sm" onclick={() => reveal(cred.secret)} disabled={busy !== null}>
						{busy === cred.secret ? 'Revealing…' : 'Reveal'}
					</Button>
				{/if}
				{#if rotateAllowed(cred)}
					<Button
						variant="secondary"
						size="sm"
						onclick={() => confirmRotate(cred) && rotate(cred.secret)}
						disabled={busy !== null}
					>
						{busy === cred.secret ? 'Rotating…' : 'Rotate'}
					</Button>
				{/if}
				{#if cred.revokesSessions}
					<Button
						variant="danger"
						size="sm"
						onclick={() => confirmRevoke(cred.secret) && revoke(cred.secret)}
						disabled={busy !== null}
					>
						Revoke sessions
					</Button>
				{/if}
			</div>

			{#if revealed[cred.secret]}
				<div class="revealed-value">
					<code>{revealed[cred.secret]}</code>
					<Button variant="secondary" size="sm" onclick={() => copy(cred.secret)}>
						{copied === cred.secret ? 'Copied' : 'Copy'}
					</Button>
				</div>
				{#if cred.reveal === 'once'}
					<p class="hint">
						This value will not be shown again. If you lose it, rotate to get one
						that can be shown.
						{#if cred.revokesSessions}Rotating logs out every signed-in device.{/if}
					</p>
				{/if}
			{:else if cred.revealed && cred.reveal === 'once'}
				<p class="hint">
					This value was already revealed and cannot be shown again. Rotate to
					get a new one you can reveal.
				</p>
			{/if}

			<p class="hint">
				{#if cred.revokesSessions}
					Rotating issues a new value and revokes every live session. Devices
					signed in with the old one must sign in again.
				{:else}
					Rotating issues a new value. Bloud cannot end this app's sessions, so
					nothing is revoked here. Give the new value to whatever uses it.
				{/if}
			</p>
		</div>
	{/each}
	{/if}
{/if}

<style>
	.loading-state {
		padding: var(--space-xl);
		text-align: center;
		color: var(--color-text-muted);
		font-size: 0.9375rem;
	}

	.credential {
		padding: var(--space-lg);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		margin-bottom: var(--space-md);
	}

	.credential-head {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		margin-bottom: var(--space-xs);
	}

	.credential-label {
		font-size: 0.9375rem;
		font-weight: 500;
	}

	.credential-reaches {
		margin: 0 0 var(--space-md) 0;
		color: var(--color-text-secondary);
		font-size: 0.875rem;
		line-height: 1.5;
	}

	.revealed-value {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		margin: var(--space-sm) 0;
	}

	.revealed-value code {
		flex: 1;
		padding: var(--space-sm) var(--space-md);
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		font-family: var(--font-mono);
		font-size: 0.8125rem;
		word-break: break-all;
	}

	.hint {
		margin: var(--space-sm) 0 0 0;
		font-size: 0.8125rem;
		line-height: 1.4;
		color: var(--color-text-muted);
	}

	.credential-actions {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		margin-top: var(--space-md);
	}

	.pill {
		display: inline-block;
		padding: 2px 8px;
		border-radius: 9999px;
		font-size: 0.6875rem;
		font-weight: 500;
		vertical-align: middle;
	}

	.pill-muted {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		border: 1px solid var(--color-border);
	}

	.error-message {
		margin-bottom: var(--space-md);
		padding: var(--space-sm) var(--space-md);
		font-size: 0.875rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		border-radius: var(--radius-md);
	}
</style>
