<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// ChatComposer is the message box: an auto-growing textarea, the send
	// control, and the stop control that stands in while a turn streams.
	//
	// The box grows to its text up to eight lines and then scrolls inside its
	// own frame, so a long message never pushes the transcript around. Enter
	// sends and Shift+Enter makes a newline, the convention every chat surface
	// has settled on. The component owns the draft: the page never sees the
	// text except as the one string a sent message carries.
	import Icon from '$lib/components/Icon.svelte';

	interface Props {
		/** A turn is in flight: the stop control stands in for send. */
		pending: boolean;
		/** A run waits for an approval answer; say so in the composer. */
		waitingApproval?: boolean;
		/** Called with the trimmed message when the operator sends it. */
		onsend: (text: string) => void;
		/** Called when the operator stops the live turn. */
		onstop: () => void;
	}

	let { pending, waitingApproval = false, onsend, onstop }: Props = $props();

	let input = $state('');
	let inputEl = $state<HTMLTextAreaElement | null>(null);

	// The composer grows to its text and stops here: eight lines, then it
	// scrolls inside its own box.
	const MAX_COMPOSER_LINES = 8;

	function submit() {
		const text = input.trim();
		if (!text || pending) return;
		input = '';
		onsend(text);
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			submit();
		}
	}

	$effect(() => {
		const el = inputEl;
		if (!el) return;
		// Reading `input` is the point of the effect: every edit re-runs the
		// sizing, so the box grows to the text and shrinks when the composer is
		// cleared. The cap is eight lines; past it the box scrolls inside.
		void input;
		el.style.height = 'auto';
		const lineHeight = parseFloat(getComputedStyle(el).lineHeight);
		const cap = lineHeight > 0 ? lineHeight * MAX_COMPOSER_LINES : 0;
		const full = el.scrollHeight;
		el.style.height = `${cap > 0 ? Math.min(full, cap) : full}px`;
		el.style.overflowY = cap > 0 && full > cap ? 'auto' : 'hidden';
	});
</script>

{#if waitingApproval}
	<p class="waiting-approval" role="status">Waiting for your approval</p>
{/if}

<form
	class="composer"
	onsubmit={(e) => {
		e.preventDefault();
		submit();
	}}
>
	<textarea
		bind:value={input}
		bind:this={inputEl}
		onkeydown={onKeydown}
		placeholder="Ask about your Bloud instance…"
		rows="1"
		aria-label="Message"
		disabled={pending}
	></textarea>
	{#if pending}
		<button
			type="button"
			class="send stop"
			onclick={onstop}
			aria-label="Stop generating"
			title="Stop generating"
		>
			<Icon name="stop" size={18} />
		</button>
	{:else}
		<button
			type="submit"
			class="send"
			disabled={input.trim() === ''}
			aria-label="Send message"
			title="Send"
		>
			<Icon name="send" size={18} />
		</button>
	{/if}
</form>

<style>
	.composer {
		display: flex;
		align-items: flex-end;
		gap: var(--space-sm);
		padding: var(--space-xs);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		background: var(--color-bg-elevated);
		transition: border-color 0.15s ease;
	}

	/* The focus ring belongs to the whole control, not to the textarea inside
	   it: one box, one ring. The refinement replaces the global textarea ring,
	   which :where() leaves at zero specificity. */
	.composer:focus-within {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
		border-color: var(--color-border-strong);
	}

	.composer textarea {
		flex: 1;
		min-width: 0;
		resize: none;
		border: none;
		background: transparent;
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.9375rem;
		line-height: 1.5;
		padding: var(--space-sm);
	}

	.composer textarea:focus {
		outline: none;
	}

	.composer textarea:disabled {
		color: var(--color-text-muted);
	}

	.send {
		flex-shrink: 0;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		width: var(--tap-target-min);
		height: var(--tap-target-min);
		border: 1px solid transparent;
		border-radius: var(--radius-md);
		background: var(--color-accent);
		color: var(--color-on-accent);
		cursor: pointer;
		transition: background 0.15s ease, color 0.15s ease, border-color 0.15s ease;
	}

	.send:hover:not(:disabled) {
		background: var(--color-accent-hover);
	}

	/* Disabled is the absence of a fill, the same treatment the shared button
	   uses: a mid-grey fill reads as an enabled button that is merely quiet. */
	.send:disabled {
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
		border-color: var(--color-border);
		cursor: not-allowed;
	}

	/* The stop control keeps the send button's geometry and takes its fill
	   away: while a turn streams, the loud control is the answer arriving. */
	.send.stop {
		background: var(--color-bg-subtle);
		border-color: var(--color-border);
		color: var(--color-text-secondary);
	}

	.send.stop:hover {
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.waiting-approval {
		margin: 0 0 var(--space-xs);
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-text-secondary);
	}
</style>