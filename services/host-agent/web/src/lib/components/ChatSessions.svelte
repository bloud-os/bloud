<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatSessions is the conversation column: the session list, the New chat
	// button, and the delete control on every row. On desktop it is a column
	// beside the conversation, collapsed until the header toggle opens it, so a
	// fresh visit reads as the conversation and nothing else. Below the drawer
	// breakpoint it is a slide-in drawer that the chat page opens from its own
	// header; the page owns the open value and the scrim lives here so the
	// drawer carries its own dismissal.
	import Icon from './Icon.svelte';
	import Modal from './Modal.svelte';
	import type { ChatSession } from '$lib/clients/generated/types';

	interface Props {
		sessions: ChatSession[];
		currentId: string;
		/** Desktop column stands. Collapsed by default; the header toggle opens it. */
		visible?: boolean;
		/** Mobile drawer open. Ignored on desktop, where the column stands. */
		open?: boolean;
		onselect: (id: string) => void;
		onnew: () => void;
		ondelete: (id: string) => void;
		onrename: (id: string, title: string) => void;
		onclose?: () => void;
	}

	let {
		sessions,
		currentId,
		visible = false,
		open = false,
		onselect,
		onnew,
		ondelete,
		onrename,
		onclose
	}: Props = $props();
	let renamingId = $state<string | null>(null);
	let renameText = $state('');

	function startRename(session: ChatSession) {
		renamingId = session.id;
		renameText = titleOf(session);
	}

	function commitRename() {
		if (!renamingId) return;
		const title = renameText.trim();
		const id = renamingId;
		renamingId = null;
		if (title) onrename(id, title);
	}

	// The session the delete dialog names. Null closes the dialog. The dialog
	// follows the DeleteUserModal pattern: an alertdialog that names the target
	// in the consequence and lands the caret on Cancel.
	let pendingDelete = $state<ChatSession | null>(null);

	// The drawer owns its own opening move: focus lands on the first control,
	// so a keyboard user is inside it the moment it appears. The page gives
	// focus back to the toggle when the drawer closes.
	let newChatEl = $state<HTMLButtonElement | null>(null);

	$effect(() => {
		if (open) newChatEl?.focus();
	});

	function titleOf(s: ChatSession): string {
		return s.title || 'Untitled';
	}

	function confirmDelete() {
		const target = pendingDelete;
		pendingDelete = null;
		if (target) ondelete(target.id);
	}
</script>

