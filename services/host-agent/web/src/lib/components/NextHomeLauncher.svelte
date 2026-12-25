<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { browser } from '$app/environment';
	import { resolve } from '$app/paths';
	import AppIcon from './AppIcon.svelte';
	import Icon from './Icon.svelte';
	import { appSheet } from '$lib/next/appSheet.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import { isLaunchable } from '$lib/store';
	import type { App } from '$lib/types';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { appStatusTone, appTitle, needsAttention, type Tone } from '$lib/utils/homeDashboard';

	interface Props {
		apps: App[];
	}

	let { apps }: Props = $props();

	function openSheet(app: App) {
		appSheet.open(app.catalog_id);
	}

	function openSheetFromContextMenu(event: MouseEvent, app: App) {
		event.preventDefault();
		openSheet(app);
	}
</script>

{#snippet tileBody(app: App, tone: Tone)}
	<span class="ticon">
		<AppIcon appName={app.catalog_id} displayName={app.display_name} size="lg" />
		<span class="tdot">
			<StatusDot {tone} size={9} />
		</span>
	</span>
	<span class="tname">{app.display_name}</span>
{/snippet}

<section class="card launcher" aria-label="Your apps">
	<div class="launcher-head">
		<h2>Your apps</h2>
		<span class="sub">{apps.length} installed</span>
	</div>
	<div class="app-grid">
		{#each apps as app (app.catalog_id)}
			{@const tone = appStatusTone(app.status)}
			{@const href = browser && isLaunchable(app) ? getAppUrl(app.catalog_id) : undefined}
			{#if href}
				<!-- eslint-disable svelte/no-navigation-without-resolve -->
				<a
					class="app-tile"
					class:attention={needsAttention(app)}
					href={href}
					target="_blank"
					rel="noopener noreferrer"
					title={appTitle(app.display_name, app.status)}
					aria-label={appTitle(app.display_name, app.status)}
					oncontextmenu={(event) => openSheetFromContextMenu(event, app)}
				>
					{@render tileBody(app, tone)}
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			{:else}
				<button
					type="button"
					class="app-tile"
					class:attention={needsAttention(app)}
					title={appTitle(app.display_name, app.status)}
					aria-label={appTitle(app.display_name, app.status)}
					onclick={() => openSheet(app)}
					oncontextmenu={(event) => openSheetFromContextMenu(event, app)}
				>
					{@render tileBody(app, tone)}
				</button>
			{/if}
		{/each}
		<a class="app-tile add" href={resolve('/catalog')} title="Add an app">
			<span class="ticon add-icon"><Icon name="plus" size={21} /></span>
			<span class="tname">Add app</span>
		</a>
	</div>
</section>

<style>
	.card {
		max-width: 100%;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.launcher {
		padding: 12px 14px 14px;
	}

	.launcher-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		margin-bottom: 6px;
		padding: 0 2px;
	}

	.launcher-head h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 21px;
		font-weight: 500;
		letter-spacing: -0.012em;
	}

	.launcher-head .sub {
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.app-grid {
		display: grid;
		grid-template-columns: repeat(5, minmax(0, 1fr));
		gap: 2px;
		margin: 0 -4px;
	}

	.app-tile {
		position: relative;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 7px;
		min-width: 0;
		min-height: 88px;
		padding: 9px 6px 7px;
		border: 0;
		border-radius: 16px;
		background: none;
		color: var(--color-text);
		font-family: var(--font-sans);
		text-align: center;
		text-decoration: none;
		cursor: pointer;
		transition: background 0.14s;
	}

	.app-tile:hover {
		background: var(--color-bg-subtle);
	}

	.ticon {
		position: relative;
		display: grid;
		place-items: center;
		width: 52px;
		height: 52px;
		border: 1px solid transparent;
		border-radius: 15px;
		background: var(--color-bg-subtle);
		flex: none;
	}

	.ticon :global(.app-icon.size-lg) {
		width: 100%;
		height: 100%;
		border-radius: 15px;
		background: transparent;
	}

	.ticon :global(.app-icon.size-lg img) {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.ticon :global(.app-icon.size-lg.letter) {
		background: var(--color-accent-softer);
	}

	.ticon :global(.app-icon.size-lg .app-letter) {
		font-family: var(--font-serif);
		font-size: 24px;
		font-weight: 600;
		color: var(--color-accent-solid);
	}

	.app-tile.attention .ticon {
		background: var(--color-warning-bg);
		border-color: color-mix(in srgb, var(--color-warning) 35%, transparent);
	}

	.tdot {
		position: absolute;
		right: -2px;
		bottom: -2px;
		display: grid;
		place-items: center;
		width: 14px;
		height: 14px;
		border: 2px solid var(--color-bg-elevated);
		border-radius: 50%;
		background: var(--color-bg-elevated);
	}

	.tname {
		max-width: 100%;
		font-size: 12.5px;
		font-weight: 500;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.app-tile.add .ticon {
		background: transparent;
		border: 1px dashed var(--color-border-strong);
		color: var(--color-accent-solid);
	}

	.app-tile.add .tname {
		color: var(--color-text-secondary);
	}

	@media (max-width: 900px) {
		.launcher {
			padding: 10px 10px 12px;
		}

		.app-grid {
			grid-template-columns: repeat(4, minmax(0, 1fr));
			gap: 2px;
			margin: 0 -2px;
		}

		.app-tile {
			min-height: 82px;
			padding: 8px 4px 6px;
		}

		.ticon {
			width: 46px;
			height: 46px;
			border-radius: 13px;
		}

		.ticon :global(.app-icon.size-lg) {
			border-radius: 13px;
		}

		.tname {
			font-size: 11.5px;
		}
	}
</style>
