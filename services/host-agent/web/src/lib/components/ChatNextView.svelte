<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look Chat route: slim header, sessions column, conversation card,
	// and composer. The route page owns the shared controller, so the thread
	// survives a switch between the classic and next looks.
	import { onMount } from 'svelte';
	import ChatAgentMenu from './ChatAgentMenu.svelte';
	import ChatNextComposer from './ChatNextComposer.svelte';
	import ChatNextSessions from './ChatNextSessions.svelte';
	import ChatNextTranscript from './ChatNextTranscript.svelte';
	import Icon from './Icon.svelte';
	import type { ChatController } from './chatController.svelte';

	interface Props {
		chat: ChatController;
	}

	let { chat }: Props = $props();

	let draft = $state('');
	let focusRequest = $state(0);
	let sessionsOpen = $state(false);
	let hydrated = $state(false);
	let isNarrow = $state(false);
	let toggleEl = $state<HTMLButtonElement | null>(null);
	let wasOverlayOpen = false;

	const currentTitle = $derived.by(() => {
		const session = chat.sessions.find((item) => item.id === chat.currentId);
		if (session?.title) return session.title;
		const first = chat.blocks.find((block) => block.type === 'user')?.text?.trim();
		return first || 'New chat';
	});

	onMount(() => {
		try {
			sessionsOpen = window.localStorage.getItem('bloud.chat.sessions') === 'open';
		} catch {
			sessionsOpen = false;
		}
		hydrated = true;
		const mq = window.matchMedia('(max-width: 900px)');
		isNarrow = mq.matches;
		const onChange = (event: MediaQueryListEvent) => {
			isNarrow = event.matches;
		};
		mq.addEventListener('change', onChange);
		return () => mq.removeEventListener('change', onChange);
	});

	$effect(() => {
		if (!hydrated) return;
		try {
			window.localStorage.setItem('bloud.chat.sessions', sessionsOpen ? 'open' : 'closed');
		} catch {
			// Storage is optional; the pane still works for this visit.
		}
	});

	$effect(() => {
		if (sessionsOpen && isNarrow) {
			wasOverlayOpen = true;
			return;
		}
		if (!wasOverlayOpen) return;
		wasOverlayOpen = false;
		if (isNarrow) toggleEl?.focus();
	});

	$effect(() => {
		if (!sessionsOpen || !isNarrow) return;
		const onEscape = (event: KeyboardEvent) => {
			if (event.key === 'Escape') sessionsOpen = false;
		};
		window.addEventListener('keydown', onEscape);
		return () => window.removeEventListener('keydown', onEscape);
	});

	function closeSessions() {
		sessionsOpen = false;
	}

	function toggleSessions() {
		sessionsOpen = !sessionsOpen;
	}

	function useSuggestion(prompt: string) {
		draft = prompt;
		focusRequest += 1;
	}

	function startNewChat() {
		chat.newChat();
		draft = '';
		if (isNarrow) sessionsOpen = false;
	}

	function selectSession(id: string) {
		void chat.switchSession(id);
		if (isNarrow) sessionsOpen = false;
	}
</script>

<svelte:head>
	<title>Chat · Bloud</title>
</svelte:head>

<h1 class="visually-hidden">Chat</h1>

