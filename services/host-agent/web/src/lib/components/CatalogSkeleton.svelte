<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Skeleton from './Skeleton.svelte';

	interface Props {
		/** How many cards to draw. Enough to fill the grid on a laptop. */
		count?: number;
	}

	// The catalog's own loading state. The catalog is the one route whose content
	// is not in the home snapshot, so it arrives on its own read and needs its own
	// skeleton: "Loading catalog..." over an empty page is the same bare-spinner
	// problem one level down.
	//
	// It draws cards and nothing else. The toolbar above already holds the real
	// search field while this runs, so a placeholder filter row here drew a second
	// one and then removed it.
	let { count = 8 }: Props = $props();
</script>

<div class="catalog-skeleton" aria-hidden="true">
	<div class="cards">
		{#each Array(count) as _, i (i)}
			<div class="card">
				<Skeleton width="44px" height="44px" radius="var(--radius-md)" />
				<div class="lines">
					<Skeleton width="38%" height="15px" />
					<Skeleton width="92%" height="12px" />
					<Skeleton width="70%" height="12px" />
					<Skeleton width="46%" height="11px" />
				</div>
			</div>
		{/each}
	</div>
</div>

<style>
	.catalog-skeleton {
		display: flex;
		flex-direction: column;
	}

	/* The same track sizing as `.apps-grid` in the catalog toolbar, so the cards
	   do not reflow when the real ones arrive. It had drifted to a 340px minimum
	   against the grid's 240px, which meant the skeleton promised a wider card
	   than the catalog ever delivered and the grid reflowed on arrival. */
	.cards {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
		gap: var(--space-md);
	}

	/* The same horizontal card the real one is: icon left, words beside it. */
	.card {
		display: flex;
		align-items: flex-start;
		gap: var(--space-md);
		padding: 12px var(--space-md);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
	}

	.lines {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
	}
</style>
