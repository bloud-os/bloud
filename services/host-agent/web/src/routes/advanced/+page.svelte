<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { browser } from '$app/environment';
	import { resolve } from '$app/paths';
	import AdvancedAppList from '$lib/components/AdvancedAppList.svelte';
	import AdvancedSummary from '$lib/components/AdvancedSummary.svelte';
	import AdvancedSystemServices from '$lib/components/AdvancedSystemServices.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import Skeleton from '$lib/components/Skeleton.svelte';
	import { buildAdvancedView, lastCheckText } from '$lib/next/advanced';
	import { graphView, select, startGraphPoll, stopGraphPoll, usePublicUrl } from '$lib/store';

	const view = select(graphView);
	const address = usePublicUrl();

	const payload = $derived(view.current.graph.payload);
	const loaded = $derived(view.current.loaded);
	const error = $derived(view.current.error);
	const stale = $derived(view.current.stale);
	const advanced = $derived(payload ? buildAdvancedView(payload) : null);
	const lastCheck = $derived(lastCheckText(payload?.orchestrator?.lastConverged, Date.now()));
	const addressText = $derived(
		address.edit ||
			(browser && advanced?.connectionAddress
				? `${window.location.protocol}//${advanced.connectionAddress}`
				: '')
	);

	onMount(() => {
		startGraphPoll();
		return () => stopGraphPoll();
	});
</script>

<svelte:head>
	<title>Advanced · Bloud</title>
</svelte:head>

