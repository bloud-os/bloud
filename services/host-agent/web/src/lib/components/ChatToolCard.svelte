<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatToolCard is one tool call in the next-look transcript. The summary
	// shows identity and state; the body shows the effect, the arguments, and
	// links to the app it touched.
	import { browser } from '$app/environment';
	import { resolve } from '$app/paths';
	import AppIcon from './AppIcon.svelte';
	import Icon from './Icon.svelte';
	import { allApps, isLaunchable, select } from '$lib/store';
	import type { ChatBlock } from './chatBlocks';
	import { getAppUrl } from '$lib/utils/appUrl';

	const LOGO_PATH =
		'M26 16.5c0-2.8-2.3-5-5-5-0.4 0-0.8 0.1-1.2 0.2C19 9.1 16.5 7 13.5 7 9.9 7 7 9.9 7 13.5' +
		'c0 0.3 0 0.5 0.1 0.8C4.7 14.8 3 16.8 3 19.2c0 2.9 2.4 5.3 5.3 5.3h15.4c2.4 0 4.3-1.9 4.3-4.3' +
		'c0-2-1.4-3.7-3.2-4.2 0.1-0.2 0.2-0.3 0.2-0.5z';

	interface Props {
		block: ChatBlock;
	}

	let { block }: Props = $props();

	const installed = select(allApps);
	const isBloud = $derived(block.app === 'bloud' || block.app === 'bloud-mcp');

	let targetApp = $derived.by(() => {
		const apps = installed.current;
		if (block.app && !isBloud) {
			return apps.find((app) => app.catalog_id === block.app);
		}
		const preview = (block.preview ?? '').trim();
		if (!preview) return undefined;
		return apps.find(
			(app) =>
				app.catalog_id === preview ||
				app.display_name.toLowerCase() === preview.toLowerCase()
		);
	});

	let openUrl = $derived(
		browser && targetApp && isLaunchable(targetApp) ? getAppUrl(targetApp.catalog_id) : ''
	);
	let logsUrl = $derived(
		targetApp ? `${resolve('/logs')}?app=${encodeURIComponent(targetApp.catalog_id)}` : ''
	);

	function humanize(name: string): string {
		const words = name.replace(/_/g, ' ').trim();
		return words.charAt(0).toUpperCase() + words.slice(1);
	}

	function toolLabel(): string {
		const raw = block.tool || block.name || 'tool';
		const name = isBloud && raw.startsWith('bloud_') ? raw.slice('bloud_'.length) : raw;
		return humanize(name);
	}

	function tierLabel(tier?: string): string {
		if (tier === 'destructive') return 'Destructive';
		if (tier === 'change') return 'Change';
		return 'Read';
	}
</script>

