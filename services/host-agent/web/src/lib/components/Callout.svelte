<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Icon from './Icon.svelte';

	interface Props {
		/** Stable id for the heading, so the caller can keep its own labelling. */
		titleId: string;
		title: string;
		icon?: string;
		children?: import('svelte').Snippet;
	}

	let { titleId, title, icon = 'warning', children }: Props = $props();
</script>

<!-- A consequence has to be met next to the control that causes it, not in a
     sentence the operator can scroll past. Both settings that restart every app
     carry this one, so both read the same way. The fill and the rule are the
     warning pair; the icon carries the meaning as well as the color, so the
     notice survives a color-blind display and a grayscale print. -->
<aside class="callout" aria-labelledby={titleId}>
	<span class="callout-icon" aria-hidden="true">
		<Icon name={icon} size={16} />
	</span>
	<div class="callout-body">
		<strong id={titleId}>{title}</strong>
		{@render children?.()}
	</div>
</aside>

<style>
	.callout {
		display: flex;
		gap: var(--space-sm);
		align-items: flex-start;
		margin-bottom: var(--space-md);
		padding: var(--space-md);
		background: var(--color-warning-bg);
		border: 1px solid var(--color-warning);
		border-radius: var(--radius-md);
		color: var(--color-text);
	}

	.callout-icon {
		color: var(--color-warning);
		display: inline-flex;
		margin-top: 2px;
	}

	.callout-body {
		display: flex;
		flex-direction: column;
		gap: var(--space-xs);
		min-width: 0;
	}

	/* The wording arrives from the caller's snippet, so it carries the caller's
	   scope, not this component's. `:global` keeps the rule on this component's
	   own subtree without reaching past it. */
	.callout-body :global(p) {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}
</style>
