<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { browser } from '$app/environment';
	import type { AppProgress } from '$lib/store';
	import type { CatalogApp } from '$lib/types';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { formatAppName, formatSizeMB } from '$lib/utils/format';
	import { nextCatalogCardView, nextCatalogProgressLabel } from '$lib/utils/nextCatalog';
	import Button from './Button.svelte';
	import Icon from './Icon.svelte';

	interface Props {
		app: CatalogApp;
		status?: string | null;
		progress?: AppProgress | null;
		onopen: (catalogId: string) => void;
	}

	let { app, status = null, progress = null, onopen }: Props = $props();

	let view = $derived(nextCatalogCardView(app, status));
	let displayName = $derived(app.displayName || formatAppName(app.catalogId));
	let sizeLabel = $derived(formatSizeMB(app.estimatedSizeMB));
	let openUrl = $derived(browser ? getAppUrl(app.catalogId) : '');
	let progressLabel = $derived(nextCatalogProgressLabel(progress));
	let initial = $derived(displayName.charAt(0).toUpperCase());
	let imgFailed = $state(false);
</script>

<article class="card" aria-busy={view.state === 'installing' || view.state === 'uninstalling'}>
	<div class="icon-wrap">
		<div class="icon-tile" class:letter={imgFailed}>
			{#if imgFailed}
				<span class="letter-glyph">{initial}</span>
			{:else}
				<img src={`/api/apps/${app.catalogId}/icon`} alt="" onerror={() => (imgFailed = true)} />
			{/if}
		</div>
		{#if view.state === 'installing'}
			<span class="spinner" aria-hidden="true"></span>
		{/if}
	</div>

	<div class="body">
		<div class="title-row">
			<h2 class="title">
				<button
					class="card-action"
					type="button"
					aria-label={view.accessibleLabel}
					onclick={() => onopen(app.catalogId)}
				>
					{displayName}
				</button>
			</h2>
			{#if view.badge}
				<span
					class="badge"
					class:ok={view.badgeTone === 'ok'}
					class:warn={view.badgeTone === 'warn'}
					title={view.state === 'needs-setup' ? app.installBlockers?.[0] : undefined}
				>
					{view.badge}{#if view.state === 'installing' && progressLabel} {progressLabel}{/if}
				</span>
			{/if}
		</div>

		<p class="description">{app.description}</p>

		<div class="foot">
			<span class="meta">
				{#if app.category}
					<span class="category">{app.category}</span>
				{/if}
				{#if app.category && sizeLabel}
					<span class="separator" aria-hidden="true">·</span>
				{/if}
				{#if sizeLabel}
					<span class="size">{sizeLabel}</span>
				{/if}
			</span>

			<span class="action-slot">
				{#if view.action === 'open'}
					<!-- eslint-disable svelte/no-navigation-without-resolve -->
					<a
						class="action-link"
						href={openUrl}
						target="_blank"
						rel="noopener"
						aria-label={`Open ${displayName} in a new tab`}
					>
						<Icon name="check-circle" size={14} />
						Open
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{:else if view.action === 'review'}
					<Button variant="soft" size="sm" onclick={() => onopen(app.catalogId)}>
						{view.actionLabel}
					</Button>
				{:else if view.action === 'view'}
					<Button variant="ghost" size="sm" onclick={() => onopen(app.catalogId)}>
						{view.actionLabel}
					</Button>
				{/if}
			</span>
		</div>
	</div>
</article>

<style>
	.card {
		position: relative;
		display: flex;
		gap: 12px;
		padding: 14px;
		border-radius: 22px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-sm), var(--shadow-md);
		text-align: left;
		transition:
			transform 0.18s,
			box-shadow 0.18s,
			border-color 0.18s;
	}

	.card:hover {
		transform: translateY(-2px);
		box-shadow: var(--shadow-popover);
		border-color: var(--color-border-strong);
	}

	.card:has(.card-action:focus-visible) {
		outline: 2px solid var(--color-focus);
		outline-offset: 2px;
	}

	.icon-wrap {
		position: relative;
		align-self: flex-start;
		flex: none;
		width: 48px;
		height: 48px;
	}

	.icon-tile {
		width: 48px;
		height: 48px;
		border-radius: 14px;
		overflow: hidden;
		background: var(--color-bg-subtle);
		display: grid;
		place-items: center;
	}

	/* A third-party icon can be solid black; the dark theme puts it on a light
	   plate so it stays visible, while letter tiles keep their dark well. */
	:global(:root[data-theme='dark']) .icon-tile:not(.letter) {
		background: var(--color-icon-tile);
	}

	.icon-tile img {
		width: 100%;
		height: 100%;
		object-fit: cover;
	}

	.icon-tile.letter {
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
		font-family: var(--font-serif);
		font-size: 1.3rem;
		font-weight: 600;
	}

	.spinner {
		position: absolute;
		inset: -4px;
		border: 2px solid var(--color-border);
		border-top-color: var(--color-accent-solid);
		border-radius: 50%;
		animation: spin 1s linear infinite;
	}

	@keyframes spin {
		to {
			transform: rotate(360deg);
		}
	}

	.body {
		min-width: 0;
		flex: 1;
		display: flex;
		flex-direction: column;
		gap: 3px;
	}

	.title-row {
		display: flex;
		align-items: center;
		gap: 7px;
		flex-wrap: wrap;
	}

	.title {
		margin: 0;
		font-size: 0.88rem;
		font-weight: 600;
		letter-spacing: -0.01em;
		line-height: 1.3;
	}

	.card-action {
		padding: 0;
		margin: 0;
		min-height: 0;
		min-width: 0;
		background: none;
		border: none;
		color: inherit;
		font: inherit;
		text-align: left;
		cursor: pointer;
		white-space: normal;
		overflow-wrap: anywhere;
	}

	.card-action:focus {
		outline: none;
	}

	.card-action::after {
		content: '';
		position: absolute;
		inset: 0;
		border-radius: 22px;
	}

	.badge {
		display: inline-flex;
		align-items: center;
		gap: 4px;
		padding: 2px 8px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
		font-family: var(--font-sans);
		font-size: 0.65rem;
		font-weight: 600;
		letter-spacing: 0.01em;
		white-space: nowrap;
	}

	.badge.ok {
		background: var(--color-success-tint);
		color: var(--color-success);
	}

	.badge.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	.description {
		margin: 0;
		display: -webkit-box;
		-webkit-line-clamp: 2;
		line-clamp: 2;
		-webkit-box-orient: vertical;
		overflow: hidden;
		font-family: var(--font-sans);
		font-size: 0.74rem;
		line-height: 1.42;
		color: var(--color-text-secondary);
	}

	.foot {
		display: flex;
		align-items: center;
		gap: 7px;
		margin-top: 6px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		color: var(--color-text-muted);
	}

	.meta {
		display: flex;
		align-items: center;
		gap: 7px;
		min-width: 0;
	}

	.category {
		text-transform: capitalize;
	}

	.separator {
		color: var(--color-text-muted);
	}

	.action-slot {
		position: relative;
		z-index: 1;
		margin-left: auto;
		display: flex;
	}

	.action-link {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		gap: 7px;
		min-height: 36px;
		padding: 0 13px;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.75rem;
		font-weight: 600;
		text-decoration: none;
		white-space: nowrap;
		transition: background 0.18s;
	}

	.action-link:hover {
		background: var(--color-border-subtle);
	}

	@media (max-width: 900px) {
		.action-link {
			min-height: 44px;
			padding: 0 15px;
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.card:hover {
			transform: none;
		}

		.spinner {
			animation: none;
		}
	}
</style>
