<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look conversation: the service state panel while Chat cannot
	// answer, then the empty state with suggestions and the transcript blocks.
	import Icon from './Icon.svelte';
	import ChatBlockView from './ChatBlockView.svelte';
	import ChatStatePanel from './ChatStatePanel.svelte';
	import type { ChatBlock } from './chatBlocks';
	import type { chatStateResponse } from '$lib/clients/generated/types';

	interface Props {
		blocks: ChatBlock[];
		pending: boolean;
		copiedIndex: number;
		oncopied: (index: number) => void;
		/** Fills the composer with one suggested prompt. */
		onsuggest: (prompt: string) => void;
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
		onsuggest,
		serviceState,
		stateError = null,
		answeringRequestId = null,
		onanswer
	}: Props = $props();

	const SUGGESTIONS = [
		'What is installed?',
		'What is degraded?',
		'What could I add next?'
	];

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
					<div class="orb">
						<Icon name="chat" size={26} />
					</div>
					<h2>Ask about your instance</h2>
					<p>Ask what is installed, what is degraded, or what you could add next.</p>

					<div class="suggests">
						{#each SUGGESTIONS as prompt (prompt)}
							<button class="suggest" type="button" onclick={() => onsuggest(prompt)}>
								{prompt}
							</button>
						{/each}
					</div>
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
					<div class="bubble bot thinking">
						<span class="pulse" aria-hidden="true"></span>
						Thinking...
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
		display: flex;
		flex-direction: column;
		gap: 12px;
		min-height: 100%;
		padding: 22px;
	}

	.empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 9px;
		max-width: 420px;
		margin: auto;
		text-align: center;
	}

	.orb {
		display: grid;
		place-items: center;
		width: 58px;
		height: 58px;
		margin-bottom: 4px;
		border-radius: 22px;
		background: color-mix(in srgb, var(--color-accent-solid) 15%, var(--color-bg-elevated));
		color: var(--color-accent-solid);
	}

	.empty h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.5rem;
		font-weight: 500;
		letter-spacing: -0.015em;
	}

	.empty p {
		margin: 0;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.suggests {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: 7px;
		margin-top: 6px;
	}

	.suggest {
		height: 36px;
		padding: 0 13px;
		border: 0;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.75rem;
		font-weight: 500;
		white-space: nowrap;
		cursor: pointer;
		transition: background 0.18s, color 0.18s;
	}

	.suggest:hover {
		background: var(--color-border);
		color: var(--color-text);
	}

	.message {
		display: flex;
		flex-direction: column;
		max-width: 100%;
	}

	.message.assistant {
		align-items: flex-start;
	}

	.bubble {
		max-width: min(78%, 36rem);
		padding: 10px 14px;
		border-radius: 18px;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.45;
		overflow-wrap: anywhere;
	}

	.bubble.bot {
		background: var(--color-bg-subtle);
		color: var(--color-text);
		border-bottom-left-radius: 6px;
	}

	.thinking {
		display: flex;
		align-items: center;
		gap: 8px;
		color: var(--color-text-muted);
		font-style: italic;
	}

	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--color-accent-solid);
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

	@media (max-width: 900px) {
		.transcript {
			gap: 10px;
			padding: 15px 13px;
		}

		.empty {
			gap: 7px;
		}

		.orb {
			width: 50px;
			height: 50px;
			margin-bottom: 2px;
			border-radius: 18px;
		}

		.empty h2 {
			font-size: 1.25rem;
		}

		.empty p {
			font-size: 0.78rem;
		}

		.suggests {
			gap: 6px;
			margin-top: 4px;
		}

		.suggest {
			min-height: 44px;
			height: 44px;
		}
	}
</style>
