// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The chat turns, transcript blocks, sessions and service state both chat
 * views share. The page owns one controller for its lifetime.
 */

import {
	delChatSessionsId,
	getChatSessions,
	getChatSessionsId,
	getChatState,
	patchChatSessionsId
} from '$lib/clients/generated/client';
import type { ChatSession, chatStateResponse } from '$lib/clients/generated/types';
import { storedBlockMap, type ChatBlock, type ProxyEvent } from './chatBlocks';
import { handleChatEvent } from './chatProtocol';
import { rememberSessionId, savedSessionId } from './chatStorage';
import type { ChatMessage } from '$lib/types';
import { messageOf } from '$lib/utils/error';

export interface ChatController {
	readonly blocks: ChatBlock[];
	readonly messages: ChatMessage[];
	readonly sessions: ChatSession[];
	readonly currentId: string;
	readonly pending: boolean;
	readonly error: string | null;
	readonly streamText: string;
	readonly toolCalls: ChatBlock[];
	readonly state: chatStateResponse | null;
	readonly stateError: string | null;
	/** The block index carrying the "Copied" badge, or -1 for none. */
	copiedIndex: number;
	start(): Promise<void>;
	refreshState(): Promise<void>;
	refreshSessions(): Promise<void>;
	switchSession(id: string): Promise<void>;
	newChat(): void;
	removeSession(id: string): Promise<void>;
	renameSession(id: string, title: string): Promise<void>;
	send(text: string): Promise<void>;
	stop(): void;
	dispose(): void;
}

function errorMessage(e: unknown): string {
	return messageOf(
		e,
		'Something went wrong. Check that an AI provider is configured under Settings, then AI.'
	);
}

async function errorFrom(res: Response): Promise<string> {
	return res
		.json()
		.then((body: { error?: string }) => body.error || `Request failed: ${res.status}`)
		.catch(() => `Request failed: ${res.status}`);
}

