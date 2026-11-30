<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AppIcon from './AppIcon.svelte';
	import IconButton from './IconButton.svelte';
	import { appView, homeLoading, select } from '$lib/store';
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

	let stateLabel = $derived(isFailed ? 'Failed' : isDegraded ? 'Degraded' : isStopped ? 'Stopped' : '');
	let ariaState = $derived(
		[isInstalling ? 'installing' : '', stateLabel.toLowerCase()].filter(Boolean).join(' ')
	);

	function activate(event: MouseEvent | KeyboardEvent) {
		if (event instanceof KeyboardEvent && event.key !== 'Enter' && event.key !== ' ') return;
		if (!app) return;
		event.preventDefault();
		onAppClick?.(app);
	}
</script>

<!-- Tiles stay activatable in every state: installing/failed open the install
     detail modal (investigation is the point), running opens the app. The
     activatable element is a div rather than a button so GridStack's drag handler
     does not skip it (it ignores mousedowns that land on buttons).

     The actions button is a sibling of that div, not a child. A `role="button"`
     element must hold no focusable descendant: axe fails it as `nested-interactive`
     (serious, WCAG 4.1.2), because a screen reader announces the outer button and
     loses, or double-announces, the inner one. The wrapper carries the drag handle
     and the positioning; the tile keeps the activation and the plate. -->
<div class="app-slot grid-drag-handle">
	<div
		class="app-tile"
		class:installing={isInstalling}
		class:failed={isFailed}
		class:degraded={isDegraded}
		class:stopped={isStopped}
		role="button"
		tabindex="0"
		aria-label={ariaState ? `${displayName}: ${ariaState}` : displayName}
		title={displayName}
		onclick={activate}
		onkeydown={activate}
		oncontextmenu={(e) => app && onAppContextMenu?.(e, app)}
	>
		<div class="app-icon-wrapper">
			<AppIcon appName={itemId} displayName={displayName} size="lg" transparent={isInstalling} />
			{#if isInstalling}
				<div class="install-spinner" role="status" aria-label="Installing"></div>
			{/if}
		</div>
		<span class="app-label">{displayName}</span>
		{#if stateLabel}
			<span class="phase-label" class:failed={isFailed} class:degraded={isDegraded}>{stateLabel}</span>
		{/if}
	</div>
	{#if app && !isInstalling}
		<!-- The same menu the right-click opens, given a control a person can see.
		     Rename, client access, and uninstall were reachable only through
		     `oncontextmenu`, which has no visible affordance and no touch path. The
		     click stops here so the grid never reads it as a tile activation. -->
		<div class="tile-menu">
			<IconButton
				icon="more-vertical"
				size={16}
				title="{displayName} actions"
				variant="ghost"
				onclick={(e) => {
					e.stopPropagation();
					onAppContextMenu?.(e, app);
				}}
			/>
		</div>
	{/if}
</div>

<style>
	/* The grid item's content box. It owns the positioning for the actions button
	   and the hover lift, so the button and the plate move as one. */
	.app-slot {
		position: relative;
		width: 100%;
		height: 100%;
		transition: transform 0.15s ease;
	}

	.app-slot:hover {
		transform: translateY(-1px);
	}

	.app-tile {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 6px;
		padding: var(--space-sm);
		width: 100%;
		height: 100%;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		color: var(--color-text);
		text-align: center;
		transition:
			border-color 0.15s ease,
			box-shadow 0.15s ease;
	}

	.app-slot:hover .app-tile {
		border-color: var(--color-border-strong);
		box-shadow: var(--shadow-sm);
	}

	.app-tile:focus-visible {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
	}

	/* The icon dims and the word says why. The dim used to sit on the whole tile,
	   which took the new "Stopped" label down with it: muted text at 0.55 over the
	   cream canvas is not a label anyone can read. */
	.app-tile.stopped .app-icon-wrapper {
		opacity: 0.55;
	}

	.app-icon-wrapper {
		position: relative;
		width: 48px;
		height: 48px;
		display: flex;
		align-items: center;
		justify-content: center;
	}

	.app-icon-wrapper :global(.app-icon.size-lg) {
		width: 48px;
		height: 48px;
		border-radius: 12px;
	}

	.app-icon-wrapper :global(.app-icon.size-lg img) {
		width: 38px;
		height: 38px;
	}

	.app-tile.failed .app-icon-wrapper {
		box-shadow: 0 0 0 2px var(--color-error);
		border-radius: 12px;
	}

	.app-tile.degraded .app-icon-wrapper {
		box-shadow: 0 0 0 2px var(--color-warning);
		border-radius: 12px;
	}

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

	.app-label {
		font-family: var(--font-sans);
		font-size: 12px;
		font-weight: 500;
		line-height: 1.25;
		color: var(--color-text);
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
		overflow-wrap: anywhere;
		width: 100%;
	}

	.phase-label {
		font-family: var(--font-sans);
		/* Was a literal 10px, under the 11px floor the rest of the UI keeps. The
		   root font size is 17px, so this renders 11.7px. */
		font-size: 0.6875rem;
		font-weight: 500;
		line-height: 1.2;
		color: var(--color-text-muted);
	}

	/* The actions control stays out of the way until the pointer is on the tile or
	   the keyboard is inside it, and stays put on a touch screen, where there is no
	   hover to wait for. */
	.tile-menu {
		position: absolute;
		top: 2px;
		right: 2px;
		opacity: 0;
		transition: opacity 0.15s ease;
	}

	.app-slot:hover .tile-menu,
	.app-slot:focus-within .tile-menu {
		opacity: 1;
	}

	@media (hover: none) {
		.tile-menu {
			opacity: 1;
		}
	}

	.phase-label.failed {
		color: var(--color-error);
	}

	.phase-label.degraded {
		color: var(--color-warning);
	}
</style>
