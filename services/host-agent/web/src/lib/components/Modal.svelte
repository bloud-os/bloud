<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';

	interface Props {
		open: boolean;
		onclose: () => void;
		/**
		 * id of the element inside the modal that names it, normally its
		 * heading. Required: a dialog whose name comes from its whole body is
		 * what a screen reader has to listen to on every open.
		 */
		labelledBy: string;
		/** id of the element inside the modal that explains the consequence. */
		describedBy?: string;
		/** `alertdialog` for a confirmation that interrupts with a consequence. */
		dialogRole?: 'dialog' | 'alertdialog';
		size?: 'default' | 'lg' | 'xl' | 'fullscreen';
		/**
		 * For `xl` only: shrink the frame to its content instead of filling the
		 * insets. A list needs a frame that never moves, because a filter that drops
		 * rows would otherwise resize the window mid-word. A page that replaces the
		 * list has no such constraint, and 453px of detail in an 832px frame is most
		 * of a dialog spent on nothing.
		 */
		fit?: boolean;
		children: Snippet;
	}

	let {
		open,
		onclose,
		labelledBy,
		describedBy = undefined,
		dialogRole = 'dialog',
		size = 'default',
		fit = false,
		children
	}: Props = $props();

	let dialog: HTMLDialogElement | undefined = $state();

	// Plain instance state on purpose. These are never read by the template, and
	// making them $state would make the open effect depend on its own writes.
	/** Where the dialog lived before it was portal'd to `body`. */
	let portalHome: HTMLElement | null = null;
	let portalAnchor: Node | null = null;
	let inerted: HTMLElement[] = [];

	/**
	 * Everything a modal has to take over to be a real dialog.
	 *
	 * `<dialog>` + `showModal()` gives the top layer, the backdrop, and a
	 * browser-enforced sequential focus scope, but it does not lock the page
	 * scroll and it does not put `inert` on the rest of the document, so
	 * assistive tech can still walk out behind the modal. Both are added here.
	 *
	 * The dialog is moved to `document.body` while open because a dialog nested
	 * inside the page content cannot make its own ancestors inert: the sidebar
	 * and the rest of the shell are siblings of an *ancestor* of the dialog, so
	 * no subset of the dialog's own ancestors can exclude them. Once the dialog
	 * is a direct child of `body`, every other element child of `body` is the
	 * background and can be marked inert exactly.
	 */
	$effect(() => {
		if (!dialog || !open) return;

		const el = dialog;
		const trigger = document.activeElement instanceof HTMLElement ? document.activeElement : null;

		portalIn(el);
		inertBackground(el);
		lockPageScroll();

		if (!el.open) el.showModal();
		focusFirstControl(el);

		return () => {
			if (el.open) el.close();
			releaseBackground();
			portalOut(el);
			if (trigger && trigger.isConnected) trigger.focus();
		};
	});

	function portalIn(el: HTMLElement) {
		if (el.parentElement === document.body) return;
		portalHome = el.parentElement;
		portalAnchor = el.nextSibling;
		document.body.appendChild(el);
	}

	function portalOut(el: HTMLElement) {
		if (!portalHome || el.parentElement === portalHome) return;
		// The anchor can be gone if the caller re-rendered around the dialog while
		// it was portal'd out; appending is the only remaining option then.
		if (portalAnchor && portalHome.contains(portalAnchor)) {
			portalHome.insertBefore(el, portalAnchor);
		} else {
			portalHome.appendChild(el);
		}
		portalHome = null;
		portalAnchor = null;
	}

	function inertBackground(el: HTMLElement) {
		for (const node of Array.from(document.body.children)) {
			if (node === el || !(node instanceof HTMLElement) || node.tagName === 'SCRIPT') continue;
			// Recorded even when something already set `inert`, because the modal
			// that set it may close first and would otherwise leave the background
			// inert with no dialog left to release it.
			node.inert = true;
			inerted.push(node);
		}
	}

	function lockPageScroll() {
		document.body.style.overflow = 'hidden';
	}

	/**
	 * Lift the scroll lock and the inert background only when no other modal is
	 * still open. A confirmation opened on top of a modal owns the same two
	 * things, and the modal underneath releasing them would leave the topmost
	 * dialog scrolling and its background reachable.
	 *
	 * The surface is recomputed from what is open, not unwound from a stack. The
	 * guard that used to sit here returned early whenever any dialog stayed open,
	 * so a confirmation cancelled over a modal never released the `inert` it had
	 * put on that modal, and the dialog underneath was left on screen but dead.
	 * Recomputing hands the surface to the dialog that is now topmost and keeps
	 * everything behind it inert.
	 */
	function releaseBackground() {
		const openDialogs = Array.from(document.querySelectorAll('dialog[open]'));
		const topmost = openDialogs.length > 0 ? openDialogs[openDialogs.length - 1] : null;
		for (const node of inerted) {
			// Nothing is inert when no dialog is left. With one open, everything but
			// the topmost stays inert, which hands the surface back to the dialog the
			// closing one was covering.
			node.inert = topmost !== null && node !== topmost;
		}
		inerted = [];
		if (!topmost) document.body.style.overflow = '';
	}

	function focusFirstControl(el: HTMLElement) {
		const target = el.querySelector<HTMLElement>('[data-autofocus]') ?? focusableWithin(el)[0] ?? el;
		target.focus();
	}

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
		return Array.from(el.querySelectorAll<HTMLElement>(FOCUSABLE)).filter(
			(node) => node.offsetParent !== null || node === document.activeElement
		);
	}

	/**
	 * Keep Tab inside the dialog. Browsers already scope sequential focus
	 * navigation to a modal `<dialog>`; this is the same guarantee written down
	 * rather than assumed, and it also catches focus that arrived on the dialog
	 * element itself.
	 */
	function trapTab(e: KeyboardEvent) {
		if (e.key !== 'Tab' || !dialog) return;
		const items = focusableWithin(dialog);
		if (items.length === 0) {
			e.preventDefault();
			dialog.focus();
			return;
		}
		// Focus can be on the dialog itself (nothing focusable inside, or a click on
		// its padding). Pull it into the dialog before the browser picks a target,
		// which would be the first thing in document order outside it.
		if (!dialog.contains(document.activeElement)) {
			e.preventDefault();
			(e.shiftKey ? items.at(-1) : items[0])?.focus();
			return;
		}
		wrapAtEdges(e, items);
	}

	/**
	 * Only the two ends of the list are ever reached by Tab. Everything between
	 * them the browser already keeps inside the dialog.
	 */
	function wrapAtEdges(e: KeyboardEvent, items: HTMLElement[]) {
		const active = document.activeElement;
		const atStart = active === items[0] || active === dialog;
		if (e.shiftKey && atStart) {
			e.preventDefault();
			items.at(-1)?.focus();
			return;
		}
		if (!e.shiftKey && active === items.at(-1)) {
			e.preventDefault();
			items[0].focus();
		}
	}

	function handleClick(e: MouseEvent) {
		if (e.target === dialog) {
			onclose();
		}
	}

	function handleCancel(e: Event) {
		e.preventDefault();
		onclose();
	}