function newKey(): string {
	if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
		return crypto.randomUUID();
	}
	return `turn-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

class ChatState implements ChatController {
	private blocksState = $state<ChatBlock[]>([]);
	private sessionsState = $state<ChatSession[]>([]);
	private currentIdState = $state('');
	private pendingState = $state(false);
	private errorState = $state<string | null>(null);
	private copiedIndexState = $state(-1);
	private stateValue = $state<chatStateResponse | null>(null);
	private stateErrorValue = $state<string | null>(null);
	private toolSeq = 0;
	private blockSeq = 0;
	private stateTimer: ReturnType<typeof setTimeout> | null = null;
	private liveRequest: AbortController | null = null;
	private sessionsReady = false;

	get blocks(): ChatBlock[] {
		return this.blocksState;
	}

	get messages(): ChatMessage[] {
		return this.blocksState
			.filter((block) => block.type === 'user' || block.type === 'assistant')
			.map((block) => ({
				role: block.type === 'user' ? 'user' : 'assistant',
				content: block.text ?? ''
			}));
	}

	get sessions(): ChatSession[] {
		return this.sessionsState;
	}

	get currentId(): string {
		return this.currentIdState;
	}

	get pending(): boolean {
		return this.pendingState;
	}

	get error(): string | null {
		return this.errorState;
	}

	get streamText(): string {
		const streaming = [...this.blocksState]
			.reverse()
			.find((block) => block.type === 'assistant' && block.streaming);
		return streaming?.text ?? '';
	}

	get toolCalls(): ChatBlock[] {
		return this.blocksState.filter((block) => block.type === 'tool');
	}

	get state(): chatStateResponse | null {
		return this.stateValue;
	}

	get stateError(): string | null {
		return this.stateErrorValue;
	}

	get copiedIndex(): number {
		return this.copiedIndexState;
	}

	set copiedIndex(value: number) {
		this.copiedIndexState = value;
	}

	async start() {
		await this.refreshState();
		if (!this.sessionsReady) await this.refreshSessions();
		await this.maybeRestoreSession();
	}

	private async maybeRestoreSession() {
		if (this.currentIdState || this.stateValue?.state !== 'ready') return;
		const saved = savedSessionId();
		if (saved) await this.switchSession(saved);
	}

	async refreshState() {
		if (this.stateTimer) {
			clearTimeout(this.stateTimer);
			this.stateTimer = null;
		}
		try {
			const next = await getChatState();
			this.stateValue = next;
			this.stateErrorValue = null;
			if (next.state === 'starting' || next.state === 'error') {
				this.stateTimer = setTimeout(() => void this.refreshState(), 2000);
			}
			if (next.state === 'ready') {
				if (!this.sessionsReady) await this.refreshSessions();
				this.sessionsReady = true;
				await this.maybeRestoreSession();
			} else this.sessionsReady = false;
		} catch (e) {
			this.stateErrorValue = errorMessage(e);
			this.stateValue = { state: 'error', error: this.stateErrorValue };
		}
	}

	dispose() {
		if (this.stateTimer) {
			clearTimeout(this.stateTimer);
			this.stateTimer = null;
		}
		this.liveRequest?.abort();
	}

	async refreshSessions() {
		try {
			this.sessionsState = await getChatSessions();
		} catch {
			this.sessionsState = [];
		}
	}

	async switchSession(id: string) {
		this.currentIdState = id;
		rememberSessionId(id);
		this.copiedIndexState = -1;
		this.errorState = null;
		this.blocksState = [];
		if (!id) return;
		try {
			const res = await getChatSessionsId(id);
			// A slower response from an earlier selection must not replace the
			// transcript of the session the page now shows.
			if (this.currentIdState !== id) return;
			const stored = res.blocks ?? res.messages ?? [];
			this.blocksState = storedBlockMap(stored);
		} catch (e) {
			if (this.currentIdState !== id) return;
			this.errorState = errorMessage(e);
		}
	}

	newChat() {
		void this.switchSession('');
	}

	async removeSession(id: string) {
		try {
			await delChatSessionsId(id);
		} catch (e) {
			this.errorState = errorMessage(e);
			return;
		}
		await this.refreshSessions();
		if (id === this.currentIdState) await this.switchSession('');
	}

	async renameSession(id: string, title: string) {
		try {
			const res = await patchChatSessionsId(id, { title });
			this.sessionsState = this.sessionsState.map((session) =>
				session.id === id ? res.session : session
			);
		} catch (e) {
			this.errorState = errorMessage(e);
		}
	}

	appendBlock(block: ChatBlock) {
		this.blocksState = [...this.blocksState, block];
	}

	streamingAssistant(): ChatBlock {
		const current = [...this.blocksState]
			.reverse()
			.find((block) => block.type === 'assistant' && block.streaming);
		if (current) return current;
		const created: ChatBlock = {
			id: `assistant-${++this.blockSeq}`,
			type: 'assistant',
			text: '',
			streaming: true
		};
		this.appendBlock(created);
		return created;
	}

	updateBlock(id: string, patch: Partial<ChatBlock>) {
		this.blocksState = this.blocksState.map((block) =>
			block.id === id ? { ...block, ...patch } : block
		);
	}

	finishStreaming() {
		this.blocksState = this.blocksState.map((block) =>
			block.streaming ? { ...block, streaming: false } : block
		);
	}

	// adoptSession makes the list follow the session the server just minted.
	adoptSession(id: string) {
		this.currentIdState = id;
		rememberSessionId(id);
		if (!this.sessionsState.some((session) => session.id === id)) void this.refreshSessions();
	}

	allBlocks(): ChatBlock[] {
		return this.blocksState;
	}

	setError(message: string) {
		this.errorState = message;
	}

	reloadCurrent() {
		if (this.currentIdState) void this.switchSession(this.currentIdState);
	}

	nextId(prefix: string): string {
		if (prefix === 'tool') return `tool-${++this.toolSeq}`;
		return `${prefix}-${++this.blockSeq}`;
	}

	handleEvent(evt: ProxyEvent) {
		handleChatEvent(this, evt);
	}

	parseEvents(raw: string) {
		for (const line of raw.split('\n')) {
			if (!line.startsWith('data:')) continue;
			try {
				this.handleEvent(JSON.parse(line.slice(5).trim()));
			} catch {
				// Ignore malformed frames; the next frame still renders.
			}
		}
	}

	async readStream(res: Response) {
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
				this.parseEvents(buf.slice(0, sep));
				buf = buf.slice(sep + 2);
				sep = buf.indexOf('\n\n');
			}
		}
	}

	async streamTurn(request: (signal: AbortSignal) => Promise<Response>) {
		this.errorState = null;
		this.copiedIndexState = -1;
		this.pendingState = true;
		this.liveRequest = new AbortController();
		try {
			const res = await request(this.liveRequest.signal);
			if (!res.ok || !res.body) {
				this.errorState = await errorFrom(res);
				return;
			}
			await this.readStream(res);
		} catch (e) {
			if (!this.liveRequest?.signal.aborted) this.errorState = errorMessage(e);
		} finally {
			this.finishStreaming();
			this.pendingState = false;
			this.liveRequest = null;
		}
	}

	async send(text: string) {
		const prompt = text.trim();
		if (!prompt || this.pendingState) return;
		if (this.stateValue && this.stateValue.state !== 'ready') return;
		this.appendBlock({
			id: `user-${++this.blockSeq}`,
			type: 'user',
			text: prompt
		});
		const key = newKey();
		await this.streamTurn((signal) =>
			fetch('/api/chat/turns', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key },
				body: JSON.stringify({ session_id: this.currentIdState, message: prompt }),
				signal
			})
		);
	}

	stop() {
		this.liveRequest?.abort();
	}
}

/** The one state machine both Chat views render. */
export function createChatController(): ChatController {
	return new ChatState();
}
