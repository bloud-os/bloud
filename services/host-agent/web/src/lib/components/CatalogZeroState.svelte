<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Icon from './Icon.svelte';

	/**
	 * The state where the filters match nothing.
	 *
	 * The dialog frame no longer shrinks to fit, so this state holds a full frame
	 * and has to fill it. It names what was searched for, says how many apps
	 * exist, and offers the one action that fixes it.
	 *
	 * The parent decides what the action is: only it knows which of the two
	 * filters is the one hiding the apps. This component renders that decision.
	 */
	interface ZeroStateAction {
		label: string;
		run: () => void;
	}

	interface Props {
		/** The query the grid actually filtered on, not the raw field text. */
		query: string;
		category: string | null;
		/** How many apps exist before any filter, so the text can say it. */
		total: number;
		categories: string[];
		action: ZeroStateAction;
		onpick: (category: string) => void;
	}

	let { query, category, total, categories, action, onpick }: Props = $props();
</script>

<div class="zero-state">
	<span class="zero-glyph" aria-hidden="true">
		<Icon name="search" size={26} />
	</span>
	<h3 class="zero-title">
		{#if total === 0}
			No apps to show
		{:else if query}
			No apps match <span class="zero-query">{query}</span>
		{:else}
			No apps in {category}
		{/if}
	</h3>
	<p class="zero-body">
		{#if total === 0}
			The catalog directory holds no apps. Check the apps directory on the
			server, then reload the page.
		{:else}
			{total}
			{total === 1 ? 'app is' : 'apps are'} available. Try a shorter word, or
			undo the filter.
		{/if}
	</p>
	{#if total > 0}
		<button class="zero-btn" onclick={action.run}>{action.label}</button>
		{#if query && categories.length > 0}
			<p class="zero-or">Or browse a category</p>
			<div class="zero-cats">
				{#each categories as item (item)}
					<button
						class="pill"
						class:active={category === item}
						aria-pressed={category === item}
						onclick={() => onpick(item)}
					>
						{item}
					</button>
				{/each}
			</div>
		{/if}
	{/if}
</div>

<style>
	.zero-state {
		flex: 1 1 auto;
		display: flex;
		flex-direction: column;
		align-items: center;
		justify-content: center;
		gap: var(--space-sm);
		padding: var(--space-2xl) var(--space-lg);
		text-align: center;
	}

	.zero-glyph {
		display: flex;
		align-items: center;
		justify-content: center;
		width: 56px;
		height: 56px;
		margin-bottom: var(--space-xs);
		border-radius: 50%;
		background: var(--color-bg-subtle);
		color: var(--color-text-muted);
	}

	.zero-title {
		margin: 0;
		font-size: 1.125rem;
		font-weight: 600;
	}

	.zero-query {
		font-family: var(--font-mono);
		font-size: 0.9375rem;
		padding: 1px 6px;
		border-radius: var(--radius-sm);
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.zero-body {
		margin: 0;
		max-width: 46ch;
		font-size: 0.875rem;
		color: var(--color-text-secondary);
	}

	.zero-btn {
		margin-top: var(--space-sm);
		padding: 0 var(--space-md);
		font-family: var(--font-serif);
		font-size: 0.875rem;
		background: var(--color-accent);
		color: var(--color-on-accent);
		border: 1px solid var(--color-accent);
		border-radius: var(--radius-md);
		cursor: pointer;
		transition: background 0.15s ease, border-color 0.15s ease;
	}

	.zero-btn:hover {
		background: var(--color-accent-hover);
		border-color: var(--color-accent-hover);
	}

	.zero-or {
		margin: var(--space-md) 0 0;
		font-size: 0.75rem;
		text-transform: uppercase;
		letter-spacing: 0.06em;
		color: var(--color-text-muted);
	}

	.zero-cats {
		display: flex;
		flex-wrap: wrap;
		justify-content: center;
		gap: var(--space-xs);
		margin-left: 0;
	}

	.pill {
		position: relative;
		display: inline-flex;
		align-items: center;
		height: 32px;
		/* base.css floors every button at 44px and WCAG 2.5.5 is why. The chip
		   keeps that hit area by growing a transparent ::after past its own box
		   rather than wearing 44px of padding: same target, honest size. */
		min-height: 32px;
		padding: 0 var(--space-sm);
		font-family: var(--font-serif);
		font-size: 0.8125rem;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
		color: var(--color-text-secondary);
		cursor: pointer;
		white-space: nowrap;
		transition: background 0.15s ease, border-color 0.15s ease, color 0.15s ease;
	}

	.pill::after {
		content: '';
		position: absolute;
		inset: -6px 0;
	}

	.pill:hover {
		background: var(--color-bg-subtle);
		border-color: var(--color-border-strong);
		color: var(--color-text);
	}

	.pill.active {
		background: var(--color-accent);
		border-color: var(--color-accent);
		color: var(--color-on-accent);
	}
</style>
