<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount } from 'svelte';
	import {
		deleteSession,
		getSession,
		listSessions,
		type ChatMessage,
		type ChatSession
	} from '$lib/clients/chatClient';
	import ChatToolCalls from '$lib/components/ChatToolCalls.svelte';
	import McpConnectionPanel from '$lib/components/McpConnectionPanel.svelte';
	import { renderMarkdown } from '$lib/utils/markdown';

	// The transcript is the current session's messages. Sessions live on the
	// server; switching loads one, and a reload keeps the thread.
	let messages = $state<ChatMessage[]>([]);
	let sessions = $state<ChatSession[]>([]);
	let currentId = $state('');
	let input = $state('');
	let pending = $state(false);
	let error = $state<string | null>(null);
	let transcriptEl = $state<HTMLElement | null>(null);

	// The in-flight answer and the tool calls of the current turn. Each call
	// carries the app identity an MCP-sourced tool reports, so the transcript
	// can name the app instead of a raw function name.
	let streamText = $state('');
	let toolCalls = $state<
		{ id: number; name: string; app?: string; display?: string; tool?: string }[]
	>([]);
	let toolSeq = 0;

	function errorMessage(e: unknown): string {
		if (e && typeof e === 'object' && 'message' in e) {
			return String((e as { message: string }).message);
		}
		return 'Something went wrong. Check that an AI provider is configured under Settings, then AI.';
	}

	async function refreshSessions() {
		try {
			sessions = await listSessions();
		} catch {
			sessions = [];
		}
	}

	async function switchSession(id: string) {
		currentId = id;
		streamText = '';
		if (!id) {
			messages = [];
			return;
		}
		try {
			const res = await getSession(id);
			messages = res.messages.map((m) => ({ role: m.role, content: m.content }));
		} catch (e) {
			error = errorMessage(e);
		}
	}

	async function removeCurrent() {
		if (!currentId) return;
		try {
			await deleteSession(currentId);
		} catch (e) {
			error = errorMessage(e);
		}
		await refreshSessions();
		await switchSession('');
	}

	// finishStream commits the streamed answer and refreshes the session list.
	function finishStream() {
		if (streamText) messages = [...messages, { role: 'assistant', content: streamText }];
		streamText = '';
		toolCalls = [];
		void refreshSessions();
	}

	// adoptSession makes the picker follow the session the server just minted.
	// Until the list catches up the select has no option for its value and
	// paints blank, so an unknown id refreshes the list at once.
	function adoptSession(id: string) {
		currentId = id;
		if (!sessions.some((s) => s.id === id)) void refreshSessions();
	}

	// One SSE event from the stream.
	function handleEvent(evt: {
		type?: string;
		id?: string;
		text?: string;
		name?: string;
		app?: string;
		display?: string;
		tool?: string;
		message?: string;
	}) {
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
			const j = (await res.json()) as { error?: string };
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

	async function send() {
		const text = input.trim();
		if (!text || pending) return;
		input = '';
		error = null;
		streamText = '';
		toolCalls = [];
		messages = [...messages, { role: 'user', content: text }];
		pending = true;
		try {
			const res = await fetch('/api/chat', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ session_id: currentId, message: text }),
			});
			if (!res.ok || !res.body) {
				error = await errorFrom(res);
				return;
			}
			await readStream(res);
		} catch (e) {
			error = errorMessage(e);
			toolCalls = [];
		} finally {
			pending = false;
		}
	}

	function onKeydown(e: KeyboardEvent) {
		if (e.key === 'Enter' && !e.shiftKey) {
			e.preventDefault();
			send();
		}
	}

	$effect(() => {
		const count = messages.length;
		const waiting = pending;
		const live = streamText;
		if (transcriptEl && (count > 0 || waiting || live)) {
			transcriptEl.scrollTop = transcriptEl.scrollHeight;
		}
	});

	onMount(refreshSessions);
