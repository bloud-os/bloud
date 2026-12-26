<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount, onDestroy, tick } from 'svelte';
	import { browser } from '$app/environment';
	import Icon from './Icon.svelte';
	import type { App, Point } from '$lib/types';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { isAdmin, select } from '$lib/store';

	const admin = select(isAdmin);

	interface Props {
		app: App | null;
		position: Point;
		onRename?: (app: App) => void;
		onUninstall?: (app: App) => void;
		onClientAccess?: (app: App) => void;
		onClose?: () => void;
	}

	let { app, position, onRename, onUninstall, onClientAccess, onClose }: Props = $props();

	let menuEl = $state<HTMLDivElement>();

	function handleRename() {
		if (app) {
			onRename?.(app);
			onClose?.();
		}
	}

	function handleUninstall() {
		if (app) {
			onUninstall?.(app);
			onClose?.();
		}
	}

	// The component stays mounted while the prop is null, so onMount is not
	// enough: move focus into the first item when the menu opens.
	$effect(() => {
		if (!app) return;
		void tick().then(() => menuEl?.querySelector<HTMLElement>('.context-item')?.focus());
	});

	function handleClientAccess() {
		if (app) {
			onClientAccess?.(app);
			onClose?.();
		}
	}

	/**
	 * The tile is a real link, but the browser's own menu never gets a chance to
	 * offer "Copy link address": the tile suppresses it so this menu can open.
	 * The item puts the address on the clipboard from the same right-click.
	 */
	async function handleCopyLink() {
		if (!app) return;
		try {
			await navigator.clipboard.writeText(getAppUrl(app.catalog_id));
		} catch (err) {
			console.error('Could not copy the app address to the clipboard:', err);
		}
		onClose?.();
	}

	function handleDocumentClick(event: MouseEvent) {
		// Dismiss only on clicks outside the menu; clicks inside (buttons, padding)
		// must not close it before the button's own handler runs.
		if (menuEl && event.target instanceof Node && menuEl.contains(event.target)) return;
		onClose?.();
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			onClose?.();
			return;
		}
		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
		event.preventDefault();
		const items = [...(menuEl?.querySelectorAll<HTMLElement>('.context-item') ?? [])];
		if (items.length === 0) return;
		const current = items.indexOf(document.activeElement as HTMLElement);
		const step = event.key === 'ArrowDown' ? 1 : -1;
		items[(current + step + items.length) % items.length]?.focus();
	}

	// Nudge set after the menu is measured, so a menu opened near an edge stays
	// whole. The tile actions button sits in a tile's top-right corner, so the
	// right-hand column opened the menu off-screen.
	let nudge = $state({ x: 0, y: 0 });

	function keepInsideViewport() {
		if (!menuEl || !browser) return;
		const box = menuEl.getBoundingClientRect();
		const margin = 8;
		nudge = {
			x: Math.min(0, window.innerWidth - margin - box.right),
			y: Math.min(0, window.innerHeight - margin - box.bottom)
		};
	}

	onMount(() => {
		document.addEventListener('click', handleDocumentClick);
		keepInsideViewport();
	});

	onDestroy(() => {
		if (browser) {
			document.removeEventListener('click', handleDocumentClick);
		}
	});
</script>

{#if app && admin.current}
	<div
		bind:this={menuEl}
		class="context-menu"
		style="left: {position.x + nudge.x}px; top: {position.y + nudge.y}px;"
		role="menu"
		aria-label={`Menu for ${app.display_name}`}
		tabindex="-1"
		onkeydown={handleKeydown}
	>
		<button class="context-item" role="menuitem" onclick={handleRename}>
			<Icon name="edit" size={16} />
			Rename
		</button>
		{#if app.has_client_access}
			<button class="context-item" role="menuitem" onclick={handleClientAccess}>
				<Icon name="key" size={16} />
				Client access
			</button>
		{/if}
		<button class="context-item" role="menuitem" onclick={handleCopyLink}>
			<Icon name="copy" size={16} />
			Copy link address
		</button>
		<hr class="context-divider" role="separator" />
		{#if !app.derived}
			<button class="context-item danger" role="menuitem" onclick={handleUninstall}>
				<Icon name="trash" size={16} />
				Uninstall
			</button>
		{/if}
	</div>
{/if}

<style>
	.context-menu {
		position: fixed;
		z-index: 1000;
		min-width: 180px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		box-shadow: var(--shadow-popover);
		padding: var(--space-xs) 0;
		animation: fadeIn 0.1s ease;
	}

	@keyframes fadeIn {
		from {
			opacity: 0;
			transform: scale(0.95);
		}
		to {
			opacity: 1;
			transform: scale(1);
		}
	}

	.context-item {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		width: 100%;
		padding: var(--space-sm) var(--space-md);
		background: transparent;
		border: none;
		color: var(--color-text);
		font-family: var(--font-serif);
		font-size: 0.875rem;
		text-align: left;
		cursor: pointer;
		transition: background 0.1s ease;
	}

	.context-item:hover {
		background: var(--color-bg-subtle);
	}

	.context-item.danger {
		color: var(--color-error);
	}

	.context-item.danger:hover {
		background: color-mix(in srgb, var(--color-danger) 14%, transparent);
	}

	.context-divider {
		height: 1px;
		margin: var(--space-xs) 0;
		border: none;
		background: var(--color-border);
	}
</style>
