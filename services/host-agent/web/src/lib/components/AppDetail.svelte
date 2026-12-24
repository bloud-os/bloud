<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { browser } from '$app/environment';
	import AppIcon from './AppIcon.svelte';
	import Button from './Button.svelte';
	import CloseButton from './CloseButton.svelte';
	import IconButton from './IconButton.svelte';
	import Icon from './Icon.svelte';
	import type { CatalogApp } from '$lib/types';
	import type { BriefSection } from '$lib/utils/installBrief';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { isAdmin, select } from '$lib/store';

	const admin = select(isAdmin);

	/**
	 * The app detail, without a modal of its own.
	 *
	 * The catalog is a modal with two views, and this is the second one: the
	 * list swaps to a single app's page in the same dialog, and Back swaps back.
	 * The body was the inside of `AppDetailModal`, which owned its own dialog;
	 * a nested dialog for the detail would put one modal over another and make
	 * the back button the only way to see the list again.
	 */
	interface Props {
		app: CatalogApp;
		status?: string | null;
		/**
		 * What the install will do, built by the catalog from this app's metadata.
		 * The decision to install a multi-gigabyte app deserves more than one line
		 * of description: this is where the download size, the sign-in wiring, and
		 * any app pulled in alongside get stated, before the install rather than in
		 * the changelog after it.
		 */
		sections?: BriefSection[];
		/** Return to the catalog list. */
		onback: () => void;
		/** Close the whole catalog. */
		onclose: () => void;
		oninstall: (appName: string) => void;
		/**
		 * Ask to remove this app.
		 *
		 * The detail does not remove anything itself. Removing an app deletes its
		 * containers, and it deletes the data directory only when the operator
		 * chooses that in the confirmation, and the home grid already requires an
		 * explicit confirmation for that through `UninstallModal`. Two doors on one
		 * destructive act must not carry two safety levels, so this hands the name
		 * to the catalog, which opens the same dialog and the same store command.
		 */
		onuninstall: (appName: string) => void;
	}

	let { app, status = null, sections = [], onback, onclose, oninstall, onuninstall }: Props = $props();

	let installed = $derived(status === 'running' || status === 'error' || status === 'failed');
	let installing = $derived(status === 'installing' || status === 'starting');
	let isUninstalling = $derived(status === 'uninstalling');
	// Why this app cannot be installed yet, straight from the API. The same rule
	// the orchestrator applies to the install, so the detail cannot offer a button
	// the backend would refuse.
	let blockers = $derived(app.installBlockers ?? []);
	let blocked = $derived(!installed && !installing && blockers.length > 0);
	let launchUrl = $derived(browser ? getAppUrl(app.catalogId) : '');
	let copiedUrl = $state<string | null>(null);
	let copied = $derived(copiedUrl !== null && copiedUrl === launchUrl);

	async function copyLaunchUrl() {
		if (!launchUrl) return;
		try {
			await navigator.clipboard.writeText(launchUrl);
			copiedUrl = launchUrl;
		} catch {
			// Clipboard unavailable; the address stays on screen to select by hand.
		}
	}

	function doInstall() {
		oninstall(app.catalogId);
		onback();
	}

	function doUninstall() {
		onuninstall(app.catalogId);
	}

	function formatAppName(name: string): string {
		return name.charAt(0).toUpperCase() + name.slice(1);
	}
</script>

