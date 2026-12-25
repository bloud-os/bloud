<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { RouteId } from '$app/types';
	import ChatComposer from '$lib/components/ChatComposer.svelte';
	import ChatSessions from '$lib/components/ChatSessions.svelte';
	import ChatTranscript from '$lib/components/ChatTranscript.svelte';
	import ChatNextView from '$lib/components/ChatNextView.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import McpConnectionPanel from '$lib/components/McpConnectionPanel.svelte';
	import { createChatController } from '$lib/components/chatController.svelte';
	import { useAIPool } from '$lib/store';
	import { screenUiMode } from '$lib/uiMode';
	import { uiMode } from '$lib/uiMode.svelte';
	import { readChatQuery } from '$lib/utils/chatQuery';
	import { chatSetupNotice } from '$lib/utils/chatSetupNotice';

	const chat = createChatController();
	const mode = $derived(screenUiMode('chat', uiMode.current));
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

	// The sessions column stands only when the operator opened it; below the
	// breakpoint the same handle opens the drawer instead, and `isNarrow` says
	// which of the two the handle means. The breakpoint matches the layout's.
	let sessionsVisible = $state(false);
	let sessionsOpen = $state(false);
	let isNarrow = $state(false);

	const conversationsHidden = $derived(isNarrow ? !sessionsOpen : !sessionsVisible);

	function toggleSessions() {
		if (isNarrow) sessionsOpen = !sessionsOpen;
		else sessionsVisible = !sessionsVisible;
	}

	// The drawer owns the keyboard, the same contract the navigation drawer
	// makes: Escape closes it, and closing gives focus back to the toggle
	// that opened it instead of leaving it under the scrim.
	let toggleEl = $state<HTMLButtonElement | null>(null);
	let drawerWasOpen = false;

	$effect(() => {
		if (sessionsOpen) {
			drawerWasOpen = true;
			return;
		}
		if (!drawerWasOpen) return;
		drawerWasOpen = false;
		toggleEl?.focus();
	});

	$effect(() => {
		if (!sessionsOpen) return;
		const closeOnEscape = (event: KeyboardEvent) => {
			if (event.key === 'Escape') sessionsOpen = false;
		};
		window.addEventListener('keydown', closeOnEscape);
		return () => window.removeEventListener('keydown', closeOnEscape);
	});

	const currentTitle = $derived(
		chat.sessions.find((s) => s.id === chat.currentId)?.title || 'New chat'
	);

	function newChat() {
		sessionsOpen = false;
		chat.newChat();
	}

	onMount(() => {
		void chat.refreshSessions();
	});

	onMount(() => {
		const mq = window.matchMedia('(max-width: 768px)');
		isNarrow = mq.matches;
		const onChange = (e: MediaQueryListEvent) => {
			isNarrow = e.matches;
			// A drawer that was open on a phone must not stay open, with its
			// scrim, when the window widens into the column layout.
			if (!e.matches) sessionsOpen = false;
		};
		mq.addEventListener('change', onChange);
		return () => mq.removeEventListener('change', onChange);
	});
</script>

<svelte:head>
	<title>Chat · Bloud</title>
</svelte:head>

{#if mode === 'next'}
	<ChatNextView {chat} />
{:else}
	<h1 class="visually-hidden">Chat</h1>

	<div class="chat">
		<ChatSessions
			sessions={chat.sessions}
			currentId={chat.currentId}
			visible={sessionsVisible}
			open={sessionsOpen}
			onselect={(id) => void chat.switchSession(id)}
			onnew={newChat}
			ondelete={(id) => void chat.removeSession(id)}
			onclose={() => (sessionsOpen = false)}
		/>

		<div class="conversation">
			<!-- The header carries the one handle for the sessions column and the
			     drawer, plus the current conversation's name on narrow screens.
			     It stays a sliver: the conversation is the page. -->
			<header class="chat-header">
				<button
					class="sessions-toggle"
					type="button"
					aria-label={conversationsHidden ? 'Show conversations' : 'Hide conversations'}
					aria-expanded={!conversationsHidden}
					bind:this={toggleEl}
					onclick={toggleSessions}
				>
					<Icon name="chat" size={20} />
				</button>
				<span class="current-title">{currentTitle}</span>
			</header>

			<ChatTranscript
				messages={chat.messages}
				toolCalls={chat.toolCalls}
				pending={chat.pending}
				streamText={chat.streamText}
				copiedIndex={chat.copiedIndex}
				oncopied={(index) => (chat.copiedIndex = index)}
				onregenerate={() => void chat.regenerate()}
				regenerateDisabled={chat.pending}
			/>

			<div class="composer-area">
				{#if chat.error}
					<div class="error" role="alert">{chat.error}</div>
				{/if}

				<ChatComposer
					pending={chat.pending}
					onsend={(text) => void chat.send(text)}
					onstop={() => chat.stop()}
				/>

				<McpConnectionPanel />
			</div>
		</div>
	</div>
{/if}

<style>
	.chat {
		display: flex;
		height: 100dvh;
	}

	@media (max-width: 768px) {
		/* Clear the fixed mobile bar, the same allowance the layout makes. */
		.chat {
			height: calc(100dvh - 56px);
		}
	}

	.conversation {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
	}

	/* --- Header: the column handle, a sliver of chrome --------------------- */
	.chat-header {
		display: flex;
		align-items: center;
		gap: var(--space-xs);
		padding: var(--space-xs) var(--space-sm);
		border-bottom: 1px solid var(--color-border);
	}

	.sessions-toggle {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		border: none;
		border-radius: var(--radius-sm);
		background: transparent;
		color: var(--color-text-secondary);
		cursor: pointer;
	}

	/* The conversation's name is the drawer's context on a phone, where the
	   column is out of sight. On desktop the column carries it when open. */
	.current-title {
		display: none;
	}

	@media (max-width: 768px) {
		.current-title {
			display: block;
			min-width: 0;
			overflow: hidden;
			text-overflow: ellipsis;
			white-space: nowrap;
			font-size: 0.9375rem;
			color: var(--color-text-secondary);
		}
	}

	/* --- Composer area: the same centered column as the transcript -------- */
	.composer-area {
		width: 100%;
		/* The transcript column plus its side padding, so the composer and the
		   text above it share the same two edges. */
		max-width: calc(48rem + 2 * var(--space-xl));
		margin: 0 auto;
		padding: var(--space-xs) var(--space-md) var(--space-md);
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
	}

	@media (min-width: 769px) {
		.composer-area {
			padding: var(--space-sm) var(--space-xl) var(--space-lg);
		}
	}

	.error {
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-md);
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		font-size: 0.875rem;
	}
</style>