</script>

<svelte:head>
	<title>Chat · Bloud</title>
</svelte:head>

<div class="chat">
	<header class="chat-header">
		<h1>Chat</h1>
		<p class="subtitle">Ask about your Bloud instance. This version is read-only.</p>
		<div class="session-controls">
			<select
				aria-label="Chat session"
				bind:value={currentId}
				onchange={() => void switchSession(currentId)}
			>
				<option value="">New chat</option>
				{#each sessions as s (s.id)}
					<option value={s.id}>{s.title || 'Untitled'}</option>
				{/each}
			</select>
			<button type="button" class="ghost" onclick={() => void switchSession('')}>New</button>
			<button type="button" class="ghost" disabled={!currentId} onclick={() => void removeCurrent()}>
				Delete
			</button>
		</div>

		<McpConnectionPanel />
	</header>

	<div class="transcript" bind:this={transcriptEl} role="log" aria-live="polite">
		{#if messages.length === 0 && !pending}
			<div class="empty">
				<p>Ask what is installed, what is degraded, or what you could add next.</p>
			</div>
		{/if}

		{#each messages as msg (msg)}
			<div class="message {msg.role}">
				<div class="bubble">
					{#if msg.role === 'assistant'}
						<!-- renderMarkdown escapes HTML first and emits a fixed tag set. -->
						<!-- eslint-disable-next-line svelte/no-at-html-tags -->
						{@html renderMarkdown(msg.content)}
					{:else}
						{msg.content}
					{/if}
				</div>
			</div>
		{/each}

		{#if toolCalls.length > 0}
			<ChatToolCalls calls={toolCalls} />
		{/if}

		{#if pending && !streamText && toolCalls.length === 0}
			<div class="message assistant">
				<div class="bubble thinking">
					<span class="pulse" aria-hidden="true"></span>
					Thinking…
				</div>
			</div>
		{/if}

		{#if streamText}
			<div class="message assistant">
				<div class="bubble streaming">{streamText}<span class="caret" aria-hidden="true"></span></div>
			</div>
		{/if}
	</div>

	{#if error}
		<div class="error" role="alert">{error}</div>
	{/if}

	<form
		class="composer"
		onsubmit={(e) => {
			e.preventDefault();
			void send();
		}}
	>
		<textarea
			bind:value={input}
			onkeydown={onKeydown}
			placeholder="Ask about your Bloud instance…"
			rows="2"
			aria-label="Message"
			disabled={pending}
		></textarea>
		<button type="submit" disabled={pending || input.trim() === ''}>Send</button>
	</form>
</div>

<style>
	.chat {
		display: flex;
		flex-direction: column;
		height: 100dvh;
	}

	@media (max-width: 768px) {
		.chat {
			height: calc(100dvh - 56px);
		}
	}

	.chat-header {
		padding: var(--space-lg) var(--space-xl) var(--space-sm);
		display: flex;
		flex-direction: column;
		gap: var(--space-sm);
	}

	.chat-header h1 {
		margin: 0;
		font-size: 1.5rem;
		font-weight: 600;
		color: var(--color-text);
	}

	.subtitle {
		margin: 0;
		color: var(--color-text-secondary);
		font-size: 0.875rem;
	}

	.session-controls {
		display: flex;
		gap: var(--space-sm);
		align-items: center;
		flex-wrap: wrap;
	}

	.session-controls select {
		flex: 1;
		min-width: 10rem;
		padding: var(--space-xs) var(--space-sm);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: var(--color-bg);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.875rem;
	}

	.ghost {
		padding: var(--space-xs) var(--space-md);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: transparent;
		color: var(--color-text-secondary);
		cursor: pointer;
		font-size: 0.875rem;
	}

	.ghost:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}

	.ghost:not(:disabled):hover {
		color: var(--color-text);
		border-color: var(--color-border-strong);
	}

	.transcript {
		flex: 1;
		min-height: 0;
		overflow-y: auto;
		display: flex;
		flex-direction: column;
		gap: var(--space-md);
		padding: var(--space-md) var(--space-xl);
	}

	.empty {
		margin: auto;
		text-align: center;
		color: var(--color-text-muted);
		max-width: 28rem;
	}

	.message {
		display: flex;
	}

	.message.user {
		justify-content: flex-end;
	}

	.message.assistant {
		justify-content: flex-start;
	}

	.bubble {
		max-width: min(42rem, 85%);
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-lg);
		overflow-wrap: anywhere;
		line-height: 1.5;
		white-space: normal;
	}

	.message.user .bubble {
		background: var(--color-accent);
		color: var(--color-on-accent);
		border-bottom-right-radius: var(--radius-sm);
		white-space: pre-wrap;
	}

	.message.assistant .bubble {
		background: var(--color-bg-subtle);
		color: var(--color-text);
		border: 1px solid var(--color-border);
		border-bottom-left-radius: var(--radius-sm);
	}

	.thinking {
		display: flex;
		align-items: center;
		gap: var(--space-sm);
		color: var(--color-text-muted);
		font-style: italic;
	}

	.pulse {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--color-accent);
		animation: pulse 1s ease-in-out infinite;
	}

	@keyframes pulse {
		0%,
		100% {
			opacity: 0.3;
			transform: scale(0.8);
		}
		50% {
			opacity: 1;
			transform: scale(1);
		}
	}

	.caret {
		display: inline-block;
		width: 2px;
		height: 1em;
		margin-left: 2px;
		vertical-align: text-bottom;
		background: var(--color-accent);
		animation: blink 1s step-end infinite;
	}

	@keyframes blink {
		50% {
			opacity: 0;
		}
	}

	.bubble :global(.md-heading) {
		margin: 0.5em 0 0.2em;
		font-weight: 600;
	}

	.bubble :global(.md-para) {
		margin: 0.3em 0;
	}

	.bubble :global(.md-list) {
		margin: 0.3em 0;
		padding-left: 1.25em;
	}

	.bubble :global(.md-code-inline) {
		background: color-mix(in srgb, var(--color-text) 10%, transparent);
		padding: 0 4px;
		border-radius: 4px;
		font-family: var(--font-mono);
		font-size: 0.9em;
	}

	.bubble :global(.md-code-block) {
		background: color-mix(in srgb, var(--color-text) 8%, transparent);
		padding: var(--space-sm);
		border-radius: var(--radius-sm);
		overflow-x: auto;
		font-family: var(--font-mono);
		font-size: 0.85em;
		margin: 0.3em 0;
	}

	.error {
		margin: 0 var(--space-xl) var(--space-sm);
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-md);
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 30%, transparent);
		font-size: 0.875rem;
	}

	.composer {
		display: flex;
		gap: var(--space-sm);
		align-items: stretch;
		padding: var(--space-md) var(--space-xl);
		border-top: 1px solid var(--color-border);
	}

	.composer textarea {
		flex: 1;
		resize: none;
		padding: var(--space-sm) var(--space-md);
		border-radius: var(--radius-md);
		border: 1px solid var(--color-border);
		background: var(--color-bg);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 0.9375rem;
		line-height: 1.5;
	}

	.composer textarea:focus {
		outline: 2px solid var(--color-focus);
		outline-offset: -1px;
		border-color: var(--color-focus);
	}

	.composer button {
		flex-shrink: 0;
		padding: 0 var(--space-lg);
		border-radius: var(--radius-md);
		border: none;
		background: var(--color-accent);
		color: var(--color-on-accent);
		font-weight: 600;
		cursor: pointer;
	}

	.composer button:disabled {
		opacity: 0.5;
		cursor: not-allowed;
	}

	.composer button:not(:disabled):hover {
		background: var(--color-accent-hover);
	}
</style>