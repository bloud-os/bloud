<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look conversation column: New chat, the session list, and the
	// delete control on every row. Below the grid breakpoint only New chat
	// stands; the session list stays out of the way of the conversation.
	import Icon from './Icon.svelte';
	import Modal from './Modal.svelte';
	import type { ChatSession } from '$lib/clients/generated/types';

	interface Props {
		sessions: ChatSession[];
		currentId: string;
		onselect: (id: string) => void;
		onnew: () => void;
		ondelete: (id: string) => void;
		onrename: (id: string, title: string) => void;
	}

	let { sessions, currentId, onselect, onnew, ondelete, onrename }: Props = $props();

	// The session the delete dialog names. Null closes the dialog.
	let pendingDelete = $state<ChatSession | null>(null);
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

	function titleOf(s: ChatSession): string {
		return s.title || 'Untitled';
	}

	function confirmDelete() {
		const target = pendingDelete;
		pendingDelete = null;
		if (target) ondelete(target.id);
	}
</script>

<aside class="sessions" aria-label="Chat sessions">
	<button class="new-chat" type="button" onclick={onnew}>
		<Icon name="plus" size={16} />
		<span>New chat</span>
	</button>

	<h3>Sessions</h3>

	<div class="session-list">
		{#if currentId === ''}
			<button class="sess-item active" type="button" onclick={onnew}>
				<Icon name="chat" size={15} />
				New chat
			</button>
		{/if}
		{#each sessions as s (s.id)}
			<div class="session-row" class:active={s.id === currentId}>
				{#if renamingId === s.id}
					<input
						class="sess-rename"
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
						class="sess-title"
						type="button"
						title={titleOf(s)}
						onclick={() => onselect(s.id)}
					>
						{titleOf(s)}
					</button>
					<button
						class="sess-rename-btn"
						type="button"
						aria-label={`Rename conversation "${titleOf(s)}"`}
						onclick={() => startRename(s)}
					>
						<Icon name="edit" size={15} />
					</button>
				{/if}
				<button
					class="sess-delete"
					type="button"
					aria-label={`Delete conversation "${titleOf(s)}"`}
					onclick={() => (pendingDelete = s)}
				>
					<Icon name="trash" size={15} />
				</button>
			</div>
		{/each}
		{#if sessions.length === 0}
			<p class="sess-none">No conversations yet. Your chats stay on this server.</p>
		{/if}
	</div>
</aside>

<Modal
	open={pendingDelete !== null}
	onclose={() => (pendingDelete = null)}
	labelledBy="next-delete-session-title"
	describedBy="next-delete-session-consequence"
	dialogRole="alertdialog"
>
	{#if pendingDelete}
		<header class="confirm-header">
			<h2 id="next-delete-session-title">Delete this conversation?</h2>
		</header>
		<div class="confirm-body">
			<p id="next-delete-session-consequence">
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
		--chat-accent-soft: color-mix(in srgb, var(--color-accent-solid) 15%, var(--color-bg-elevated));
		display: flex;
		flex-direction: column;
		gap: 8px;
		min-height: 540px;
		min-width: 0;
		padding: 14px;
		border-radius: 24px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-md);
	}

	.new-chat {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		width: 100%;
		min-height: 44px;
		padding: 0 16px;
		border: 0;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 600;
		cursor: pointer;
		transition: background 0.18s;
	}

	.new-chat:hover {
		background: var(--color-border);
	}

	h3 {
		margin: 0;
		padding: 0 6px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.session-list {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-height: 0;
		flex: 1;
		overflow-y: auto;
	}

	.sess-item,
	.sess-title {
		display: flex;
		align-items: center;
		min-height: 40px;
		padding: 0 11px;
		border: 0;
		border-radius: 12px;
		background: none;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.78rem;
		text-align: left;
		cursor: pointer;
	}

	.sess-item {
		gap: 8px;
		width: 100%;
	}

	.sess-item.active {
		background: var(--chat-accent-soft);
		color: var(--color-accent-solid);
		font-weight: 600;
	}

	.sess-item:hover,
	.sess-title:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.sess-item.active:hover {
		background: var(--chat-accent-soft);
		color: var(--color-accent-solid);
	}

	.session-row {
		display: flex;
		align-items: center;
		gap: 2px;
		border-radius: 12px;
	}

	.session-row.active {
		background: var(--chat-accent-soft);
	}

	.sess-title {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		line-height: 1.25;
		padding-top: 6px;
		padding-bottom: 6px;
	}

	.session-row.active .sess-title {
		color: var(--color-accent-solid);
		font-weight: 600;
	}

	.sess-rename {
		flex: 1;
		min-width: 0;
		min-height: 34px;
		padding: 0 8px;
		border: 1px solid var(--color-border-strong);
		border-radius: 8px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.78rem;
	}

	.sess-rename-btn,
	.sess-delete {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex: none;
		min-width: var(--tap-target-min);
		min-height: var(--tap-target-min);
		padding: 0;
		border: 0;
		border-radius: 10px;
		background: transparent;
		color: var(--color-text-muted);
		cursor: pointer;
	}

	.sess-rename-btn,
	.sess-delete {
		opacity: 0;
		transition: opacity 0.15s ease;
	}

	.session-row:hover .sess-rename-btn,
	.session-row:hover .sess-delete,
	.session-row:focus-within .sess-rename-btn,
	.session-row:focus-within .sess-delete,
	.session-row.active .sess-rename-btn,
	.session-row.active .sess-delete {
		opacity: 1;
	}

	@media (hover: none) {
		.sess-rename-btn,
		.sess-delete {
			opacity: 1;
		}
	}

	.sess-rename-btn:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.sess-delete:hover {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.sess-none {
		margin: 0;
		padding: 4px 11px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		line-height: 1.5;
		color: var(--color-text-muted);
	}

	/* The modal footer buttons, matched to the dialog's own surface. */
	.btn {
		min-height: 44px;
		padding: 0 16px;
		border: 1px solid transparent;
		border-radius: 999px;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 600;
		cursor: pointer;
	}

	.btn-secondary {
		background: var(--color-bg-elevated);
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.btn-secondary:hover {
		background: var(--color-bg-subtle);
	}

	.btn-danger {
		background: var(--color-danger);
		color: var(--color-on-danger);
	}

	.btn-danger:hover {
		background: var(--color-danger-hover);
	}

	.confirm-header {
		padding: var(--space-lg) var(--space-lg) 0;
	}

	.confirm-header h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.125rem;
	}

	.confirm-body {
		padding: var(--space-md) var(--space-lg);
		font-family: var(--font-serif);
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
		padding: 0 var(--space-lg) var(--space-lg);
	}

	@media (max-width: 900px) {
		.sessions {
			min-height: 0;
			padding: 0;
			border: 0;
			background: none;
			box-shadow: none;
			gap: 0;
		}

		h3,
		.session-list,
		.sess-none {
			display: none;
		}

		.new-chat {
			width: auto;
			align-self: flex-start;
		}

		.sess-item {
			min-height: 44px;
		}
	}
</style>
