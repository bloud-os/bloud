<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AppIcon from './AppIcon.svelte';
	import IconButton from './IconButton.svelte';
	import TileShell from './TileShell.svelte';
	import { appView, homeLoading, isLaunchable, opensProgressInsteadOfLaunching, select } from '$lib/store';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { browser } from '$app/environment';
	import { type App } from '$lib/types';

	interface Props {
		itemId: string;
		onAppClick?: (app: App) => void;
		onAppContextMenu?: (e: MouseEvent, app: App) => void;
	}

	let { itemId, onAppClick, onAppContextMenu }: Props = $props();

	const view = select((s) => appView(s, itemId));
	const loading = select(homeLoading);

	let app = $derived(view.current.app);
	let displayName = $derived(app?.display_name ?? itemId);
	let status = $derived(app?.status ?? null);
	let isInstalling = $derived(app ? view.current.installing : !loading.current);
	let isFailed = $derived(status === 'failed');
	let isDegraded = $derived(status === 'error');
	// While installing, the tile shows only the app name; the icon itself
	// carries the loading animation (a spinning accent ring). Live phase
	// detail lives in the install detail modal, not on the tile.
	let isStopped = $derived(status === 'stopped');

	// A tile the browser can open is a real link: the hover address, middle-click,
	// and "Copy link address" come from the element itself. The states that open
	// the install view instead keep the div and the custom handler.
	let href = $derived(browser && isLaunchable(app) ? getAppUrl(app.catalog_id) : undefined);

	let state = $derived<'installing' | 'failed' | 'degraded' | 'stopped' | undefined>(
		isInstalling
			? 'installing'
			: isFailed
				? 'failed'
				: isDegraded
					? 'degraded'
					: isStopped
						? 'stopped'
						: undefined
	);

	function activate(event: MouseEvent | KeyboardEvent) {
		if (event instanceof KeyboardEvent && event.key !== 'Enter' && event.key !== ' ') return;
		if (!app) return;
		event.preventDefault();
		onAppClick?.(app);
	}

	function openMenu(event: MouseEvent) {
		if (!app) return;
		event.stopPropagation();
		onAppContextMenu?.(event, app);
	}
</script>

<TileShell {displayName} {state} {href} onactivate={activate} oncontextmenu={(event) => openMenu(event)}>
	{#snippet icon()}
		<AppIcon appName={itemId} {displayName} size="lg" transparent={isInstalling} />
		{#if isInstalling}
			<div class="install-spinner" role="status" aria-label="Installing"></div>
		{/if}
	{/snippet}

	{#snippet menu()}
		{#if app && !isInstalling}
			<!-- The same menu the right-click opens, given a control a person can see.
			     Rename, client access, and uninstall were reachable only through
			     `oncontextmenu`, which has no visible affordance and no touch path. The
			     click stops here so the grid never reads it as a tile activation. -->
			<IconButton
				icon="more-vertical"
				size={16}
				title="{displayName} actions"
				variant="ghost"
				onclick={openMenu}
			/>
		{/if}
	{/snippet}
</TileShell>

<style>
	.install-spinner {
		position: absolute;
		inset: -4px;
		border: 2px solid var(--color-border);
		border-top-color: var(--color-accent);
		border-radius: 50%;
		animation: spin 0.9s linear infinite;
	}

	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}
</style>