<div class="advanced-page">
	<a class="backlink" href={resolve('/settings')}>
		<Icon name="chevron-left" size={15} />
		Settings
	</a>

	<header class="adv-head">
		<div>
			<div class="eyebrow">Advanced</div>
			<h1>Advanced</h1>
			<p>Your address, app status, and the services Bloud runs for you.</p>
		</div>
	</header>

	{#if !loaded && !error}
		<div class="loading-state" role="status">
			<div class="loading-grid" aria-hidden="true">
				<div class="soft-card adv-card">
					<Skeleton width="38%" height="22px" />
					<div class="sk-gap">
						<Skeleton width="72%" height="40px" radius="999px" />
						<Skeleton width="84%" height="13px" />
					</div>
				</div>
				<div class="soft-card adv-card">
					<Skeleton width="30%" height="22px" />
					<div class="sk-gap">
						<Skeleton width="88%" height="13px" />
						<Skeleton width="70%" height="13px" />
						<Skeleton width="52%" height="13px" />
					</div>
				</div>
			</div>
			<div class="soft-card adv-card" aria-hidden="true">
				<Skeleton width="18%" height="22px" />
				<div class="sk-gap">
					<Skeleton width="100%" height="44px" radius="16px" />
					<Skeleton width="100%" height="44px" radius="16px" />
				</div>
			</div>
			<span class="visually-hidden">Loading advanced details</span>
		</div>
	{:else if !loaded}
		<section class="soft-card adv-card error-card" role="alert">
			<h2>Could not load this page</h2>
			<p>{error}</p>
			<p class="helper">Bloud tries again automatically.</p>
		</section>
	{:else if advanced}
		{#if error}
			<div class="stale-note" role="status">
				{error}{stale ? ' (showing the last good read)' : ''}
			</div>
		{/if}

		<AdvancedSummary
			{addressText}
			addressLoading={address.loading}
			appHealth={advanced.appHealth}
			serviceHealth={advanced.serviceHealth}
			{lastCheck}
		/>

		<section class="soft-card adv-card">
			<div class="ac-head compact">
				<h2>Tools</h2>
				<span class="sub">For troubleshooting</span>
			</div>
			<div class="tool-list">
				<a class="adv-tool" href={resolve('/terminal')}>
					<span class="tool-ic"><Icon name="terminal" size={18} /></span>
					<span class="rtxt">
						<b>Terminal</b>
						<span>Open a shell inside an app's container.</span>
					</span>
					<span class="chev"><Icon name="chevron-right" size={17} /></span>
				</a>
				<a class="adv-tool" href={resolve('/logs')}>
					<span class="tool-ic"><Icon name="logs" size={18} /></span>
					<span class="rtxt">
						<b>Logs</b>
						<span>Recent output from your apps, newest first.</span>
					</span>
					<span class="chev"><Icon name="chevron-right" size={17} /></span>
				</a>
			</div>
		</section>

		<AdvancedAppList apps={advanced.apps} />
		<AdvancedSystemServices services={advanced.services} />
	{/if}
</div>

<style>
	.advanced-page {
		max-width: 868px;
		margin: 0 auto;
		padding: 22px 24px 64px;
		font-family: var(--font-sans);
		font-size: 14px;
		line-height: 1.45;
		color: var(--color-text);
	}

	.backlink {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		min-height: 32px;
		margin-bottom: 8px;
		font-size: 12.5px;
		font-weight: 500;
		color: var(--color-text-muted);
		text-decoration: none;
	}

	.backlink:hover {
		color: var(--color-text);
	}

	.adv-head {
		display: flex;
		align-items: flex-end;
		justify-content: space-between;
		gap: 14px;
		flex-wrap: wrap;
		margin-bottom: 14px;
	}

	.eyebrow {
		margin-bottom: 4px;
		font-size: 12px;
		font-weight: 600;
		color: var(--color-text-muted);
		letter-spacing: 0.02em;
	}

	.adv-head h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-weight: 500;
		font-size: 31px;
		letter-spacing: -0.02em;
		line-height: 1.1;
	}

	.adv-head p {
		margin: 4px 0 0;
		font-size: 13.5px;
		color: var(--color-text-secondary);
	}

	.soft-card {
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.adv-card {
		padding: 15px 17px;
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

	.ac-head .sub {
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.tool-list {
		margin-top: 8px;
		border: 1px solid var(--color-border);
		border-radius: 16px;
		overflow: hidden;
	}

	.adv-tool {
		display: flex;
		align-items: center;
		gap: 11px;
		min-height: 58px;
		padding: 9px 12px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		text-decoration: none;
	}

	.adv-tool + .adv-tool {
		border-top: 1px solid var(--color-border);
	}

	.adv-tool:hover {
		background: var(--color-bg-subtle);
	}

	.tool-ic {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		border-radius: 12px;
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
		flex: none;
	}

	.rtxt {
		flex: 1;
		min-width: 0;
	}

	.rtxt b {
		display: block;
		font-size: 13.5px;
		font-weight: 600;
	}

	.rtxt span {
		display: block;
		margin-top: 1px;
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.chev {
		display: inline-flex;
		flex: none;
		color: var(--color-text-muted);
	}

	.loading-state {
		display: flex;
		flex-direction: column;
		gap: 14px;
	}

	.loading-grid {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 14px;
	}

	.sk-gap {
		display: flex;
		flex-direction: column;
		gap: 10px;
		margin-top: 12px;
	}

	.helper {
		margin: 7px 0 0;
		font-size: 12px;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.error-card h2 {
		font-family: var(--font-serif);
		font-weight: 500;
		font-size: 20px;
		margin: 0 0 6px;
	}

	.error-card p {
		margin: 0;
		font-size: 13px;
		color: var(--color-text-secondary);
	}

	.stale-note {
		margin-bottom: 12px;
		padding: 8px 12px;
		border-radius: 12px;
		background: var(--color-warning-bg);
		color: var(--color-warning);
		font-size: 12.5px;
	}

	@media (max-width: 1020px) {
		.loading-grid {
			grid-template-columns: 1fr;
		}
	}

	@media (max-width: 900px) {
		.advanced-page {
			padding: 16px 14px 24px;
		}

		.adv-head h1 {
			font-size: 26px;
		}

		.backlink {
			min-height: 44px;
		}
	}
</style>
