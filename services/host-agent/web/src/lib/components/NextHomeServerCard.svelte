<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { StorageStats, systemStatusResponse } from '$lib/clients/generated/types';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import { clampPercent } from '$lib/utils/format';
	import {
		formatRelativeTime,
		formatUptime,
		serverBadge,
		storageLabel
	} from '$lib/utils/homeDashboard';

	interface Props {
		appCount: number;
		health: { phase: string; status?: string };
		status: systemStatusResponse | null;
		storage: StorageStats | null;
	}

	let { appCount, health, status, storage }: Props = $props();

	let server = $derived(serverBadge(health));
	let uptime = $derived(status ? formatUptime(status.uptime) : '…');
	let lastCheck = $derived(status ? formatRelativeTime(status.lastCheck, Date.now()) : '…');
	let storageText = $derived(storage ? storageLabel(storage) : 'Reading…');
	let storagePercent = $derived(storage ? clampPercent(storage.percentage) : 0);
</script>

<section class="card home-card" aria-label="Server">
	<div class="ac-head">
		<h3>Server</h3>
		<span class="pill {server.tone}">
			<StatusDot tone={server.tone} size={7} />
			{server.label}
		</span>
	</div>
	<div class="stat-grid">
		<div class="stat">
			<b>{appCount}</b>
			<span>Apps installed</span>
		</div>
		<div class="stat">
			<b>{uptime}</b>
			<span>Uptime</span>
		</div>
		<div class="stat">
			<b>{lastCheck}</b>
			<span>Last check</span>
		</div>
	</div>
	<div class="storage">
		<div class="storage-meta">
			<span>Storage for apps</span>
			<span>{storageText}</span>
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
		<StatusDot tone={server.tone} size={7} />
		Bloud checks the stack every minute.
	</div>
</section>

<style>
	.card {
		max-width: 100%;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.home-card {
		padding: 15px 17px;
	}

	.home-card h3 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 20px;
		font-weight: 500;
		letter-spacing: -0.012em;
	}

	.ac-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		margin-bottom: 10px;
	}

	.pill {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		height: 30px;
		padding: 0 11px;
		border-radius: 999px;
		font-family: var(--font-sans);
		font-size: 12.5px;
		font-weight: 600;
		white-space: nowrap;
	}

	.pill.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.pill.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	.pill.neutral {
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.stat-grid {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 8px;
	}

	.stat {
		padding: 9px 10px;
		border-radius: 12px;
		background: var(--color-bg-subtle);
	}

	.stat b {
		display: block;
		font-family: var(--font-sans);
		font-size: 15px;
		font-weight: 600;
		letter-spacing: -0.01em;
		line-height: 1.25;
		font-variant-numeric: tabular-nums;
	}

	.stat span {
		display: block;
		margin-top: 1px;
		font-family: var(--font-sans);
		font-size: 11.5px;
		color: var(--color-text-secondary);
	}

	.storage {
		margin-top: 12px;
	}

	.storage-meta {
		display: flex;
		justify-content: space-between;
		gap: 8px;
		margin-bottom: 6px;
		font-family: var(--font-sans);
		font-size: 12px;
		color: var(--color-text-secondary);
	}

	.bar {
		height: 7px;
		border-radius: 99px;
		background: var(--color-border-subtle);
		overflow: hidden;
	}

	.bar > i {
		display: block;
		height: 100%;
		border-radius: 99px;
		background: var(--color-text);
	}

	.server-foot {
		display: flex;
		align-items: center;
		gap: 6px;
		margin-top: 10px;
		font-family: var(--font-sans);
		font-size: 11.5px;
		color: var(--color-text-muted);
	}
</style>
