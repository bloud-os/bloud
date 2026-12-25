<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { tick } from 'svelte';
	import Icon from './Icon.svelte';

	/**
	 * The category filter as one button over a menu.
	 *
	 * It replaces a row of chips. Five chips is a row that wraps to two on a phone
	 * and spends 110px of the frame before the list can start, and every category
	 * the catalog adds makes that worse. One button costs the same whatever it
	 * holds, so the toolbar stops growing when the catalog does.
	 *
	 * The component owns the menu: which row is checked, whether it is open, and
	 * where focus goes when it shuts. The parent only says what the categories are
	 * and what got chosen.
	 */
	interface Props {
		categories: string[];
		selected: string | null;
		onchange: (category: string | null) => void;
	}

	let { categories, selected, onchange }: Props = $props();

	let rootEl = $state<HTMLDivElement>();
	let open = $state(false);

	/** The button names the filter it applies, so the toolbar states the constraint. */
	let label = $derived(selected ?? 'Filter');

	async function toggle() {
		open = !open;
		if (!open) return;
		await focusChecked();
	}

	function items(): HTMLElement[] {
		return [...(rootEl?.querySelectorAll<HTMLElement>('[role="menuitemradio"]') ?? [])];
	}

	/**
	 * Open on the row already in force, so the menu reads as a state to change
	 * rather than a list to hunt through.
	 */
	async function focusChecked() {
		await tick();
		const rows = items();
		(rows.find((el) => el.getAttribute('aria-checked') === 'true') ?? rows[0])?.focus();
	}

	function close() {
		open = false;
		// The menu that closed held the focus. Left alone, Tab walks off the dialog.
		rootEl?.querySelector<HTMLButtonElement>('.filter-btn')?.focus();
	}

	function choose(category: string | null) {
		onchange(category);
		close();
	}

	/** ArrowDown opens the menu from the button, which is what a menu button does. */
	function onButtonKeydown(event: KeyboardEvent) {
		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
		event.preventDefault();
		open = true;
		void focusChecked();
	}

	function onMenuKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			close();
			return;
		}
		if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return;
		event.preventDefault();
		const rows = items();
		if (rows.length === 0) return;
		const at = rows.indexOf(document.activeElement as HTMLElement);
		const step = event.key === 'ArrowDown' ? 1 : -1;
		rows[(at + step + rows.length) % rows.length]?.focus();
	}

	/**
	 * Close when focus leaves the control. A menu still open after Tab moves away
	 * covers the very list it just filtered.
	 */
	interface DivFocusTarget {
		currentTarget: HTMLDivElement;
	}

	type DivFocusEvent = FocusEvent & DivFocusTarget;

	function onFocusOut(event: DivFocusEvent) {
		const next = event.relatedTarget as Node | null;
		if (next && event.currentTarget.contains(next)) return;
		open = false;
	}
</script>

<div class="filter" bind:this={rootEl} onfocusout={onFocusOut}>
	<button
		class="filter-btn"
		class:filter-active={selected !== null}
		aria-haspopup="true"
		aria-expanded={open}
		aria-controls="category-menu"
		onclick={toggle}
		onkeydown={onButtonKeydown}
	>
		<Icon name="filter" size={15} />
		<span>{label}</span>
	</button>
	{#if open}
		<!-- menuitemradio, not a tablist: these are mutually exclusive filters over
		     one list, and the active state was a black pill with nothing behind it. -->
		<div
			class="filter-menu"
			id="category-menu"
			role="menu"
			tabindex="-1"
			aria-label="Filter apps by category"
			onkeydown={onMenuKeydown}
		>
			<button
				class="filter-item"
				role="menuitemradio"
				aria-checked={selected === null}
				onclick={() => choose(null)}
			>
				All apps
			</button>
			{#each categories as category (category)}
				<button
					class="filter-item"
					role="menuitemradio"
					aria-checked={selected === category}
					onclick={() => choose(category)}
				>
					{category}
				</button>
			{/each}
		</div>
	{/if}
</div>

<style>
	.filter {
		position: relative;
		margin-left: auto;
	}

	/* The button wears the same 32px box as a chip, for the same reason: base.css
	   floors every button at 44px, and a 44px control in a 62px toolbar is the
	   reason the old chip row looked like a banner. The ::after keeps the 44px
	   target WCAG 2.5.5 asks for without spending it on the drawing. */
	.filter-btn {
		position: relative;
		display: inline-flex;
		align-items: center;
		gap: var(--space-xs);
		height: 32px;
		min-height: 32px;
		padding: 0 var(--space-sm);
		font-family: var(--font-serif);
		font-size: 0.8125rem;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		color: var(--color-text-secondary);
		cursor: pointer;
		white-space: nowrap;
		transition: background 0.15s ease, border-color 0.15s ease, color 0.15s ease;
	}

	.filter-btn::after {
		content: '';
		position: absolute;
		inset: -6px 0;
	}

	.filter-btn:hover {
		background: var(--color-bg-subtle);
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	/* A filter that is on has to be legible at a glance from across the room,
	   because the menu that set it is closed by then. */
	.filter-active {
		background: var(--color-accent);
		border-color: var(--color-accent);
		color: var(--color-on-accent);
	}

	.filter-menu {
		position: absolute;
		z-index: 20;
		top: calc(100% + var(--space-xs));
		right: 0;
		min-width: 190px;
		padding: var(--space-xs);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		box-shadow: var(--shadow-popover);
	}

	.filter-item {
		display: flex;
		align-items: center;
		justify-content: space-between;
		width: 100%;
		min-height: var(--tap-target-min);
		padding: 0 var(--space-sm);
		background: none;
		border: none;
		border-radius: var(--radius-sm);
		text-align: left;
		font-family: var(--font-serif);
		font-size: 0.875rem;
		color: var(--color-text);
		cursor: pointer;
		text-transform: capitalize;
	}

	.filter-item:hover {
		background: var(--color-bg-subtle);
	}

	.filter-item[aria-checked='true'] {
		font-weight: 600;
		color: var(--color-accent);
	}
</style>
