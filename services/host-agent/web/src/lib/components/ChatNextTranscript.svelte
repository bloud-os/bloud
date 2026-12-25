<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look conversation: the empty state with its suggested prompts and
	// the honest no-endpoint notice, then the message transcript, the tool chips
	// of the live turn, and the two in-flight states.
	import { resolve } from '$app/paths';
	import Icon from './Icon.svelte';
	import IconButton from './IconButton.svelte';
	import ChatToolCalls from './ChatToolCalls.svelte';
	import type { ChatMessage } from '$lib/types';
	import type { ToolCall } from './chatController.svelte';
	import { renderMarkdown } from '$lib/utils/markdown';
	import type { ChatSetupNotice } from '$lib/utils/chatSetupNotice';

	interface Props {
		messages: ChatMessage[];
		toolCalls: ToolCall[];
		/** A turn is live: the thinking bubble stands in for the answer. */
		pending: boolean;
		/** The answer arriving right now, empty until the first delta. */
		streamText: string;
		/** The message index carrying the "Copied" badge, or -1 for none. */
		copiedIndex: number;
		oncopied: (index: number) => void;
		/** Re-answers the trailing turn. The last message is the only carrier. */
		onregenerate: () => void;
		regenerateDisabled?: boolean;
		/** The setup notice to show while Chat cannot answer yet. */
		notice: ChatSetupNotice | null;
		/** Fills the composer with one suggested prompt. */
		onsuggest: (prompt: string) => void;
	}

	let {
		messages,
		toolCalls,
		pending,
		streamText,
		copiedIndex,
		oncopied,
		onregenerate,
		regenerateDisabled = false,
		notice,
		onsuggest
	}: Props = $props();

	const SUGGESTIONS = [
		'What is installed?',
		'What is degraded?',
		'What could I add next?'
	];

	let scrollEl = $state<HTMLElement | null>(null);

	$effect(() => {
		const count = messages.length;
		const waiting = pending;
		const live = streamText;
		if (scrollEl && (count > 0 || waiting || live)) {
			scrollEl.scrollTop = scrollEl.scrollHeight;
		}
	});

	async function copy(content: string, index: number) {
		try {
			await navigator.clipboard.writeText(content);
			oncopied(index);
		} catch {
			// Clipboard unavailable; the text stays on screen to select by hand.
		}
	}
</script>

<div class="transcript-scroll" bind:this={scrollEl} role="log" aria-live="polite">
	<div class="transcript">
		{#if messages.length === 0 && !pending}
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

				{#if notice}
					<div class="chat-notice">
						<span class="notice-icon"><Icon name="info" size={18} /></span>
						<div class="notice-body">
							<b>{notice.title}</b>
							<span>{notice.body}</span>
							<a class="notice-link" href={resolve('/settings/ai')}>Open AI settings</a>
						</div>
					</div>
				{/if}
			</div>
		{/if}

		{#each messages as msg, i (msg)}
			{#if msg.role === 'assistant'}
				<div class="message assistant">
					<div class="bubble bot">
						<!-- renderMarkdown escapes HTML first and emits a fixed tag set. -->
						<!-- eslint-disable-next-line svelte/no-at-html-tags -->
						{@html renderMarkdown(msg.content)}
					</div>
					<div class="actions">
						<IconButton
							icon={i === copiedIndex ? 'check-circle' : 'copy'}
							variant="ghost"
							title={i === copiedIndex ? 'Copied' : 'Copy answer'}
							onclick={() => void copy(msg.content, i)}
						/>
						{#if i === messages.length - 1}
							<IconButton
								icon="refresh"
								variant="ghost"
								title="Regenerate answer"
								disabled={regenerateDisabled}
								onclick={onregenerate}
							/>
						{/if}
					</div>
					{#if i === copiedIndex}
						<span class="visually-hidden" role="status">Answer copied to the clipboard.</span>
					{/if}
				</div>
			{:else}
				<div class="message user">
					<div class="bubble user-bubble">{msg.content}</div>
				</div>
			{/if}
		{/each}

		{#if toolCalls.length > 0}
			<ChatToolCalls calls={toolCalls} />
		{/if}

		{#if pending && !streamText && toolCalls.length === 0}
			<div class="message assistant">
				<div class="bubble bot thinking">
					<span class="pulse" aria-hidden="true"></span>
					Thinking...
				</div>
			</div>
		{/if}

		{#if streamText}
			<div class="message assistant">
				<div class="bubble bot">{streamText}<span class="caret" aria-hidden="true"></span></div>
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

	.chat-notice {
		display: flex;
		align-items: flex-start;
		gap: 11px;
		width: 100%;
		margin-top: 10px;
		padding: 12px 14px;
		border-radius: 16px;
		background: var(--color-accent-softer);
		border: 1px solid var(--color-border);
		text-align: left;
	}

	.notice-icon {
		display: inline-flex;
		color: var(--color-accent-solid);
		margin-top: 1px;
	}

	.notice-body {
		min-width: 0;
	}

	.notice-body b {
		display: block;
		margin-bottom: 2px;
		font-family: var(--font-sans);
		font-size: 0.78rem;
		font-weight: 600;
	}

	.notice-body span {
		display: block;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.notice-link {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-height: 36px;
		margin-top: 8px;
		padding: 0 13px;
		border: 1px solid var(--color-border-strong);
		border-radius: 999px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.75rem;
		font-weight: 600;
		text-decoration: none;
		transition: background 0.18s;
	}

	.notice-link:hover {
		background: var(--color-bg-subtle);
	}

	.message {
		display: flex;
		flex-direction: column;
		max-width: 100%;
	}

	.message.user {
		align-items: flex-end;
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

	.bubble.user-bubble {
		background: var(--color-accent);
		color: var(--color-on-accent);
		border-bottom-right-radius: 6px;
		white-space: pre-wrap;
	}

	.bubble.bot {
		background: var(--color-bg-subtle);
		color: var(--color-text);
		border-bottom-left-radius: 6px;
	}

	.actions {
		display: flex;
		gap: 2px;
		margin-top: 2px;
		margin-left: 4px;
	}

	@media (hover: hover) {
		.actions {
			opacity: 0;
			transition: opacity 0.15s ease;
		}

		.message.assistant:hover .actions,
		.actions:focus-within {
			opacity: 1;
		}
	}

	.bubble :global(.md-heading) {
		margin: 0.5em 0 0.2em;
		font-family: var(--font-serif);
		font-weight: 600;
	}

	.bubble :global(.md-para) {
		margin: 0.3em 0;
	}

	.bubble :global(.md-list) {
		margin: 0.3em 0;
		padding-left: 1.25em;
	}

	.bubble :global(.md-code-inline) {
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 0 4px;
		border-radius: 4px;
		font-family: var(--font-mono);
		font-size: 0.9em;
	}

	.bubble :global(.md-code-block) {
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: var(--space-sm);
		border-radius: var(--radius-sm);
		overflow-x: auto;
		font-family: var(--font-mono);
		font-size: 0.85em;
		margin: 0.3em 0;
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

	.caret {
		display: inline-block;
		width: 2px;
		height: 1em;
		margin-left: 2px;
		vertical-align: text-bottom;
		background: var(--color-accent-solid);
		animation: blink 1s step-end infinite;
	}

	@keyframes blink {
		50% {
			opacity: 0;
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

		.chat-notice {
			margin-top: 6px;
			padding: 11px;
		}

		.suggests {
			gap: 6px;
			margin-top: 4px;
		}

		.suggest,
		.notice-link {
			min-height: 44px;
		}

		.suggest {
			height: 44px;
		}
	}
</style>
