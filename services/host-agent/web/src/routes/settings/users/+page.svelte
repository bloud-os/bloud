<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import NextUsersSettings from '$lib/components/NextUsersSettings.svelte';
	import UsersSettingsSection from '$lib/components/UsersSettingsSection.svelte';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';

	const next = $derived(screenUiMode('settings', uiMode.current) === 'next');
</script>

<svelte:head>
	<title>Users · Settings · Bloud</title>
</svelte:head>

{#if next}
	<NextUsersSettings />
{:else}
	<UsersSettingsSection />
{/if}
