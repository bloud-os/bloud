<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// One approval card: identity, plain action, effect, the invocation as
	// Hermes sent it, and the allowed choices. Focus lands on Deny when the
	// card first waits for an answer. Escape never answers.
	import { tick } from 'svelte';
	import { resolve } from '$app/paths';
	import AppIcon from './AppIcon.svelte';
	import { allowedApprovalChoices, type ChatBlock } from './chatBlocks';

	interface Props {
		block: ChatBlock;
		answering?: boolean;
		onanswer?: (requestId: string, choice: string) => void;
	}

	let { block, answering = false, onanswer }: Props = $props();

	function humanize(name: string): string {
		const words = name.replace(/_/g, ' ').trim();
		return words.charAt(0).toUpperCase() + words.slice(1);
	}

	function tierLabel(tier?: string): string {
		if (tier === 'destructive') return 'Destructive';
		if (tier === 'change') return 'Change';
		return 'Read';
	}

	function choiceLabel(choice?: string): string {
		if (choice === 'once') return 'Approved once';
		if (choice === 'session') return 'Approved for this chat';
		if (choice === 'deny') return 'Denied';
		return choice ?? '';
	}

	function choiceAction(choice: string): string {
		if (choice === 'once') return 'Allow once';
		if (choice === 'session') return 'Allow for this chat';
		if (choice === 'deny') return 'Deny';
		return choice;
	}

	const choices = $derived(allowedApprovalChoices(block.choices, block.tier));
	const pending = $derived(
		!block.choice && !block.cancelled && !block.capabilityOff && choices.length > 0
	);

	let denyButton = $state<HTMLButtonElement | null>(null);
	let focusedBlock = $state('');
	$effect(() => {
		if (!pending) return;
		if (focusedBlock === block.id) return;
		focusedBlock = block.id;
		void tick().then(() => denyButton?.focus());
	});
</script>