{#if open}
	<button
		class="scrim"
		type="button"
		aria-label="Close conversations"
		onclick={() => onclose?.()}
	></button>
{/if}

<aside class="sessions" class:open class:visible aria-label="Conversations">
	<div class="sessions-header">
		<button class="new-chat" type="button" bind:this={newChatEl} onclick={onnew}>
			<Icon name="plus" size={16} />
			<span>New chat</span>
		</button>
		<button
			class="close-drawer"
			type="button"
			aria-label="Close conversations"
			onclick={() => onclose?.()}
		>
			<Icon name="close" size={18} />
		</button>
	</div>

	<div class="session-list">
		{#if sessions.length === 0}
			<p class="empty">No conversations yet.</p>
		{/if}
		{#each sessions as s (s.id)}
			<div class="session-row" class:active={s.id === currentId}>
				{#if renamingId === s.id}
					<input
						class="session-rename"
						aria-label="Conversation title"
						bind:value={renameText}
						onblur={commitRename}
						onkeydown={(e) => {
							if (e.key === 'Enter') commitRename();
							if (e.key === 'Escape') renamingId = null;
						}}
					/>
				{:else}
					<button
						class="session-title"
						type="button"
						title={titleOf(s)}
						onclick={() => {
							onselect(s.id);
							onclose?.();
						}}
					>
						{titleOf(s)}
					</button>
					<button
						class="session-rename-btn"
						type="button"
						aria-label={`Rename conversation "${titleOf(s)}"`}
						onclick={() => startRename(s)}
					>
						<Icon name="edit" size={16} />
					</button>
				{/if}
				<button
					class="session-delete"
					type="button"
					aria-label={`Delete conversation "${titleOf(s)}"`}
					onclick={() => (pendingDelete = s)}
				>
					<Icon name="trash" size={16} />
				</button>
			</div>
		{/each}
	</div>
</aside>

<Modal
	open={pendingDelete !== null}
	onclose={() => (pendingDelete = null)}
	labelledBy="delete-session-title"
	describedBy="delete-session-consequence"
	dialogRole="alertdialog"
>
	{#if pendingDelete}
		<header class="confirm-header">
			<h2 id="delete-session-title">Delete this conversation?</h2>
		</header>
		<div class="confirm-body">
			<p id="delete-session-consequence">
				<strong>{titleOf(pendingDelete)}</strong> and its messages are deleted.
				This cannot be undone.
			</p>
		</div>
		<footer class="confirm-footer">
			<button class="btn btn-secondary" onclick={() => (pendingDelete = null)} data-autofocus>
				Cancel
			</button>
			<button class="btn btn-danger" onclick={confirmDelete}>Delete</button>
		</footer>
	{/if}
</Modal>

<style>
	.sessions {
		width: 16rem;
		flex-shrink: 0;
		/* Collapsed by default: the conversation is the page until the operator
		   asks for the column. The mobile drawer re-shows it as an overlay,
		   where there is no column to collapse. */
		display: none;
		flex-direction: column;
		/* A well, the same surface the navigation rail uses, so the two read as
		   one chrome and the conversation stays the only lift on the page. */
		background: var(--color-bg-subtle);
		border-right: 1px solid var(--color-border);
	}

	.sessions.visible {
		display: flex;
	}

	.sessions-header {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
		padding: var(--space-md);
	}

	.new-chat {
		flex: 1;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: var(--space-xs);
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.875rem;
		font-weight: 500;
		cursor: pointer;
		transition: background 0.15s ease, border-color 0.15s ease;
	}

	.new-chat:hover {
		border-color: var(--color-border-strong);
	}

	.close-drawer {
		display: none;
	}

	.session-list {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		padding: 0 var(--space-sm) var(--space-md);
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	.empty {
		margin: var(--space-md) var(--space-sm);
		color: var(--color-text-muted);
		font-size: 0.875rem;
		text-align: center;
	}

	.session-row {
		display: flex;
		align-items: center;
		gap: 2px;
		border-radius: var(--radius-md);
	}

	.session-row.active {
		background: var(--color-bg-elevated);
	}

	.session-title {
		flex: 1;
		min-width: 0;
		padding: var(--space-sm) var(--space-sm);
		border: none;
		border-radius: var(--radius-md);
		background: transparent;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.875rem;
		text-align: left;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		cursor: pointer;
	}

	.session-row.active .session-title {
		color: var(--color-text);
		font-weight: 600;
	}

	.session-rename {
		flex: 1;
		min-width: 0;
		min-height: 34px;
		padding: 0 8px;
		border: 1px solid var(--color-border-strong);
		border-radius: var(--radius-md);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.875rem;
	}

	.session-rename-btn,
	.session-delete {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex-shrink: 0;
		border: none;
		border-radius: var(--radius-md);
		background: transparent;
		color: var(--color-text-muted);
		cursor: pointer;
		transition: background 0.15s ease, color 0.15s ease;
	}

	.session-rename-btn:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.session-delete:hover {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.scrim {
		display: none;
	}

	/* --- Off-canvas drawer, narrow screens ---------------------------------- */
	@media (max-width: 768px) {
		.sessions {
			display: flex;
			position: fixed;
			top: 0;
			left: 0;
			bottom: 0;
			width: 17rem;
			z-index: 90;
			transform: translateX(-100%);
			/* A closed drawer is off-canvas, not gone. Without this the controls
			   stay in the tab order, and a phone keyboard user tabs through four
			   invisible controls. The slide-out stays painted until the slide
			   ends, the same allowance the navigation drawer uses. */
			visibility: hidden;
			transition: transform 0.2s ease, visibility 0s linear 0.2s;
			box-shadow: var(--shadow-popover);
		}

		.sessions.open {
			transform: none;
			visibility: visible;
			transition: transform 0.2s ease, visibility 0s;
		}

		.close-drawer {
			display: inline-flex;
			align-items: center;
			justify-content: center;
			border: none;
			border-radius: var(--radius-sm);
			background: transparent;
			color: var(--color-text-muted);
			cursor: pointer;
		}

		.scrim {
			display: block;
			position: fixed;
			inset: 0;
			z-index: 85;
			background: var(--color-scrim);
			border: none;
			cursor: pointer;
		}
	}

	/* The two button variants the dialog uses, copied from the section that
	   opens it: Svelte scopes a component's styles to its own markup. */
	.btn {
		padding: var(--space-sm) var(--space-lg);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		border: 1px solid transparent;
		border-radius: var(--radius-md);
		cursor: pointer;
		transition: all 0.15s ease;
	}

	.btn:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}

	.btn-secondary {
		background: var(--color-bg-elevated);
		color: var(--color-text);
		border-color: var(--color-border);
	}

	.btn-secondary:hover:not(:disabled) {
		background: var(--color-bg-subtle);
	}

	.btn-danger {
		background: var(--color-danger);
		color: var(--color-on-danger);
	}

	.btn-danger:hover:not(:disabled) {
		background: var(--color-danger-hover);
	}

	.confirm-header {
		padding: var(--space-lg) var(--space-lg) 0 var(--space-lg);
	}

	.confirm-header h2 {
		margin: 0;
		font-size: 1.125rem;
	}

	.confirm-body {
		padding: var(--space-md) var(--space-lg);
		font-size: 0.9375rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.confirm-body p {
		margin: 0;
	}

	.confirm-footer {
		display: flex;
		justify-content: flex-end;
		gap: var(--space-sm);
		padding: 0 var(--space-lg) var(--space-lg) var(--space-lg);
	}
</style>