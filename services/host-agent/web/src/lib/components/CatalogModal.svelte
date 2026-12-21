<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { SvelteSet } from 'svelte/reactivity';
	import Modal from './Modal.svelte';
	import CloseButton from './CloseButton.svelte';
	import CatalogAppCard from './CatalogAppCard.svelte';
	import CatalogSkeleton from './CatalogSkeleton.svelte';
	import CategoryFilter from './CategoryFilter.svelte';
	import CatalogZeroState from './CatalogZeroState.svelte';
	import { debounce } from '$lib/utils/debounce';
	import AppDetail from './AppDetail.svelte';
	import UninstallConfirm from './UninstallConfirm.svelte';
	import Icon from './Icon.svelte';
	import { type CatalogApp, AppStatus } from '$lib/types';
	import { installBrief, type BriefContext } from '$lib/utils/installBrief';
	import { allApps, select, useAppActions } from '$lib/store';
	import { fetchCatalog } from '$lib/clients/catalog';

	/**
	 * The catalog as a modal with two views.
	 *
	 * The list and one app's page share this dialog: choosing a card swaps the
	 * list for the app, and Back swaps it back. Before, the catalog was a route
	 * and the app detail was a second modal stacked on top of it, so the detail
	 * covered the list it came from and the only way back was to close it.
	 *
	 * The route still exists and still renders this (`/catalog`), so the URL is
	 * shareable and the browser Back button closes the modal.
	 */
	interface Props {
		open?: boolean;
		onclose: () => void;
	}

	let { open = true, onclose }: Props = $props();

	const installedApps = select(allApps);

	const appActions = useAppActions();

	let catalogApps = $state<CatalogApp[]>([]);
	let catalogLoading = $state(true);
	let catalogError = $state('');

	let selectedApp = $state<CatalogApp | null>(null);

	let searchQuery = $state('');
	let appliedQuery = $state('');
	let selectedCategory = $state<string | null>(null);

	// Removal is confirmed, never implicit. The detail hands the name here and the
	// same confirmation the home grid shows answers, so one destructive act has
	// one safety level and one write path. It renders inside this dialog rather
	// than as a second one: a dialog stacked on a dialog leaves the one underneath
	// inert, and closing the top one has to hand the surface back.
	let uninstallTarget = $state<string | null>(null);

	/**
	 * Put the caret in the search field when the dialog opens.
	 *
	 * `Modal` looks for `[data-autofocus]` once, at open. The catalog is still
	 * loading at that moment, so the field does not exist yet and focus lands on
	 * the close button instead - the control nobody came to the catalog for. This
	 * effect catches the field when it appears. It runs once per open, so a later
	 * catalog refresh that re-renders the field does not pull focus out from
	 * under the operator.
	 */
	let searchEl = $state<HTMLInputElement>();
	let searchFocused = $state(false);

	$effect(() => {
		if (!open) {
			searchFocused = false;
			return;
		}
		if (searchFocused || !searchEl || selectedApp) return;
		searchFocused = true;
		searchEl.focus();
	});

	function getAppStatus(name: string): AppStatus | undefined {
		return installedApps.current.find((a) => a.catalog_id === name)?.status;
	}

	// The catalog read is the answer to "is this a real app a person can install",
	// and the installed read is the answer to "is it here already". The detail's
	// brief is built from those two facts and nothing else, so it can never claim
	// a wiring the catalog did not declare.
	const briefContext: BriefContext = {
		isInstalled: (name) => getAppStatus(name) !== undefined,
		isUserApp: (name) => catalogApps.some((a) => a.catalogId === name),
		displayName: (name) => catalogApps.find((a) => a.catalogId === name)?.displayName || name
	};

	let detailSections = $derived(selectedApp ? installBrief(selectedApp, briefContext) : []);

	let categories = $derived.by(() => {
		const cats = new SvelteSet<string>();
		for (const app of catalogApps) {
			if (app.category) cats.add(app.category);
		}
		return Array.from(cats).sort();
	});

	/** Case- and punctuation-insensitive, so "qBittorrent" sorts under Q, not Z. */
	const nameCollator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });

	let filteredApps = $derived.by(() => {
		let result = catalogApps;

		if (selectedCategory) {
			result = result.filter((app) => app.category === selectedCategory);
		}

		if (appliedQuery) {
			const query = appliedQuery.toLowerCase();
			result = result.filter(
				(app) =>
					app.catalogId.toLowerCase().includes(query) ||
					app.displayName?.toLowerCase().includes(query) ||
					app.description?.toLowerCase().includes(query)
			);
		}

		/* The catalog arrives in app-id order, and ids do not sort where their labels
		   do: `ha-mcp` sorts before `hermes` and `homeassistant` sorts after
		   `hindsight`, so "Home Assistant MCP" and "Home Assistant" land at opposite
		   ends of the H block. The copy is a new array because an unfiltered result is
		   the store's own array. */
		return [...result].sort((a, b) =>
			nameCollator.compare(a.displayName ?? a.catalogId, b.displayName ?? b.catalogId)
		);
	});

	/**
	 * The filter runs on a delay, not on every keystroke.
	 *
	 * The field is bound straight to the filter, so each character re-renders every
	 * card in the catalog. "jellyfin" is eight keystrokes and two hundred and forty
	 * card renders, and the last seven of them describe a query nobody meant to
	 * search for. 150ms is under the pause a person takes between words, so the
	 * grid redraws once, on the word they actually typed.
	 */
	const SEARCH_DEBOUNCE_MS = 150;
	const applySearch = debounce((query: string) => {
		appliedQuery = query;
	}, SEARCH_DEBOUNCE_MS);

	$effect(() => {
		applySearch(searchQuery.trim());
		return () => applySearch.cancel();
	});

	// Announced, not printed next to the grid: the count is the only feedback a
	// filter gives to someone who cannot see the grid redraw.
	let resultCount = $derived(filteredApps.length);

	onMount(async () => {
		try {
			catalogApps = await fetchCatalog();
		} catch (err) {
			catalogError = err instanceof Error ? err.message : 'Failed to load apps';
		} finally {
			catalogLoading = false;
		}
	});

	async function handleInstall(appName: string) {
		// The command never throws: the outcome is the return value, and the store
		// holds the record either way.
		const result = await appActions.install(appName);
		if (!result.ok) console.error('Install failed:', result.error);
	}

	async function handleUninstall(appName: string, clearData: boolean) {
		const result = await appActions.uninstall(appName, clearData);
		if (!result.ok) console.error('Uninstall failed:', result.error);
		// The detail describes an app that is no longer there, so fall back to the
		// list whether the removal landed or the store reported the failure.
		uninstallTarget = null;
		selectedApp = null;
	}

	function clearFilters() {
		searchQuery = '';
		appliedQuery = '';
		selectedCategory = null;
	}

	/**
	 * What the zero state offers, which depends on what is actually filtering.
	 *
	 * "Clear filters" next to a search box the operator never touched is an
	 * instruction about something that is not wrong, so the control names the one
	 * thing that hides the apps and does only that.
	 */
	let zeroAction = $derived.by(() => {
		if (selectedCategory && appliedQuery) {
			return { label: 'Clear search and category', run: clearFilters };
		}
		if (selectedCategory) {
			return { label: 'Show every category', run: () => (selectedCategory = null) };
		}
		return { label: 'Clear search', run: () => (searchQuery = '') };
	});
