<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import Icon from '$lib/components/Icon.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import type { ServiceEntry } from '$lib/next/advanced';

	interface Props {
		services: ServiceEntry[];
	}

	let { services }: Props = $props();
	let showServices = $state(false);
</script>

<section class="soft-card adv-card">
	<button
		class="svc-toggle"
		type="button"
		aria-expanded={showServices}
		aria-controls="system-services-list"
		onclick={() => (showServices = !showServices)}
	>
		<span class="sic">
			<svg
				class="ic"
				viewBox="0 0 24 24"
				fill="none"
				stroke="currentColor"
				stroke-width="1.8"
				stroke-linecap="round"
				aria-hidden="true"
			>
				<path d="M4 7.5h9.5" />
				<circle cx="16.5" cy="7.5" r="2.3" />
				<path d="M20 16.5h-9.5" />
				<circle cx="7.5" cy="16.5" r="2.3" />
			</svg>
		</span>
		<b>{showServices ? 'Hide system services' : 'Show system services'}</b>
		<span class="chev-wrap"><Icon name="chevron-right" size={18} /></span>
	</button>
	<p class="svc-note">
		These are the plumbing Bloud runs for you: they route each address to the right app and
		handle sign-in. You normally do not need to look at them.
	</p>
	<div class="svc-list" id="system-services-list" hidden={!showServices}>
		{#if services.length === 0}
			<p class="svc-empty">No system services are installed.</p>
		{/if}
		{#each services as service (service.id)}
			<div class="svc-row">
				<div class="sh">
					<b>{service.displayName}</b>
					<span class="stag">{service.kind}</span>
					<span class="pill {service.status.tone}">
						<StatusDot tone={service.status.tone} size={7} />
						{service.status.label}
					</span>
				</div>
				<p>{service.description}</p>
				{#if service.containers.length > 0}
					<div class="chipset">
						{#each service.containers as container (container.id)}
							<span class="gchip">
								<StatusDot tone={container.status.tone} size={6} />
								{container.label}
								<span class="visually-hidden">: {container.status.label}</span>
							</span>
						{/each}
					</div>
				{/if}
			</div>
		{/each}
	</div>
</section>

<style>
	.soft-card {
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 24px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.adv-card {
		padding: 15px 17px;
		margin-top: 14px;
	}

	.svc-toggle {
		display: flex;
		align-items: center;
		gap: 10px;
		width: 100%;
		min-height: 44px;
		padding: 0;
		border: 0;
		background: none;
		color: var(--color-text);
		text-align: left;
		cursor: pointer;
	}

	.svc-toggle .sic {
		display: grid;
		place-items: center;
		width: 34px;
		height: 34px;
		border-radius: 11px;
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
		flex: none;
	}

	.svc-toggle .ic {
		width: 18px;
		height: 18px;
	}

	.svc-toggle b {
		font-size: 14px;
		font-weight: 600;
	}

	.chev-wrap {
		display: inline-flex;
		margin-left: auto;
		color: var(--color-text-muted);
		transition: transform 0.2s;
	}

	.svc-toggle[aria-expanded='true'] .chev-wrap {
		transform: rotate(90deg);
	}

	.svc-note {
		margin: 4px 0 0 44px;
		font-size: 12px;
		line-height: 1.5;
		color: var(--color-text-secondary);
	}

	.svc-list {
		display: flex;
		flex-direction: column;
		gap: 8px;
		margin-top: 12px;
	}

	.svc-list[hidden] {
		display: none;
	}

	.svc-empty {
		margin: 0;
		font-size: 12px;
		color: var(--color-text-secondary);
	}

	.svc-row {
		padding: 11px 13px;
		border-radius: 16px;
		background: var(--color-bg);
		border: 1px solid var(--color-border);
	}

	.svc-row .sh {
		display: flex;
		align-items: center;
		gap: 7px;
		flex-wrap: wrap;
	}

	.svc-row .sh b {
		font-size: 13.5px;
		font-weight: 600;
	}

	.svc-row .sh .pill {
		margin-left: auto;
		height: 26px;
		padding: 0 9px;
		font-size: 11.5px;
	}

	.svc-row p {
		margin: 3px 0 0;
		font-size: 12px;
		color: var(--color-text-secondary);
	}

	.pill {
		display: inline-flex;
		align-items: center;
		gap: 6px;
		border-radius: 999px;
		font-weight: 600;
		white-space: nowrap;
		flex: none;
	}

	.pill.ok {
		background: var(--color-success-bg);
		color: var(--color-success);
	}

	.pill.warn {
		background: var(--color-warning-bg);
		color: var(--color-warning);
	}

	.pill.bad {
		background: var(--color-error-bg);
		color: var(--color-error);
	}

	.pill.neutral {
		background: var(--color-bg-subtle);
		color: var(--color-text-secondary);
	}

	.stag {
		padding: 2px 6px;
		border-radius: 6px;
		background: var(--color-bg-subtle);
		font-size: 10px;
		font-weight: 700;
		letter-spacing: 0.07em;
		text-transform: uppercase;
		color: var(--color-text-muted);
	}

	.chipset {
		display: flex;
		flex-wrap: wrap;
		gap: 5px;
		margin-top: 8px;
	}

	.gchip {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		padding: 3px 8px;
		border-radius: 8px;
		background: var(--color-bg-subtle);
		border: 1px solid var(--color-border);
		font-size: 11.5px;
		font-weight: 500;
		color: var(--color-text-secondary);
	}
</style>
