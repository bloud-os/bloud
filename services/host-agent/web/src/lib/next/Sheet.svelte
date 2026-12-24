<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import Icon from '../components/Icon.svelte';

	interface Props {
		open: boolean;
		onclose: () => void;
		labelledBy: string;
		children: Snippet;
		footer?: Snippet;
	}

	let { open, onclose, labelledBy, children, footer }: Props = $props();

	let sheetEl = $state<HTMLElement | null>(null);

	const FOCUSABLE = [
		'a[href]',
		'button:not([disabled])',
		'input:not([disabled]):not([type="hidden"])',
		'select:not([disabled])',
		'textarea:not([disabled])',
		'[tabindex]:not([tabindex="-1"])',
		'[contenteditable]:not([contenteditable="false"])'
	].join(',');

	function focusableWithin(el: HTMLElement): HTMLElement[] {
		return Array.from(el.querySelectorAll<HTMLElement>(FOCUSABLE));
	}

	function focusFirstControl(el: HTMLElement) {
		const target = el.querySelector<HTMLElement>('[data-autofocus]') ?? focusableWithin(el)[0] ?? el;
		target.focus();
	}

	function trapTab(event: KeyboardEvent) {
		if (event.key !== 'Tab' || !sheetEl) return;
		const items = focusableWithin(sheetEl);
		if (items.length === 0) {
			event.preventDefault();
			sheetEl.focus();
			return;
		}
		if (!sheetEl.contains(document.activeElement)) {
			event.preventDefault();
			const edge = event.shiftKey ? items.at(-1) : items[0];
			edge?.focus();
			return;
		}
		wrapAtEdges(event, items);
	}

	function wrapAtEdges(event: KeyboardEvent, items: HTMLElement[]) {
		const active = document.activeElement;
		const atStart = active === items[0] || active === sheetEl;
		if (event.shiftKey && atStart) {
			event.preventDefault();
			items.at(-1)?.focus();
			return;
		}
		if (!event.shiftKey && active === items.at(-1)) {
			event.preventDefault();
			items[0].focus();
		}
	}

	function handleKeydown(event: KeyboardEvent) {
		if (event.key === 'Escape') {
			event.preventDefault();
			onclose();
			return;
		}
		trapTab(event);
	}

	$effect(() => {
		if (!open || !sheetEl) return;
		const el = sheetEl;
		const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;
		document.body.style.overflow = 'hidden';
		document.addEventListener('keydown', handleKeydown);
		focusFirstControl(el);
		return () => {
			document.removeEventListener('keydown', handleKeydown);
			document.body.style.overflow = '';
			if (trigger?.isConnected) trigger.focus();
		};
	});
</script>

<div
	class="scrim"
	class:open
	onclick={(event) => event.target === event.currentTarget && onclose()}
	role="presentation"
></div>
<div
	bind:this={sheetEl}
	class="sheet"
	class:open
	role="dialog"
	aria-modal="true"
	aria-labelledby={labelledBy}
	aria-hidden={!open}
	tabindex="-1"
>
	<div class="sheet-top">
		<span class="sheet-grab" aria-hidden="true"></span>
		<button class="close" type="button" aria-label="Close" onclick={onclose}>
			<Icon name="close" size={16} />
		</button>
	</div>
	<div class="sheet-scroll">
		{@render children()}
	</div>
	{#if footer}
		<div class="sheet-foot">
			{@render footer()}
		</div>
	{/if}
</div>

<style>
	.scrim {
		position: fixed;
		inset: 0;
		z-index: 60;
		background: var(--color-scrim);
		backdrop-filter: blur(3px);
		-webkit-backdrop-filter: blur(3px);
		opacity: 0;
		pointer-events: none;
		transition: opacity 0.25s;
	}

	.scrim.open {
		opacity: 1;
		pointer-events: auto;
	}

	.sheet {
		position: fixed;
		top: 14px;
		right: 14px;
		bottom: 14px;
		z-index: 70;
		display: flex;
		flex-direction: column;
		width: min(500px, calc(100vw - 28px));
		overflow: hidden;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 32px;
		box-shadow: var(--shadow-popover);
		transform: translateX(calc(100% + 24px));
		visibility: hidden;
		transition: transform 0.32s cubic-bezier(0.22, 0.9, 0.26, 1);
	}

	.sheet.open {
		transform: none;
		visibility: visible;
	}

	.sheet:focus {
		outline: none;
	}

	.sheet-top {
		display: flex;
		align-items: center;
		justify-content: space-between;
		flex: none;
		padding: 12px 14px 4px;
	}

	.sheet-grab {
		display: none;
		width: 40px;
		height: 4px;
		border-radius: 99px;
		background: var(--color-border-strong);
	}

	.close {
		display: grid;
		place-items: center;
		width: 36px;
		height: 36px;
		padding: 0;
		border-radius: 50%;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text-secondary);
		cursor: pointer;
		transition:
			background 0.18s,
			color 0.18s,
			border-color 0.18s;
	}

	.close:hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}

	.sheet-scroll {
		flex: 1;
		min-width: 0;
		overflow-y: auto;
		padding: 4px 22px 22px;
	}

	.sheet-foot {
		display: flex;
		flex-direction: column;
		gap: 9px;
		flex: none;
		padding: 12px 18px 16px;
		border-top: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
	}

	@media (max-width: 900px) {
		.sheet {
			inset: 0;
			width: 100%;
			max-width: 100%;
			height: 100%;
			border: 0;
			border-radius: 0;
			transform: translateY(100%);
		}

		.sheet.open {
			transform: none;
		}

		.sheet-grab {
			display: block;
			margin: 0 auto;
		}

		.sheet-top {
			padding: 10px 14px 2px;
		}

		.sheet-scroll {
			padding: 2px 18px 20px;
		}

		.sheet-foot {
			padding: 12px 16px calc(14px + env(safe-area-inset-bottom));
		}

		.close {
			width: 44px;
			height: 44px;
		}
	}
</style>
