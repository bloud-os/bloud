<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look conversation column: search, the session rows, and the
	// rename and delete controls. The shell toggle opens it; below the drawer
	// breakpoint it overlays the conversation with its own scrim.
	import Icon from './Icon.svelte';
	import ChatDeleteSessionModal from './ChatDeleteSessionModal.svelte';
	import type { ChatSession } from '$lib/clients/generated/types';

	interface Props {
		sessions: ChatSession[];
		currentId: string;
		open: boolean;
		overlay?: boolean;
		onselect: (id: string) => void;
		onnew: () => void;
		ondelete: (id: string) => void;
		onrename: (id: string, title: string) => void;
		onclose?: () => void;
	}

	let {
		sessions,
		currentId,
		open,
		overlay = false,
		onselect,
		onnew,
		ondelete,
		onrename,
		onclose
	}: Props = $props();

	let query = $state('');
	let searchEl = $state<HTMLInputElement | null>(null);
	let pendingDelete = $state<ChatSession | null>(null);
	let renamingId = $state<string | null>(null);
	let renameText = $state('');

	let filtered = $derived.by(() => {
		const q = query.trim().toLowerCase();
		if (!q) return sessions;
		return sessions.filter((session) => titleOf(session).toLowerCase().includes(q));
	});
	let showNewRow = $derived(
		currentId === '' && (!query.trim() || 'new chat'.includes(query.trim().toLowerCase()))
	);

	$effect(() => {
		if (open && overlay) searchEl?.focus();
	});

	function titleOf(s: ChatSession): string {
		return s.title || 'Untitled';
	}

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

</script>