{#if block.choice && !block.capabilityOff && !block.cancelled}
	<p class="approval-line">{choiceLabel(block.choice)}</p>
{:else}
	<div
		class="approval-card"
		role="group"
		aria-label="Approval request"
		aria-busy={answering}
		data-request-id={block.requestId ?? ''}
	>
		<div class="approval-head">
			{#if block.app === 'bloud' || block.app === 'bloud-mcp'}
				<img class="bloud-icon" src="/favicon.svg" alt="" />
				<span class="tool-owner">{block.display || 'Bloud'}</span>
			{:else if block.app}
				<AppIcon appName={block.app} displayName={block.display} size="sm" />
				<span class="tool-owner">{block.display || block.app}</span>
			{:else}
				<span class="tool-owner">{humanize(block.tool || block.name || 'Terminal')}</span>
			{/if}
			{#if block.tier}
				<span class="tier tier-{block.tier}">{tierLabel(block.tier)}</span>
			{/if}
			{#if block.app && block.app !== 'bloud' && block.app !== 'bloud-mcp' && !block.tier}
				<span class="approval-trust">Untrusted server</span>
			{/if}
		</div>

		{#if block.title}
			<h3 class="approval-title">{block.title}</h3>
		{:else if block.description}
			<h3 class="approval-title">{block.description}</h3>
		{/if}
		{#if block.description && block.description !== block.title}
			<p class="approval-text">{block.description}</p>
		{/if}
		{#if block.effect}
			<p class="tool-effect">{block.effect}</p>
		{/if}

		{#if block.command}
			<pre class="tool-command">{block.command}</pre>
		{:else if block.preview}
			<details class="approval-invocation">
				<summary>Invocation</summary>
				<pre class="tool-command">{block.preview}</pre>
			</details>
		{/if}

		<p class="approval-note">This approval covers only these arguments.</p>

		{#if block.capabilityOff}
			<p class="approval-off">Agent changes are off.</p>
			<a class="approval-settings" href={resolve('/settings/ai')}>Open Settings</a>
			{#if block.choice}
				<p class="approval-answer">{choiceLabel(block.choice)}</p>
			{/if}
		{:else if block.cancelled}
			<p class="approval-cancelled">Run cancelled</p>
		{:else if !block.choice}
			{#if answering}
				<span class="approval-busy" role="status">Sending…</span>
			{/if}
			<div class="approval-choices" role="group" aria-label="Approval choices">
				{#each choices as choice (choice)}
					{#if choice === 'deny'}
						<button
							type="button"
							class="approval-choice choice-deny"
							disabled={answering}
							bind:this={denyButton}
							onclick={() => onanswer?.(block.requestId ?? '', choice)}
						>
							{choiceAction(choice)}
						</button>
					{:else}
						<button
							type="button"
							class="approval-choice choice-{choice}"
							disabled={answering}
							onclick={() => onanswer?.(block.requestId ?? '', choice)}
						>
							{choiceAction(choice)}
						</button>
					{/if}
				{/each}
			</div>
		{:else}
			<p class="approval-answer">{choiceLabel(block.choice)}</p>
		{/if}
	</div>
{/if}

<style>
	.approval-line {
		margin: 0;
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.75rem;
	}

	.approval-card {
		display: flex;
		flex-direction: column;
		gap: 6px;
		max-width: min(42rem, 95%);
		padding: 10px 14px;
		border-radius: 16px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		font-family: var(--font-sans);
		font-size: 0.8125rem;
		line-height: 1.45;
		color: var(--color-text);
		overflow-wrap: anywhere;
	}

	.approval-head {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 6px;
	}

	.bloud-icon {
		width: 22px;
		height: 22px;
		flex: none;
	}

	.tool-owner {
		font-weight: 600;
	}

	.approval-trust {
		padding: 1px 7px;
		border-radius: 999px;
		font-size: 0.65rem;
		color: var(--color-text-muted);
		border: 1px solid var(--color-border);
	}

	.approval-title {
		margin: 0;
		font-size: 0.9rem;
		font-weight: 600;
		color: var(--color-text);
	}

	.tier {
		padding: 1px 7px;
		border-radius: 999px;
		font-size: 0.65rem;
		font-weight: 600;
		border: 1px solid var(--color-border);
	}

	.tier-change {
		color: var(--color-warning);
	}

	.tier-destructive {
		color: var(--color-error);
	}

	.tool-effect,
	.approval-text {
		margin: 0;
	}

	.tool-command {
		margin: 0;
		padding: 6px 8px;
		border-radius: var(--radius-sm);
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		font-family: var(--font-mono);
		font-size: 0.75rem;
		white-space: pre-wrap;
	}

	.approval-invocation summary {
		cursor: pointer;
		color: var(--color-text-secondary);
		font-size: 0.75rem;
		margin-bottom: 4px;
	}

	.approval-note,
	.approval-off,
	.approval-cancelled,
	.approval-answer {
		margin: 0;
		font-size: 0.75rem;
		color: var(--color-text-secondary);
	}

	.approval-off,
	.approval-cancelled {
		color: var(--color-text);
		font-weight: 500;
	}

	.approval-settings {
		align-self: flex-start;
		color: var(--color-accent);
		font-size: 0.78rem;
		font-weight: 500;
	}

	.approval-choices {
		display: flex;
		flex-wrap: wrap;
		gap: 6px;
	}

	.approval-choice {
		min-height: var(--tap-target-min, 36px);
		padding: 4px 10px;
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: var(--color-bg-subtle);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.75rem;
		font-weight: 500;
		cursor: pointer;
	}

	.approval-choice:hover:not(:disabled) {
		border-color: var(--color-border-strong);
	}

	.approval-choice:focus-visible {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
	}

	.approval-choice:disabled {
		opacity: 0.6;
		cursor: not-allowed;
	}

	.approval-busy {
		font-size: 0.72rem;
		color: var(--color-text-muted);
	}
</style>
