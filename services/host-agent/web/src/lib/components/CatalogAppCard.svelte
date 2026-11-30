<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { browser } from '$app/environment';
	import AppIcon from './AppIcon.svelte';
	import Icon from './Icon.svelte';
	import type { CatalogApp } from '$lib/types';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { formatSizeMB } from '$lib/utils/format';
	import { catalogCardLabel, catalogCardState } from '$lib/utils/catalogCard';

	interface Props {
		app: CatalogApp;
		status?: string | null;
		onclick: () => void;
	}

	let { app, status = null, onclick }: Props = $props();

	let state = $derived(catalogCardState(status));
	let installed = $derived(state === 'installed');
	let installing = $derived(state === 'installing');
	let uninstalling = $derived(state === 'uninstalling');
	// A required endpoint the operator has not configured yet. The card says so
	// rather than offering an install the orchestrator will refuse, and the modal
	// spells out the same sentence the API returned.
	let blocked = $derived(!installed && !installing && (app.installBlockers?.length ?? 0) > 0);

	let displayName = $derived(app.displayName || formatAppName(app.catalogId));
	let sizeLabel = $derived(formatSizeMB(app.estimatedSizeMB));
	let cardLabel = $derived(catalogCardLabel(displayName, state));
	let hasMeta = $derived(Boolean(app.category) || Boolean(sizeLabel));
	let hasFoot = $derived(hasMeta || installed);

	// An installed card opens the app as well as managing it, so the state
	// carries a consequence instead of being a colour.
	let openUrl = $derived(browser ? getAppUrl(app.catalogId) : '');

	function formatAppName(name: string): string {
		return name.charAt(0).toUpperCase() + name.slice(1);
	}
</script>

<article
	class="app-card"
	class:installed
	class:installing
	aria-busy={installing || uninstalling}
