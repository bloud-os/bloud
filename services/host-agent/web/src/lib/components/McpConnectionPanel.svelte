<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// McpConnectionPanel surfaces the Bloud MCP endpoint: the address an
	// external agent dials, and the credential it authenticates with.
	//
	// The endpoint is host-agent's own listener, so it is not a routed app and
	// draws no tile; the chat page hosts the panel instead. The bearer itself
	// is rendered by ClientAccessPanel, entirely from the descriptor the
	// client-credentials endpoint returns, so this file holds no per-app logic.
	import ClientAccessPanel from './ClientAccessPanel.svelte';
	import { fetchPublicURL } from '$lib/clients/settingsClient';
	import { isAdmin, select } from '$lib/store';
	import { mcpEndpointURL } from '$lib/utils/mcpEndpoint';

	const admin = select(isAdmin);

	let mcpURL = $state('');
	let urlCopied = $state(false);

	$effect(() => {
		if (!admin.current) return;
		fetchPublicURL()
			.then((s) => (mcpURL = mcpEndpointURL(s.url)))
			.catch(() => {
				mcpURL = '';
			});
	});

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
	<details class="connect">
		<summary>Connect an agent</summary>
		<div class="connect-body">
			<p>
				Bloud serves a read-only MCP endpoint on its own listener. An agent on the
				Bloud machine, or on a network allowed to reach it, can ask what is installed,
				what is degraded, and how the apps are wired. It cannot change anything. The
				copied address is the loopback form: on another machine, replace localhost
				with the Bloud machine's address.
			</p>
			{#if mcpURL}
				<div class="connect-url">
					<code>{mcpURL}</code>
					<button type="button" class="ghost" onclick={() => void copyURL()}>
						{urlCopied ? 'Copied' : 'Copy'}
					</button>
				</div>
			{/if}
			<ClientAccessPanel appName="bloud-mcp" />
		</div>
	</details>
{/if}

<style>
	.connect {
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		background: var(--color-bg-subtle);
	}

	.connect summary {
		cursor: pointer;
		padding: var(--space-xs) var(--space-md);
		font-size: 0.875rem;
		color: var(--color-text-secondary);
		user-select: none;
	}

	.connect-body {
		padding: 0 var(--space-md) var(--space-md);
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
		/* The open panel is the one block tall enough to push the composer off a
		   phone screen, so it scrolls inside its own cap and the composer stays
		   pinned at every width. */
		max-height: 40dvh;
		overflow-y: auto;
	}

	.connect-body p {
		margin: 0;
		font-size: 0.875rem;
		color: var(--color-text-secondary);
		line-height: 1.5;
	}

	.connect-url {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
	}

	.connect-url code {
		flex: 1;
		padding: var(--space-xs) var(--space-sm);
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--color-text) 6%, transparent);
		font-family: var(--font-mono);
		font-size: 0.8125rem;
		overflow-x: auto;
		white-space: nowrap;
	}

	.ghost {
		padding: var(--space-xs) var(--space-md);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: transparent;
		color: var(--color-text-secondary);
		cursor: pointer;
		font-size: 0.875rem;
	}

	.ghost:not(:disabled):hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}
</style>