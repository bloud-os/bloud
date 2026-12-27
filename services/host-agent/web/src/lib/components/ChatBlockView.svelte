<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatBlockView renders one transcript block: user or assistant text, a
	// commentary or reasoning block, a tool card with its app identity, and an
	// approval card when one is present.
	import AppIcon from './AppIcon.svelte';
	import ChatApprovalCard from './ChatApprovalCard.svelte';
	import IconButton from './IconButton.svelte';
	import type { ChatBlock } from './chatBlocks';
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

	async function copy() {
		try {
			await navigator.clipboard.writeText(block.text ?? '');
			oncopied(index);
		} catch {
			// Clipboard unavailable; the text stays on screen to select by hand.
		}
	}

	function humanize(name: string): string {
		const words = name.replace(/_/g, ' ').trim();
		return words.charAt(0).toUpperCase() + words.slice(1);
	}

	function toolLabel(block: ChatBlock): string {
		const raw = block.tool || block.name || 'tool';
		const name =
			(block.app === 'bloud' || block.app === 'bloud-mcp') && raw.startsWith('bloud_')
				? raw.slice('bloud_'.length)
				: raw;
		return humanize(name);
	}

	function tierLabel(tier?: string): string {
		if (tier === 'destructive') return 'Destructive';
		if (tier === 'change') return 'Change';
		return 'Read';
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
	<div class="message assistant">
		<div class="bubble bot assistant-bubble">
			<!-- renderMarkdown escapes HTML first and emits a fixed tag set. -->
			<!-- eslint-disable-next-line svelte/no-at-html-tags -->
			{@html renderMarkdown(block.text ?? '')}
			{#if block.streaming}<span class="caret" aria-hidden="true"></span>{/if}
		</div>
		<div class="actions">
			<IconButton
				icon={index === copiedIndex ? 'check-circle' : 'copy'}
				variant="ghost"
				title={index === copiedIndex ? 'Copied' : 'Copy answer'}
				onclick={() => void copy()}
			/>
		</div>
		{#if index === copiedIndex}
			<span class="visually-hidden" role="status">Answer copied to the clipboard.</span>
		{/if}
	</div>
{:else if block.type === 'commentary'}
	<div class="message assistant">
		<div class="block commentary" data-block="commentary">
			<span class="block-label">Commentary</span>
			<div class="block-body">{(block.text ?? '').trim()}</div>
		</div>
	</div>
{:else if block.type === 'reasoning'}
	<div class="message assistant">
		<details class="reasoning" data-block="reasoning">
			<summary class="reasoning-toggle">Reasoning</summary>
			<div class="block-body">{(block.text ?? '').trim()}</div>
		</details>
	</div>
{:else if block.type === 'tool'}
	<div class="message assistant">
		<div class="tool-card" data-status={block.status} data-app={block.app ?? ''}>
			<div class="tool-head">
				{#if block.app === 'bloud' || block.app === 'bloud-mcp'}
					<img class="bloud-icon" src="/favicon.svg" alt="" />
					<span class="tool-owner">{block.display || 'Bloud'}</span>
				{:else if block.app}
					<AppIcon appName={block.app} displayName={block.display} size="sm" />
					<span class="tool-owner">{block.display || block.app}</span>
				{/if}
				{#if block.app || block.display}
					<span class="tool-sep" aria-hidden="true">·</span>
				{/if}
				<span class="tool-name">{toolLabel(block)}</span>
				{#if block.tier}
					<span class="tier tier-{block.tier}">{tierLabel(block.tier)}</span>
				{/if}
				{#if block.status === 'running'}
					<span class="pulse" aria-hidden="true"></span>
				{:else if block.error}
					<span class="tool-error">failed</span>
				{/if}
			</div>
			{#if block.effect}<p class="tool-effect">{block.effect}</p>{/if}
			{#if block.command}<pre class="tool-command">{block.command}</pre>{/if}
			{#if block.preview && block.preview !== block.command}
				{#if block.preview.length > 160}
					<details class="tool-output">
						<summary>Result</summary>
						<pre>{block.preview}</pre>
					</details>
				{:else}
					<p class="tool-preview" title={block.name}>{block.preview}</p>
				{/if}
			{/if}
		</div>
	</div>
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
		max-width: min(86%, 42rem);
		padding: 10px 14px;
		border-radius: 18px;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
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
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border-subtle);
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

	.assistant-bubble :global(.md-list) {
		margin: 0.3em 0;
		padding-left: 1.25em;
	}

	.assistant-bubble :global(.md-code-inline) {
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 0 4px;
		border-radius: 4px;
		font-family: var(--font-mono);
		font-size: 0.9em;
	}

	.assistant-bubble :global(.md-code-block) {
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: var(--space-sm);
		border-radius: var(--radius-sm);
		overflow-x: auto;
		font-family: var(--font-mono);
		font-size: 0.85em;
		margin: 0.3em 0;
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

	.block,
	.tool-card,
	.approval-card {
		max-width: min(42rem, 95%);
		padding: 10px 14px;
		border-radius: 16px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.45;
		color: var(--color-text);
		overflow-wrap: anywhere;
	}

	.reasoning {
		max-width: min(42rem, 95%);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.reasoning-toggle {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		padding: 2px 4px;
		border-radius: var(--radius-sm);
		font-size: 0.7rem;
		font-weight: 600;
		color: var(--color-text-muted);
		text-transform: uppercase;
		letter-spacing: 0.02em;
		cursor: pointer;
		list-style: none;
	}

	.reasoning-toggle::-webkit-details-marker {
		display: none;
	}

	.reasoning-toggle::before {
		content: '▸';
		font-size: 0.85em;
		line-height: 1;
	}

	.reasoning[open] .reasoning-toggle::before {
		content: '▾';
	}

	.reasoning-toggle:hover {
		color: var(--color-text);
	}

	.reasoning .block-body {
		margin-top: 6px;
		padding: 10px 14px;
		border-radius: 16px;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
	}

	.block-label {
		display: block;
		margin-bottom: 4px;
		font-size: 0.7rem;
		font-weight: 600;
		color: var(--color-text-muted);
		text-transform: uppercase;
		letter-spacing: 0.02em;
	}

	.block-body {
		white-space: pre-wrap;
	}

	.tool-card {
		display: flex;
		flex-direction: column;
		gap: 6px;
		min-width: 14rem;
	}

	.tool-head,
	.approval-head {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 6px;
	}

	.bloud-icon {
		width: 22px;
		height: 22px;
		flex: none;
	}

	.tool-owner {
		font-weight: 600;
	}

	.tool-name {
		color: var(--color-text-secondary);
	}

	.tool-sep {
		color: var(--color-text-muted);
	}

	.tier {
		padding: 1px 7px;
		border-radius: 999px;
		font-size: 0.65rem;
		font-weight: 600;
		border: 1px solid var(--color-border);
	}

	.tier-change {
		color: var(--color-warning);
	}

	.tier-destructive {
		color: var(--color-error);
	}

	.tool-effect,
	.tool-preview,
	.approval-text {
		margin: 0;
	}

	.tool-preview {
		color: var(--color-text-secondary);
		white-space: pre-wrap;
	}

	.tool-output summary {
		cursor: pointer;
		font-size: 0.75rem;
		color: var(--color-text-secondary);
	}

	.tool-output pre {
		margin: 6px 0 0;
		padding: 6px 8px;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--color-text) 6%, transparent);
		font-family: var(--font-mono);
		font-size: 0.72rem;
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.tool-command {
		margin: 0;
		padding: 6px 8px;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		font-family: var(--font-mono);
		font-size: 0.75rem;
		white-space: pre-wrap;
	}

	.tool-error {
		font-size: 0.758rem;
		color: var(--color-error);
	}

	.approval-card {
		display: flex;
		flex-direction: column;
		gap: 6px;
	}

	.approval-choices {
		display: flex;
		gap: 6px;
	}

	.choice {
		padding: 1px 8px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		font-size: 0.7rem;
	}

	.approval-answer,
	.approval-line {
		margin: 0;
		color: var(--color-text-secondary);
		font-size: 0.75rem;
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
</style>
