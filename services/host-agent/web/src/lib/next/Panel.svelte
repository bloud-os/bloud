<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();
</script>

<div class="panel">
	{@render children()}
</div>

<style>
	.panel {
		max-width: 100%;
		padding: 4px 16px 18px 64px;
		border-top: 1px solid var(--color-border);
		background: var(--color-accent-softer);
	}

	@media (max-width: 900px) {
		.panel {
			padding: 4px 13px 16px;
		}
	}
</style>
