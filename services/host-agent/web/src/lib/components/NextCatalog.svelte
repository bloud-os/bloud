<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Chip from '$lib/next/Chip.svelte';
	import EmptyState from '$lib/next/EmptyState.svelte';
	import { appSheet } from '$lib/next/appSheet.svelte';
	import { appStatuses, select, useCatalog } from '$lib/store';
	import { catalogCategories } from '$lib/utils/catalogBrowse';
	import { filterNextCatalogApps, nextCatalogEmptyState } from '$lib/utils/nextCatalog';
	import Icon from './Icon.svelte';
	import NextCatalogCard from './NextCatalogCard.svelte';
	import Skeleton from './Skeleton.svelte';

	const statuses = select(appStatuses);
	const progress = select((s) => s.progress.byId);
	const catalog = useCatalog();

	let searchQuery = $state('');
	let selectedCategory = $state<string | null>(null);

	let catalogApps = $derived(catalog.apps);
	let catalogLoading = $derived(catalog.loading);
	let catalogError = $derived(catalog.error);
	let categories = $derived(catalogCategories(catalogApps));
	let filteredApps = $derived(
		filterNextCatalogApps(catalogApps, { query: searchQuery, category: selectedCategory })
	);
	let resultCount = $derived(filteredApps.length);
	let empty = $derived(nextCatalogEmptyState(searchQuery, selectedCategory, catalogApps.length));

	function statusOf(catalogId: string): string | undefined {
		return statuses.current[catalogId];
	}

	function categoryLabel(category: string): string {
		return category.charAt(0).toUpperCase() + category.slice(1);
	}

	function progressOf(catalogId: string) {
		return progress.current[catalogId] ?? null;
	}

	function openSheet(catalogId: string) {
		appSheet.open(catalogId);
	}
</script>

<div class="catalog-page">
	<header class="page-head">
		<div class="eyebrow">Catalog</div>
		<h1>Add something new</h1>
		<p>Install an app and Bloud sets up the address, sign-in, and storage.</p>
	</header>

	<div class="search-wrap">
		<span class="search-icon" aria-hidden="true">
			<Icon name="search" size={18} />
		</span>
		<input
			class="search-input"
			type="search"
			placeholder="Search apps"
			aria-label="Search apps"
			autocomplete="off"
			bind:value={searchQuery}
		/>
	</div>

	{#if !catalogLoading && !catalogError && categories.length > 0}
		<div class="chips" role="group" aria-label="Filter by category">
			<Chip active={selectedCategory === null} onclick={() => (selectedCategory = null)}>All</Chip>
			{#each categories as category (category)}
				<Chip
					active={selectedCategory === category}
					onclick={() => (selectedCategory = category)}
				>
					{categoryLabel(category)}
				</Chip>
			{/each}
		</div>
	{/if}

	<div class="meta-row">
		{#if !catalogLoading && !catalogError}
			<span aria-live="polite">
				{resultCount}
				{resultCount === 1 ? 'app' : 'apps'}
			</span>
		{:else}
			<span></span>
		{/if}
		<span>Approximate sizes</span>
	</div>

	{#if catalogLoading}
		<p class="visually-hidden" role="status">Loading catalog</p>
		<div class="grid" aria-hidden="true">
			{#each Array(6) as _, index (index)}
				<div class="skeleton-card">
					<Skeleton width="48px" height="48px" radius="14px" />
					<div class="skeleton-lines">
						<Skeleton width="38%" height="15px" />
						<Skeleton width="92%" height="12px" />
						<Skeleton width="70%" height="12px" />
						<Skeleton width="46%" height="11px" />
					</div>
				</div>
			{/each}
		</div>
	{:else if catalogError}
		<EmptyState title="Could not load the catalog" description={catalogError} />
	{:else if filteredApps.length === 0}
		<EmptyState title={empty.title} description={empty.description} />
	{:else}
		<div class="grid">
			{#each filteredApps as app (app.catalogId)}
				<NextCatalogCard
					{app}
					status={statusOf(app.catalogId)}
					progress={progressOf(app.catalogId)}
					onopen={openSheet}
				/>
			{/each}
		</div>
	{/if}
</div>

<style>
	.catalog-page {
		max-width: 1120px;
		margin: 0 auto;
		padding: 22px 24px 64px;
		font-family: var(--font-sans);
	}

	.page-head {
		margin-bottom: 16px;
	}

	.eyebrow {
		margin-bottom: 4px;
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.02em;
		color: var(--color-text-muted);
	}

	h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.82rem;
		font-weight: 500;
		letter-spacing: -0.02em;
		line-height: 1.12;
	}

	.page-head p {
		margin: 4px 0 0;
		font-size: 0.8rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.search-wrap {
		position: relative;
		margin-bottom: 10px;
	}

	.search-icon {
		position: absolute;
		left: 16px;
		top: 50%;
		transform: translateY(-50%);
		display: flex;
		color: var(--color-text-muted);
		pointer-events: none;
	}

	.search-input {
		width: 100%;
		height: 48px;
		padding: 0 18px 0 46px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.82rem;
		box-shadow: var(--shadow-sm), var(--shadow-md);
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.search-input::placeholder {
		color: var(--color-text-muted);
	}

	.search-input:focus {
		outline: none;
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 4px var(--color-accent-softer);
	}

	.search-input::-webkit-search-cancel-button {
		-webkit-appearance: none;
		appearance: none;
	}

	.chips {
		display: flex;
		gap: 6px;
		overflow-x: auto;
		padding-bottom: 4px;
		margin-bottom: 12px;
		scrollbar-width: none;
		text-transform: capitalize;
	}

	.chips::-webkit-scrollbar {
		display: none;
	}

	.meta-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		margin-bottom: 10px;
		font-size: 0.7rem;
		color: var(--color-text-muted);
	}

	.grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: 12px;
	}

	.skeleton-card {
		display: flex;
		gap: 12px;
		padding: 14px;
		border-radius: 22px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.skeleton-lines {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 8px;
	}

	@media (max-width: 900px) {
		.catalog-page {
			padding: 16px 14px 96px;
		}

		h1 {
			font-size: 1.53rem;
		}

		.grid {
			grid-template-columns: 1fr;
		}
	}
</style>
