<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import {
		delChatSessionsId,
		getChatSessions,
		getChatSessionsId,
		postChat,
		postChatSessionsIdRegenerate
	} from '$lib/clients/generated/client';
	import type { ChatSession, ErrorResponse } from '$lib/clients/generated/types';
	import type { ChatMessage } from '$lib/types';
	import ChatComposer from '$lib/components/ChatComposer.svelte';
	import ChatSessions from '$lib/components/ChatSessions.svelte';
	import ChatTranscript from '$lib/components/ChatTranscript.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import { messageOf } from '$lib/utils/error';
	import McpConnectionPanel from '$lib/components/McpConnectionPanel.svelte';

	// The transcript is the current session's messages. Sessions live on the
	// server; the sessions column lists them, switching loads one, and a reload
	// keeps the thread. The page owns the sessions and the turn machinery; the
	// transcript, the composer, and the sessions column own their own surfaces.
	let messages = $state<ChatMessage[]>([]);
	let sessions = $state<ChatSession[]>([]);
	let currentId = $state('');
	let pending = $state(false);
	let error = $state<string | null>(null);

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

	// The message index carrying the "Copied" badge, or -1 for none. One badge
	// at a time: copying another answer retires this one, and a new turn or a
	// session switch clears it. The page holds the value so the badge never
	// needs a timer to retire itself.
	let copiedIndex = $state(-1);

	// The in-flight answer and the tool calls of the current turn. Each call
	// carries the app identity an MCP-sourced tool reports, so the transcript
	// can name the app instead of a raw function name.
	interface ToolCall {
		id: number;
		name: string;
		app?: string;
		display?: string;
		tool?: string;
	}

	interface ChatEvent {
		type?: string;
		id?: string;
		text?: string;
		name?: string;
		app?: string;
		display?: string;
		tool?: string;
		message?: string;
	}

	let streamText = $state('');
	let toolCalls = $state<ToolCall[]>([]);
	let toolSeq = 0;

	// The live request, so the stop control can abort it. Plain state, not
	// runes: the template never reads it, only the handlers do.
	let controller: AbortController | null = null;

	const currentTitle = $derived(
		sessions.find((s) => s.id === currentId)?.title || 'New chat'
	);

	function errorMessage(e: unknown): string {
		return messageOf(
			e,
			'Something went wrong. Check that an AI provider is configured under Settings, then AI.'
		);
	}

	async function refreshSessions() {
		try {
			sessions = await getChatSessions();
		} catch {
			sessions = [];
		}
	}

	async function switchSession(id: string) {
		currentId = id;
		streamText = '';
		copiedIndex = -1;
		if (!id) {
			messages = [];
			return;
		}
		try {
			const res = await getChatSessionsId(id);
			messages = res.messages.map((m) => ({
				role: m.role as ChatMessage['role'],
				content: m.content
			}));
		} catch (e) {
			error = errorMessage(e);
		}
	}

	function newChat() {
		sessionsOpen = false;
		void switchSession('');
	}

	async function removeSession(id: string) {
		try {
			await delChatSessionsId(id);
		} catch (e) {
			error = errorMessage(e);
			return;
		}
		await refreshSessions();
		if (id === currentId) await switchSession('');
	}

	// finishStream commits the streamed answer and refreshes the session list.
	function finishStream() {
		if (streamText) messages = [...messages, { role: 'assistant', content: streamText }];
		streamText = '';
		toolCalls = [];
		void refreshSessions();
	}

	// adoptSession makes the sessions column follow the session the server just
	// minted. Until the list catches up it has no row for the id and paints
	// nothing active, so an unknown id refreshes the list at once.
	function adoptSession(id: string) {
		currentId = id;
		if (!sessions.some((s) => s.id === id)) void refreshSessions();
	}

	// One SSE event from the stream.
	function handleEvent(evt: ChatEvent) {
		switch (evt.type) {
			case 'session':
				if (evt.id) adoptSession(evt.id);
				break;
			case 'delta':
				streamText += evt.text ?? '';
				break;
			case 'tool':
				toolCalls = [
					...toolCalls,
					{ id: ++toolSeq, name: evt.name ?? '', app: evt.app, display: evt.display, tool: evt.tool }
				];
				break;
			case 'done':
				finishStream();
				break;
			case 'error':
				error = evt.message ?? 'The assistant failed to answer.';
				toolCalls = [];
				break;
		}
	}

	async function errorFrom(res: Response): Promise<string> {
		try {
			const j = (await res.json()) as Partial<ErrorResponse>;
			if (j.error) return j.error;
		} catch {
			/* non-JSON error body */
		}
		return `Request failed: ${res.status}`;
	}

	function parseEvents(raw: string) {
		for (const line of raw.split('\n')) {
			if (!line.startsWith('data:')) continue;
			handleEvent(JSON.parse(line.slice(5).trim()));
		}
	}

	async function readStream(res: Response) {
		const reader = res.body!.getReader();
		const decoder = new TextDecoder();
		let buf = '';
		let more = true;
		while (more) {
			const { done, value } = await reader.read();
			more = !done;
			if (done) continue;
			buf += decoder.decode(value, { stream: true });
			let sep = buf.indexOf('\n\n');
			while (sep >= 0) {
				parseEvents(buf.slice(0, sep));
				buf = buf.slice(sep + 2);
				sep = buf.indexOf('\n\n');
			}
		}
	}

	// streamTurn carries one turn to its end: the request is live until the
	// stream closes, the stop control can abort it, and an abort keeps whatever
	// already arrived as the answer. Both the send and the regenerate paths
	// run through here, so they stream the same events.
	async function streamTurn(request: (signal: AbortSignal) => Promise<Response>) {
		error = null;
		streamText = '';
		toolCalls = [];
		copiedIndex = -1;
		pending = true;
		controller = new AbortController();
		try {
			const res = await request(controller.signal);
			if (!res.ok || !res.body) {
				error = await errorFrom(res);
				return;
			}
			await readStream(res);
		} catch (e) {
			if (controller?.signal.aborted) {
				// Stopped mid-turn: the text that arrived stays as the answer.
				// The server never saw the turn through, so nothing else is
				// committed and the next load will not show a half answer.
				if (streamText) messages = [...messages, { role: 'assistant', content: streamText }];
				toolCalls = [];
				streamText = '';
			} else {
				error = errorMessage(e);
				toolCalls = [];
			}
		} finally {
			pending = false;
			controller = null;
		}
	}

	async function send(text: string) {
		messages = [...messages, { role: 'user', content: text }];
		await streamTurn((signal) =>
			postChat({ session_id: currentId, message: text }, signal)
		);
	}

	async function regenerate() {
		if (!currentId || pending) return;
		const last = messages[messages.length - 1];
		if (!last || last.role !== 'assistant') return;
		// The server deletes the trailing answer and re-streams it, so the
		// transcript drops it here and the new answer takes its place.
		messages = messages.slice(0, -1);
		await streamTurn((signal) => postChatSessionsIdRegenerate(currentId, signal));
	}

	function stop() {
		controller?.abort();
	}

	onMount(refreshSessions);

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

<h1 class="visually-hidden">Chat</h1>

<div class="chat">
	<ChatSessions
		sessions={sessions}
		currentId={currentId}
		visible={sessionsVisible}
		open={sessionsOpen}
		onselect={(id) => void switchSession(id)}
		onnew={newChat}
		ondelete={(id) => void removeSession(id)}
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
			{messages}
			toolCalls={toolCalls}
			{pending}
			{streamText}
			copiedIndex={copiedIndex}
			oncopied={(index) => (copiedIndex = index)}
			onregenerate={() => void regenerate()}
			regenerateDisabled={pending}
		/>

		<div class="composer-area">
			{#if error}
				<div class="error" role="alert">{error}</div>
			{/if}

			<ChatComposer {pending} onsend={(text) => void send(text)} onstop={stop} />

			<McpConnectionPanel />
		</div>
	</div>
</div>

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