<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import type { RouteId } from '$app/types';
	import { isAdmin, select } from '$lib/store';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();

	const admin = select(isAdmin);

	// The gate reads the session slice rather than a mount-time snapshot, so a
	// role that arrives after this layout mounted cannot leave a non-admin
	// looking at an admin form. `ready` stays false for a non-admin, so no tab
	// fires an admin-only request on a page that is already redirecting away.
	const ready = $derived(admin.current);

	$effect(() => {
		if (!admin.current) void goto(resolve('/'));
	});

	interface Tab {
		href: RouteId;
		label: string;
	}

	// One tab per settings subpage. The order is the order a person is likely to
	// need them in: set the address and the clock once at the start, then the AI
	// endpoints an app asks for, then the accounts.
	const TABS: Tab[] = [
		{ href: '/settings', label: 'General' },
		{ href: '/settings/users', label: 'Users' },
		{ href: '/settings/ai', label: 'AI' }
	];

	const currentPath = $derived(page.url.pathname);
</script>

<div class="page">
	<!-- The header rule is the tab bar's rule. Two hairlines one under the other
	     read as a gap nobody filled in, so the header drops its own border and the
	     active tab sits on the line the nav carries. -->
	<header class="page-header flush">
		<div class="header-content">
			<h1>Settings</h1>
			<p class="subtitle">Configure your Bloud instance</p>
		</div>
	</header>

	<nav class="settings-tabs" aria-label="Settings sections">
		<ul>
			{#each TABS as tab (tab.href)}
				<li>
					<a
						href={resolve(tab.href)}
						class:active={currentPath === tab.href}
						aria-current={currentPath === tab.href ? 'page' : undefined}
					>
						{tab.label}
					</a>
				</li>
			{/each}
		</ul>
	</nav>

	{#if ready}
		{@render children()}
	{/if}
</div>

<style>
	/* The header keeps the shared `.page-header` spacing but not its border. */
	.page-header.flush {
		border-bottom: 0;
		margin-bottom: 0;
	}

	/* Links that navigate, not ARIA tabs. Each destination is a route, so the
	   back button and a pasted URL work, and `aria-current` says which one the
	   page is on. A `role="tablist"` would promise arrow-key traversal and a
	   single tab stop, and then have to deliver both. The sidebar marks its
	   current row the same way. */
	.settings-tabs {
		margin: 0 0 var(--space-xl) 0;
		border-bottom: 1px solid var(--color-border);
	}

	.settings-tabs ul {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-xs);
		margin: 0;
		padding: 0;
		list-style: none;
	}

	.settings-tabs a {
		display: flex;
		align-items: center;
		/* The underline is the nav's own rule, so the link has to overlap it. */
		margin-bottom: -1px;
		padding: var(--space-sm) var(--space-md);
		min-height: var(--tap-target-min);
		font-size: 0.9375rem;
		color: var(--color-text-secondary);
		text-decoration: none;
		white-space: nowrap;
		border-bottom: 2px solid transparent;
	}

	/* No scroll container here on purpose. `overflow-x: auto` would clip the
	   focus ring on the first tab, because an outline drawn with a positive
	   offset falls outside the box and a scroll container clips at the box. */

	.settings-tabs a:hover {
		color: var(--color-text);
	}

	/* The same marker the sidebar uses for its current row: the accent, and the
	   weight, and nothing else. */
	.settings-tabs a.active {
		color: var(--color-text);
		font-weight: 600;
		border-bottom-color: var(--color-accent);
	}
</style>
