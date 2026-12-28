<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatToolGroup folds one run of consecutive tool calls into a single
	// disclosure. It stays open by default so the compact cards are visible.
	import ChatToolCard from './ChatToolCard.svelte';
	import { formatDuration, type ChatBlock } from './chatBlocks';

	interface Props {
		blocks: ChatBlock[];
	}

	let { blocks }: Props = $props();

	let totalSeconds = $derived(
		blocks.reduce((total, block) => total + (block.duration ?? 0), 0)
	);
	let duration = $derived(formatDuration(totalSeconds));
	let countLabel = $derived(
		blocks.length === 1 ? 'Used 1 tool' : `Used ${blocks.length} tools`
	);
</script>

<details class="tool-group" open>
	<summary class="tool-group-head">
		{countLabel}
		{#if duration}<span class="tool-group-meta">· {duration}</span>{/if}
	</summary>
	<div class="tool-stack">
		{#each blocks as block (block.id)}
			<ChatToolCard {block} />
		{/each}
	</div>
</details>

<style>
	.tool-group {
		align-self: flex-start;
		max-width: 100%;
		width: 100%;
	}

	.tool-group-head {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		min-width: 0;
		min-height: 0;
		padding: 2px 4px;
		font-family: var(--font-sans);
		font-size: 0.65rem;
		font-weight: 600;
		line-height: 1.45;
		color: var(--color-text-muted);
		letter-spacing: 0.02em;
		list-style: none;
		cursor: pointer;
	}

	.tool-group-head::-webkit-details-marker {
		display: none;
	}

	.tool-group-head::before {
		content: '▸';
		font-size: 0.6rem;
		line-height: 1;
		flex: none;
	}

	.tool-group[open] > .tool-group-head::before {
		content: '▾';
	}

	.tool-group-head:hover {
		color: var(--color-text);
	}

	.tool-group-meta {
		font-weight: 500;
		color: var(--color-text-muted);
	}

	.tool-stack {
		display: flex;
		flex-direction: column;
		gap: 4px;
		align-items: flex-start;
		width: 100%;
		margin-top: 4px;
	}
</style>
