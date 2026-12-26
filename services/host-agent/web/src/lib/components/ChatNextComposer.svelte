<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look message box: a filled pill, a round send control, and the
	// stop control that replaces send while a turn streams. The box grows to its
	// text up to eight lines, the same rule the classic composer uses.
	import Icon from './Icon.svelte';

	interface Props {
		/** The composer draft, owned by the view so suggestions can fill it. */
		value?: string;
		/** A turn is in flight: the stop control stands in for send. */
		pending: boolean;
		/** A run waits for an approval answer; say so in the composer. */
		waitingApproval?: boolean;
		/** Incremented when the view asks for focus, for a query or a suggestion. */
		focusRequest?: number;
		/** Called with the trimmed message when the operator sends it. */
		onsend: (text: string) => void;
		/** Called when the operator stops the live turn. */
		onstop: () => void;
	}

	let {
		value = $bindable(''),
		pending,
		waitingApproval = false,
		focusRequest = 0,
		onsend,
		onstop
	}: Props = $props();

	let inputEl = $state<HTMLTextAreaElement | null>(null);

	const MAX_COMPOSER_LINES = 8;

	function submit() {
		const text = value.trim();
		if (!text || pending) return;
		value = '';
		onsend(text);
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			submit();
		}
	}

	$effect(() => {
		if (focusRequest > 0) inputEl?.focus();
	});

	$effect(() => {
		const el = inputEl;
		if (!el) return;
		// Reading `value` is the point: every edit re-runs the sizing.
		void value;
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
	class="composer-box"
	onsubmit={(e) => {
		e.preventDefault();
		submit();
	}}
>
	<textarea
		bind:value
		bind:this={inputEl}
		onkeydown={onKeydown}
		placeholder="Ask about your Bloud instance..."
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
		<button type="submit" class="send" aria-label="Send message" title="Send">
			<Icon name="send" size={18} />
		</button>
	{/if}
</form>

<style>
	.composer-box {
		display: flex;
		align-items: flex-end;
		gap: 8px;
		padding: 5px 5px 5px 16px;
		border-radius: 24px;
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		transition: border-color 0.18s;
	}

	.composer-box:focus-within {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
		border-color: var(--color-border-strong);
	}

	.composer-box textarea {
		flex: 1;
		min-width: 0;
		min-height: 40px;
		padding: 10px 0;
		resize: none;
		border: 0;
		background: transparent;
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.5;
	}

	.composer-box textarea:focus {
		outline: none;
	}

	.composer-box textarea:disabled {
		color: var(--color-text-muted);
	}

	.composer-box textarea::placeholder {
		color: var(--color-text-muted);
	}

	.send {
		flex: none;
		display: grid;
		place-items: center;
		width: 44px;
		height: 44px;
		padding: 0;
		border: 1px solid transparent;
		border-radius: 50%;
		background: var(--color-accent-solid);
		color: var(--color-on-accent);
		cursor: pointer;
		transition: filter 0.18s, background 0.18s, border-color 0.18s, color 0.18s;
	}

	.send:hover {
		filter: brightness(1.06);
	}

	.send.stop {
		background: var(--color-bg-subtle);
		border-color: var(--color-border);
		color: var(--color-text-secondary);
		filter: none;
	}

	.send.stop:hover {
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	@media (max-width: 900px) {
		.composer-box textarea {
			min-height: 44px;
		}
	}

	.waiting-approval {
		margin: 0 0 var(--space-xs);
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-text-secondary);
	}
</style>
