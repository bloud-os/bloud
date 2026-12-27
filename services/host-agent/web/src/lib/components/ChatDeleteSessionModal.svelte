<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatDeleteSessionModal asks before a stored conversation is deleted.
	import Modal from './Modal.svelte';
	import type { ChatSession } from '$lib/clients/generated/types';

	interface Props {
		session: ChatSession | null;
		onclose: () => void;
		onconfirm: (session: ChatSession) => void;
	}

	let { session, onclose, onconfirm }: Props = $props();

	function titleOf(s: ChatSession): string {
		return s.title || 'Untitled';
	}

	function confirm() {
		if (session) onconfirm(session);
	}
</script>

<Modal
	open={session !== null}
	{onclose}
	labelledBy="next-delete-session-title"
	describedBy="next-delete-session-consequence"
	dialogRole="alertdialog"
>
	{#if session}
		<header class="confirm-header">
			<h2 id="next-delete-session-title">Delete this conversation?</h2>
		</header>
		<div class="confirm-body">
			<p id="next-delete-session-consequence">
				<strong>{titleOf(session)}</strong> and its messages are deleted.
				This cannot be undone.
			</p>
		</div>
		<footer class="confirm-footer">
			<button class="btn btn-secondary" onclick={onclose} data-autofocus>Cancel</button>
			<button class="btn btn-danger" onclick={confirm}>Delete</button>
		</footer>
	{/if}
</Modal>

<style>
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
</style>
