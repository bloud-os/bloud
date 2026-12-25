<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	interface Props {
		name: string;
		size?: number;
	}

	let { name, size = 20 }: Props = $props();

	// Names added for the next-look screens, drawn inline so the icon set stays
	// in one component instead of depending on a new static file.
	const INLINE_PATHS: Record<string, string> = {
		logs: 'M4 6h16M4 12h16M4 18h10',
		'chevron-right': 'm9 6 6 6-6 6',
		'chevron-down': 'm6 9 6 6 6-6',
		'chevron-up': 'm6 15 6-6 6 6',
		globe: 'M21 12a9 9 0 1 1-18 0a9 9 0 1 1 18 0M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18',
		clock: 'M21 12a9 9 0 1 1-18 0a9 9 0 1 1 18 0M12 7v5l3 2',
		'user-plus':
			'M12.5 8a3.5 3.5 0 1 1-7 0a3.5 3.5 0 1 1 7 0M2.5 20a6.5 6.5 0 0 1 13 0M19 8v6M16 11h6',
		code: 'm8 8-4 4 4 4M16 8l4 4-4 4M13.5 5l-3 14',
		download: 'M12 4v12M6 12l6 6 6-6M5 21h14'
	};

	const inlinePath = $derived(INLINE_PATHS[name]);
</script>

{#if inlinePath}
	<svg
		class="icon"
		width={size}
		height={size}
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="1.8"
		stroke-linecap="round"
		stroke-linejoin="round"
		aria-hidden="true"
	>
		<path d={inlinePath} />
	</svg>
{:else}
	<span
		class="icon"
		style="
		width: {size}px;
		height: {size}px;
		-webkit-mask-image: url('/icons/{name}.svg');
		mask-image: url('/icons/{name}.svg');
	"
	></span>
{/if}

<style>
	.icon {
		display: inline-block;
		flex: none;
		background-color: currentColor;
		-webkit-mask-size: contain;
		mask-size: contain;
		-webkit-mask-repeat: no-repeat;
		mask-repeat: no-repeat;
		-webkit-mask-position: center;
		mask-position: center;
	}

	svg.icon {
		background-color: transparent;
	}
</style>