</script>

<!-- The dialog names itself after whichever of its three views is showing, so a
     screen reader announces "Remove immich?" and not "App Catalog" over a
     confirmation. The ids stay written here because `modalContract.test.ts`
     asserts each one points at a heading that exists in this file or a child. -->
<Modal
	{open}
	{onclose}
	size="xl"
	fit={selectedApp !== null || uninstallTarget !== null}
	labelledBy={uninstallTarget ? 'uninstall-title' : selectedApp ? 'app-detail-title' : 'catalog-title'}
>
	{#if uninstallTarget}
		<UninstallConfirm
			appName={uninstallTarget}
			onclose={() => (uninstallTarget = null)}
			onuninstall={handleUninstall}
		/>
	{:else if selectedApp}
		<AppDetail
			app={selectedApp}
			status={getAppStatus(selectedApp.catalogId)}
			sections={detailSections}
			onback={() => (selectedApp = null)}
			{onclose}
			oninstall={handleInstall}
			onuninstall={(appName) => (uninstallTarget = appName)}
		/>
	{:else}
		<!-- The title, the search, the category chips, and the close button are one
		     sticky toolbar, so the three things an operator returns to while
		     scrolling a long list stay on screen. They share one row because two
		     stacked rows cost 64px of the frame for no gain: at 1100px there is room
		     for all four, and the row wraps on its own when there is not. -->
		<header class="catalog-header">
			<h2 id="catalog-title">App Catalog</h2>

			<div class="search-wrapper">
				<span class="search-icon" aria-hidden="true">
					<Icon name="search" size={18} />
				</span>
				<!-- Rendered before the catalog arrives. A field that appears when the read
				     lands moves the toolbar, and this is the control the operator reached
				     the dialog for. type="search" so a phone shows the right keyboard; the
				     field had no name at all before, so a screen reader announced only
				     "edit". aria-controls ties the field to the grid it changes, and the
				     live region below says what the change did, because a filter that
				     redraws a grid in silence has no visible effect for someone not looking
				     at it. The browser's own cancel button is switched off in CSS: this
				     field also draws one, and two X marks is one too many. -->
				<input
					type="search"
					class="search-input"
					placeholder="Search apps"
					aria-label="Search apps"
					autocomplete="off"
					aria-controls="catalog-results"
					data-autofocus
					bind:this={searchEl}
					bind:value={searchQuery}
				/>
				{#if searchQuery}
					<button
						class="search-clear"
						onclick={() => (searchQuery = '')}
						aria-label="Clear search"
					>
						<Icon name="close" size={16} />
					</button>
				{/if}
			</div>

				{#if !catalogLoading && !catalogError && categories.length > 0}
				<CategoryFilter
					{categories}
					selected={selectedCategory}
					onchange={(category) => (selectedCategory = category)}
				/>
			{/if}

			<span class="catalog-close">
				<CloseButton onclick={onclose} />
			</span>

			{#if !catalogLoading && !catalogError}
				<!-- Announced, not printed next to the grid: the count is the only feedback a
				     filter gives to someone who cannot see the grid redraw. -->
				<p class="visually-hidden" role="status" aria-live="polite">
					{resultCount}
					{resultCount === 1 ? 'app' : 'apps'} match
					{#if selectedCategory}in {selectedCategory}{/if}
				</p>
			{/if}
		</header>

		<div class="catalog-body">
			{#if catalogLoading}
				<CatalogSkeleton />
			{:else if catalogError}
				<div class="error-state">
					<p>{catalogError}</p>
				</div>
			{:else if filteredApps.length === 0}
				<CatalogZeroState
					query={appliedQuery}
					category={selectedCategory}
					total={catalogApps.length}
					{categories}
					action={zeroAction}
					onpick={(category) => {
						searchQuery = '';
						appliedQuery = '';
						selectedCategory = category;
					}}
				/>
			{:else}
				<div class="apps-grid" id="catalog-results">
					{#each filteredApps as app (app.catalogId)}
						<CatalogAppCard
							{app}
							status={getAppStatus(app.catalogId)}
							onclick={() => (selectedApp = app)}
						/>
					{/each}
				</div>
			{/if}
		</div>
	{/if}
</Modal>

<style>
	/* Sticky over the scrolling `.modal-content`, so the toolbar stays reachable
	   however far the list runs. The fill is opaque because cards scroll under it. */
	.catalog-header {
		position: sticky;
		top: 0;
		z-index: 2;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-sm) var(--space-md);
		/* The right padding clears the placed close button, so a long chip row
		   wraps before it reaches the glyph instead of sliding under it. The close
		   sits 4px from the edge and is 44px wide, so nothing may draw in the last
		   52px. */
		padding: var(--space-sm) calc(var(--tap-target-min) + var(--space-sm))
			var(--space-sm) var(--space-md);
		background: var(--color-bg-elevated);
		border-bottom: 1px solid var(--color-border);
	}

	.catalog-header h2 {
		margin: 0;
		font-size: 1.125rem;
		font-weight: 600;
		white-space: nowrap;
	}

	/* Placed, not flexed. Close belongs in the corner of the dialog at every
	   width, including the ones where the toolbar wraps to three rows, and a flex
	   item can only sit in one row. */
	.catalog-close {
		position: absolute;
		top: var(--space-xs);
		right: var(--space-xs);
	}

	.search-wrapper {
		position: relative;
		flex: 1 1 220px;
		min-width: 180px;
		max-width: 320px;
	}

	.search-icon {
		position: absolute;
		left: 12px;
		top: 50%;
		transform: translateY(-50%);
		/* Blockify the box around the glyph. A plain inline span sizes to the
		   inherited line-height, which is 27px here against an 18px icon, and the
		   glyph sits on that line's baseline: the box centered, the icon did not,
		   and it sat 5px high. A flex box hugs the glyph instead. */
		display: flex;
		color: var(--color-text-muted);
		pointer-events: none;
	}

	.search-input {
		width: 100%;
		padding: var(--space-sm) 44px var(--space-sm) 38px;
		min-width: 0;
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		transition: border-color 0.15s ease, box-shadow 0.15s ease;
	}

	.search-input::placeholder {
		color: var(--color-text-muted);
	}

	.search-input:focus {
		border-color: var(--color-accent);
		box-shadow: 0 0 0 3px color-mix(in srgb, var(--color-text) 12%, transparent);
	}

	/* The field is `type=search`, so WebKit draws its own cancel button inside it,
	   and this field also draws one. Two X marks sat side by side, one of them with
	   no accessible name. The custom one stays because it is the labelled one. */
	.search-input::-webkit-search-cancel-button,
	.search-input::-webkit-search-decoration {
		-webkit-appearance: none;
		appearance: none;
		margin: 0;
	}

	.search-clear {
		position: absolute;
		right: 2px;
		top: 50%;
		transform: translateY(-50%);
		display: flex;
		align-items: center;
		justify-content: center;
		/* The global 44px minimum applies to this button, so the field has to be
		   tall enough to hold it and the glyph has to stay centred inside it. */
		width: var(--tap-target-min);
		height: var(--tap-target-min);
		padding: 0;
		background: transparent;
		border: none;
		color: var(--color-text-muted);
		cursor: pointer;
		border-radius: var(--radius-sm);
		transition: color 0.1s ease, background 0.1s ease;
	}

	.search-clear:hover {
		color: var(--color-text);
		background: var(--color-bg-subtle);
	}

	/* `flex: 1` is what lets the zero state sit in the frame instead of floating
	   at the top of a dialog that is now mostly empty. */
	.catalog-body {
		flex: 1 1 auto;
		display: flex;
		flex-direction: column;
		padding: var(--space-md);
	}

	.apps-grid {
		display: grid;
		/* 320px, not 240. A card has to hold a category, a size, and an Open action
		   on one line, and a 240px track made that line overflow on every installed
		   app. This floor gives three columns on a laptop, two on a tablet, one on a
		   phone, and never a card too narrow for its own footer. */
		grid-template-columns: repeat(auto-fill, minmax(320px, 1fr));
		gap: var(--space-md);
	}

	.error-state {
		padding: var(--space-2xl);
		text-align: center;
		color: var(--color-error);
	}

</style>
