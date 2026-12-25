<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AddressSettingsSection from '$lib/components/AddressSettingsSection.svelte';
	import TimezoneSettingsSection from '$lib/components/TimezoneSettingsSection.svelte';
</script>

<svelte:head>
	<title>General · Settings · Bloud</title>
</svelte:head>

<div class="general-sections">
	<AddressSettingsSection />
	<TimezoneSettingsSection />
</div>

<style>
	/* The page layout owns the measure, so only the gap between the two forms
	   belongs here. */
	.general-sections {
		display: flex;
		flex-direction: column;
		gap: var(--space-2xl);
	}
</style>
