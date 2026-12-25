<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { resolve } from '$app/paths';
	import Icon from './Icon.svelte';
	import NextHomeActivity from './NextHomeActivity.svelte';
	import NextHomeLauncher from './NextHomeLauncher.svelte';
	import NextHomeServerCard from './NextHomeServerCard.svelte';
	import NextSearch from '$lib/next/NextSearch.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import {
		gridApps,
		healthView,
		select,
		startWidgetPoll,
		storageView,
		systemStatsView,
		usePublicUrl
	} from '$lib/store';
	import { attentionApps, greetingLine, healthChip } from '$lib/utils/homeDashboard';

	const apps = select(gridApps);
	const stats = select(systemStatsView);
	const storage = select(storageView);
	const health = select(healthView);
	const liveActivity = select((s) => s.progress.activity);
	const user = select((s) => s.session.user);
	const publicUrl = usePublicUrl();

	let address = $derived(publicUrl.confirmed ?? '');
	let attention = $derived(attentionApps(apps.current));
	let greeting = $derived(greetingLine(new Date(), user.current?.username ?? ''));
	let chip = $derived(healthChip(attention.length));
	let statusValue = $derived(stats.current.value);
	let storageValue = $derived(storage.current.value);
	let healthReading = $derived({
		phase: health.current.phase,
		status: health.current.value?.status
	});
	let copied = $state(false);

	async function copyAddress() {
		if (!address) return;
		try {
			await navigator.clipboard.writeText(address);
			copied = true;
		} catch {
			// Clipboard unavailable; the address stays on screen to copy by hand.
		}
	}

	onMount(() => {
		const stops = [
			startWidgetPoll('status'),
			startWidgetPoll('storage'),
			startWidgetPoll('health')
		];
		return () => stops.forEach((stop) => stop());
	});
</script>

<svelte:head>
	<title>Home · Bloud</title>
</svelte:head>