<header class="detail-header">
	<IconButton
		icon="arrow-left"
		size={20}
		title="Back to catalog"
		variant="ghost"
		onclick={onback}
	/>
	<div class="detail-app-header">
		<AppIcon appName={app.catalogId} displayName={app.displayName} size="lg" />
		<div class="detail-app-info">
			<h2 id="app-detail-title">{app.displayName || formatAppName(app.catalogId)}</h2>
			{#if app.category}
				<span class="detail-app-category">{app.category}</span>
			{/if}
		</div>
	</div>
	<CloseButton onclick={onclose} />
</header>

<div class="detail-body">
	{#if app.description}
		<p class="detail-description">{app.description}</p>
	{/if}

	{#if app.screenshots?.length}
		<div class="screenshots">
			{#each app.screenshots as screenshot, i (i)}
				<img src={screenshot} alt="Screenshot" class="screenshot" />
			{/each}
		</div>
	{/if}

	{#if sections.length}
		<!-- Stated as a list of plain facts rather than as prose: the reader is
		     deciding, so each line has to be scannable in one pass. -->
		<div class="brief">
			{#each sections as section (section.title)}
				<div class="brief-section">
					<h3 class="brief-title">{section.title}</h3>
					<ul class="brief-list">
						{#each section.lines as line (line)}
							<li>{line}</li>
						{/each}
					</ul>
				</div>
			{/each}
		</div>
	{/if}

	{#if blocked}
		<div class="alert alert-error">
			<ul class="brief-list">
				{#each blockers as reason (reason)}
					<li>{reason}</li>
				{/each}
			</ul>
		</div>
	{/if}

	{#if installed}
		<div class="installed-notice">
			<Icon name="check-circle" size={20} />
			<span>This app is installed</span>
		</div>
		{#if launchUrl}
			<div class="launch-url">
				<span class="launch-label">Launch URL</span>
				<code>{launchUrl}</code>
				<IconButton
					icon={copied ? 'check-circle' : 'copy'}
					title={copied ? 'Copied' : 'Copy launch URL'}
					onclick={() => void copyLaunchUrl()}
				/>
				{#if copied}
					<span class="visually-hidden" role="status">Launch URL copied to the clipboard.</span>
				{/if}
			</div>
		{/if}
	{/if}
</div>

<footer class="detail-footer">
	{#if isUninstalling}
		<Button variant="secondary" onclick={onback}>Close</Button>
		<span class="status-text">Uninstalling...</span>
	{:else if installed}
		<Button variant="secondary" onclick={onback}>Close</Button>
		{#if admin.current}
			<Button variant="danger" onclick={doUninstall}>Uninstall</Button>
		{/if}
	{:else}
		<Button variant="secondary" onclick={onback}>Cancel</Button>
		{#if admin.current}
			<!-- Disabled rather than hidden: the requirement is stated next to the
			     control it blocks, so the operator is not left hunting for why an
			     Install button is missing. -->
			<Button
				variant="primary"
				onclick={doInstall}
				disabled={installing || blocked}
				title={blocked ? (app.installBlockers?.[0] ?? '') : ''}
			>
				{#if installing}Installing...{:else}Install{/if}
			</Button>
		{/if}
	{/if}
</footer>

<style>
	.detail-header {
		display: flex;
		justify-content: space-between;
		align-items: center;
		gap: var(--space-sm);
		padding: var(--space-md) var(--space-lg);
		border-bottom: 1px solid var(--color-border);
	}

	.detail-app-header {
		display: flex;
		align-items: center;
		gap: var(--space-md);
		flex: 1;
		min-width: 0;
	}

	.detail-app-info h2 {
		margin: 0;
		font-size: 1.25rem;
		font-weight: 500;
	}

	.detail-app-category {
		font-size: 0.75rem;
		text-transform: uppercase;
		letter-spacing: 0.03em;
		color: var(--color-text-muted);
	}

	.detail-body {
		padding: var(--space-lg);
	}

	.detail-footer {
		display: flex;
		gap: var(--space-sm);
		justify-content: flex-end;
		padding: var(--space-lg);
		border-top: 1px solid var(--color-border);
	}

	.detail-description {
		margin: 0 0 var(--space-lg) 0;
		font-size: 0.9375rem;
		color: var(--color-text-secondary);
		line-height: 1.5;
	}

	/* The brief sits in its own panel so it reads as what Bloud will do, not as
	   more marketing copy from the app's own description. */
	.brief {
		display: grid;
		gap: var(--space-md);
		margin: 0 0 var(--space-lg) 0;
		padding: var(--space-md);
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.brief-section {
		display: grid;
		gap: var(--space-xs);
	}

	.brief-title {
		margin: 0;
		font-size: 0.6875rem;
		font-weight: 600;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--color-text-muted);
	}

	.brief-list {
		margin: 0;
		padding-left: var(--space-md);
		font-size: 0.875rem;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.brief-list li + li {
		margin-top: 2px;
	}

	.screenshots {
		display: flex;
		gap: var(--space-sm);
		overflow-x: auto;
		padding-bottom: var(--space-sm);
		margin-bottom: var(--space-lg);
	}

	.screenshot {
		flex-shrink: 0;
		width: 280px;
		height: auto;
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
	}

	.installed-notice {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		padding: var(--space-md);
		background: var(--color-success-bg);
		color: var(--color-success);
		border-radius: var(--radius-md);
	}

	.launch-url {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: var(--space-xs) var(--space-sm);
		margin-top: var(--space-md);
		padding: var(--space-sm) var(--space-sm) var(--space-sm) var(--space-md);
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md);
	}

	.launch-label {
		grid-column: 1 / -1;
		font-size: 0.6875rem;
		font-weight: 600;
		text-transform: uppercase;
		letter-spacing: 0.04em;
		color: var(--color-text-muted);
	}

	.launch-url code {
		min-width: 0;
		overflow-wrap: anywhere;
		font-family: var(--font-mono);
		font-size: 0.8125rem;
		color: var(--color-text-secondary);
	}

	.alert {
		padding: var(--space-md);
		border-radius: var(--radius-md);
		margin-bottom: var(--space-md);
		font-size: 0.9375rem;
	}

	.alert-error {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.status-text {
		font-size: 0.9375rem;
		color: var(--color-text-muted);
		font-style: italic;
	}
</style>
