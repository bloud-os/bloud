<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatToolCalls renders the tool calls of the current chat turn as chips.
	//
	// An MCP-sourced call names the app it belongs to, with the app's icon, so
	// the operator sees "Immich MCP · get_photo" instead of a raw function
	// name. A built-in call shows its plain-language label. The chips live for
	// the turn: the transcript clears them when the answer lands.
	import AppIcon from './AppIcon.svelte';

	interface ToolCallChip {
		id: number;
		name: string;
		app?: string;
		display?: string;
		tool?: string;
	}

	interface Props {
		calls: ToolCallChip[];
	}

	let { calls }: Props = $props();

	function toolLabel(name: string): string {
		switch (name) {
			case 'list_installed_apps':
				return 'Checking installed apps…';
			case 'list_catalog':
				return 'Reading the catalog…';
			case 'read_app_logs':
				return 'Reading app logs…';
			default:
				return 'Working…';
		}
	}

	// humanize turns a provider's snake_case tool name into words for the chip;
	// the raw name rides in the title attribute for anyone who needs it.
	function humanize(name: string): string {
		const words = name.replace(/_/g, ' ').trim();
		return words.charAt(0).toUpperCase() + words.slice(1);
	}
</script>

<div class="tool-calls" aria-label="Tool activity">
	{#each calls as tc (tc.id)}
		<div class="tool-call">
			{#if tc.app}
				<AppIcon appName={tc.app} displayName={tc.display} size="sm" />
				<span title={tc.tool}>{tc.display || tc.app} · {humanize(tc.tool || tc.name)}</span>
			{:else}
				<span class="pulse" aria-hidden="true"></span>
				<span>{toolLabel(tc.name)}</span>
			{/if}
		</div>
	{/each}
</div>

<style>
	.tool-calls {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-xs);
		align-self: flex-start;
		max-width: min(42rem, 85%);
	}

	.tool-call {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
		padding: 2px var(--space-sm) 2px 2px;
		border-radius: var(--radius-lg);
		border: 1px solid var(--color-border);
		/* Outline only: the answer bubble carries the fill, and a chip that
		   matched it would flatten the transcript's hierarchy. */
		background: transparent;
		color: var(--color-text-secondary);
		font-size: 0.8125rem;
	}

	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--color-accent);
		animation: pulse 1s ease-in-out infinite;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 0.3;
			transform: scale(0.8);
		}
		50% {
			opacity: 1;
			transform: scale(1);
		}
	}
</style>