>
	<div class="icon-wrapper">
		<AppIcon appName={app.catalogId} displayName={app.displayName} transparent={installing} />
		{#if installing}
			<div class="install-spinner" role="status" aria-label="Installing"></div>
		{/if}
	</div>

	<div class="card-main">
		<!-- The name and the state share one row so the state sits in the same place
		     on every card and the description starts on the same line on every card.
		     The badge stays outside `.app-title`: the harness matches a card by that
		     element's text, and a badge inside it makes "Jellyfin" read as
		     "Jellyfin Installed". -->
		<div class="card-title-row">
			<h3 class="app-title">
				<button class="card-action" {onclick} disabled={installing} aria-label={cardLabel}>
					{displayName}
				</button>
			</h3>
			{#if installed}
				<span class="state-badge">
					<Icon name="check-circle" size={12} />
					Installed
				</span>
			{:else if uninstalling}
				<span class="state-badge neutral">Uninstalling</span>
			{:else if blocked}
				<!-- title carries the first reason so the badge alone is not the only
				     place the requirement is stated. The modal states it in full. -->
				<span class="state-badge neutral" title={app.installBlockers?.[0]}>Needs setup</span>
			{/if}
		</div>

		{#if app.description}
			<p class="app-description">{app.description}</p>
		{/if}

		<!-- Category and size move down here, opposite the Open action. They were
		     under the name, which put the two least important facts on the row a
		     reader reaches second and left the description to wrap into a third
		     line for want of room. -->
		{#if hasFoot}
			<div class="card-foot">
				{#if hasMeta}
					<p class="app-meta">
						{#if app.category}
							<span class="app-category">{app.category}</span>
						{/if}
						{#if sizeLabel}
							<span class="app-size">{sizeLabel}</span>
						{/if}
					</p>
				{/if}
				{#if installed}
					<!-- An app's own subdomain is not a Bloud route, so resolve() has nothing
					     to say about it. A link rather than a button calling window.open so
					     middle-click and "open in new tab" still work. -->
					<!-- eslint-disable svelte/no-navigation-without-resolve -->
					<a
						class="open-link"
						href={openUrl}
						target="_blank"
						rel="noopener"
						aria-label={`Open ${displayName} in a new tab`}
					>
						Open
						<Icon name="external-link" size={12} />
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{/if}
			</div>
		{/if}
	</div>
</article>

<style>
	/* A wide card: the icon on the left, the words beside it. The old card stacked
	   them, which gave a 272 x 226 box (1.20:1) holding 170px of content, so every
	   card carried 56px of dead air and the grid showed two rows at a time. The
	   horizontal shape is what every other home-server catalog uses for the same
	   reason: it is what lets a description fit on two lines and the grid show
	   six. */
	.app-card {
		position: relative;
		display: flex;
		align-items: flex-start;
		/* Tight on purpose: the icon belongs to the words beside it, and every px
		   here comes straight off the meta line, which is the one row that has to
		   hold a category, a size, and an Open action at once. */
		gap: var(--space-sm);
		padding: 12px var(--space-md);
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-lg);
		transition: border-color 0.15s ease, box-shadow 0.15s ease, transform 0.15s ease;
	}

	.app-card:hover {
		border-color: var(--color-text-muted);
		transform: translateY(-1px);
		box-shadow: var(--shadow-sm);
	}

	/* Installed keeps its border and the border carries the state. The tint it
	   used to replace the border with measured 1.04:1 against an uninstalled
	   card, which is no separation at all, and it disappeared entirely under
	   deuteranopia simulation. A solid --color-success border is 7:1 against
	   both the card and the page, so it survives greyscale. */
	.app-card.installed,
	.app-card.installed:hover {
		border-color: var(--color-success);
	}

	.app-card:has(.card-action:focus-visible) {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
	}

	.icon-wrapper {
		position: relative;
		flex-shrink: 0;
	}

	.card-main {
		flex: 1 1 auto;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 2px;
	}

	.card-title-row {
		display: flex;
		align-items: baseline;
		justify-content: space-between;
		gap: var(--space-sm);
		min-width: 0;
	}

	.card-action {
		max-width: 100%;
		padding: 0;
		margin: 0;
		/* base.css floors every button at 44px, and that floor is right for a button
		   the pointer has to find. This one is not that control: its ::after covers
		   the whole card, so the target is a 115 x 344 surface and the 44px floor
		   only inflated the title row by 24px of empty box. */
		min-height: 0;
		min-width: 0;
		background: none;
		border: none;
		color: inherit;
		font: inherit;
		text-align: left;
		cursor: pointer;
		/* Wraps instead of truncating. "AFFiNE" and "AFFiNE ..." are two apps that
		   install two different things, "Hermes" and "Hermes ..." likewise, and
		   "Cal" is everything that survived of Calino. A truncated product name is
		   not a shorter name, it is a different one. */
		white-space: normal;
		overflow-wrap: anywhere;
	}

	/* The stretched hit area: the whole card is the control, the way it always
	   was, without the whole card becoming the button's accessible name. */
	.card-action::after {
		content: '';
		position: absolute;
		inset: 0;
		border-radius: var(--radius-lg);
	}

	.card-action:focus {
		outline: none;
	}

	.card-action:disabled {
		cursor: default;
	}

	.app-title {
		margin: 0;
		font-size: 0.9375rem;
		font-weight: 600;
		min-width: 0;
	}

	.app-description {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--color-text-secondary);
		line-height: 1.45;
		/* Two lines, then a real ellipsis at a word boundary, and the block is
		   always two lines tall so the footer sits on the same line in every card
		   of a row. The -webkit prefix is still the only way to get the clamp and
		   the glyph together; without it the description was cut mid-word, which
		   reads as a bug rather than as there being more to read. */
		min-height: 2.9em;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
	}

	.card-foot {
		display: flex;
		align-items: center;
		justify-content: space-between;
		/* One line, always. With `wrap` the meta broke after the separator and the
		   size landed under the category on exactly the installed cards, where the
		   Open action takes the room. */
		flex-wrap: nowrap;
		gap: var(--space-sm);
		margin-top: var(--space-xs);
		min-width: 0;
	}

	.app-meta {
		display: flex;
		align-items: center;
		/* The separator dot is gone: the gap alone separates the two, and the row is
		   the tightest one on the card. */
		gap: var(--space-sm);
		margin: 0;
		min-width: 0;
		font-size: 0.6875rem;
		color: var(--color-text-muted);
	}

	/* The category is the one fact here the toolbar already filters on, so it is
	   the one allowed to give up room. The size is not: it is the number an
	   operator reads before installing 4.9 GB of something. */
	.app-category {
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		text-transform: uppercase;
		letter-spacing: 0.03em;
	}

	.app-size {
		flex-shrink: 0;
	}

	/* A tag, not a stadium: the rounding here was 9999px while the design system's
	   scale is 4, 6, and 8px. */
	.state-badge {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		flex-shrink: 0;
		padding: 1px 6px;
		border-radius: var(--radius-sm);
		background: var(--color-success-tint);
		color: var(--color-success);
		font-size: 0.6875rem;
		font-weight: 600;
		white-space: nowrap;
	}

	.state-badge.neutral {
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.open-link {
		position: relative;
		/* Above the title button's stretched hit area, or the Open action would
		   be unreachable wherever the card is also clickable. */
		z-index: 1;
		display: inline-flex;
		align-items: center;
		flex-shrink: 0;
		gap: 4px;
		/* Pushed to the right end of the footer so every Open sits in the same
		   place, and the meta line keeps the left. */
		margin-left: auto;
		padding: 2px 8px;
		border: 1px solid var(--color-success);
		border-radius: var(--radius-sm);
		background: var(--color-bg-elevated);
		color: var(--color-success);
		font-size: 0.75rem;
		font-weight: 500;
		text-decoration: none;
		white-space: nowrap;
		transition: background 0.15s ease, color 0.15s ease;
	}

	.open-link:hover {
		background: var(--color-success);
		color: var(--color-on-success);
	}

	.app-card.installing {
		opacity: 0.7;
		pointer-events: none;
	}

	.install-spinner {
		position: absolute;
		inset: -4px;
		border: 2px solid var(--color-border);
		border-top-color: var(--color-accent);
		border-radius: 50%;
		animation: spin 1s linear infinite;
	}

	@keyframes spin {
		to { transform: rotate(360deg); }
	}
</style>
