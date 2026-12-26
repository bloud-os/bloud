<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { browser } from '$app/environment';
	import AppIcon from '$lib/components/AppIcon.svelte';
	import EmptyState from '$lib/next/EmptyState.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import type { AppEntry } from '$lib/next/advanced';
	import { getAppUrl } from '$lib/utils/appUrl';

	interface Props {
		apps: AppEntry[];
	}

	let { apps }: Props = $props();

	let manualApps = $derived(apps.filter((app) => !app.derived));
	let automaticApps = $derived(apps.filter((app) => app.derived));

	function appUrl(id: string): string {
		return browser ? getAppUrl(id) : '';
	}
</script>

<section class="soft-card adv-card">
	<div class="ac-head compact">
		<h2>Installed apps</h2>
		<span class="sub">{apps.length} {apps.length === 1 ? 'app' : 'apps'}</span>
	</div>
	{#if apps.length === 0}
		<EmptyState title="No apps installed" description="Add an app from the catalog to see it here." />
	{:else}
		{#if manualApps.length > 0}
			<div class="app-list">
				{#each manualApps as app (app.id)}
					{@render appRow(app)}
				{/each}
			</div>
		{/if}
		{#if automaticApps.length > 0}
			<div class="ac-head compact automatic-head">
				<h2>Automatic</h2>
				<span class="sub">{automaticApps.length} {automaticApps.length === 1 ? 'app' : 'apps'}</span>
			</div>
			<p class="automatic-note">Bloud adds and removes these apps from your settings.</p>
			<div class="app-list">
				{#each automaticApps as app (app.id)}
					{@render appRow(app)}
				{/each}
			</div>
		{/if}
	{/if}
</section>

{#snippet appRow(app: AppEntry)}
	{@const url = appUrl(app.id)}
	<div class="app-row">
		<span class="aicon">
			<AppIcon appName={app.id} displayName={app.displayName} size="sm" />
		</span>
		<span class="app-text">
			<b>{app.displayName}</b>
			<span class="app-url">{app.derivedReason || url}</span>
		</span>
		<span class="pill {app.status.tone}">
			<StatusDot tone={app.status.tone} size={7} />
			{app.status.label}
		</span>
		<!-- The href is an absolute app origin, not a SvelteKit route. -->
		<!-- eslint-disable svelte/no-navigation-without-resolve -->
		<a
			class="open-link"
			href={url}
			target="_blank"
			rel="noopener noreferrer"
			aria-label="Open {app.displayName}"
		>
			Open
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	</div>
{/snippet}

<style>
	.soft-card {
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.adv-card {
		padding: 15px 17px;
		margin-top: 14px;
	}

	.adv-card h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-weight: 500;
		font-size: 20px;
		letter-spacing: -0.012em;
	}

	.ac-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		margin-bottom: 10px;
	}

	.ac-head.compact {
		margin-bottom: 2px;
	}

	.automatic-head {
		margin-top: 18px;
	}

	.automatic-note {
		margin: 4px 0 0;
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.ac-head .sub {
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.app-list {
		margin-top: 8px;
		border: 1px solid var(--color-border);
		border-radius: 16px;
		overflow: hidden;
	}

	.app-row {
		display: flex;
		align-items: center;
		gap: 10px;
		padding: 8px 11px;
		background: var(--color-bg-elevated);
	}

	.app-row + .app-row {
		border-top: 1px solid var(--color-border);
	}

	.aicon {
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		border-radius: 10px;
		background: var(--color-bg-subtle);
		overflow: hidden;
		flex: none;
	}

	.aicon :global(.app-icon) {
		width: 100%;
		height: 100%;
		border-radius: 10px;
	}

	.aicon :global(.app-icon img) {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.aicon :global(.app-icon.letter) {
		background: var(--color-accent-softer);
	}

	.aicon :global(.app-letter) {
		font-family: var(--font-serif);
		font-size: 17px;
		font-weight: 600;
		color: var(--color-accent-solid);
	}

	.app-text {
		flex: 1;
		min-width: 0;
	}

	.app-text b {
		display: block;
		font-size: 13.5px;
		font-weight: 600;
	}

	.app-url {
		display: block;
		font-size: 12px;
		color: var(--color-text-muted);
		overflow-wrap: anywhere;
	}

	.pill {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 30px;
		padding: 0 11px;
		border-radius: 999px;
		font-size: 12.5px;
		font-weight: 600;
		white-space: nowrap;
		flex: none;
	}

	.pill.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.pill.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	.pill.bad {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.pill.neutral {
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.open-link {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex: none;
		min-height: 36px;
		padding: 0 13px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		font-size: 12.5px;
		font-weight: 600;
		color: var(--color-text);
		text-decoration: none;
		transition: background 0.18s;
	}

	.open-link:hover {
		background: var(--color-border);
	}

	@media (max-width: 900px) {
		.open-link {
			min-height: 44px;
			padding: 0 15px;
		}
	}
</style>
