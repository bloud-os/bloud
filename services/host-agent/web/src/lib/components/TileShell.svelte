<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';

	/**
	 * The shape every home-screen tile has: one cell of the grid, an icon, a
	 * name, and an optional state word.
	 *
	 * An app and a launcher are different things to open and the same thing to
	 * look at, so they share this frame rather than each carrying a copy of the
	 * same eighty lines of CSS. What differs (which icon, what a click does,
	 * which menu a right-click opens) arrives as a snippet or a callback.
	 *
	 * Class names here are e2e contracts: `app-slot`, `app-tile`, `app-label`,
	 * `phase-label`, and `install-spinner` are asserted by the browser checks.
	 */
	interface Props {
		displayName: string;
		/**
		 * The URL the tile opens, when it opens a page of its own. A tile with an
		 * href is a real link: the browser shows the address on hover, middle-click
		 * and Ctrl/Cmd-click open a new tab, and Enter activates it natively, so no
		 * custom click or keydown handler is attached. A tile without one (an app
		 * still installing, a launcher without a URL) keeps the div and the custom
		 * handler.
		 */
		href?: string;
		/**
		 * The tile's state, or nothing when it is simply there and working. One
		 * value, because the word under the name, the colour of that word, the
		 * ring on a broken icon, and what a screen reader announces are four
		 * renderings of one fact. A caller that passed a colour and a word could
		 * pass a red "Stopped".
		 */
		state?: 'installing' | 'failed' | 'degraded' | 'stopped';
		onactivate: (event: MouseEvent | KeyboardEvent) => void;
		oncontextmenu?: (event: MouseEvent) => void;
		/** The icon artwork, and anything drawn over it (the install spinner). */
		icon: Snippet;
		/** The actions control the pointer reveals. Omitted on a launcher. */
		menu?: Snippet;
	}

	let { displayName, state = undefined, href = undefined, onactivate, oncontextmenu, icon, menu }: Props =
		$props();

	/** The word the tile says. Installing is announced, not printed: the icon
	 *  carries that state, and live phase detail lives in the install modal. */
	const STATE_WORD = { failed: 'Failed', degraded: 'Degraded', stopped: 'Stopped' } as const;

	let word = $derived(state && state !== 'installing' ? STATE_WORD[state] : '');
	// What a screen reader hears: the name, then the state, if there is one.
	let spokenState = $derived(
		[state === 'installing' ? 'installing' : '', word.toLowerCase()].filter(Boolean).join(' ')
	);
	let accessibleName = $derived(spokenState ? `${displayName}: ${spokenState}` : displayName);
</script>

<!-- Tiles stay activatable in every state: installing/failed open the install
     detail modal (investigation is the point), running opens the app. A tile
     with an href is a real link, so the browser owns hover, middle-click, and
     Enter; a tile without one is a div rather than a button so GridStack's drag
     handler does not skip it (it ignores mousedowns that land on buttons).

     The actions button is a sibling of the tile, not a child. A `role="button"`
     element must hold no focusable descendant: axe fails it as `nested-interactive`
     (serious, WCAG 4.1.2), because a screen reader announces the outer button and
     loses, or double-announces, the inner one. The wrapper carries the drag handle
     and the positioning; the tile keeps the activation. -->
<div class="app-slot grid-drag-handle">
	{#if href}
		<!-- eslint-disable svelte/no-navigation-without-resolve -->
		<a
			class:installing={state === 'installing'}
			class:failed={state === 'failed'}
			class:degraded={state === 'degraded'}
			class:stopped={state === 'stopped'}
			class="app-tile"
			href={href}
			target="_blank"
			rel="noopener noreferrer"
			aria-label={accessibleName}
			title={displayName}
			{oncontextmenu}
		>
			{@render tileContent()}
		</a>
		<!-- eslint-enable svelte/no-navigation-without-resolve -->
	{:else}
		<div
			class:installing={state === 'installing'}
			class:failed={state === 'failed'}
			class:degraded={state === 'degraded'}
			class:stopped={state === 'stopped'}
			class="app-tile"
			role="button"
			tabindex="0"
			aria-label={accessibleName}
			title={displayName}
			onclick={onactivate}
			onkeydown={onactivate}
			{oncontextmenu}
		>
			{@render tileContent()}
		</div>
	{/if}
	{#if menu}
		<div class="tile-menu">{@render menu()}</div>
	{/if}
</div>

{#snippet tileContent()}
	<div class="app-icon-wrapper">{@render icon()}</div>
	<span class="app-label">{displayName}</span>
	{#if word}
		<span class="phase-label" class:failed={state === 'failed'} class:degraded={state === 'degraded'}>
			{word}
		</span>
	{/if}
{/snippet}

<style>
	/* The grid item's content box. It owns the positioning for the actions
	   button, so the button and the tile move as one. */
	.app-slot {
		position: relative;
		width: 100%;
		height: 100%;
	}

	/* No card. An app on the launch screen is its icon and its name on the
	   canvas; the border, the white fill, and the inner well that used to hold
	   the icon were three frames around one glyph, and at six columns they were
	   most of what the eye landed on. What marks the tile is the pointer: the
	   cell takes a wash of one tone step while it is hovered or focused, which
	   is also the space the drag moves. */
	.app-tile {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: 8px;
		width: 100%;
		height: 100%;
		padding: var(--space-sm);
		border-radius: var(--radius-lg);
		color: var(--color-text);
		text-align: center;
		transition: background-color 0.12s ease;
		/* The tile is an anchor on the launchable states. The browser's default
		   underline and pointer cursor would fight the grid's grab affordance. */
		text-decoration: none;
		cursor: inherit;
	}

	.app-slot:hover .app-tile,
	.app-tile:focus-visible {
		background: var(--color-bg-elevated);
	}

	.app-tile:focus-visible {
		outline: 2px solid var(--color-focus);
		outline-offset: -2px;
	}

	.app-icon-wrapper {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 72px;
		height: 72px;
	}

	/* The icon artwork fills the wrapper, so the tile behind it shows only
	   through the icon's own transparency (and in the dark theme, which is what
	   that plate exists for: four icons in the catalog are solid black). */
	.app-icon-wrapper :global(.app-icon.size-lg) {
		width: 64px;
		height: 64px;
		border-radius: 16px;
	}

	.app-icon-wrapper :global(.app-icon.size-lg img) {
		width: 64px;
		height: 64px;
	}

	.app-tile.stopped .app-icon-wrapper {
		opacity: 0.55;
	}

	.app-tile.failed :global(.app-icon),
	.app-tile.degraded :global(.app-icon) {
		box-shadow: 0 0 0 2px var(--color-error);
	}

	.app-tile.degraded :global(.app-icon) {
		box-shadow: 0 0 0 2px var(--color-warning);
	}

	.app-label {
		font-family: var(--font-sans);
		font-size: 12px;
		font-weight: 500;
		line-height: 1.3;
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
		/* 0.6875rem of a 17px root is 11.7px, the floor the rest of the UI keeps. */
		font-size: 0.6875rem;
		font-weight: 500;
		line-height: 1.2;
		color: var(--color-text-muted);
	}

	.phase-label.failed {
		color: var(--color-error);
	}

	.phase-label.degraded {
		color: var(--color-warning);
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
</style>