<div class="chat-page">
	<div class="chat-grid" class:sessions-closed={!sessionsOpen}>
		{#if sessionsOpen && isNarrow}
			<button
				class="sessions-scrim"
				type="button"
				aria-label="Close conversations"
				onclick={closeSessions}
			></button>
		{/if}
		<ChatNextSessions
			sessions={chat.sessions}
			currentId={chat.currentId}
			open={sessionsOpen}
			overlay={isNarrow}
			onselect={selectSession}
			onnew={startNewChat}
			ondelete={(id) => void chat.removeSession(id)}
			onrename={(id, title) => void chat.renameSession(id, title)}
			onclose={closeSessions}
		/>

		<div class="chat-card">
			<header class="chat-slim">
				<button
					class="slim-icon"
					type="button"
					aria-label={sessionsOpen ? 'Hide conversations' : 'Show conversations'}
					aria-expanded={sessionsOpen}
					aria-controls="chat-sessions-pane"
					bind:this={toggleEl}
					onclick={toggleSessions}
				>
					<svg class="icon" viewBox="0 0 24 24" aria-hidden="true">
						<rect x="3" y="4" width="18" height="16" rx="3" />
						<path d="M9 4v16" />
					</svg>
				</button>
				<span class="current-title">{currentTitle}</span>
				<div class="chat-slim-actions">
					<button class="new-chat-btn" type="button" title="New chat" onclick={startNewChat}>
						<Icon name="plus" size={16} />
						<span>New chat</span>
					</button>
					<ChatAgentMenu />
				</div>
			</header>

			<ChatNextTranscript
				blocks={chat.blocks}
				pending={chat.pending}
				copiedIndex={chat.copiedIndex}
				oncopied={(index) => (chat.copiedIndex = index)}
				onsuggest={useSuggestion}
				serviceState={chat.state}
				stateError={chat.stateError}
				answeringRequestId={chat.answeringRequestId}
				onanswer={(requestId, choice) => void chat.answerApproval(requestId, choice)}
			/>

			<div class="chat-composer">
				{#if chat.error}
					<div class="error" role="alert">{chat.error}</div>
				{/if}

				{#if chat.state?.state === 'ready'}
					<ChatNextComposer
						bind:value={draft}
						pending={chat.pending}
						waitingApproval={chat.waitingForApproval}
						{focusRequest}
						onsend={(text) => void chat.send(text)}
						onstop={() => void chat.stop()}
					/>
				{/if}
			</div>
		</div>
	</div>
</div>

<style>
	.chat-page {
		width: 100%;
		max-width: none;
		margin: 0;
		padding: 12px 16px;
		height: calc(100dvh - 64px);
		display: flex;
		flex-direction: column;
		overflow: hidden;
	}

	.chat-grid {
		position: relative;
		flex: 1;
		min-height: 0;
		display: grid;
		grid-template-columns: 248px minmax(0, 1fr);
		gap: 14px;
		align-items: stretch;
	}

	.chat-grid.sessions-closed {
		grid-template-columns: minmax(0, 1fr);
	}

	.chat-card {
		position: relative;
		flex: 1;
		min-width: 0;
		min-height: 0;
		height: 100%;
		display: flex;
		flex-direction: column;
		overflow: hidden;
		border-radius: 24px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-md);
	}

	.chat-slim {
		display: flex;
		align-items: center;
		gap: 8px;
		flex: none;
		min-height: 48px;
		padding: 6px 10px;
		border-bottom: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
	}

	.slim-icon {
		width: 36px;
		height: 36px;
		min-width: 36px;
		min-height: 36px;
		padding: 0;
		border-radius: 50%;
		border: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
		color: var(--color-text-secondary);
		display: grid;
		place-items: center;
		flex: none;
		cursor: pointer;
		transition: background 0.18s, color 0.18s, border-color 0.18s;
	}

	.slim-icon:hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}

	.slim-icon .icon {
		width: 18px;
		height: 18px;
		background: transparent;
		fill: none;
		stroke: currentColor;
		stroke-width: 1.8;
		stroke-linecap: round;
		stroke-linejoin: round;
	}

	.current-title {
		flex: 1;
		min-width: 0;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		font-family: var(--font-sans);
		font-size: 0.765rem;
		font-weight: 600;
		line-height: 1.45;
		color: var(--color-text);
	}

	.chat-slim-actions {
		display: flex;
		align-items: center;
		gap: 6px;
		flex: none;
	}

	.new-chat-btn {
		display: inline-flex;
		align-items: center;
		gap: 7px;
		min-height: 36px;
		padding: 0 11px;
		border: 0;
		border-radius: 999px;
		background: var(--color-bg-subtle);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.735rem;
		font-weight: 600;
		white-space: nowrap;
		cursor: pointer;
		transition: background 0.18s;
	}

	.new-chat-btn:hover {
		background: var(--color-border);
	}

	.chat-composer {
		flex: none;
		padding: 10px 12px 12px;
		border-top: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
	}

	.error {
		margin-bottom: 10px;
		padding: 10px 14px;
		border-radius: 14px;
		font-family: var(--font-sans);
		font-size: 0.765rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
	}

	@media (max-width: 900px) {
		.chat-page {
			padding: 10px 12px;
			height: calc(100dvh - 140px);
		}

		.sessions-scrim {
			display: block;
			position: absolute;
			top: 57px;
			right: 0;
			bottom: 0;
			left: 0;
			z-index: 20;
			background: var(--color-scrim);
			border-radius: 0 0 20px 20px;
			border: 0;
		}

		.chat-grid {
			grid-template-columns: minmax(0, 1fr);
			gap: 0;
		}

		.chat-card {
			min-height: 0;
			height: 100%;
		}

		.chat-slim {
			padding: 6px 8px;
		}

		.slim-icon {
			width: 40px;
			height: 40px;
			min-width: 40px;
			min-height: 40px;
		}

		.new-chat-btn {
			min-height: 44px;
		}

		.chat-composer {
			padding: 10px 12px 12px;
		}
	}
</style>
