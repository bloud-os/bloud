<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { tick } from 'svelte';
	import { browser } from '$app/environment';
	import { resolve } from '$app/paths';
	import '../styles/next-app-sheet.css';
	import AppIcon from '../components/AppIcon.svelte';
	import Button from '../components/Button.svelte';
	import Icon from '../components/Icon.svelte';
	import Sheet from './Sheet.svelte';
	import StatusDot from './StatusDot.svelte';
	import { appSheet } from './appSheet.svelte';
	import {
		displayAppAddress,
		integrationGroups,
		isMcpHelper,
		setupItems,
		sheetApp,
		sheetLifecycle,
		type IntegrationChip,
		type SetupIcon
	} from './appSheetView';
	import { fetchAppMetadata } from '$lib/clients/catalog';
	import type { CatalogAppWithRelations } from '$lib/types';
	import {
		allApps,
		appStatuses,
		catalogView,
		isAdmin,
		select,
		useAppActions,
		useCatalog
	} from '$lib/store';
	import { getAppUrl } from '$lib/utils/appUrl';
	import { formatAppName, formatSizeMB } from '$lib/utils/format';

	const catalog = useCatalog();
	const catalogData = select(catalogView);
	const installedApps = select(allApps);
	const statuses = select(appStatuses);
	const progressById = select((s) => s.progress.byId);
	const admin = select(isAdmin);
	const appActions = useAppActions();

	const appId = $derived(appSheet.current);
	let fetchedMeta = $state<CatalogAppWithRelations | null>(null);
	let metaLoading = $state(false);
	const app = $derived(sheetApp(appId, catalogData.current.byId, fetchedMeta));
	const installed = $derived(
		appId ? installedApps.current.find((entry) => entry.catalog_id === appId) : undefined
	);

	$effect(() => {
		const id = appId;
		const hidden = !!id && !catalogData.current.byId[id] &&
			installedApps.current.some((entry) => entry.catalog_id === id);
		fetchedMeta = null;
		metaLoading = hidden;
		if (!hidden || !id) return;
		let cancelled = false;
		fetchAppMetadata(id)
			.then((meta) => { if (!cancelled) fetchedMeta = meta; })
			.catch(() => { if (!cancelled) fetchedMeta = null; })
			.finally(() => { if (!cancelled) metaLoading = false; });
		return () => { cancelled = true; };
	});
	const lifecycle = $derived(sheetLifecycle(installed?.status));
	const derivedApp = $derived(!!(app?.agentRuntime || app?.agentToolsFor?.length));
	const displayName = $derived(
		app?.displayName || installed?.display_name || (appId ? formatAppName(appId) : '')
	);
	const categoryLabel = $derived(app?.category ? formatAppName(app.category) : '');
	const sizeLabel = $derived(formatSizeMB(app?.estimatedSizeMB));
	const appUrl = $derived(browser && appId ? getAppUrl(appId) : '');
	const address = $derived(displayAppAddress(appUrl));
	const setup = $derived(app ? setupItems(app, address) : []);
	const groups = $derived(
		app ? integrationGroups(app, catalogData.current.byId) : { usedBy: [], worksWith: [], empty: true }
	);
	const blockers = $derived(app?.installBlockers ?? []);
	const blocked = $derived(!installed && blockers.length > 0);
	const progressDetail = $derived(
		appId ? (progressById.current[appId]?.phaseDetail ?? '') : ''
	);
	const logsHref = $derived(
		appId ? `${resolve('/logs')}?app=${encodeURIComponent(appId)}` : resolve('/logs')
	);
	const terminalHref = $derived(
		appId ? `${resolve('/terminal')}?app=${encodeURIComponent(appId)}` : resolve('/terminal')
	);
	const canViewLogs = $derived(
		admin.current && installed !== undefined && lifecycle !== 'uninstalling'
	);
	const canOpenTerminal = $derived(
		admin.current &&
			lifecycle === 'running' &&
			!app?.headless &&
			(app?.containers?.length ?? 0) > 0
	);

	let confirmingRemove = $state(false);
	let headingEl = $state<HTMLHeadingElement | null>(null);
	let bodyEl = $state<HTMLDivElement | null>(null);
	let confirmEl = $state<HTMLDivElement | null>(null);

	$effect(() => {
		const id = appId;
		confirmingRemove = false;
		if (!id) return;
		const scroller = bodyEl?.parentElement;
		if (scroller) scroller.scrollTop = 0;
	});

	function chipHint(id: string): { tone: 'ok' | 'warn'; label: string } | null {
		const status = statuses.current[id];
		if (status === 'running') return { tone: 'ok', label: 'Installed' };
		if (status === 'error' || status === 'failed' || status === 'stopped') {
			return { tone: 'warn', label: 'Needs attention' };
		}
		return null;
	}

	async function switchTo(id: string) {
		appSheet.open(id);
		await tick();
		headingEl?.focus();
	}

	function handleInstall() {
		if (app) void appActions.install(app.catalogId);
	}

	async function askRemove() {
		confirmingRemove = true;
		await tick();
		confirmEl?.focus();
	}

	function handleRemove(clearData: boolean) {
		if (!app) return;
		const id = app.catalogId;
		confirmingRemove = false;
		appSheet.close();
		void appActions.uninstall(id, clearData);
	}
