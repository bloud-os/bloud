<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';

	interface Props {
		title: string;
		description?: string;
		children?: Snippet;
	}

	let { title, description, children }: Props = $props();
</script>

<div class="empty">
	<b>{title}</b>
	{#if description}
		<span class="description">{description}</span>
	{/if}
	{@render children?.()}
</div>

<style>
	.empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		max-width: 100%;
		padding: 40px 20px;
		text-align: center;
		color: var(--color-text-secondary);
		background: var(--color-bg-elevated);
		border: 1px dashed var(--color-border-strong);
		border-radius: 22px;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.45;
	}

	.empty b {
		display: block;
		font-size: 0.9375rem;
		font-weight: 600;
		color: var(--color-text);
		margin-bottom: 3px;
	}

	.description {
		display: block;
		max-width: 100%;
		overflow-wrap: anywhere;
	}
</style>
