<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AddressSettingsSection from '$lib/components/AddressSettingsSection.svelte';
	import NextGeneralSettings from '$lib/components/NextGeneralSettings.svelte';
	import TimezoneSettingsSection from '$lib/components/TimezoneSettingsSection.svelte';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';

	const next = $derived(screenUiMode('settings', uiMode.current) === 'next');
</script>

<svelte:head>
	<title>General · Settings · Bloud</title>
</svelte:head>

{#if next}
	<NextGeneralSettings />
{:else}
	<div class="general-sections">
		<AddressSettingsSection />
		<TimezoneSettingsSection />
	</div>
{/if}

<style>
	/* The page layout owns the measure, so only the gap between the two forms
	   belongs here. */
	.general-sections {
		display: flex;
		flex-direction: column;
		gap: var(--space-2xl);
	}
</style>