</script>

{#snippet setupIcon(kind: SetupIcon)}
	<svg
		viewBox="0 0 24 24"
		fill="none"
		stroke="currentColor"
		stroke-width="1.8"
		stroke-linecap="round"
		stroke-linejoin="round"
		aria-hidden="true"
	>
		{#if kind === 'globe'}
			<circle cx="12" cy="12" r="9" />
			<path d="M3 12h18M12 3a14 14 0 0 1 0 18M12 3a14 14 0 0 0 0 18" />
		{:else if kind === 'key'}
			<path
				d={'M21 2l-2 2m-7.61 7.61a5.5 5.5 0 1 1-7.778 7.778 5.5 5.5 0 0 1 ' +
					'7.777-7.777zm0 0L15.5 7.5m0 0l3 3L22 7l-3-3m-3.5 3.5L19 4'}
			/>
		{:else if kind === 'database'}
			<ellipse cx="12" cy="6" rx="7" ry="3" />
			<path d="M5 6v6c0 1.7 3.1 3 7 3s7-1.3 7-3V6M5 12v6c0 1.7 3.1 3 7 3s7-1.3 7-3v-6" />
		{:else if kind === 'folder'}
			<path d="M3 7a2 2 0 0 1 2-2h4l2 2h8a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z" />
		{:else}
			<path d="M9 3v5M15 3v5M7 8h10v3a5 5 0 0 1-10 0zM12 16v5" />
		{/if}
	</svg>
{/snippet}

{#snippet stateIcon(tone: 'ok' | 'warn' | 'neutral')}
	{#if tone === 'ok'}
		<svg
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="1.8"
			stroke-linecap="round"
			stroke-linejoin="round"
			aria-hidden="true"
		>
			<path d="m5 12 4 4 10-10" />
		</svg>
	{:else if tone === 'warn'}
		<svg
			viewBox="0 0 24 24"
			fill="none"
			stroke="currentColor"
			stroke-width="1.8"
			stroke-linecap="round"
			stroke-linejoin="round"
			aria-hidden="true"
		>
			<path d="M12 3 2.5 20h19z" />
			<path d="M12 9v5M12 17h.01" />
		</svg>
	{:else}
		<span class="spinner" aria-hidden="true"></span>
	{/if}
{/snippet}

{#snippet integrationList(label: string, items: IntegrationChip[])}
	<div class="int-group">
		<div class="int-label">{label}</div>
		<div class="int-chips">
			{#each items as item (item.id)}
				{@const hint = chipHint(item.id)}
				<button type="button" class="int-chip" onclick={() => void switchTo(item.id)}>
					<span class="int-ic">
						<AppIcon appName={item.id} displayName={item.displayName} size="sm" transparent />
					</span>
					<span class="int-name">{item.displayName}</span>
					{#if hint}
						<span class="int-hint"><StatusDot tone={hint.tone} size={6} />{hint.label}</span>
					{/if}
				</button>
			{/each}
		</div>
	</div>
{/snippet}

<Sheet open={appId !== null} onclose={() => appSheet.close()} labelledBy="next-app-sheet-title">
	{#if app}
		<div class="app-sheet-body" bind:this={bodyEl}>
			<div class="hero">
				<div class="hero-icon">
					<AppIcon appName={app.catalogId} displayName={displayName} size="lg" />
				</div>
				<h2 id="next-app-sheet-title" tabindex="-1" data-autofocus bind:this={headingEl}>
					{displayName}
				</h2>
				{#if categoryLabel || sizeLabel}
					<div class="meta">
						{#if categoryLabel}<span>{categoryLabel}</span>{/if}
						{#if categoryLabel && sizeLabel}<span>·</span>{/if}
						{#if sizeLabel}<span>{sizeLabel}</span>{/if}
					</div>
				{/if}
				{#if app.description}
					<p class="desc">{app.description}</p>
				{/if}

				{#if lifecycle === 'running'}
					<div class="state-card ok">
						{@render stateIcon('ok')}
						<div><b>Running</b><span>Ready at {address}</span></div>
					</div>
				{:else if lifecycle === 'stopped'}
					<div class="state-card warn">
						{@render stateIcon('warn')}
						<div>
							<b>Stopped</b>
							<span>
								{installed?.derived
									? 'Bloud tries again automatically.'
									: 'Something went wrong on the last restart. Try again to bring it back.'}
							</span>
						</div>
					</div>
				{:else if lifecycle === 'attention'}
					<div class="state-card warn">
						{@render stateIcon('warn')}
						<div>
							<b>Needs attention</b>
							<span>
								{installed?.last_error ||
									(installed?.derived
										? 'Bloud tries again automatically.'
										: 'Something went wrong on the last restart. Try again to bring it back.')}
							</span>
						</div>
					</div>
				{:else if lifecycle === 'installing'}
					<div class="state-card">
						{@render stateIcon('neutral')}
						<div>
							<b>Setting up</b>
							<span>{progressDetail || 'Bloud is creating the containers and wiring sign-in.'}</span>
						</div>
					</div>
				{:else if lifecycle === 'uninstalling'}
					<div class="state-card">
						{@render stateIcon('neutral')}
						<div><b>Removing</b><span>Bloud is removing this app.</span></div>
					</div>
				{/if}
			</div>

			<div class="sec-title">What Bloud sets up</div>
			<div class="setup-list">
				{#each setup as item (item.title)}
					<div class="setup">
						<span class="sicon">{@render setupIcon(item.icon)}</span>
						<div><b>{item.title}</b><span>{item.detail}</span></div>
					</div>
				{/each}
			</div>

			{#if blockers.length > 0 && lifecycle === 'available'}
				<div class="note-box blockers">
					<b>Cannot install yet</b>
					<ul>
						{#each blockers as reason (reason)}
							<li>{reason}</li>
						{/each}
					</ul>
				</div>
			{/if}

			{#if isMcpHelper(app)}
				<div class="note-box">
					MCP helpers have no page of their own. They give an agent tools to reach other apps on this
					instance.
				</div>
			{/if}

			<div class="sec-title">Integrations</div>
			<p class="int-lead">
				Bloud keeps these apps connected, including the keys and addresses they share.
			</p>
			{#if groups.empty}
				<div class="int-empty">No other app uses this yet.</div>
			{:else}
				<div class="int-groups">
					{#if groups.usedBy.length > 0}
						{@render integrationList('Used by', groups.usedBy)}
					{/if}
					{#if groups.worksWith.length > 0}
						{@render integrationList('Works with', groups.worksWith)}
					{/if}
				</div>
			{/if}

			{#if canViewLogs || canOpenTerminal}
				<div class="sec-title">Troubleshooting</div>
				<div class="sheet-tools">
					{#if canViewLogs}
						<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
						<a class="tool-btn" href={logsHref} onclick={() => appSheet.close()}>
							<Icon name="logs" size={16} />View logs
						</a>
					{/if}
					{#if canOpenTerminal}
						<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
						<a class="tool-btn" href={terminalHref} onclick={() => appSheet.close()}>
							<Icon name="terminal" size={16} />Open terminal
						</a>
					{/if}
				</div>
			{/if}
		</div>
	{:else if appId}
		<div class="app-sheet-body" bind:this={bodyEl}>
			<div class="hero">
				<h2 id="next-app-sheet-title" tabindex="-1" data-autofocus bind:this={headingEl}>
					{catalog.loading || metaLoading ? 'Loading app' : 'App not available'}
				</h2>
				<p class="desc">
					{catalog.loading || metaLoading
						? 'Bloud is loading the catalog.'
						: 'This app is not in the catalog.'}
				</p>
			</div>
		</div>
	{:else}
		<h2 id="next-app-sheet-title">App</h2>
	{/if}

	{#snippet footer()}
		{#if appId && app}
			{#if confirmingRemove && installed && admin.current && !installed.derived}
				<div
					class="confirm-box"
					role="group"
					aria-label={`Remove ${displayName}`}
					tabindex="-1"
					bind:this={confirmEl}
				>
					<b>Remove {displayName}?</b>
					<p>Keep your data so you can add it back later, or delete everything this app stored.</p>
					<div class="confirm-buttons">
						<Button variant="ghost" block onclick={() => handleRemove(false)}>
							Remove and keep data
						</Button>
						<Button variant="danger" block onclick={() => handleRemove(true)}>
							Remove and delete data
						</Button>
						<Button variant="soft" block onclick={() => (confirmingRemove = false)}>
							Cancel
						</Button>
					</div>
				</div>
			{:else if lifecycle === 'available'}
				{#if admin.current && !derivedApp}
					<Button variant="accent" block disabled={blocked} onclick={handleInstall}>
						<Icon name="download" size={17} />Install
					</Button>
					<p class="foot-helper">You can remove it later and keep your data.</p>
				{:else}
					<Button variant="soft" block onclick={() => appSheet.close()}>Close</Button>
				{/if}
			{:else if lifecycle === 'installing' || lifecycle === 'uninstalling'}
				<Button variant="soft" block onclick={() => appSheet.close()}>Close</Button>
			{:else if lifecycle === 'stopped' || lifecycle === 'attention'}
				{#if admin.current && !installed?.derived}
					<div class="foot-row">
						<Button variant="accent" onclick={handleInstall}>Try again</Button>
						<button class="linkbtn" type="button" onclick={() => void askRemove()}>
							Remove app
						</button>
					</div>
				{:else}
					<Button variant="soft" block onclick={() => appSheet.close()}>Close</Button>
				{/if}
			{:else if lifecycle === 'running'}
				<div class="foot-row">
					{#if !app.headless && appUrl}
						<!-- eslint-disable-next-line svelte/no-navigation-without-resolve -->
						<a class="action-primary" href={appUrl} onclick={() => appSheet.close()}>Open app</a>
					{/if}
					{#if admin.current && !installed?.derived}
						<button class="linkbtn" type="button" onclick={() => void askRemove()}>
							Remove app
						</button>
					{:else if app.headless || !appUrl}
						<Button variant="soft" block onclick={() => appSheet.close()}>Close</Button>
					{/if}
				</div>
			{/if}
		{/if}
	{/snippet}
</Sheet>

<style>
	.app-sheet-body { font-family: var(--font-sans); color: var(--color-text); }
</style>
