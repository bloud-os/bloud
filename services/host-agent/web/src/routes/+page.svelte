<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The dashboard is a component because two routes render it: the home route,
	// and `/catalog`, which shows the same dashboard with the catalog modal over
	// it. The view owns the grid and the tile menus; the route owns the title.
	// The Home screen switches to the next look through the shared UI mode.
	import HomeView from '$lib/components/HomeView.svelte';
	import NextHome from '$lib/components/NextHome.svelte';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';

	const screenMode = $derived(screenUiMode('home', uiMode.current));
</script>

<svelte:head>
	<title>Home · Bloud</title>
</svelte:head>

{#if screenMode === 'next'}
	<NextHome />
{:else}
	<HomeView />
{/if}
