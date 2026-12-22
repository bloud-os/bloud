<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { select } from '$lib/store';
	import AppIcon from '$lib/components/AppIcon.svelte';
	import IconButton from '$lib/components/IconButton.svelte';
	import TileShell from '$lib/components/TileShell.svelte';

	const launchers = select((s) => s.launchers.items);

	interface Props {
		itemId: string;
		onContextMenu?: (event: MouseEvent, itemId: string) => void;
	}

	let { itemId, onContextMenu }: Props = $props();

	let launcher = $derived(launchers.current.find((l) => l.id === itemId));
	let displayName = $derived(launcher?.name ?? itemId);
	let url = $derived(launcher?.url ?? '');
	// A launcher with a URL is a real link, the same fix the app tile got: the
	// browser owns hover, middle-click, and Enter. A record without a URL keeps
	// the div and the custom handler below.
	let href = $derived(url || undefined);

	function activate(event: MouseEvent | KeyboardEvent) {
		if (event instanceof KeyboardEvent && event.key !== 'Enter' && event.key !== ' ') return;
		if (!url) return;
		event.preventDefault();
		window.open(url, '_blank', 'noopener,noreferrer');
	}

	/**
	 * Right-click opens the operator's menu for this record. The default browser
	 * menu is suppressed because the tile is Bloud's own control, not a page
	 * element, and "Save link as" on a tile that stands for an integration is
	 * not an action anyone means.
	 */
	function handleContextMenu(event: MouseEvent) {
		event.preventDefault();
		onContextMenu?.(event, itemId);
	}

	/**
	 * The visible actions button routes into the same callback the right-click
	 * uses, so there is one menu for both paths. The click stops here so the
	 * grid never reads it as a tile activation and opens the launcher URL.
	 */
	function openMenu(event: MouseEvent) {
		event.stopPropagation();
		onContextMenu?.(event, itemId);
	}
</script>

<!-- A launcher is a tile with no lifecycle: it always opens the operator's URL
     in a new tab. It shares TileShell with AppTile so the two are the same shape
     on the grid, and differs only in what it draws and what a click does. -->
<TileShell {displayName} {href} onactivate={activate} oncontextmenu={handleContextMenu}>
	{#snippet icon()}
		{#if launcher?.app}
			<!-- A remote install of a catalog app borrows that app's icon, so the
			     tile looks the way the local one did. The icon lives with the
			     catalog entry, not with the record. -->
			<AppIcon appName={launcher.app} {displayName} size="lg" />
		{:else if launcher?.icon}
			<img src={launcher.icon} alt="" class="launcher-icon" />
		{:else}
			<span class="launcher-glyph" aria-hidden="true">↗</span>
		{/if}
	{/snippet}

	{#snippet menu()}
		<!-- The same menu the right-click opens, given a control a person can see.
		     Configure and Remove were reachable only through `oncontextmenu`, which
		     has no visible affordance and no touch path. -->
		<IconButton
			icon="more-vertical"
			size={16}
			title="{displayName} actions"
			variant="ghost"
			onclick={openMenu}
		/>
	{/snippet}
</TileShell>

<style>
	.launcher-icon {
		width: 64px;
		height: 64px;
		border-radius: 16px;
		object-fit: cover;
	}

	.launcher-glyph {
		font-size: 30px;
		line-height: 1;
		color: var(--color-text-muted);
	}
</style>
