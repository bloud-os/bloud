<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { RouteId } from '$app/types';
	import ChatNextView from '$lib/components/ChatNextView.svelte';
	import { createChatController } from '$lib/components/chatController.svelte';
	import { useAIPool } from '$lib/store';
	import { readChatQuery } from '$lib/utils/chatQuery';
	import { chatSetupNotice } from '$lib/utils/chatSetupNotice';

	const chat = createChatController();
	const ai = useAIPool({ refreshModels: false });
	const setupNotice = $derived(
		chatSetupNotice({
			loading: ai.loading,
			error: ai.error,
			endpoints: ai.endpoints,
			inference: ai.capability('inference')
		})
	);

	// The top search hands a question in through `?q=`. Send it once, after the
	// endpoint read answers, and drop the parameter so a reload cannot send it.
	let pendingPrompt = $state('');
	let autoSent = $state(false);
	let lastSearch = '';

	$effect(() => {
		const url = page.url;
		if (url.search === lastSearch) return;
		lastSearch = url.search;
		const query = readChatQuery(url.search);
		if (!query.found) return;
		autoSent = false;
		pendingPrompt = query.prompt;
		const cleaned = `/chat${query.clearedSearch ?? ''}${url.hash}`;
		void goto(resolve(cleaned as RouteId), {
			replaceState: true,
			noScroll: true,
			keepFocus: true,
			state: page.state
		});
	});

	$effect(() => {
		if (!pendingPrompt || autoSent) return;
		if (ai.loading) return;
		if (setupNotice) {
			pendingPrompt = '';
			return;
		}
		if (chat.pending) return;
		autoSent = true;
		const prompt = pendingPrompt;
		pendingPrompt = '';
		void chat.send(prompt);
	});

	onMount(() => {
		void chat.refreshSessions();
	});
</script>

<ChatNextView {chat} />