<details class="tool-card" data-status={block.status} data-app={block.app ?? ''}>
	<summary class="tool-head">
		{#if isBloud}
			<span class="mcp-ic" aria-hidden="true">
				<svg viewBox="0 0 32 32"><path d={LOGO_PATH} /></svg>
			</span>
		{:else if block.app}
			<span class="mcp-ic"><AppIcon appName={block.app} displayName={block.display} size="sm" /></span>
		{/if}
		{#if block.display || block.app || isBloud}
			<span class="tool-owner">{block.display || (isBloud ? 'Bloud' : block.app)}</span>
			<span class="tool-sep" aria-hidden="true">·</span>
		{/if}
		<span class="tool-name">{toolLabel()}</span>
		{#if block.tier}
			<span class="tier tier-{block.tier}">{tierLabel(block.tier)}</span>
		{/if}
		{#if block.status === 'running'}
			<span class="pulse" aria-hidden="true"></span>
		{:else if block.error}
			<span class="tool-error">failed</span>
		{:else}
			<svg class="tool-ok" viewBox="0 0 24 24" aria-hidden="true">
				<path d="m5 12 4 4L19 6" />
			</svg>
		{/if}
	</summary>
	<div class="tool-detail">
		{#if block.effect}<p class="tool-effect">{block.effect}</p>{/if}
		{#if block.command}
			<p class="tool-kv"><span>Command</span><code>{block.command}</code></p>
		{/if}
		{#if block.preview && block.preview !== block.command}
			<p class="tool-kv">
				<span>{block.tier ? 'Input' : 'Result'}</span>
				<code>{block.preview}</code>
			</p>
		{/if}
		{#if openUrl || logsUrl}
			<div class="tool-links">
				{#if openUrl && targetApp}
					<!-- An app's own subdomain is not a Bloud route. -->
					<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
					<a href={openUrl} target="_blank" rel="noopener">Open {targetApp.display_name}</a>
				{/if}
				{#if logsUrl}
					<!-- The logs href already carries resolve('/logs'). -->
					<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
					<a href={logsUrl}>View logs</a>
				{/if}
			</div>
		{/if}
	</div>
</details>

<style>
	.tool-card {
		max-width: min(78%, 46rem);
		padding: 6px 10px;
		border-radius: 12px;
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		font-family: var(--font-sans);
		font-size: 0.735rem;
		line-height: 1.25;
		color: var(--color-text);
		overflow-wrap: anywhere;
	}

	.tool-head {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 6px;
		min-width: 0;
		min-height: 0;
		list-style: none;
		cursor: pointer;
	}

	.tool-head::-webkit-details-marker {
		display: none;
	}

	.mcp-ic {
		width: 20px;
		height: 20px;
		border-radius: 7px;
		display: grid;
		place-items: center;
		flex: none;
		background: color-mix(in srgb, var(--color-accent-solid) 15%, var(--color-bg-elevated));
		color: var(--color-accent-solid);
		font-family: var(--font-serif);
		font-size: 0.7rem;
		font-weight: 600;
		overflow: hidden;
	}

	.mcp-ic svg {
		width: 14px;
		height: 14px;
		fill: currentColor;
	}

	.mcp-ic :global(.app-icon) {
		width: 20px;
		height: 20px;
		border-radius: 7px;
	}

	.mcp-ic :global(.app-icon img) {
		width: 20px;
		height: 20px;
		object-fit: cover;
	}

	.tool-owner {
		font-weight: 600;
	}

	.tool-sep {
		color: var(--color-text-muted);
	}

	.tool-name {
		color: var(--color-text-secondary);
	}

	.tier {
		padding: 1px 7px;
		border-radius: 999px;
		font-size: 0.59rem;
		font-weight: 600;
		border: 1px solid var(--color-border);
		color: var(--color-text-secondary);
	}

	.tier-change {
		color: var(--color-warning);
	}

	.tier-destructive {
		color: var(--color-error);
	}

	.tool-ok {
		width: 13px;
		height: 13px;
		flex: none;
		color: var(--color-success);
		fill: none;
		stroke: currentColor;
		stroke-width: 2.2;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--color-accent-solid);
		animation: pulse 1s ease-in-out infinite;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 0.3;
			transform: scale(0.8);
		}
		50% {
			opacity: 1;
			transform: scale(1);
		}
	}

	.tool-error {
		font-size: 0.7rem;
		color: var(--color-error);
	}

	.tool-detail {
		display: flex;
		flex-direction: column;
		gap: 4px;
		margin-top: 6px;
		padding-top: 6px;
		border-top: 1px solid var(--color-border);
		font-size: 0.7rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.tool-effect,
	.tool-kv {
		margin: 0;
	}

	.tool-kv {
		display: flex;
		align-items: baseline;
		gap: 8px;
		flex-wrap: wrap;
	}

	.tool-kv > span {
		flex: none;
		font-size: 0.65rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.tool-kv code {
		font-family: var(--font-mono);
		font-size: 0.68rem;
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: 1px 5px;
		border-radius: 5px;
		color: var(--color-text);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.tool-links {
		display: flex;
		flex-wrap: wrap;
		gap: 8px;
	}

	.tool-links a {
		color: var(--color-accent-solid);
		font-weight: 600;
		text-decoration: underline;
		text-underline-offset: 2px;
	}

	@media (max-width: 900px) {
		.tool-card {
			max-width: 94%;
		}
	}
</style>