<aside id="chat-sessions-pane" class="sessions" class:open aria-label="Chat sessions">
	<div class="sessions-head">
		<h3>Sessions</h3>
		<button
			class="sessions-close"
			type="button"
			aria-label="Close conversations"
			onclick={() => onclose?.()}
		>
			<Icon name="close" size={18} />
		</button>
	</div>

	<div class="sess-search">
		<Icon name="search" size={14} />
		<input
			bind:this={searchEl}
			bind:value={query}
			type="search"
			placeholder="Search chats"
			aria-label="Search chats"
			autocomplete="off"
		/>
	</div>

	<div class="sess-list">
		{#if showNewRow}
			<div class="sess-row active">
				<button class="sess-item" type="button" onclick={onnew}>
					<span>New chat</span>
				</button>
			</div>
		{/if}
		{#each filtered as s (s.id)}
			<div class="sess-row" class:active={s.id === currentId} class:renaming={renamingId === s.id}>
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
						class="sess-item"
						type="button"
						title={titleOf(s)}
						onclick={() => onselect(s.id)}
					>
						<span>{titleOf(s)}</span>
					</button>
				{/if}
				<div class="sess-row-actions">
					{#if renamingId !== s.id}
						<button
							class="sess-act"
							type="button"
							aria-label={`Rename conversation "${titleOf(s)}"`}
							title="Rename"
							onclick={() => startRename(s)}
						>
							<Icon name="edit" size={14} />
						</button>
					{/if}
					<button
						class="sess-act"
						type="button"
						aria-label={`Delete conversation "${titleOf(s)}"`}
						title="Delete"
						onclick={() => (pendingDelete = s)}
					>
						<Icon name="trash" size={14} />
					</button>
				</div>
			</div>
		{/each}
		{#if sessions.length === 0 && currentId !== ''}
			<p class="sess-none">No conversations yet. Your chats stay on this server.</p>
		{/if}
		{#if sessions.length > 0 && filtered.length === 0}
			<p class="sess-none">No chats match.</p>
		{/if}
	</div>
</aside>

<ChatDeleteSessionModal
	session={pendingDelete}
	onclose={() => (pendingDelete = null)}
	onconfirm={(target) => {
		pendingDelete = null;
		ondelete(target.id);
	}}
/>

<style>
	.sessions {
		--chat-accent-soft: color-mix(in srgb, var(--color-accent-solid) 15%, var(--color-bg-elevated));
		display: none;
		flex-direction: column;
		gap: 8px;
		min-height: 0;
		min-width: 0;
		height: 100%;
		overflow: hidden;
		padding: 14px;
		border-radius: 24px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-md);
	}

	.sessions.open {
		display: flex;
	}

	.sessions-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		padding: 0 2px 0 6px;
	}

	h3 {
		margin: 0;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.sessions-close {
		display: none;
		width: 36px;
		height: 36px;
		min-width: 36px;
		min-height: 36px;
		padding: 0;
		border: 1px solid var(--color-border);
		border-radius: 50%;
		background: var(--color-bg-elevated);
		color: var(--color-text-secondary);
		place-items: center;
		cursor: pointer;
	}

	.sess-search {
		position: relative;
		flex: none;
	}

	.sess-search :global(.icon) {
		position: absolute;
		left: 10px;
		top: 50%;
		transform: translateY(-50%);
		color: var(--color-text-muted);
		pointer-events: none;
	}

	.sess-search input {
		width: 100%;
		height: 36px;
		min-height: 36px;
		padding: 0 10px 0 31px;
		border-radius: 10px;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.735rem;
	}

	.sess-search input::placeholder {
		color: var(--color-text-muted);
	}

	.sess-search input:focus {
		outline: none;
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 3px var(--chat-accent-soft);
	}

	.sess-list {
		display: flex;
		flex-direction: column;
		gap: 2px;
		min-height: 0;
		flex: 1;
		overflow-y: auto;
	}

	.sess-row {
		position: relative;
		display: flex;
		align-items: center;
		border-radius: 12px;
	}

	.sess-row:hover {
		background: var(--color-bg-subtle);
	}

	.sess-row.active {
		background: var(--chat-accent-soft);
	}

	.sess-row-actions {
		position: absolute;
		right: 4px;
		top: 50%;
		transform: translateY(-50%);
		display: flex;
		align-items: center;
		gap: 1px;
		padding: 0 2px 0 16px;
		border-radius: 10px;
		background: linear-gradient(90deg, transparent, var(--color-bg-subtle) 14px);
		opacity: 0;
		pointer-events: none;
		transition: opacity 0.12s;
	}

	.sess-row.active .sess-row-actions {
		background: linear-gradient(90deg, transparent, var(--chat-accent-soft) 14px);
	}

	.sess-row:hover .sess-row-actions,
	.sess-row:focus-within .sess-row-actions {
		opacity: 1;
		pointer-events: auto;
	}

	.sess-row.renaming .sess-row-actions {
		opacity: 0;
		pointer-events: none;
	}

	.sess-item {
		display: flex;
		align-items: center;
		gap: 8px;
		width: 100%;
		min-width: 0;
		flex: 1;
		min-height: 40px;
		padding: 0 11px;
		border: 0;
		border-radius: 12px;
		background: none;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.765rem;
		text-align: left;
		cursor: pointer;
	}

	.sess-item span {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.sess-row:hover .sess-item {
		color: var(--color-text);
	}

	.sess-row.active .sess-item {
		color: var(--color-accent-solid);
		font-weight: 600;
	}

	.sess-act {
		width: 28px;
		height: 28px;
		min-width: 28px;
		min-height: 28px;
		padding: 0;
		border-radius: 8px;
		border: 0;
		background: none;
		color: var(--color-text-muted);
		display: grid;
		place-items: center;
		flex: none;
		cursor: pointer;
	}

	.sess-act:hover {
		background: var(--color-bg-elevated);
		color: var(--color-text);
	}

	.sess-rename {
		flex: 1;
		min-width: 0;
		height: 32px;
		padding: 0 8px;
		border-radius: 8px;
		border: 1px solid var(--color-border-strong);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.735rem;
	}

	.sess-rename:focus {
		outline: none;
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 3px var(--chat-accent-soft);
	}

	.sess-none {
		margin: 0;
		padding: 4px 11px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		line-height: 1.5;
		color: var(--color-text-muted);
	}


	@media (max-width: 900px) {
		.sessions {
			position: absolute;
			top: 57px;
			left: 0;
			bottom: 0;
			width: min(300px, calc(100vw - 48px));
			height: auto;
			z-index: 25;
			padding: 14px;
			border-radius: 0 0 20px 20px;
			box-shadow: var(--shadow-popover);
		}

		.sessions-close {
			display: grid;
			min-width: 40px;
			min-height: 40px;
		}

		.sess-search input {
			height: 44px;
			min-height: 44px;
		}

		.sess-item {
			min-height: 44px;
		}

		.sess-act {
			width: 40px;
			height: 40px;
			min-width: 40px;
			min-height: 40px;
		}

		.sess-row-actions {
			opacity: 1;
			pointer-events: auto;
		}

		.sess-item {
			padding-right: 82px;
		}
	}

	@media (hover: none) {
		.sess-row-actions {
			opacity: 1;
			pointer-events: auto;
		}

		.sess-item {
			padding-right: 82px;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.sess-row-actions {
			transition: none;
		}
	}
</style>
