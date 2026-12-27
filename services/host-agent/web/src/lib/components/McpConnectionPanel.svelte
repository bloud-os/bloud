<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// McpConnectionPanel surfaces the Bloud MCP endpoint: the address an
	// external agent dials, and the credential it authenticates with.
	//
	// The endpoint is host-agent's own listener, so it is not a routed app and
	// draws no tile; the chat page hosts the panel below the composer instead.
	// Admins can also open the write gate here; it stays off until they do.
	// It is a collapsed card by default, so it never pushes the conversation,
	// and the body scrolls inside its own cap when it is open on a short screen.
	// The bearer itself is rendered by ClientAccessPanel, entirely from the
	// descriptor the client-credentials endpoint returns, so this file holds no
	// per-app logic.
	import ClientAccessPanel from './ClientAccessPanel.svelte';
	import Icon from './Icon.svelte';
	import {
		getSettingsMcpWriteEnabled,
		putSettingsMcpWriteEnabled
	} from '$lib/clients/generated/client';
	import { fetchPublicURL } from '$lib/clients/settingsClient';
	import { isAdmin, select } from '$lib/store';
	import { mcpEndpointURL } from '$lib/utils/mcpEndpoint';

	const admin = select(isAdmin);

	let open = $state(false);
	let mcpURL = $state('');
	let urlCopied = $state(false);
	let writesEnabled = $state(false);
	let writesSaving = $state(false);
	let writesError = $state('');

	$effect(() => {
		if (!admin.current) return;
		fetchPublicURL()
			.then((s) => (mcpURL = mcpEndpointURL(s.url)))
			.catch(() => {
				mcpURL = '';
			});
		getSettingsMcpWriteEnabled()
			.then((res) => (writesEnabled = res.enabled))
			.catch(() => {
				writesEnabled = false;
			});
	});

	async function toggleWrites(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const next = input.checked;
		writesSaving = true;
		writesError = '';
		try {
			const res = await putSettingsMcpWriteEnabled({ enabled: next });
			writesEnabled = res.enabled;
		} catch {
			writesError = 'Could not change the MCP write setting.';
			input.checked = writesEnabled;
		} finally {
			writesSaving = false;
		}
	}

	async function copyURL() {
		if (!mcpURL) return;
		try {
			await navigator.clipboard.writeText(mcpURL);
			urlCopied = true;
			setTimeout(() => (urlCopied = false), 2000);
		} catch {
			// clipboard unavailable; the address stays on screen to copy by hand
		}
	}
</script>

{#if admin.current}
	<section class="connect">
		<button
			class="connect-toggle"
			type="button"
			aria-expanded={open}
			aria-controls="connect-agent-body"
			onclick={() => (open = !open)}
		>
			<span class="connect-title">Connect an agent</span>
			<span class="chevron" class:open>
				<Icon name="chevron-left" size={16} />
			</span>
		</button>

		{#if open}
			<div class="connect-body" id="connect-agent-body">
				<p>
					Bloud serves its MCP endpoint on the front door at <code>/mcp</code>,
					behind this agent bearer. An agent that can reach your Bloud address can
					read what is installed, what is degraded, and how the apps are wired.
					With writes enabled below, it can also install and change apps after you
					approve each change.
				</p>
				<label class="write-gate">
					<input
						type="checkbox"
						checked={writesEnabled}
						disabled={writesSaving}
						onchange={toggleWrites}
					/>
					<span>Allow agents to change this instance</span>
				</label>
				{#if writesError}<p class="write-error" role="alert">{writesError}</p>{/if}
				{#if mcpURL}
					<div class="connect-url">
						<code>{mcpURL}</code>
						<button type="button" class="copy-btn" onclick={() => void copyURL()}>
							{urlCopied ? 'Copied' : 'Copy'}
						</button>
					</div>
				{/if}
				<ClientAccessPanel appName="bloud-mcp" />
			</div>
		{/if}
	</section>
{/if}

<style>
	.connect {
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		background: var(--color-bg-elevated);
		overflow: hidden;
	}

	.connect-toggle {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-sm);
		width: 100%;
		padding: var(--space-sm) var(--space-md);
		border: none;
		background: transparent;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.875rem;
		cursor: pointer;
		transition: color 0.15s ease;
	}

	.connect-toggle:hover {
		color: var(--color-text);
	}

	.chevron {
		display: inline-flex;
		color: var(--color-text-muted);
		transition: transform 0.15s ease;
		/* The set carries one chevron and points it left. Rotated, it is the
		   accordion glyph: down while the card is closed, up while it stands
		   open. */
		transform: rotate(-90deg);
	}

	.chevron.open {
		transform: rotate(90deg);
	}

	.connect-body {
		padding: 0 var(--space-md) var(--space-md);
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
		/* The open panel is the one block tall enough to crowd a phone screen,
		   so it scrolls inside its own cap and the composer stays pinned. */
		max-height: 40dvh;
		overflow-y: auto;
	}

	.connect-body p {
		margin: 0;
		font-size: 0.875rem;
		color: var(--color-text-secondary);
		line-height: 1.5;
	}

	.write-gate {
		display: inline-flex;
		align-items: center;
		gap: var(--space-sm);
		min-height: var(--tap-target-min);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 600;
		color: var(--color-text);
		cursor: pointer;
	}

	.write-gate input {
		width: 16px;
		height: 16px;
		accent-color: var(--color-accent-solid);
	}

	.write-error {
		color: var(--color-error) !important;
		font-size: 0.78rem !important;
	}

	.connect-url {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
	}

	.connect-url code {
		flex: 1;
		min-width: 0;
		padding: var(--space-xs) var(--space-sm);
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--color-text) 6%, transparent);
		font-family: var(--font-mono);
		font-size: 0.8125rem;
		overflow-x: auto;
		white-space: nowrap;
	}

	.copy-btn {
		flex-shrink: 0;
		padding: var(--space-xs) var(--space-md);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: transparent;
		color: var(--color-text-secondary);
		cursor: pointer;
		font-size: 0.875rem;
	}

	.copy-btn:hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}
</style>