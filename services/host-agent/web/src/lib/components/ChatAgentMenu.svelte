<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatAgentMenu is the "Connect an agent" popover in the chat header. It
	// carries the Bloud MCP endpoint, the write switch, and the agent bearer.
	// Only an admin sees it.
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
	let triggerEl = $state<HTMLButtonElement | null>(null);
	let popoverEl = $state<HTMLDivElement | null>(null);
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

	$effect(() => {
		if (!open) return;
		const onPointer = (event: MouseEvent) => {
			const target = event.target;
			if (!(target instanceof Node)) return;
			if (popoverEl?.contains(target) || triggerEl?.contains(target)) return;
			open = false;
		};
		const onKey = (event: KeyboardEvent) => {
			if (event.key !== 'Escape') return;
			open = false;
			triggerEl?.focus();
		};
		document.addEventListener('click', onPointer);
		document.addEventListener('keydown', onKey);
		return () => {
			document.removeEventListener('click', onPointer);
			document.removeEventListener('keydown', onKey);
		};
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
		} catch {
			// Clipboard unavailable; the address stays on screen.
		}
	}
</script>

{#if admin.current}
	<div class="agent-menu">
		<button
			class="agent-trigger"
			type="button"
			aria-label="Connect an agent"
			title="Connect an agent"
			aria-haspopup="dialog"
			aria-expanded={open}
			aria-controls="agent-popover"
			bind:this={triggerEl}
			onclick={() => {
				open = !open;
				urlCopied = false;
			}}
		>
			<Icon name="plug" size={18} />
		</button>

		{#if open}
			<div
				class="agent-pop"
				id="agent-popover"
				role="dialog"
				aria-label="Connect an agent"
				bind:this={popoverEl}
			>
				<b>Connect an agent</b>
				<p>
					Bloud serves its MCP endpoint on the front door at <code>/mcp</code>, behind
					this agent bearer. An agent that can reach your Bloud address can read what is
					installed, what is degraded, and how the apps are wired. With writes enabled
					below, it can also install and change apps after you approve each change.
				</p>
				<label class="agent-write">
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
					<div class="agent-url">
						<code>{mcpURL}</code>
						<button type="button" class="copy-url" onclick={() => void copyURL()}>
							{urlCopied ? 'Copied' : 'Copy'}
						</button>
					</div>
				{/if}
				<div class="bearer-panel">
					<ClientAccessPanel appName="bloud-mcp" />
				</div>
			</div>
		{/if}
	</div>
{/if}

<style>
	.agent-menu {
		position: relative;
	}

	.agent-trigger {
		width: 36px;
		height: 36px;
		min-width: 36px;
		min-height: 36px;
		padding: 0;
		border-radius: 50%;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text-secondary);
		display: grid;
		place-items: center;
		cursor: pointer;
		transition: background 0.18s, color 0.18s, border-color 0.18s;
	}

	.agent-trigger:hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}

	.agent-pop {
		position: absolute;
		right: 0;
		top: calc(100% + 8px);
		width: min(360px, calc(100vw - 48px));
		max-height: min(62dvh, 430px);
		overflow-y: auto;
		padding: 12px 14px;
		border-radius: 16px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-popover);
		font-family: var(--font-sans);
		font-size: 0.735rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
		z-index: 30;
	}

	.agent-pop b {
		display: block;
		color: var(--color-text);
		font-size: 0.765rem;
		margin-bottom: 4px;
	}

	.agent-pop p {
		margin: 4px 0 0;
		line-height: 1.45;
	}

	.agent-pop code {
		font-family: var(--font-mono);
		font-size: 0.68rem;
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: 1px 4px;
		border-radius: 5px;
	}

	.agent-write {
		display: flex;
		align-items: center;
		gap: 8px;
		margin-top: 10px;
		font-size: 0.735rem;
		font-weight: 600;
		color: var(--color-text);
		cursor: pointer;
	}

	.agent-write input {
		width: 15px;
		height: 15px;
		margin: 0;
		accent-color: var(--color-accent-solid);
	}

	.write-error {
		color: var(--color-error);
		font-size: 0.7rem;
	}

	.agent-url {
		display: flex;
		align-items: center;
		gap: 6px;
		margin-top: 10px;
	}

	.agent-url code {
		flex: 1;
		min-width: 0;
		padding: 6px 8px;
		border-radius: 8px;
		background: var(--color-bg-subtle);
		font-size: 0.65rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.copy-url {
		flex: none;
		min-height: 30px;
		padding: 0 10px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		background: transparent;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.7rem;
		cursor: pointer;
	}

	.copy-url:hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}

	.bearer-panel :global(.credential) {
		margin: 10px 0 0;
		padding: 10px 0 0;
		border: 0;
		border-top: 1px solid var(--color-border);
		border-radius: 0;
		background: transparent;
	}

	.bearer-panel :global(.credential-head) {
		margin: 0;
	}

	.bearer-panel :global(.credential-label) {
		font-size: 0.735rem;
		font-weight: 600;
		color: var(--color-text);
	}

	.bearer-panel :global(.credential-reaches) {
		margin: 4px 0 0;
		font-size: 0.7rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.bearer-panel :global(.credential-actions) {
		margin-top: 8px;
		flex-wrap: wrap;
	}

	.bearer-panel :global(.revealed-value) {
		margin-top: 8px;
		margin-bottom: 0;
	}

	.bearer-panel :global(.revealed-value code) {
		padding: 6px 8px;
		border-radius: 8px;
		background: var(--color-bg-subtle);
		font-family: var(--font-mono);
		font-size: 0.65rem;
		color: var(--color-text);
		overflow-wrap: anywhere;
		word-break: break-all;
	}

	.bearer-panel :global(.hint) {
		margin: 6px 0 0;
		font-size: 0.68rem;
		color: var(--color-text-muted);
		line-height: 1.4;
	}

	.bearer-panel :global(.loading-state) {
		padding: 10px 0 0;
		text-align: left;
		font-size: 0.7rem;
		color: var(--color-text-muted);
	}

	@media (max-width: 900px) {
		.agent-trigger {
			width: 44px;
			height: 44px;
			min-width: 44px;
			min-height: 44px;
		}
	}
</style>
