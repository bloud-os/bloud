<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import '../app.css';
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { page } from '$app/state';
	import NextShell from '$lib/components/NextShell.svelte';
	import LoadingShell from '$lib/components/LoadingShell.svelte';
	import SetupWizard from '$lib/components/SetupWizard.svelte';
	import { applyTheme, theme, watchSystemTheme } from '$lib/theme.svelte';
	import { select, useDashboard } from '$lib/store';

	interface Props {
		children: Snippet;
	}

	let { children }: Props = $props();

	const currentPath = $derived(page.url.pathname);

	// The session read and the stream are the store's business now. This page only
	// says when the dashboard starts and stops, and renders the four states the
	// session slice can be in: not asked yet, anonymous, needs setup, ready.
	const session = select((s) => s.session);

	// The shell is the dashboard's own shape: top bar, content, tab bar. Two
	// routes draw that dashboard, and every other route would be shown a page it
	// did not ask for.
	const dashboardRoute = $derived(currentPath === '/' || currentPath === '/catalog');

	// The platform owns what starting the dashboard means. The page only says
	// when it lives.
	useDashboard();

	onMount(() => {
		// The inline script in app.html already put the palette on the document.
		// This says it again, so a page that got here without that script (a strict
		// content policy, a cached document) still lands on the right theme, and it
		// starts the listener that follows the operating system.
		applyTheme(theme.resolved);
		const stopWatchingSystem = watchSystemTheme();
		return stopWatchingSystem;
	});
</script>

{#if session.current.status === 'bootstrapping'}
	<!-- The shell, in blocks, rather than a spinner on an empty canvas.

	     The session read is what this state waits on, and on a cold start it is a
	     second or more of a page that shows nothing. Nothing in the shell depends
	     on the answer: the top bar, the content, and the tab bar are the same shape
	     for every visitor. The route children stay out of this on purpose. A route
	     that renders before the session is known reads admin rights as "not an
	     admin" and redirects Settings to Home, which is a worse bug than the
	     spinner it replaces. -->
	{#if dashboardRoute}
		<LoadingShell />
	{/if}
{:else if session.current.setupRequired}
	<SetupWizard />
{:else}
	<NextShell>
		{@render children()}
	</NextShell>
{/if}
