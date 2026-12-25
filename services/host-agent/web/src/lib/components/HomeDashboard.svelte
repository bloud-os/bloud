<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import AppIcon from './AppIcon.svelte';
	import Button from './Button.svelte';
	import ErrorState from './ErrorState.svelte';
	import Icon from './Icon.svelte';
	import LoadingGrid from './LoadingGrid.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import '$lib/styles/next-home.css';
	import {
		gridApps,
		graphView,
		homeLoading,
		isLaunchable,
		select,
		startGraphPoll,
		startWidgetPoll,
		storageView,
		stopGraphPoll,
		systemStatsView,
		usePublicUrl
	} from '$lib/store';
	import type { App, Launcher } from '$lib/types';
	import { getAppUrl } from '$lib/utils/appUrl';
	import {
		clampPercent,
		formatActivity,
		formatBytes,
		formatGreeting,
		formatRelativeTime,
		formatUptime
	} from '$lib/utils/format';
	import { needsAttention } from '$lib/utils/statusColor';

	interface Props {
		onAppClick?: (app: App) => void;
		onAppContextMenu?: (event: MouseEvent, app: App) => void;
		onLauncherContextMenu?: (event: MouseEvent, itemId: string) => void;
	}

	let { onAppClick, onAppContextMenu, onLauncherContextMenu }: Props = $props();

	const installed = select(gridApps);
	const launchers = select((s) => s.launchers.items);
	const loading = select(homeLoading);
	const readError = select((s) => s.apps.error);
	const user = select((s) => s.session.user);
	const system = select(systemStatsView);
	const storage = select(storageView);
	const graph = select(graphView);
	const progressActivity = select((s) => s.progress.activity);
	const publicUrl = usePublicUrl();

	let mounted = $state(false);
	let hour = $state(0);
	let copied = $state(false);

	onMount(() => {
		mounted = true;
		hour = new Date().getHours();
		const stopStatus = startWidgetPoll('status');
		const stopStorage = startWidgetPoll('storage');
		startGraphPoll();
		return () => {
			stopStatus();
			stopStorage();
			stopGraphPoll();
		};
	});

	let apps = $derived(installed.current);
	let launcherItems = $derived(launchers.current);
	let attentionApps = $derived(apps.filter((app) => needsAttention(app.status)));
	let greeting = $derived(formatGreeting(hour, user.current?.username));
	let address = $derived(publicUrl.confirmed ?? '');
	let stats = $derived(system.current.value);
	let storageStats = $derived(storage.current.value);
	let orchestrator = $derived(graph.current.graph.payload?.orchestrator);

	let health = $derived.by(() => {
		const count = attentionApps.length;
		if (count === 0) return { tone: 'ok' as const, label: 'All systems healthy' };
		return {
			tone: 'warn' as const,
			label: count === 1 ? '1 app needs attention' : `${count} apps need attention`
		};
	});

	let serverPill = $derived.by(() => {
		if (orchestrator?.loopStopped) return { tone: 'warn' as const, label: 'Stopped' };
		if (system.current.phase === 'error' || system.current.phase === 'stale') {
			return { tone: 'warn' as const, label: 'Metrics unavailable' };
		}
		if (stats) return { tone: 'ok' as const, label: 'Running' };
		return { tone: 'neutral' as const, label: 'Checking' };
	});

	let uptimeText = $derived.by(() => {
		if (stats) return formatUptime(stats.uptime);
		if (system.current.phase === 'error' || system.current.phase === 'stale') return 'Unavailable';
		return 'Reading…';
	});

	let lastCheckText = $derived.by(() => {
		const at = orchestrator?.lastConverged;
		if (at) return formatRelativeTime(at, Date.now());
		if (graph.current.graph.error && !graph.current.graph.payload) return 'Unavailable';
		if (graph.current.graph.loaded) return 'Never';
		return 'Reading…';
	});

	let appsStorageUsed = $derived.by(() => {
		if (!storageStats) return null;
		if (storageStats.stores && storageStats.stores.length > 0) {
			return storageStats.stores.reduce((sum, store) => sum + store.used, 0);
		}
		return storageStats.used;
	});

	let storagePercent = $derived(
		storageStats && appsStorageUsed !== null && storageStats.total > 0
			? clampPercent((appsStorageUsed / storageStats.total) * 100)
			: 0
	);

	let storageMeta = $derived.by(() => {
		if (!storageStats || appsStorageUsed === null) {
			if (storage.current.phase === 'error' || storage.current.phase === 'stale') {
				return 'Unavailable';
			}
			return 'Reading…';
		}
		return `${formatBytes(appsStorageUsed)} of ${formatBytes(storageStats.total)}`;
	});

	let activityEntries = $derived.by(() => {
		const useful = (entry: { event: string }) =>
			entry.event !== 'converge_step' && entry.event !== 'drain_complete';
		const fromGraph = (orchestrator?.recentActivity ?? []).filter(useful);
		if (fromGraph.length > 0) return fromGraph.slice(0, 5);
		return [...progressActivity.current].reverse().filter(useful).slice(0, 5);
	});

	function openCatalog() {
		void goto(resolve('/catalog'));
	}

	async function copyAddress() {
		if (!address) return;
		try {
			await navigator.clipboard.writeText(address);
			copied = true;
		} catch {
			// Clipboard unavailable; the address stays on screen to select by hand.
		}
	}

	function statusWord(status: string): string {
		if (!status) return 'Running';
		return status.charAt(0).toUpperCase() + status.slice(1);
	}

	function tileTone(app: App): 'ok' | 'warn' | 'neutral' {
		if (needsAttention(app.status)) return 'warn';
		if (app.status === 'running') return 'ok';
		return 'neutral';
	}

	function activityTone(entry: { event: string; detail: string }): 'ok' | 'warn' {
		const text = `${entry.event} ${entry.detail}`.toLowerCase();
		return /fail|error|watch|stop/.test(text) ? 'warn' : 'ok';
	}

	function attentionMessage(app: App): string {
		if (app.status === 'stopped') {
			return 'It stopped. Open the logs to see what happened, or try again from the app.';
		}
		return 'Something went wrong. Open the logs to see what happened, or try again from the app.';
	}

	function launcherHref(launcher: Launcher) {
		return launcher.url || undefined;
	}
