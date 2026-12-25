<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import StatusDot from '$lib/next/StatusDot.svelte';
	import { activityRows, type HomeActivityEntry } from '$lib/utils/homeDashboard';

	interface Props {
		history: HomeActivityEntry[];
		live: HomeActivityEntry[];
	}

	let { history, live }: Props = $props();
	let rows = $derived(activityRows(history, live, Date.now()));
</script>

<section class="card home-card" aria-label="Activity">
	<div class="ac-head">
		<h3>Activity</h3>
		<span class="sub">What changed recently</span>
	</div>
	{#if rows.length > 0}
		<div class="act-list">
			{#each rows as row (row.key)}
				<div class="act-item">
					<span class="act-dot"><StatusDot tone={row.tone} size={7} /></span>
					<span class="act-text">{row.text}</span>
					<span class="act-time">{row.time}</span>
				</div>
			{/each}
		</div>
	{:else}
		<p class="act-empty">Nothing has changed yet.</p>
	{/if}
</section>

<style>
	.card {
		max-width: 100%;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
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

	.ac-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		margin-bottom: 4px;
	}

	.ac-head .sub {
		font-family: var(--font-sans);
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.act-list {
		display: flex;
		flex-direction: column;
	}

	.act-item {
		display: grid;
		grid-template-columns: 8px minmax(0, 1fr) auto;
		column-gap: 10px;
		align-items: start;
		padding: 8px 0;
		border-top: 1px solid var(--color-bg-subtle);
	}

	.act-item:first-child {
		padding-top: 2px;
		border-top: 0;
	}

	.act-dot {
		display: grid;
		place-items: center;
		width: 8px;
		height: 18px;
	}

	.act-text {
		min-width: 0;
		font-family: var(--font-sans);
		font-size: 12.5px;
		line-height: 18px;
		color: var(--color-text);
		overflow-wrap: anywhere;
	}

	.act-time {
		font-family: var(--font-sans);
		font-size: 11.5px;
		line-height: 18px;
		color: var(--color-text-muted);
		white-space: nowrap;
	}

	.act-empty {
		margin: 4px 0 0;
		font-family: var(--font-sans);
		font-size: 12.5px;
		color: var(--color-text-muted);
	}
</style>
