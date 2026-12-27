<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatNextBlockView renders the next-look transcript block: user and
	// assistant bubbles, reasoning and commentary disclosures, and approval
	// cards. Tool calls render inside ChatToolGroup.
	import ChatApprovalCard from './ChatApprovalCard.svelte';
	import Icon from './Icon.svelte';
	import { formatDuration, type ChatBlock } from './chatBlocks';
	import { renderMarkdown } from '$lib/utils/markdown';

	interface Props {
		block: ChatBlock;
		index: number;
		copiedIndex: number;
		oncopied: (index: number) => void;
		answeringRequestId?: string | null;
		onanswer?: (requestId: string, choice: string) => void;
	}

	let {
		block,
		index,
		copiedIndex,
		oncopied,
		answeringRequestId = null,
		onanswer
	}: Props = $props();

	let reasoningPreview = $derived.by(() => {
		const line = (block.text ?? '').trim().split('\n').find((part) => part.trim()) ?? '';
		const trimmed = line.trim();
		return trimmed.length > 90 ? `${trimmed.slice(0, 89)}…` : trimmed;
	});
	let reasoningTime = $derived(formatDuration(block.duration));

	async function copy() {
		try {
			await navigator.clipboard.writeText(block.text ?? '');
			oncopied(index);
		} catch {
			// Clipboard unavailable; the text stays on screen to select by hand.
		}
	}

	function choiceLabel(choice?: string): string {
		if (choice === 'once') return 'Approved once';
		if (choice === 'session') return 'Approved for this chat';
		if (choice === 'deny') return 'Denied';
		return choice ?? '';
	}
</script>

