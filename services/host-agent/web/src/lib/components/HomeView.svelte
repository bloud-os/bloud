<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount, tick } from 'svelte';
	import { browser } from '$app/environment';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import GridStackGrid from '$lib/components/GridStackGrid.svelte';
	import AppContextMenu from '$lib/components/AppContextMenu.svelte';
	import ClientAccessModal from '$lib/components/ClientAccessModal.svelte';
	import LoadingGrid from '$lib/components/LoadingGrid.svelte';
	import EmptyState from '$lib/components/EmptyState.svelte';
	import ErrorState from '$lib/components/ErrorState.svelte';
	import UninstallModal from '$lib/components/UninstallModal.svelte';
	import RenameModal from '$lib/components/RenameModal.svelte';
	import AppInstallModal from '$lib/components/AppInstallModal.svelte';
	import ExternalAppModal from '$lib/components/ExternalAppModal.svelte';
	import ExternalAppContextMenu from '$lib/components/ExternalAppContextMenu.svelte';
	import ExternalAppConfigModal from '$lib/components/ExternalAppConfigModal.svelte';
	import ExternalAppRemoveModal from '$lib/components/ExternalAppRemoveModal.svelte';
	import WidgetPicker from '$lib/widgets/WidgetPicker.svelte';
	import Button from '$lib/components/Button.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import { AppStatus, type App } from '$lib/types';
	import {
		appView,
		enabledWidgetIds,
		gridApps,
		homeLoading,
		homeSummary,
		opensProgressInsteadOfLaunching,
		select,
		useAppActions,
		useExternalAppActions
	} from '$lib/store';
	import { fetchExternalApps, type ExternalApp } from '$lib/clients/settingsClient';
	import { getAppUrl } from '$lib/utils/appUrl';

	const installed = select(gridApps);

	const appActions = useAppActions();
	const externalActions = useExternalAppActions();
	const summary = select(homeSummary);
	const loading = select(homeLoading);
	const readError = select((s) => s.apps.error);
	const launchers = select((s) => s.launchers.items);
	const widgets = select(enabledWidgetIds);

	// The Add menu. One control, one verb, three kinds of thing a home screen
	// can gain. Before this the header carried "Browse catalog" (a button of its
	// own) beside an "Add" menu holding the other two, so the same job was split
	// across two controls with different shapes and neither said what the other
	// did.
	let addMenuOpen = $state(false);
	let addMenuEl = $state<HTMLDivElement | null>(null);
	let addMenuListEl = $state<HTMLDivElement | null>(null);

	function closeAddMenu(event: MouseEvent) {
		if (addMenuEl && event.target instanceof Node && addMenuEl.contains(event.target)) return;
		addMenuOpen = false;
	}

	/**
	 * Open the menu and put focus on its first item, so the menu is reachable and
	 * usable from the keyboard alone. Without the focus move a keyboard user
	 * presses Add and lands back on Add with nothing to tab into until the next
	 * tab stop past it.
	 */
	function openAddMenu() {
		addMenuOpen = true;
		void tick().then(() => addMenuListEl?.querySelector<HTMLElement>('.add-menu-item')?.focus());
	}

	function closeAddMenuAndFocus() {
		addMenuOpen = false;
		addMenuEl?.querySelector<HTMLElement>('button')?.focus();
	}

	/** Arrow keys move between menu items; Escape closes and returns the trigger. */
	function handleAddMenuKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			closeAddMenuAndFocus();
			return;
		}
		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
		event.preventDefault();
		const items = [...(addMenuListEl?.querySelectorAll<HTMLElement>('.add-menu-item') ?? [])];
		if (items.length === 0) return;
		const current = items.indexOf(document.activeElement as HTMLElement);
		const step = event.key === 'ArrowDown' ? 1 : -1;
		items[(current + step + items.length) % items.length]?.focus();
	}

	// The kinds a home screen can gain. One row of data, not three copies of the
	// same button: a fourth kind is one entry here and nothing else.
	const addKinds = [
		{
			icon: 'store',
			name: 'App',
			note: 'Install one from the catalog',
			run: () => openCatalog()
		},
		{
			icon: 'grid',
			name: 'Widget',
			note: 'A live panel on this screen',
			run: () => (showWidgetPicker = true)
		},
		{
			icon: 'external-link',
			name: 'External app',
			note: 'A link to something you run',
			run: () => (showExternalAppModal = true)
		}
	];

	// Context menu state
	let contextMenuApp = $state<App | null>(null);
	let contextMenuPos = $state({ x: 0, y: 0 });

	// Modal state
	let uninstallAppName = $state<string | null>(null);
	let renameAppName = $state<string | null>(null);
	let renameCurrentDisplayName = $state<string>('');
	let clientAccessApp = $state<App | null>(null);
	let showWidgetPicker = $state(false);
	let installModalApp = $state<App | null>(null);

	// External tiles (launchers and remote installs) are not installed apps, so
	// they get their own menu and their own two modals rather than borrowing the
	// lifecycle ones. The menu carries only the record id and what the tile
	// already knows; the full record is fetched for the one action that needs it.
	let externalMenuId = $state<string | null>(null);
	let externalMenuPos = $state({ x: 0, y: 0 });
	let externalConfigApp = $state<ExternalApp | null>(null);
	let externalRemoveTarget = $state<{ name: string; isProvider: boolean } | null>(null);
	let externalRemoveId = $state<string | null>(null);
	let showExternalAppModal = $state(false);

	let externalRecords = $state<ExternalApp[]>([]);
	let externalRecordsInFlight: Promise<ExternalApp[]> | null = null;

	let externalMenuLauncher = $derived(launchers.current.find((l) => l.id === externalMenuId));

	// Live reference: the modal reads the app through the store rather than
	// holding the object the user clicked, so status and progress keep updating.
	const installModalView = select((s) =>
		installModalApp ? appView(s, installModalApp.catalog_id) : null
	);
	let installModalLiveApp = $derived(installModalView.current?.app ?? null);

	let mounted = $state(false);

	/** One-line summary of what is on the grid, shown under the title. */
	let subtitle = $derived.by(() => {
		if (!mounted || loading.current) return 'Loading…';
		if (readError.current) return 'Could not reach the host agent';
		const counts = summary.current;
		const noun = (count: number, word: string) => `${count} ${word}${count === 1 ? '' : 's'}`;
		// A group at zero says nothing the reader can act on, and a new instance
		// reads as "0 launchers · 0 widgets" forever. Name what is there.
		const parts = [
			counts.apps > 0 ? noun(counts.apps, 'app') : null,
			counts.launchers > 0 ? noun(counts.launchers, 'launcher') : null,
			counts.widgets > 0 ? noun(counts.widgets, 'widget') : null
		].filter((part) => part !== null);
		return parts.length > 0 ? parts.join(' · ') : 'Nothing on the grid yet';
	});

	onMount(() => {
		mounted = true;
		document.addEventListener('click', closeAddMenu);
		return () => document.removeEventListener('click', closeAddMenu);
	});

	// Clicking an in-flight or unhealthy tile opens the live install view
	// (investigation is the point); clicking a running tile opens the app.
	function handleAppClick(app: App) {
		if (!browser) return;
		if (opensProgressInsteadOfLaunching(app)) {
			installModalApp = app;
			return;
		}
		if (app.status === AppStatus.Uninstalling) return;

		window.open(getAppUrl(app.catalog_id), '_blank');
	}

	async function handleRetryInstall(appName: string) {
		const result = await appActions.install(appName);
		if (!result.ok) console.error('Retry install failed:', result.error);
	}

	function handleContextMenu(e: MouseEvent, app: App) {
		e.preventDefault();
		contextMenuApp = app;
		contextMenuPos = { x: e.clientX, y: e.clientY };
	}

	/**
	 * Read the external records, coalescing concurrent calls onto one request.
	 *
	 * The list is fetched rather than widened into the home snapshot because the
	 * config form needs fields the tile never uses: the stored contract values
	 * and which contracts hold a credential. A second source of truth on the
	 * same screen is the thing to avoid here, not a second request.
	 */
	function refreshExternalApps(): Promise<ExternalApp[]> {
		if (externalRecordsInFlight) return externalRecordsInFlight;
		externalRecordsInFlight = fetchExternalApps()
			.then((records) => {
				externalRecords = records;
				return records;
			})
			.catch((err) => {
				console.error('Could not load external apps:', err);
				return externalRecords;
			})
			.finally(() => {
				externalRecordsInFlight = null;
			});
		return externalRecordsInFlight;
	}

	function handleLauncherContextMenu(e: MouseEvent, itemId: string) {
		e.preventDefault();
		// Start the read now, not on the click that follows. The menu itself needs
		// nothing but the tile, so it opens instantly; by the time the pointer
		// reaches a menu item the record is already in.
		void refreshExternalApps();
		externalMenuId = itemId;
		externalMenuPos = { x: e.clientX, y: e.clientY };
	}

	async function handleConfigureExternalApp(itemId: string) {
		const records = await refreshExternalApps();
		const record = records.find((a) => a.id === itemId);
		if (!record) {
			console.error('No external app record for', itemId);
			return;
		}
		externalConfigApp = record;
	}

	function handleRemoveExternalApp() {
		const launcher = externalMenuLauncher;
		externalRemoveId = externalMenuId;
		externalRemoveTarget = {
			name: launcher?.name ?? 'this app',
			// A tile stands for a catalog app exactly when it carries one; a bare
			// contract provider never reaches the grid at all.
			isProvider: !!launcher?.app
		};
	}

	function doRemoveExternalApp() {
		if (!externalRemoveId) return;
		// The store owns the request and the toast. The tile leaves when the
		// external list is re-read, which `onsaved` drives.
		void externalActions.remove(externalRemoveId);
	}

	// Context menu handlers
	function handleRenameClick(app: App) {
		renameAppName = app.catalog_id;
		renameCurrentDisplayName = app.display_name;
	}

	function handleUninstallClick(app: App) {
		uninstallAppName = app.catalog_id;
	}

	function handleClientAccessClick(app: App) {
		clientAccessApp = app;
	}

	// Modal actions
	async function doUninstall(appName: string, clearData: boolean) {
		const result = await appActions.uninstall(appName, clearData);
		if (!result.ok) console.error('Uninstall failed:', result.error);
	}

	async function doRename(appName: string, newDisplayName: string) {
		const result = await appActions.rename(appName, newDisplayName);
		if (!result.ok) console.error('Rename failed:', result.error);
	}

	let isEmpty = $derived(summary.current.empty);

	// The catalog is a modal now, so the entry is a navigation to the route that
	// renders it. The URL stays shareable and the browser Back button closes the
	// modal, which a purely local `open` flag would not give.
	function openCatalog() {
		void goto(resolve('/catalog'));
	}