</script>

<div class="home-page">
	{#if !mounted || loading.current}
		<LoadingGrid />
	{:else if readError.current}
		<ErrorState message={readError.current} />
	{:else}
		<header class="home-head">
			<div>
				<div class="eyebrow">Your home server</div>
				<h1>{greeting}</h1>
				<div class="home-meta">
					<span class="pill {health.tone}">
						<StatusDot tone={health.tone === 'warn' ? 'warn' : 'ok'} size={7} />
						{health.label}
					</span>
					{#if address}
						<span class="addr-pill">
							<span class="addr-text">{address}</span>
							<button
								class="copy"
								type="button"
								aria-label={copied ? 'Copied' : 'Copy address'}
								title={copied ? 'Copied' : 'Copy address'}
								onclick={() => void copyAddress()}
							>
								<Icon name={copied ? 'check-circle' : 'copy'} size={16} />
							</button>
						</span>
					{/if}
				</div>
			</div>
			<Button variant="primary" onclick={openCatalog}>
				<Icon name="plus" size={17} />
				Add app
			</Button>
		</header>

		{#if copied}
			<span class="visually-hidden" role="status">Public address copied to the clipboard.</span>
		{/if}

		{#each attentionApps as app (app.catalog_id)}
			<div class="attention">
				<Icon name="warning" size={16} />
				<div class="atext">
					<b>{app.display_name} needs a hand</b>
					<span>{attentionMessage(app)}</span>
				</div>
				<Button variant="ghost" size="sm" onclick={() => onAppClick?.(app)}>Take a look</Button>
			</div>
		{/each}

		<section class="surface launcher" aria-label="Your apps">
			<div class="launcher-head">
				<h2>Your apps</h2>
				<span class="sub">{apps.length} installed</span>
			</div>
			<div class="app-grid">
				{#each apps as app (app.catalog_id)}
					{@const attention = needsAttention(app.status)}
					{@const launchable = !attention && isLaunchable(app)}
					{#if launchable}
						<!-- eslint-disable svelte/no-navigation-without-resolve -->
						<a
							class="app-tile"
							class:attention
							href={getAppUrl(app.catalog_id)}
							target="_blank"
							rel="noopener noreferrer"
							aria-label="{app.display_name}: {statusWord(app.status)}"
							title="{app.display_name}: {statusWord(app.status)}"
							oncontextmenu={(event) => onAppContextMenu?.(event, app)}
						>
							{@render appTile(app)}
						</a>
						<!-- eslint-enable svelte/no-navigation-without-resolve -->
					{:else}
						<button
							class="app-tile"
							class:attention
							type="button"
							aria-label="{app.display_name}: {statusWord(app.status)}"
							title="{app.display_name}: {statusWord(app.status)}"
							onclick={() => onAppClick?.(app)}
							oncontextmenu={(event) => onAppContextMenu?.(event, app)}
						>
							{@render appTile(app)}
						</button>
					{/if}
				{/each}

				{#each launcherItems as launcher (launcher.id)}
					<!-- eslint-disable svelte/no-navigation-without-resolve -->
					<a
						class="app-tile"
						href={launcherHref(launcher)}
						target="_blank"
						rel="noopener noreferrer"
						aria-label={launcher.name}
						title={launcher.name}
						oncontextmenu={(event) => onLauncherContextMenu?.(event, launcher.id)}
					>
						<span class="ticon">
							{#if launcher.app}
								<AppIcon appName={launcher.app} displayName={launcher.name} size="lg" />
							{:else if launcher.icon}
								<img src={launcher.icon} alt="" class="tile-img" />
							{:else}
								<span class="tile-glyph" aria-hidden="true">↗</span>
							{/if}
						</span>
						<span class="tname">{launcher.name}</span>
					</a>
					<!-- eslint-enable svelte/no-navigation-without-resolve -->
				{/each}

				<!-- eslint-disable svelte/no-navigation-without-resolve -->
				<a class="app-tile add" href={resolve('/catalog')} title="Add an app">
					<span class="ticon"><Icon name="plus" size={21} /></span>
					<span class="tname">Add app</span>
				</a>
				<!-- eslint-enable svelte/no-navigation-without-resolve -->
			</div>
		</section>

		<div class="home-lower">
			<section class="surface home-card server-card">
				<div class="card-head">
					<h3>Server</h3>
					<span class="pill {serverPill.tone}">
						<StatusDot
							tone={serverPill.tone === 'warn' ? 'warn' : serverPill.tone === 'ok' ? 'ok' : 'neutral'}
							size={7}
						/>
						{serverPill.label}
					</span>
				</div>
				<div class="stat-grid">
					<div class="stat"><b>{apps.length}</b><span>Apps installed</span></div>
					<div class="stat"><b>{uptimeText}</b><span>Uptime</span></div>
					<div class="stat"><b>{lastCheckText}</b><span>Last check</span></div>
				</div>
				<div class="storage">
					<div class="storage-meta">
						<span>Storage for apps</span>
						<span>{storageMeta}</span>
					</div>
					<div
						class="bar"
						role="meter"
						aria-label="Storage for apps"
						aria-valuenow={Math.round(storagePercent)}
						aria-valuemin="0"
						aria-valuemax="100"
					>
						<i style="width: {storagePercent}%"></i>
					</div>
				</div>
				<div class="server-foot">
					<StatusDot tone="ok" size={7} />Bloud checks the stack every minute.
				</div>
			</section>

			<section class="surface home-card activity-card">
				<div class="card-head activity-head">
					<h3>Activity</h3>
					<span class="sub">What changed recently</span>
				</div>
				{#if activityEntries.length > 0}
					<div class="act-list">
						{#each activityEntries as entry, i (`${entry.time}-${entry.event}-${i}`)}
							<div class="act-item">
								<span class="act-dot"><StatusDot tone={activityTone(entry)} size={7} /></span>
								<span class="act-text">{formatActivity(entry.event, entry.detail)}</span>
								<span class="act-time">{formatRelativeTime(entry.time, Date.now())}</span>
							</div>
						{/each}
					</div>
				{:else}
					<p class="act-empty">No activity yet.</p>
				{/if}
			</section>

			<section class="surface home-card new-here">
				<div class="eyebrow">Get started</div>
				<h3>New here?</h3>
				<p>
					Add something new to your home server. Bloud sets up the web address, sign-in,
					and storage for each app.
				</p>
				<Button variant="soft" size="sm" onclick={openCatalog}>
					Browse catalog
					<Icon name="chevron-right" size={15} />
				</Button>
			</section>
		</div>
	{/if}
</div>

{#snippet appTile(app: App)}
	<span class="ticon">
		<AppIcon appName={app.catalog_id} displayName={app.display_name} size="lg" />
		<span class="tdot">
			<StatusDot tone={tileTone(app)} size={9} />
		</span>
	</span>
	<span class="tname">{app.display_name}</span>
{/snippet}
