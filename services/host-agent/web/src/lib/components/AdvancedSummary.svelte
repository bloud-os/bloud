<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Icon from '$lib/components/Icon.svelte';
	import Skeleton from '$lib/components/Skeleton.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import type { HealthSummary } from '$lib/next/advanced';

	interface Props {
		addressText: string;
		addressLoading: boolean;
		appHealth: HealthSummary;
		serviceHealth: HealthSummary;
		lastCheck: string;
	}

	let { addressText, addressLoading, appHealth, serviceHealth, lastCheck }: Props = $props();
	let copied = $state(false);

	async function copyAddress() {
		if (!addressText) return;
		try {
			await navigator.clipboard.writeText(addressText);
			copied = true;
		} catch {
			// Clipboard unavailable; the address stays on screen to select by hand.
		}
	}
</script>

<div class="adv-top">
	<section class="soft-card adv-card">
		<div class="ac-head compact">
			<h2>Your address</h2>
		</div>
		<div class="addr-line">
			{#if addressText}
				<span class="addr-pill">
					<span class="addr-text">{addressText}</span>
					<button
						class="copy"
						type="button"
						aria-label={copied ? 'Address copied' : 'Copy address'}
						title={copied ? 'Copied' : 'Copy address'}
						onclick={copyAddress}
					>
						<Icon name={copied ? 'check-circle' : 'copy'} size={16} />
					</button>
				</span>
			{:else if addressLoading}
				<span class="addr-pill placeholder" aria-hidden="true">
					<Skeleton width="170px" height="16px" />
				</span>
				<span class="visually-hidden">Loading public address</span>
			{:else}
				<span class="addr-pill unavailable">Address unavailable</span>
			{/if}
		</div>
		<div class="field">
			<span class="field-label">Also reachable</span>
			<div class="chips-read">
				<span class="read-chip">localhost</span>
				<span class="read-chip">bloud.local</span>
			</div>
		</div>
		<p class="helper">
			Bloud routes every app from this address and keeps the built-in local names reachable.
		</p>
	</section>

	<section class="soft-card adv-card">
		<div class="ac-head compact">
			<h2>Health</h2>
			<span class="sub">Checked every minute</span>
		</div>
		<div class="health-list">
			<div class="health-row">
				<StatusDot tone={appHealth.tone} />
				<span><b>{appHealth.summary}</b><span class="muted">{appHealth.note}</span></span>
			</div>
			<div class="health-row">
				<StatusDot tone={serviceHealth.tone} />
				<span><b>{serviceHealth.summary}</b></span>
			</div>
			<div class="health-row">
				<StatusDot tone="neutral" />
				<span><b>{lastCheck}</b></span>
			</div>
		</div>
	</section>
</div>

<style>
	.adv-top {
		display: grid;
		grid-template-columns: 1fr 1fr;
		gap: 14px;
		margin-bottom: 14px;
	}

	.soft-card {
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.adv-card {
		padding: 15px 17px;
	}

	.adv-card + .adv-card {
		margin-top: 14px;
	}

	.adv-top .adv-card + .adv-card {
		margin-top: 0;
	}

	.adv-card h2 {
		margin: 0;
		font-family: var(--font-serif);
		font-weight: 500;
		font-size: 20px;
		letter-spacing: -0.012em;
	}

	.ac-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 10px;
		margin-bottom: 10px;
	}

	.ac-head.compact {
		margin-bottom: 2px;
	}

	.ac-head .sub {
		font-size: 12px;
		color: var(--color-text-muted);
	}

	.addr-line {
		display: flex;
		align-items: center;
		gap: 8px;
		flex-wrap: wrap;
		margin: 8px 0 2px;
	}

	.addr-pill {
		display: inline-flex;
		align-items: center;
		gap: 2px;
		height: 44px;
		max-width: 100%;
		padding: 0 3px 0 13px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 999px;
		font-size: 13px;
		font-weight: 500;
		letter-spacing: -0.005em;
		color: var(--color-text);
	}

	.addr-pill.placeholder,
	.addr-pill.unavailable {
		padding: 0 13px;
	}

	.addr-pill.unavailable {
		color: var(--color-text-muted);
	}

	.addr-text {
		min-width: 0;
		overflow-wrap: anywhere;
	}

	.addr-pill .copy {
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		min-width: 0;
		min-height: 0;
		padding: 0;
		border: 0;
		border-radius: 50%;
		background: transparent;
		color: var(--color-text-secondary);
		flex: none;
		cursor: pointer;
	}

	.addr-pill .copy:hover {
		background: var(--color-bg-subtle);
		color: var(--color-text);
	}

	.field {
		margin-top: 8px;
	}

	.field-label {
		display: block;
		margin-bottom: 5px;
		font-size: 12px;
		font-weight: 600;
		color: var(--color-text-secondary);
	}

	.chips-read {
		display: flex;
		gap: 6px;
		flex-wrap: wrap;
	}

	.read-chip {
		padding: 5px 11px;
		border-radius: 999px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		font-size: 12px;
		color: var(--color-text-secondary);
	}

	.helper {
		margin: 7px 0 0;
		font-size: 12px;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.health-list {
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin-top: 9px;
	}

	.health-row {
		display: flex;
		align-items: flex-start;
		gap: 8px;
		font-size: 12.5px;
		line-height: 1.4;
		color: var(--color-text-secondary);
	}

	.health-row :global(.dot) {
		margin-top: 4px;
	}

	.health-row b {
		font-weight: 600;
		color: var(--color-text);
	}

	.muted {
		color: var(--color-text-muted);
	}

	@media (max-width: 1020px) {
		.adv-top {
			grid-template-columns: 1fr;
		}
	}

	@media (max-width: 900px) {
		.addr-pill {
			height: 44px;
			padding: 0 0 0 14px;
		}

		.addr-pill .copy {
			width: 44px;
			height: 44px;
		}
	}
</style>