<div class="home">
	<header class="home-head">
		<div>
			<div class="eyebrow">Your home server</div>
			<h1>{greeting}</h1>
			<div class="home-meta">
				<span class="pill {chip.tone}">
					<StatusDot tone={chip.tone} size={7} />
					{chip.label}
				</span>
				{#if address}
					<span class="addr-pill">
						{address}
						<button
							class="copy"
							type="button"
							aria-label={copied ? 'Copied' : 'Copy address'}
							title={copied ? 'Copied' : 'Copy address'}
							onclick={() => void copyAddress()}
						>
							<Icon name={copied ? 'check-circle' : 'copy'} size={16} />
						</button>
					</span>
				{/if}
			</div>
			{#if copied}
				<span class="visually-hidden" role="status">Public address copied to the clipboard.</span>
			{/if}
		</div>
		<a class="btn btn-primary" href={resolve('/catalog')}>
			<Icon name="plus" size={17} />
			Add app
		</a>
	</header>

	<div class="home-hero">
		<NextSearch variant="hero" />
	</div>

	{#each attention as app (app.catalog_id)}
		<div class="attention">
			<Icon name="warning" size={16} />
			<div class="atext">
				<b>{app.display_name} needs a hand</b>
				<span>It stopped. Open the logs to see what happened, or try again from the app.</span>
			</div>
			<!-- The logs link keeps its app query; resolve() names the route path. -->
			<!-- eslint-disable svelte/no-navigation-without-resolve -->
			<a
				class="btn btn-ghost btn-sm banner-link"
				href={`${resolve('/logs')}?app=${encodeURIComponent(app.catalog_id)}`}
			>
				Take a look
			</a>
			<!-- eslint-enable svelte/no-navigation-without-resolve -->
		</div>
	{/each}

	<NextHomeLauncher apps={apps.current} />

	<div class="home-lower">
		<div class="server">
			<NextHomeServerCard
				appCount={apps.current.length}
				health={healthReading}
				status={statusValue}
				storage={storageValue}
			/>
		</div>
		<div class="activity">
			<NextHomeActivity
				history={statusValue?.recentActivity ?? []}
				live={liveActivity.current}
			/>
		</div>
		<div class="newhere">
			<section class="card home-card new-here" aria-label="Get started">
				<div class="eyebrow">Get started</div>
				<h3>New here?</h3>
				<p>
					Add something new to your home server. Bloud sets up the web address, sign-in, and
					storage for each app.
				</p>
				<a class="btn btn-soft btn-sm" href={resolve('/catalog')}>
					Browse catalog
					<Icon name="chevron-right" size={17} />
				</a>
			</section>
		</div>
	</div>
</div>

<style>
	.home {
		width: 100%;
		max-width: 1120px;
		margin: 0 auto;
		padding: 22px 24px 64px;
		font-family: var(--font-sans);
	}

	.eyebrow {
		margin-bottom: 4px;
		font-size: 0.75rem;
		font-weight: 600;
		color: var(--color-text-muted);
		letter-spacing: 0.02em;
	}

	.card {
		max-width: 100%;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.home-hero {
		max-width: 760px;
		margin: 0 auto 24px;
	}

	.home-head {
		display: flex;
		align-items: flex-end;
		justify-content: space-between;
		gap: 14px;
		flex-wrap: wrap;
		margin-bottom: 12px;
	}

	.home-head h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 32px;
		font-weight: 500;
		line-height: 1.1;
		letter-spacing: -0.02em;
	}

	.home-meta {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin-top: 9px;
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
	}

	.pill.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.pill.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	.pill.neutral {
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.addr-pill {
		display: inline-flex;
		align-items: center;
		gap: 2px;
		height: 40px;
		padding: 0 3px 0 13px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 999px;
		font-size: 13px;
		font-weight: 500;
		color: var(--color-text);
		letter-spacing: -0.005em;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.addr-pill .copy {
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		min-width: 0;
		min-height: 0;
		padding: 0;
		border: 0;
		border-radius: 50%;
		background: transparent;
		color: var(--color-text-secondary);
		flex: none;
		cursor: pointer;
	}

	.addr-pill .copy:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		min-height: 44px;
		padding: 0 16px;
		border-radius: 999px;
		border: 1px solid transparent;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 600;
		white-space: nowrap;
		text-decoration: none;
		cursor: pointer;
		transition:
			transform 0.12s,
			background 0.18s,
			border-color 0.18s,
			color 0.18s;
	}

	.btn:active {
		transform: scale(0.985);
	}

	.btn-primary {
		background: var(--color-accent);
		color: var(--color-on-accent);
	}

	.btn-primary:hover {
		opacity: 0.9;
	}

	.btn-ghost {
		background: var(--color-bg-elevated);
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.btn-ghost:hover {
		background: var(--color-bg-subtle);
	}

	.btn-soft {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.btn-soft:hover {
		background: var(--color-border-subtle);
	}

	.btn-sm {
		min-height: 36px;
		padding: 0 13px;
		font-size: 0.75rem;
	}

	.attention {
		display: flex;
		align-items: center;
		gap: 10px;
		margin-bottom: 12px;
		padding: 7px 9px 7px 12px;
		border-radius: 16px;
		background: var(--color-warning-bg);
		border: 1px solid color-mix(in srgb, var(--color-warning) 22%, transparent);
		font-size: 12.5px;
		line-height: 1.4;
	}

	.attention > :global(.icon) {
		color: var(--color-warning);
	}

	.atext {
		flex: 1;
		min-width: 0;
		color: var(--color-text-secondary);
	}

	.atext b {
		margin-right: 4px;
		font-weight: 600;
		color: var(--color-text);
	}

	.banner-link {
		margin-left: auto;
		flex: none;
	}

	.home-lower {
		display: grid;
		grid-template-columns: minmax(0, 0.95fr) minmax(0, 1.05fr);
		grid-template-areas:
			'server activity'
			'newhere activity';
		gap: 14px;
		margin-top: 14px;
	}

	.server {
		grid-area: server;
	}

	.activity {
		grid-area: activity;
	}

	.newhere {
		grid-area: newhere;
	}

	.home-card {
		padding: 15px 17px;
	}

	.home-card h3 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 20px;
		font-weight: 500;
		letter-spacing: -0.012em;
	}

	.new-here {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
	}

	.new-here h3 {
		font-size: 21px;
	}

	.new-here p {
		margin: 3px 0 10px;
		font-size: 12.5px;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	@media (max-width: 1020px) {
		.home-lower {
			grid-template-columns: 1fr 1fr;
		}
	}

	@media (max-width: 900px) {
		.home {
			padding: 16px 14px;
		}

		.home-hero {
			margin-bottom: 18px;
		}

		.home-head h1 {
			font-size: 26px;
		}

		.home-lower {
			grid-template-columns: 1fr;
			grid-template-areas:
				'server'
				'activity'
				'newhere';
		}

		.attention {
			flex-wrap: wrap;
		}

		.banner-link {
			margin-left: 0;
		}

		.addr-pill {
			height: 44px;
			padding: 0 0 0 14px;
		}

		.addr-pill .copy {
			width: 44px;
			height: 44px;
		}

		.btn-sm {
			min-height: 44px;
			padding: 0 15px;
		}
	}
</style>
