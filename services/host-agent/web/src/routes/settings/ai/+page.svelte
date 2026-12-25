<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import AISettingsSection from '$lib/components/AISettingsSection.svelte';
	import NextAISettings from '$lib/components/NextAISettings.svelte';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';

	const next = $derived(screenUiMode('settings', uiMode.current) === 'next');
</script>

<svelte:head>
	<title>AI · Settings · Bloud</title>
</svelte:head>

{#if next}
	<NextAISettings />
{:else}
	<AISettingsSection />
{/if}
