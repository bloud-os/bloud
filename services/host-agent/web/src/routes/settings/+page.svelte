<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AddressSettingsSection from '$lib/components/AddressSettingsSection.svelte';
	import ImmichSettingsSection from '$lib/components/ImmichSettingsSection.svelte';
	import TimezoneSettingsSection from '$lib/components/TimezoneSettingsSection.svelte';
</script>

<svelte:head>
	<title>Settings · Bloud</title>
</svelte:head>

<!-- The settings that describe the machine rather than what runs on it, and
     the two that restart every container when they change. They pair because a
     person who edits one is about to meet the same consequence in the other.
     The Immich key joins them because it is one saved row and one live
     credential, like the other two. -->
<div class="general-grid">
	<AddressSettingsSection />
	<TimezoneSettingsSection />
	<ImmichSettingsSection />
</div>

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
