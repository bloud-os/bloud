<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import type { HTMLButtonAttributes } from 'svelte/elements';

	/* The component's own props plus whatever a native button takes, so a caller
	   can add `aria-haspopup`, a name, or a data attribute without this file
	   growing a prop per attribute. `onclick` and `children` are restated because
	   the local shapes are narrower than the DOM ones. */
	interface Props extends Omit<HTMLButtonAttributes, 'onclick' | 'children'> {
		variant?: 'primary' | 'accent' | 'secondary' | 'soft' | 'danger' | 'ghost';
		size?: 'sm' | 'md';
		block?: boolean;
		onclick?: () => void;
		children: Snippet;
	}

	let {
		variant = 'primary',
		size = 'md',
		block = false,
		disabled = false,
		type = 'button',
		onclick,
		children,
		...rest
	}: Props = $props();
</script>

<button
	class="btn"
	class:primary={variant === 'primary'}
	class:accent={variant === 'accent'}
	class:secondary={variant === 'secondary'}
	class:soft={variant === 'soft'}
	class:danger={variant === 'danger'}
	class:ghost={variant === 'ghost'}
	class:sm={size === 'sm'}
	class:block
	{type}
	{disabled}
	{onclick}
	{...rest}
>
	{@render children()}
</button>

<style>
	.btn {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		min-height: 44px;
		padding: 0 16px;
		border-radius: 999px;
		border: 1px solid transparent;
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 600;
		white-space: nowrap;
		cursor: pointer;
		transition:
			transform 0.12s,
			background 0.18s,
			border-color 0.18s,
			color 0.18s;
	}

	.btn:active {
		transform: scale(0.985);
	}

	.btn:disabled {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		border-color: var(--color-border);
		box-shadow: none;
		cursor: not-allowed;
		opacity: 0.45;
	}

	.btn.block {
		width: 100%;
	}

	.btn.sm {
		min-height: 36px;
		padding: 0 13px;
		font-size: 0.75rem;
	}

	.btn.primary {
		background: var(--color-accent);
		color: var(--color-on-accent);
	}

	.btn.primary:hover:not(:disabled) {
		background: var(--color-accent-hover);
	}

	.btn.accent {
		background: var(--color-accent-solid);
		color: var(--color-on-accent);
	}

	.btn.accent:hover:not(:disabled) {
		filter: brightness(1.06);
	}

	.btn.secondary,
	.btn.ghost {
		background: var(--color-bg-elevated);
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.btn.secondary:hover:not(:disabled),
	.btn.ghost:hover:not(:disabled) {
		background: var(--color-bg-subtle);
	}

	.btn.soft {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.btn.soft:hover:not(:disabled) {
		background: var(--color-border-subtle);
	}

	.btn.danger {
		background: var(--color-bg-elevated);
		border-color: var(--color-border-strong);
		color: var(--color-danger);
	}

	.btn.danger:hover:not(:disabled) {
		background: var(--color-error-bg);
	}

	@media (max-width: 900px) {
		.btn.sm {
			min-height: 44px;
			padding: 0 15px;
		}
	}
</style>