{#if block.type === 'user'}
	<div class="message user">
		<div class="bubble user-bubble">{block.text}</div>
	</div>
{:else if block.type === 'assistant'}
	<div class="assistant-turn">
		<div class="message assistant">
			<div class="bubble bot assistant-bubble">
				<!-- renderMarkdown escapes HTML first and emits a fixed tag set. -->
				<!-- eslint-disable-next-line svelte/no-at-html-tags -->
				{@html renderMarkdown(block.text ?? '')}
				{#if block.streaming}<span class="caret" aria-hidden="true"></span>{/if}
			</div>
		</div>
		<div class="msg-actions">
			<button
				class="msg-act"
				type="button"
				aria-label={index === copiedIndex ? 'Copied' : 'Copy answer'}
				title={index === copiedIndex ? 'Copied' : 'Copy answer'}
				data-copy-answer
				onclick={() => void copy()}
			>
				<Icon name={index === copiedIndex ? 'check-circle' : 'copy'} size={14} />
			</button>
		</div>
		{#if index === copiedIndex}
			<span class="visually-hidden" role="status">Answer copied to the clipboard.</span>
		{/if}
	</div>
{:else if block.type === 'commentary'}
	<div class="message assistant">
		<div class="commentary-block" data-block="commentary">
			<span class="block-label">Commentary</span>
			<div class="block-body">{(block.text ?? '').trim()}</div>
		</div>
	</div>
{:else if block.type === 'reasoning'}
	<details class="reasoning" data-block="reasoning">
		<summary>
			<span class="reasoning-label">Reasoning</span>
			{#if reasoningPreview}
				<span class="reasoning-preview">{reasoningPreview}</span>
			{/if}
			{#if reasoningTime}<span class="reasoning-time">{reasoningTime}</span>{/if}
		</summary>
		<div class="block-body">{(block.text ?? '').trim()}</div>
	</details>
{:else if block.type === 'approval'}
	<div class="message assistant">
		<ChatApprovalCard
			{block}
			answering={answeringRequestId === block.requestId}
			{onanswer}
		/>
	</div>
{:else if block.type === 'approval_answered'}
	<div class="message assistant">
		<p class="approval-line">{choiceLabel(block.choice)}</p>
	</div>
{/if}

<style>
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
		max-width: min(78%, 46rem);
		padding: 10px 14px;
		border-radius: 18px;
		font-family: var(--font-sans);
		font-size: 0.794rem;
		line-height: 1.45;
		overflow-wrap: anywhere;
	}

	.user-bubble {
		background: var(--color-accent);
		color: var(--color-on-accent);
		border-bottom-right-radius: 6px;
		white-space: pre-wrap;
	}

	.assistant-bubble {
		background: var(--color-bg-subtle);
		color: var(--color-text);
		border-bottom-left-radius: 6px;
	}

	.assistant-bubble :global(.md-heading) {
		margin: 0.5em 0 0.2em;
		font-weight: 600;
	}

	.assistant-bubble :global(.md-para) {
		margin: 0.3em 0;
	}

	.assistant-bubble :global(.md-para:first-child) {
		margin-top: 0;
	}

	.assistant-bubble :global(.md-para:last-child) {
		margin-bottom: 0;
	}

	.assistant-bubble :global(.md-list) {
		margin: 0.3em 0;
		padding-left: 1.25em;
	}

	.assistant-bubble :global(.md-code-inline) {
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 1px 4px;
		border-radius: 5px;
		font-family: var(--font-mono);
		font-size: 0.71rem;
	}

	.assistant-bubble :global(code) {
		font-family: var(--font-mono);
		font-size: 0.71rem;
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 1px 4px;
		border-radius: 5px;
	}

	.assistant-bubble :global(.md-code-block) {
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: var(--space-sm);
		border-radius: var(--radius-sm);
		overflow-x: auto;
		margin: 0.3em 0;
	}

	.assistant-bubble :global(a) {
		color: var(--color-accent-solid);
		text-decoration: underline;
		text-underline-offset: 2px;
	}

	.assistant-turn {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		gap: 2px;
		max-width: 100%;
	}

	.msg-actions {
		display: flex;
		gap: 2px;
		margin-left: 4px;
		opacity: 0;
		transition: opacity 0.15s ease;
	}

	.assistant-turn:hover .msg-actions,
	.msg-actions:focus-within {
		opacity: 1;
	}

	.msg-act {
		width: 28px;
		height: 28px;
		min-width: 0;
		min-height: 0;
		border-radius: 8px;
		border: 0;
		background: none;
		color: var(--color-text-muted);
		display: grid;
		place-items: center;
		cursor: pointer;
	}

	.msg-act:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.reasoning {
		align-self: flex-start;
		max-width: min(78%, 46rem);
		font-family: var(--font-sans);
		font-size: 0.735rem;
		color: var(--color-text-secondary);
	}

	.reasoning summary {
		display: flex;
		align-items: center;
		gap: 7px;
		max-width: 100%;
		min-width: 0;
		min-height: 0;
		padding: 2px 4px;
		font-size: 0.65rem;
		font-weight: 600;
		line-height: 1.45;
		color: var(--color-text-muted);
		letter-spacing: 0.02em;
		list-style: none;
		cursor: pointer;
	}

	.reasoning summary::-webkit-details-marker {
		display: none;
	}

	.reasoning summary::before {
		content: '▸';
		font-size: 0.6rem;
		line-height: 1;
		flex: none;
	}

	.reasoning[open] summary::before {
		content: '▾';
	}

	.reasoning summary:hover {
		color: var(--color-text);
	}

	.reasoning-label {
		flex: none;
	}

	.reasoning-preview {
		flex: 0 1 auto;
		min-width: 0;
		max-width: 24rem;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-weight: 400;
		text-transform: none;
		letter-spacing: 0;
		color: var(--color-text-muted);
	}

	.reasoning-time {
		flex: none;
		font-size: 0.65rem;
		font-weight: 500;
		text-transform: none;
		letter-spacing: 0;
		color: var(--color-text-muted);
	}

	.reasoning .block-body {
		margin-top: 6px;
		padding: 10px 14px;
		border-radius: 16px;
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		color: var(--color-text);
		line-height: 1.45;
		white-space: pre-wrap;
	}

	.commentary-block {
		max-width: min(78%, 46rem);
		padding: 10px 14px;
		border-radius: 16px;
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		font-family: var(--font-sans);
		font-size: 0.794rem;
		line-height: 1.45;
		color: var(--color-text);
	}

	.block-label {
		display: block;
		margin-bottom: 4px;
		font-size: 0.65rem;
		font-weight: 600;
		color: var(--color-text-muted);
		letter-spacing: 0.02em;
	}

	.block-body {
		white-space: pre-wrap;
	}

	.approval-line {
		margin: 0;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.7rem;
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

	@media (hover: none) {
		.msg-actions {
			opacity: 1;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.msg-actions {
			transition: none;
		}
	}

	@media (max-width: 900px) {
		.bubble,
		.reasoning,
		.commentary-block {
			max-width: 94%;
		}
	}
</style>
