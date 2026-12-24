<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';

	interface Props extends Omit<HTMLButtonAttributes, 'onclick' | 'children'> {
		active?: boolean;
		onclick?: () => void;
		children: Snippet;
	}

	let { active = false, type = 'button', onclick, children, ...rest }: Props = $props();
</script>

<button class="chip" class:active {type} aria-pressed={active} {onclick} {...rest}>
	{@render children()}
</button>

<style>
	.chip {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-height: 36px;
		height: 36px;
		max-width: 100%;
		padding: 0 14px;
		border-radius: 999px;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 500;
		white-space: nowrap;
		flex: none;
		overflow: hidden;
		text-overflow: ellipsis;
		cursor: pointer;
		transition:
			background 0.18s,
			color 0.18s,
			border-color 0.18s;
	}

	.chip:hover {
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.chip.active {
		background: var(--color-text);
		color: var(--color-bg);
		border-color: var(--color-text);
	}

	@media (max-width: 900px) {
		.chip {
			min-height: 44px;
			height: 44px;
		}
	}
</style>
