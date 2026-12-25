<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	// The next-look Chat route: page header, sessions column, conversation card,
	// and composer. The route page owns the shared controller, so the thread
	// survives a switch between the classic and next looks. The composer reads
	// the `?q=` handoff from the top search once and clears it without sending.
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { RouteId } from '$app/types';
	import ChatNextSessions from './ChatNextSessions.svelte';
	import ChatNextTranscript from './ChatNextTranscript.svelte';
	import ChatNextComposer from './ChatNextComposer.svelte';
	import McpConnectionPanel from './McpConnectionPanel.svelte';
	import type { ChatController } from './chatController.svelte';
	import { useAIPool } from '$lib/store';
	import { readChatQuery } from '$lib/utils/chatQuery';

	interface Props {
		chat: ChatController;
	}

	let { chat }: Props = $props();

	const ai = useAIPool({ refreshModels: false });

	// Chat answers only when the inference capability points at a real endpoint,
	// which is the same condition the server's turn resolver checks.
	const inferenceConfigured = $derived.by(() => {
		const id = ai.capability('inference').endpointId ?? '';
		return id !== '' && ai.endpoints.some((endpoint) => endpoint.id === id);
	});
	const showNoEndpoint = $derived(!ai.loading && !ai.error && !inferenceConfigured);

	let draft = $state('');
	let focusRequest = $state(0);

	function useSuggestion(prompt: string) {
		draft = prompt;
		focusRequest += 1;
	}

	function startNewChat() {
		chat.newChat();
		draft = '';
	}

	// The top search hands a question in through `?q=`. Fill the composer and
	// drop the parameter so a reload does not fill it again. Nothing is sent.
	$effect(() => {
		const url = page.url;
		const query = readChatQuery(url.search);
		if (!query.found) return;
		if (query.prompt) {
			draft = query.prompt;
			focusRequest += 1;
		}
		const cleaned = `/chat${query.clearedSearch ?? ''}${url.hash}`;
		void goto(resolve(cleaned as RouteId), {
			replaceState: true,
			noScroll: true,
			keepFocus: true,
			state: page.state
		});
	});
</script>

<svelte:head>
	<title>Chat · Bloud</title>
</svelte:head>

<div class="chat-page">
	<div class="page-head">
		<div>
			<div class="eyebrow">Chat</div>
			<h1>Ask Bloud</h1>
			<p>A helper that knows what is installed on this instance.</p>
		</div>
	</div>

	<div class="chat-grid">
		<ChatNextSessions
			sessions={chat.sessions}
			currentId={chat.currentId}
			onselect={(id) => void chat.switchSession(id)}
			onnew={startNewChat}
			ondelete={(id) => void chat.removeSession(id)}
		/>

		<div class="chat-card">
			<ChatNextTranscript
				messages={chat.messages}
				toolCalls={chat.toolCalls}
				pending={chat.pending}
				streamText={chat.streamText}
				copiedIndex={chat.copiedIndex}
				oncopied={(index) => (chat.copiedIndex = index)}
				onregenerate={() => void chat.regenerate()}
				regenerateDisabled={chat.pending}
				showNotice={showNoEndpoint}
				onsuggest={useSuggestion}
			/>

			<div class="chat-composer">
				{#if chat.error}
					<div class="error" role="alert">{chat.error}</div>
				{/if}

				<ChatNextComposer
					bind:value={draft}
					pending={chat.pending}
					{focusRequest}
					onsend={(text) => void chat.send(text)}
					onstop={() => chat.stop()}
				/>

				<McpConnectionPanel />
			</div>
		</div>
	</div>
</div>

<style>
	.chat-page {
		width: 100%;
		max-width: 1120px;
		margin: 0 auto;
		padding: 22px 24px 64px;
	}

	.page-head {
		display: flex;
		align-items: flex-end;
		justify-content: space-between;
		gap: 16px;
		margin-bottom: 16px;
		flex-wrap: wrap;
	}

	.eyebrow {
		margin-bottom: 4px;
		font-family: var(--font-sans);
		font-size: 0.7rem;
		font-weight: 600;
		letter-spacing: 0.02em;
		color: var(--color-text-muted);
	}

	.page-head h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-size: 1.8rem;
		font-weight: 500;
		line-height: 1.12;
		letter-spacing: -0.02em;
	}

	.page-head p {
		margin: 4px 0 0;
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-text-secondary);
	}

	.chat-grid {
		display: grid;
		grid-template-columns: 220px minmax(0, 1fr);
		gap: 14px;
		align-items: stretch;
	}

	.chat-card {
		display: flex;
		flex-direction: column;
		min-width: 0;
		min-height: 540px;
		overflow: hidden;
		border-radius: 24px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		box-shadow: var(--shadow-md);
	}

	.chat-composer {
		padding: 12px 16px 14px;
		border-top: 1px solid var(--color-border);
		background: var(--color-bg-elevated);
	}

	.error {
		margin-bottom: 10px;
		padding: 10px 14px;
		border-radius: 14px;
		font-family: var(--font-sans);
		font-size: 0.78rem;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
	}

	/* The classic agent panel keeps its behavior and credentials; here it reads
	   as the quiet disclosure row the reference places under the composer. */
	.chat-composer :global(.connect) {
		margin-top: 8px;
		border: 0;
		border-radius: 0;
		background: transparent;
		overflow: visible;
	}

	.chat-composer :global(.connect-toggle) {
		justify-content: flex-start;
		gap: 5px;
		padding: 6px 2px 0;
		font-size: 0.7rem;
		color: var(--color-text-muted);
	}

	.chat-composer :global(.connect-toggle .chevron) {
		order: -1;
		transform: rotate(180deg);
	}

	.chat-composer :global(.connect-toggle .chevron.open) {
		transform: rotate(-90deg);
	}

	@media (max-width: 900px) {
		.chat-page {
			padding: 16px 14px 12px;
		}

		.page-head {
			margin-bottom: 12px;
		}

		.eyebrow,
		.page-head p {
			display: none;
		}

		.page-head h1 {
			font-size: 1.45rem;
		}

		.chat-grid {
			grid-template-columns: 1fr;
			gap: 12px;
		}

		.chat-card {
			min-height: max(460px, calc(100vh - 250px));
			min-height: max(460px, calc(100dvh - 250px));
		}

		.chat-composer {
			padding: 10px 12px 12px;
		}
	}
</style>
