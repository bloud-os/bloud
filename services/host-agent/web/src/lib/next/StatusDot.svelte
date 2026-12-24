<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	interface Props {
		tone?: 'neutral' | 'ok' | 'warn' | 'bad';
		size?: number;
	}

	let { tone = 'neutral', size = 8 }: Props = $props();
</script>

<span
	class="dot {tone}"
	style="width: {size}px; height: {size}px;"
	aria-hidden="true"
></span>

<style>
	.dot {
		display: inline-block;
		border-radius: 50%;
		flex: none;
		background: var(--color-border-strong);
	}

	.dot.ok {
		background: var(--color-success);
	}

	.dot.warn {
		background: var(--color-warning);
	}

	.dot.bad {
		background: var(--color-error);
	}
</style>
