<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatTranscript is the classic conversation column: the service state
	// panel while Chat cannot answer, then the transcript blocks.
	import ChatBlockView from './ChatBlockView.svelte';
	import ChatStatePanel from './ChatStatePanel.svelte';
	import type { ChatBlock } from './chatBlocks';
	import type { chatStateResponse } from '$lib/clients/generated/types';

	interface Props {
		blocks: ChatBlock[];
		pending: boolean;
		copiedIndex: number;
		oncopied: (index: number) => void;
		serviceState: chatStateResponse | null;
		stateError?: string | null;
		answeringRequestId?: string | null;
		onanswer?: (requestId: string, choice: string) => void;
	}

	let {
		blocks,
		pending,
		copiedIndex,
		oncopied,
		serviceState,
		stateError = null,
		answeringRequestId = null,
		onanswer
	}: Props = $props();

	let scrollEl = $state<HTMLElement | null>(null);
	const ready = $derived(serviceState?.state === 'ready');
	const streaming = $derived(blocks.some((block) => block.type === 'assistant' && block.streaming));
	const toolRunning = $derived(blocks.some((block) => block.type === 'tool' && block.status === 'running'));
	const waitingApproval = $derived(
		blocks.some(
			(block) => block.type === 'approval' && !block.choice && !block.cancelled && !block.capabilityOff
		)
	);

	$effect(() => {
		void blocks;
		void pending;
		if (scrollEl) scrollEl.scrollTop = scrollEl.scrollHeight;
	});
</script>

<div class="transcript-scroll" bind:this={scrollEl} role="log" aria-live="polite">
	{#if !ready}
		<ChatStatePanel state={serviceState} {stateError} />
	{:else}
		<div class="transcript">
			{#if blocks.length === 0 && !pending}
				<div class="empty">
					<p>Ask what is installed, what is degraded, or what you could add next.</p>
				</div>
			{/if}

			{#each blocks as block, i (block.id)}
				<ChatBlockView
					{block}
					index={i}
					{copiedIndex}
					{oncopied}
					{answeringRequestId}
					{onanswer}
				/>
			{/each}

			{#if pending && !streaming && !toolRunning && !waitingApproval}
				<div class="message assistant">
					<div class="bubble thinking">
						<span class="pulse" aria-hidden="true"></span>
						Thinking…
					</div>
				</div>
			{/if}
		</div>
	{/if}
</div>

<style>
	.transcript-scroll {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
	}

	.transcript {
		max-width: 48rem;
		width: 100%;
		margin: 0 auto;
		min-height: 100%;
		display: flex;
		flex-direction: column;
		gap: var(--space-md);
		padding: var(--space-lg) var(--space-md);
	}

	@media (min-width: 769px) {
		.transcript {
			padding: var(--space-xl);
		}
	}

	.empty {
		margin: auto;
		text-align: center;
		color: var(--color-text-muted);
		max-width: 28rem;
	}

	.message {
		display: flex;
	}

	.message.assistant {
		justify-content: flex-start;
	}

	.message.assistant .bubble {
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-lg);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border-subtle);
		color: var(--color-text);
		overflow-wrap: anywhere;
		line-height: 1.5;
	}

	.thinking {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		color: var(--color-text-muted);
		font-style: italic;
	}

	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--color-accent);
		animation: pulse 1s ease-in-out infinite;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 0.3;
			transform: scale(0.8);
		}
		50% {
			opacity: 1;
			transform: scale(1);
		}
	}
</style>
