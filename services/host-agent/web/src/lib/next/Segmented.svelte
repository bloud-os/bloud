<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	interface Option {
		value: string;
		label: string;
	}

	interface Props {
		options: Option[];
		value?: string;
		label: string;
		onchange?: (value: string) => void;
	}

	let { options, value = $bindable(''), label, onchange }: Props = $props();

	function select(next: string) {
		if (next === value) return;
		value = next;
		onchange?.(next);
	}
</script>

<div class="segmented" role="group" aria-label={label}>
	{#each options as option (option.value)}
		<button
			type="button"
			class:active={option.value === value}
			aria-pressed={option.value === value}
			onclick={() => select(option.value)}
		>
			{option.label}
		</button>
	{/each}
</div>

<style>
	.segmented {
		display: inline-flex;
		max-width: 100%;
		gap: 2px;
		padding: 4px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
	}

	.segmented button {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		min-height: 38px;
		padding: 0 14px;
		border: 0;
		border-radius: 999px;
		background: transparent;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		font-weight: 500;
		white-space: nowrap;
		cursor: pointer;
		transition:
			background 0.18s,
			color 0.18s;
	}

	.segmented button:hover {
		color: var(--color-text);
	}

	.segmented button.active {
		background: var(--color-bg-elevated);
		color: var(--color-text);
		box-shadow: var(--shadow-sm);
	}

	@media (max-width: 900px) {
		.segmented button {
			min-height: 44px;
		}
	}
</style>
