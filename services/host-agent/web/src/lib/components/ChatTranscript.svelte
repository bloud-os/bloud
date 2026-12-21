<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatTranscript is the conversation itself: the centered column of
	// messages, the tool chips of the live turn, and the two in-flight states
	// (thinking and streaming). It owns its own scroll: the container follows
	// the newest line whenever the transcript grows, a turn is waiting, or text
	// is arriving, which are all facts about this column and nothing else.
	import ChatAssistantMessage from './ChatAssistantMessage.svelte';
	import ChatToolCalls from './ChatToolCalls.svelte';
	import type { ChatMessage } from '$lib/clients/chatClient';

	interface ToolCallChip {
		id: number;
		name: string;
		app?: string;
		display?: string;
		tool?: string;
	}

	interface Props {
		messages: ChatMessage[];
		toolCalls: ToolCallChip[];
		/** A turn is live: the thinking bubble stands in for the answer. */
		pending: boolean;
		/** The answer arriving right now, empty until the first delta. */
		streamText: string;
		/** The message index carrying the "Copied" badge, or -1 for none. */
		copiedIndex: number;
		oncopied: (index: number) => void;
		/** Re-answers the trailing turn. The last message is the only carrier. */
		onregenerate: () => void;
		/** True while a turn is in flight: the control waits for it. */
		regenerateDisabled?: boolean;
	}

	let {
		messages,
		toolCalls,
		pending,
		streamText,
		copiedIndex,
		oncopied,
		onregenerate,
		regenerateDisabled = false
	}: Props = $props();

	let scrollEl = $state<HTMLElement | null>(null);

	$effect(() => {
		const count = messages.length;
		const waiting = pending;
		const live = streamText;
		if (scrollEl && (count > 0 || waiting || live)) {
			scrollEl.scrollTop = scrollEl.scrollHeight;
		}
	});
</script>

<div class="transcript-scroll" bind:this={scrollEl} role="log" aria-live="polite">
	<div class="transcript">
		{#if messages.length === 0 && !pending}
			<div class="empty">
				<p>Ask what is installed, what is degraded, or what you could add next.</p>
			</div>
		{/if}

		{#each messages as msg, i (msg)}
			{#if msg.role === 'assistant'}
				<div class="message assistant">
					<ChatAssistantMessage
						content={msg.content}
						copied={i === copiedIndex}
						oncopied={() => oncopied(i)}
						onregenerate={i === messages.length - 1 ? onregenerate : undefined}
						regenerateDisabled={regenerateDisabled}
					/>
				</div>
			{:else}
				<div class="message user">
					<div class="bubble">{msg.content}</div>
				</div>
			{/if}
		{/each}

		{#if toolCalls.length > 0}
			<ChatToolCalls calls={toolCalls} />
		{/if}

		{#if pending && !streamText && toolCalls.length === 0}
			<div class="message assistant">
				<div class="bubble thinking">
					<span class="pulse" aria-hidden="true"></span>
					Thinking…
				</div>
			</div>
		{/if}

		{#if streamText}
			<div class="message assistant">
				<div class="bubble streaming">{streamText}<span class="caret" aria-hidden="true"></span></div>
			</div>
		{/if}
	</div>
</div>

<style>
	.transcript-scroll {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
	}

	.transcript {
		/* The readable measure: a narrow centered column, the same width the
		   composer shares, so text and input share one edge. */
		max-width: 48rem;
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

	.message.user {
		justify-content: flex-end;
	}

	.message.assistant {
		justify-content: flex-start;
	}

	/* The in-flight bubbles: the assistant surface the finished answer stands
	   on, carried by the thinking and streaming states. */
	.message.assistant .bubble {
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-lg);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border-subtle);
		color: var(--color-text);
		overflow-wrap: anywhere;
		line-height: 1.5;
	}

	.message.user .bubble {
		max-width: min(36rem, 85%);
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-lg);
		/* Lighter than the old filled accent: the user's words sit on the quiet
		   well the page already uses, and the hairline is what separates them
		   from the canvas. */
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		color: var(--color-text);
		border-bottom-right-radius: var(--radius-sm);
		white-space: pre-wrap;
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

	.caret {
		display: inline-block;
		width: 2px;
		height: 1em;
		margin-left: 2px;
		vertical-align: text-bottom;
		background: var(--color-accent);
		animation: blink 1s step-end infinite;
	}

	@keyframes blink {
		50% {
			opacity: 0;
		}
	}
</style>