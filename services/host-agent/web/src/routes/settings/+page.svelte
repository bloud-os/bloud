<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AddressSettingsSection from '$lib/components/AddressSettingsSection.svelte';
	import SettingsLanding from '$lib/components/SettingsLanding.svelte';
	import TimezoneSettingsSection from '$lib/components/TimezoneSettingsSection.svelte';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';

	const next = $derived(screenUiMode('settings', uiMode.current) === 'next');
</script>

<svelte:head>
	<title>Settings · Bloud</title>
</svelte:head>

{#if next}
	<SettingsLanding />
{:else}
	<!-- The two settings that describe the machine rather than what runs on it, and
	     the two that restart every container when they change. They pair because a
	     person who edits one is about to meet the same consequence in the other. -->
	<div class="general-grid">
		<AddressSettingsSection />
		<TimezoneSettingsSection />
	</div>
{/if}

<style>
	/* Two columns once the window is wide enough for both forms side by side.
	   Each form caps its own controls at 32rem, so a column narrower than that
	   costs nothing but the empty right side a single column left behind. */
	.general-grid {
		display: grid;
		grid-template-columns: repeat(2, minmax(0, 1fr));
		gap: var(--space-2xl) var(--space-xl);
		align-items: start;
	}

	@media (max-width: 900px) {
		.general-grid {
			grid-template-columns: 1fr;
			gap: var(--space-xl);
		}
	}
</style>
