<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { resolve } from '$app/paths';
	import type { Pathname } from '$app/types';
	import Icon from './Icon.svelte';

	interface Props {
		icon?: string;
		title?: string;
		description?: string;
		actionLabel?: string;
		/** Navigate when clicked. Ignored when `onaction` is given. */
		actionHref?: Pathname;
		/** Do the thing in place, for a caller that already owns the flow. */
		onaction?: () => void;
	}

	let {
		icon = 'grid',
		title = 'No apps yet',
		description = 'Add an app from the catalog to get started.',
		actionLabel = 'Browse catalog',
		actionHref = '/catalog',
		onaction = undefined
	}: Props = $props();
</script>

<div class="empty-state">
	<div class="empty-icon">
		<Icon name={icon} size={56} />
	</div>
	<h2>{title}</h2>
	<p>{description}</p>
	{#if actionLabel}
		{#if onaction}
			<button class="action-btn" type="button" onclick={onaction}>{actionLabel}</button>
		{:else if actionHref}
			<a href={resolve(actionHref)} class="action-btn">{actionLabel}</a>
		{/if}
	{/if}
</div>

<style>
	.empty-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		text-align: center;
		gap: var(--space-sm);
		padding-top: var(--space-3xl);
	}

	.empty-icon {
		color: var(--color-text-muted);
		opacity: 0.5;
		margin-bottom: var(--space-sm);
	}

	.empty-state h2 {
		margin: 0;
		font-size: 1.25rem;
		font-weight: 500;
	}

	.empty-state p {
		margin: 0;
		max-width: 34ch;
		color: var(--color-text-muted);
		font-size: 0.9375rem;
	}

	/* A quiet action, not a filled one: the header's Add button is this page's
	   one filled control, and an empty state that shouted the same thing over
	   again would be two primaries for one job. */
	.action-btn {
		margin-top: var(--space-md);
		padding: var(--space-sm) var(--space-lg);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		border: 1px solid var(--color-border-strong);
		border-radius: var(--radius-md);
		font-family: var(--font-serif);
		font-size: 0.9375rem;
		font-weight: 400;
		text-decoration: none;
		cursor: pointer;
		transition:
			background 0.15s ease,
			border-color 0.15s ease;
	}

	.action-btn:hover {
		background: var(--color-bg-subtle);
		border-color: var(--color-text-muted);
	}
</style>