</script>

<dialog
	bind:this={dialog}
	class="modal"
	class:modal-lg={size === 'lg'}
	class:modal-xl={size === 'xl'}
	class:modal-fit={fit}
	class:modal-fullscreen={size === 'fullscreen'}
	role={dialogRole}
	aria-modal="true"
	aria-labelledby={labelledBy}
	aria-describedby={describedBy}
	tabindex="-1"
	onclick={handleClick}
	onkeydown={trapTab}
	oncancel={handleCancel}
>
	<div
		class="modal-content"
		onclick={(e) => e.stopPropagation()}
		onkeydown={(e) => {
			trapTab(e);
			e.stopPropagation();
		}}
		role="presentation"
	>
		{#if open}
			{@render children()}
		{/if}
	</div>
</dialog>

<style>
	dialog.modal {
		padding: 0;
		border: none;
		border-radius: var(--radius-lg);
		width: 90%;
		max-width: 480px;
		max-height: 85vh;
		overflow: visible;
		background: transparent;
		box-shadow: var(--shadow-md), var(--shadow-modal);
	}

	dialog.modal:focus {
		outline: none;
	}

	dialog.modal::backdrop {
		background: var(--color-scrim);
		backdrop-filter: blur(2px);
	}

	dialog.modal-lg {
		max-width: 540px;
	}

	/* The xl frame is a fixed box, not a box sized by what is in it.

	   A dialog left at `max-height` alone is content-sized, and `showModal()`
	   centres it with `margin: auto`. So every keystroke that drops cards shrinks
	   the frame and recentres it: measured on the catalog, typing "affine" took
	   the frame from 810px to 408px and moved the heading 201px down, and a query
	   with no match collapsed it to 373px. That is the layout shift, and no amount
	   of debounce fixes a frame that is defined by its own content.

	   So the size comes from the four insets instead, with a width cap. The box is
	   the same 1100 x (viewport - inset) whether the list holds 24 apps, 2, or
	   none, and the body scrolls inside it. `margin: auto` is what centres the
	   capped width between the left and right insets.

	   Only the catalog asks for xl, so this changes no other dialog. */
	dialog.modal-xl {
		/* The insets are the frame and the bounds at once, so they are named once
		   and the fit rule below can subtract them from the viewport. */
		--modal-inset-y: var(--space-xl);
		--modal-inset-x: var(--space-lg);
		position: fixed;
		inset: var(--modal-inset-y) var(--modal-inset-x);
		width: auto;
		height: auto;
		max-width: 1100px;
		max-height: none;
		margin: auto;
	}

	/* The column direction is what lets the catalog's own body claim the leftover
	   height, which is what a zero state needs to sit in rather than float at the
	   top of a frame that is mostly empty. */
	dialog.modal-xl .modal-content {
		height: 100%;
		max-height: none;
		display: flex;
		flex-direction: column;
	}

	/* A view that replaces the list has no list to fill, so the frame shrinks to
	   it. The insets stay as the bounds and `margin: auto` keeps the smaller box
	   centred inside them; a detail page long enough to reach them still scrolls
	   the same way the list does. */
	dialog.modal-xl.modal-fit {
		height: fit-content;
		max-height: calc(100vh - (2 * var(--modal-inset-y)));
	}

	dialog.modal-xl.modal-fit .modal-content {
		height: auto;
		max-height: calc(100vh - (2 * var(--modal-inset-y)));
	}

	@media (max-width: 640px) {
		dialog.modal-xl {
			--modal-inset-y: var(--space-md);
			--modal-inset-x: var(--space-sm);
		}
	}

	dialog.modal-fullscreen {
		width: 100%;
		max-width: 100%;
		height: 100%;
		max-height: 100%;
		border-radius: 0;
	}

	dialog.modal-fullscreen .modal-content {
		max-height: 100%;
		height: 100%;
		border-radius: 0;
	}

	.modal-content {
		background: var(--color-bg-elevated);
		border-radius: var(--radius-lg);
		max-height: 85vh;
		overflow-y: auto;
	}
</style>
