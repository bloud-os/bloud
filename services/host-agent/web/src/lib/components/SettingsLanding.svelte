<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { resolve } from '$app/paths';
	import type { Pathname } from '$app/types';
	import { useAIPool, usePublicUrl, useTimezone, useUsers } from '$lib/store';
	import {
		accountsSummary,
		aiEndpointsSummary,
		hostAddressSummary,
		timeZoneSummary
	} from '$lib/utils/settingsSummary';
	import Icon from './Icon.svelte';

	const url = usePublicUrl();
	const zone = useTimezone();
	const users = useUsers();
	const ai = useAIPool({ refreshModels: false });

	interface SettingsRow {
		href: Pathname;
		icon: string;
		title: string;
		summary: string;
	}

	interface SettingsGroup {
		title: string;
		rows: SettingsRow[];
	}

	const groups = $derived<SettingsGroup[]>([
		{
			title: 'General',
			rows: [
				{
					href: '/settings/general',
					icon: 'globe',
					title: 'Host address',
					summary: hostAddressSummary(url.confirmed)
				},
				{
					href: '/settings/general',
					icon: 'clock',
					title: 'Time zone',
					summary: timeZoneSummary(zone.localZone, zone.confirmed)
				}
			]
		},
		{
			title: 'Users',
			rows: [
				{
					href: '/settings/users',
					icon: 'user-plus',
					title: 'Accounts',
					summary: accountsSummary(users.list)
				}
			]
		},
		{
			title: 'AI',
			rows: [
				{
					href: '/settings/ai',
					icon: 'sun',
					title: 'AI endpoints',
					summary: aiEndpointsSummary(ai.endpoints)
				}
			]
		},
		{
			title: 'Advanced',
			rows: [
				{
					href: '/advanced',
					icon: 'code',
					title: 'Advanced',
					summary: 'Addresses, app status, and system services'
				}
			]
		}
	]);
</script>

<header class="page-head">
	<div>
		<div class="eyebrow">Settings</div>
		<h1>Settings</h1>
		<p>Your address, people, AI models, and advanced tools.</p>
	</div>
</header>

<div class="settings-groups">
	{#each groups as group (group.title)}
		<section class="sgroup" aria-labelledby="settings-group-{group.title.toLowerCase()}">
			<h2 id="settings-group-{group.title.toLowerCase()}">{group.title}</h2>
			<div class="slist">
				{#each group.rows as row (row.title)}
					<a class="srow" href={resolve(row.href)}>
						<span class="ricon"><Icon name={row.icon} size={18} /></span>
						<span class="rtxt">
							<b>{row.title}</b>
							<span>{row.summary}</span>
						</span>
						<span class="chev"><Icon name="chevron-right" size={17} /></span>
					</a>
				{/each}
			</div>
		</section>
	{/each}
</div>

<style>
	.page-head {
		margin-bottom: 16px;
	}

	.eyebrow {
		margin-bottom: 4px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.02em;
		color: var(--color-text-muted);
	}

	.page-head h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.82rem;
		font-weight: 500;
		line-height: 1.12;
		letter-spacing: -0.02em;
	}

	.page-head p {
		margin: 4px 0 0;
		font-family: var(--font-sans);
		font-size: 0.8rem;
		color: var(--color-text-secondary);
	}

	.sgroup {
		margin-bottom: 20px;
	}

	.sgroup > h2 {
		margin: 0 0 6px 6px;
		font-family: var(--font-sans);
		font-size: 0.74rem;
		font-weight: 600;
		color: var(--color-text-muted);
	}

	.slist {
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 22px;
		overflow: hidden;
		box-shadow: var(--shadow-sm), var(--shadow-md);
	}

	.srow {
		display: flex;
		align-items: center;
		gap: 12px;
		min-height: 60px;
		padding: 9px 16px;
		font-family: var(--font-sans);
		color: var(--color-text);
		text-decoration: none;
	}

	.srow + .srow {
		border-top: 1px solid var(--color-border);
	}

	.srow:hover {
		background: var(--color-bg-subtle);
	}

	/* The list clips its corners, so the focus ring is drawn inside the row. */
	.srow:focus-visible {
		outline-offset: -2px;
	}

	.ricon {
		display: grid;
		place-items: center;
		flex: none;
		width: 36px;
		height: 36px;
		border-radius: 12px;
		background: var(--color-accent-softer);
		color: var(--color-accent-solid);
	}

	.rtxt {
		flex: 1;
		min-width: 0;
	}

	.rtxt b {
		display: block;
		font-size: 0.82rem;
		font-weight: 600;
		letter-spacing: -0.005em;
	}

	.rtxt span {
		display: block;
		margin-top: 1px;
		font-size: 0.74rem;
		color: var(--color-text-muted);
	}

	.chev {
		display: flex;
		flex: none;
		color: var(--color-text-muted);
	}

	@media (max-width: 900px) {
		.page-head h1 {
			font-size: 1.53rem;
		}

		.srow {
			padding: 9px 13px;
		}
	}
</style>
