<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatAssistantMessage is one finished assistant answer: the rendered
	// markdown on a soft surface, with copy and regenerate.
	//
	// The page holds which message carries the "Copied" badge, so copying one
	// answer retires the badge on another, and a new turn clears it. No timer
	// runs here. The badge swap is announced through a live region, because
	// screen readers get no other feedback. Regenerate stands on the last
	// answer only: the route re-answers the trailing turn.
	import Icon from './Icon.svelte';
	import IconButton from './IconButton.svelte';
	import { renderMarkdown } from '$lib/utils/markdown';

	interface Props {
		content: string;
		/** True while this message is the one carrying the "Copied" badge. */
		copied: boolean;
		/** Called after the clipboard write succeeds. */
		oncopied: () => void;
		/** Called for a new answer. Absent on messages that are not the last. */
		onregenerate?: () => void;
		/** True while a turn is in flight: the control waits for it. */
		regenerateDisabled?: boolean;
	}

	let { content, copied, oncopied, onregenerate, regenerateDisabled = false }: Props = $props();

	async function copy() {
		try {
			await navigator.clipboard.writeText(content);
			oncopied();
		} catch {
			// Clipboard unavailable; the text stays on screen to select by hand.
		}
	}
</script>

<div class="assistant-message">
	<div class="bubble">
		<!-- renderMarkdown escapes HTML first and emits a fixed tag set. -->
		<!-- eslint-disable-next-line svelte/no-at-html-tags -->
		{@html renderMarkdown(content)}
	</div>

	<div class="actions">
		<IconButton
			icon={copied ? 'check-circle' : 'copy'}
			variant="ghost"
			title={copied ? 'Copied' : 'Copy answer'}
			onclick={() => void copy()}
		/>
		{#if onregenerate}
			<IconButton
				icon="refresh"
				variant="ghost"
				title="Regenerate answer"
				disabled={regenerateDisabled}
				onclick={onregenerate}
			/>
		{/if}
	</div>

	{#if copied}
		<span class="visually-hidden" role="status">Answer copied to the clipboard.</span>
	{/if}
</div>

<style>
	.assistant-message {
		display: flex;
		flex-direction: column;
		align-items: flex-start;
		max-width: 100%;
	}

	.bubble {
		max-width: 100%;
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-lg);
		/* A soft near-white lift, not a heavy fill: the answer reads as the
		   page's own surface, and the hairline is what separates it from the
		   canvas. In the dark theme the token inverts to a lift on a dark
		   canvas, the same pair the cards use. */
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border-subtle);
		color: var(--color-text);
		overflow-wrap: anywhere;
		line-height: 1.5;
	}

	.actions {
		display: flex;
		gap: 2px;
		margin-top: 2px;
		margin-left: var(--space-xs);
	}

	/* On a pointer device the controls wait for the hover, so a finished answer
	   is text and nothing else. On touch there is no hover to wait for, so the
	   controls stand open. `focus-within` keeps the keyboard user with them. */
	@media (hover: hover) {
		.actions {
			opacity: 0;
			transition: opacity 0.15s ease;
		}

		.assistant-message:hover .actions,
		.actions:focus-within {
			opacity: 1;
		}
	}

	.bubble :global(.md-heading) {
		margin: 0.5em 0 0.2em;
		font-weight: 600;
	}

	.bubble :global(.md-para) {
		margin: 0.3em 0;
	}

	.bubble :global(.md-list) {
		margin: 0.3em 0;
		padding-left: 1.25em;
	}

	.bubble :global(.md-code-inline) {
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 0 4px;
		border-radius: 4px;
		font-family: var(--font-mono);
		font-size: 0.9em;
	}

	.bubble :global(.md-code-block) {
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: var(--space-sm);
		border-radius: var(--radius-sm);
		overflow-x: auto;
		font-family: var(--font-mono);
		font-size: 0.85em;
		margin: 0.3em 0;
	}
</style>