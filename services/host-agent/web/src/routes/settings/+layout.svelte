<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import type { Snippet } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { resolve } from '$app/paths';
	import Icon from '$lib/components/Icon.svelte';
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

	const currentPath = $derived(page.url.pathname);
	const subpage = $derived(currentPath !== '/settings');
</script>

<div class="next-settings">
	<div class="settings-column">
		{#if subpage}
			<a class="backlink" href={resolve('/settings')}>
				<Icon name="chevron-left" size={15} />
				Settings
			</a>
		{/if}

		{#if ready}
			{@render children()}
		{/if}
	</div>
</div>

<style>
	.next-settings {
		width: 100%;
		max-width: 1120px;
		margin: 0 auto;
		padding: 22px 24px 64px;
	}

	.settings-column {
		max-width: 760px;
		margin: 0 auto;
	}

	.backlink {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		min-height: 32px;
		margin-bottom: 8px;
		font-family: var(--font-sans);
		font-size: 0.74rem;
		font-weight: 500;
		color: var(--color-text-muted);
		text-decoration: none;
	}

	.backlink:hover {
		color: var(--color-text);
	}

	@media (max-width: 900px) {
		.next-settings {
			padding: 16px 14px 16px;
		}

		.backlink {
			min-height: 44px;
		}
	}
</style>