</script>

<div class="page">
	<header class="page-header">
		<div class="header-content">
			<h1>Home</h1>
			<p class="subtitle">{subtitle}</p>
		</div>
		<!-- One Add control. Every item in its menu puts something new on the grid,
		     and the menu names the kind of thing rather than repeating the verb:
		     three rows, each an icon, a name, and what it gets you. -->
		<div class="add-menu" bind:this={addMenuEl}>
			<Button
				variant="primary"
				size="sm"
				aria-haspopup="menu"
				aria-expanded={addMenuOpen}
				onclick={() => (addMenuOpen ? closeAddMenuAndFocus() : openAddMenu())}
			>
				<Icon name="plus" size={15} />
				Add
			</Button>
			{#if addMenuOpen}
				<div
					class="add-menu-list"
					role="menu"
					aria-label="Add to home"
					tabindex="-1"
					bind:this={addMenuListEl}
					onkeydown={handleAddMenuKeydown}
				>
					{#each addKinds as kind (kind.name)}
						<button
							class="add-menu-item"
							type="button"
							role="menuitem"
							onclick={() => {
								addMenuOpen = false;
								kind.run();
							}}
						>
							<span class="add-menu-icon"><Icon name={kind.icon} size={17} /></span>
							<span class="add-menu-text">
								<span class="add-menu-name">{kind.name}</span>
								<span class="add-menu-note">{kind.note}</span>
							</span>
						</button>
					{/each}
				</div>
			{/if}
		</div>
	</header>

	{#if !mounted || loading.current}
		<LoadingGrid />
	{:else if readError.current}
		<ErrorState message={readError.current} />
	{:else if isEmpty}
		<EmptyState onaction={openCatalog} />
	{:else}
		<GridStackGrid
			onAppClick={handleAppClick}
			onAppContextMenu={handleContextMenu}
			onLauncherContextMenu={handleLauncherContextMenu}
		/>
	{/if}
</div>

<AppContextMenu
	app={contextMenuApp}
	position={contextMenuPos}
	onRename={handleRenameClick}
	onUninstall={handleUninstallClick}
	onClientAccess={handleClientAccessClick}
	onClose={() => (contextMenuApp = null)}
/>

<ClientAccessModal
	appName={clientAccessApp?.catalog_id ?? null}
	displayName={clientAccessApp?.display_name ?? ''}
	onclose={() => (clientAccessApp = null)}
/>

<UninstallModal
	appName={uninstallAppName}
	onclose={() => (uninstallAppName = null)}
	onuninstall={doUninstall}
/>

<RenameModal
	appName={renameAppName}
	currentDisplayName={renameCurrentDisplayName}
	onclose={() => (renameAppName = null)}
	onrename={doRename}
/>

<AppInstallModal
	app={installModalLiveApp}
	onclose={() => (installModalApp = null)}
	onretry={handleRetryInstall}
/>

<WidgetPicker open={showWidgetPicker} onclose={() => (showWidgetPicker = false)} />

<ExternalAppContextMenu
	itemId={externalMenuId}
	displayName={externalMenuLauncher?.name ?? 'external app'}
	isProvider={!!externalMenuLauncher?.app}
	position={externalMenuPos}
	onConfigure={handleConfigureExternalApp}
	onRemove={handleRemoveExternalApp}
	onClose={() => (externalMenuId = null)}
/>

<!-- Keyed on the record id so switching to a different record remounts the
     form instead of leaving the previous record's half-typed edits on screen. -->
{#key externalConfigApp?.id ?? null}
	<ExternalAppConfigModal
		app={externalConfigApp}
		onclose={() => (externalConfigApp = null)}
		onsaved={() => void refreshExternalApps()}
	/>
{/key}

<ExternalAppRemoveModal
	target={externalRemoveTarget}
	onclose={() => (externalRemoveTarget = null)}
	onremove={doRemoveExternalApp}
/>

<ExternalAppModal
	open={showExternalAppModal}
	onclose={() => (showExternalAppModal = false)}
	onsaved={() => void refreshExternalApps()}
/>

<style>
	/* One control, so nothing needs grouping: the header has a title block and
	   one action, and the action sits at the end of the row on its own. */
	.add-menu {
		position: relative;
	}

	/* A menu of kinds, not of verbs: the icon and the plain name say what you
	   get, and the line under it says where it comes from. */
	.add-menu-list {
		position: absolute;
		top: calc(100% + 6px);
		right: 0;
		z-index: 30;
		display: flex;
		flex-direction: column;
		gap: 2px;
		width: 300px;
		padding: var(--space-xs);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		box-shadow: var(--shadow-popover);
	}

	.add-menu-item {
		display: flex;
		align-items: flex-start;
		gap: var(--space-sm);
		padding: var(--space-sm) var(--space-md);
		background: none;
		border: none;
		border-radius: var(--radius-sm);
		color: var(--color-text);
		text-align: left;
		cursor: pointer;
	}

	.add-menu-item:hover,
	.add-menu-item:focus-visible {
		background: var(--color-bg-subtle);
		outline: none;
	}

	.add-menu-item:focus-visible {
		box-shadow: inset 0 0 0 2px var(--color-focus);
	}

	.add-menu-icon {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 30px;
		height: 30px;
		flex-shrink: 0;
		color: var(--color-text-secondary);
	}

	.add-menu-text {
		display: flex;
		flex-direction: column;
		gap: 1px;
		min-width: 0;
	}

	.add-menu-name {
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		line-height: 1.3;
	}

	.add-menu-note {
		font-family: var(--font-sans);
		font-size: 0.75rem;
		line-height: 1.3;
		color: var(--color-text-muted);
	}

	/* Below 640px the header stacks and the Add button sits on the left, so a
	   menu anchored to its right edge opens off the left of the screen. Anchor
	   the left edge to the button instead: 300px fits a 320px-wide phone. */
	@media (max-width: 640px) {
		.add-menu-list {
			left: 0;
			right: auto;
		}
	}
</style>
