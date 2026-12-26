// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The chat turns and sessions both chat views share.
 *
 * The page owns one controller for its lifetime, so a conversation survives a
 * switch between the classic and next look. The controller keeps the existing
 * generated client calls, the SSE parsing, and the session rules unchanged.
 */

import {
	delChatSessionsId,
	getChatSessions,
	getChatSessionsId,
	postChat,
	postChatSessionsIdRegenerate
} from '$lib/clients/generated/client';
import type { ChatSession, ErrorResponse } from '$lib/clients/generated/types';
import type { ChatMessage } from '$lib/types';
import { messageOf } from '$lib/utils/error';

export interface ToolCall {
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

export interface ChatController {
	readonly messages: ChatMessage[];
	readonly sessions: ChatSession[];
	readonly currentId: string;
	readonly pending: boolean;
	readonly error: string | null;
	readonly streamText: string;
	readonly toolCalls: ToolCall[];
	/** The message index carrying the "Copied" badge, or -1 for none. */
	copiedIndex: number;
	refreshSessions(): Promise<void>;
	switchSession(id: string): Promise<void>;
	newChat(): void;
	removeSession(id: string): Promise<void>;
	send(text: string): Promise<void>;
	regenerate(): Promise<void>;
	stop(): void;
}

function errorMessage(e: unknown): string {
	return messageOf(
		e,
		'Something went wrong. Check that an AI provider is configured under Settings, then AI.'
	);
}

function errorFrom(res: Response): Promise<string> {
	return res
		.json()
		.then((body: Partial<ErrorResponse>) => body.error || `Request failed: ${res.status}`)
		.catch(() => `Request failed: ${res.status}`);
}

class ChatState implements ChatController {
	private messagesState = $state<ChatMessage[]>([]);
	private sessionsState = $state<ChatSession[]>([]);
	private currentIdState = $state('');
	private pendingState = $state(false);
	private errorState = $state<string | null>(null);
	private copiedIndexState = $state(-1);
	private streamTextState = $state('');
	private toolCallsState = $state<ToolCall[]>([]);
	private toolSeq = 0;
	// Plain state, not runes: the template never reads it, only the handlers do.
	private liveRequest: AbortController | null = null;

	get messages(): ChatMessage[] {
		return this.messagesState;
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
		return this.streamTextState;
	}

	get toolCalls(): ToolCall[] {
		return this.toolCallsState;
	}

	get copiedIndex(): number {
		return this.copiedIndexState;
	}

	set copiedIndex(value: number) {
		this.copiedIndexState = value;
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
		this.streamTextState = '';
		this.copiedIndexState = -1;
		if (!id) {
			this.messagesState = [];
			return;
		}
		try {
			const res = await getChatSessionsId(id);
			this.messagesState = res.messages.map((m) => ({
				role: m.role as ChatMessage['role'],
				content: m.content
			}));
		} catch (e) {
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

	// finishStream commits the streamed answer and refreshes the session list.
	private finishStream() {
		if (this.streamTextState) {
			this.messagesState = [
				...this.messagesState,
				{ role: 'assistant', content: this.streamTextState }
			];
		}
		this.streamTextState = '';
		this.toolCallsState = [];
		void this.refreshSessions();
	}

	// adoptSession makes the list follow the session the server just minted.
	private adoptSession(id: string) {
		this.currentIdState = id;
		if (!this.sessionsState.some((s) => s.id === id)) void this.refreshSessions();
	}

	// One SSE event from the stream.
	private handleEvent(evt: ChatEvent) {
		switch (evt.type) {
			case 'session':
				if (evt.id) this.adoptSession(evt.id);
				break;
			case 'delta':
				this.streamTextState += evt.text ?? '';
				break;
			case 'tool':
				this.toolCallsState = [
					...this.toolCallsState,
					{
						id: ++this.toolSeq,
						name: evt.name ?? '',
						app: evt.app,
						display: evt.display,
						tool: evt.tool
					}
				];
				break;
			case 'done':
				this.finishStream();
				break;
			case 'error':
				this.errorState = evt.message ?? 'The assistant failed to answer.';
				this.toolCallsState = [];
				break;
		}
	}

	private parseEvents(raw: string) {
		for (const line of raw.split('\n')) {
			if (!line.startsWith('data:')) continue;
			this.handleEvent(JSON.parse(line.slice(5).trim()));
		}
	}

	private async readStream(res: Response) {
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

	// streamTurn carries one turn to its end: the request stays live until the
	// stream closes, and an abort keeps the text that already arrived.
	private async streamTurn(request: (signal: AbortSignal) => Promise<Response>) {
		this.errorState = null;
		this.streamTextState = '';
		this.toolCallsState = [];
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
			this.handleTurnFailure(e);
		} finally {
			this.pendingState = false;
			this.liveRequest = null;
		}
	}

	private handleTurnFailure(e: unknown) {
		if (this.liveRequest?.signal.aborted) {
			if (this.streamTextState) {
				this.messagesState = [
					...this.messagesState,
					{ role: 'assistant', content: this.streamTextState }
				];
			}
			this.toolCallsState = [];
			this.streamTextState = '';
			return;
		}
		this.errorState = errorMessage(e);
		this.toolCallsState = [];
	}

	async send(text: string) {
		const prompt = text.trim();
		if (!prompt || this.pendingState) return;
		this.messagesState = [...this.messagesState, { role: 'user', content: prompt }];
		await this.streamTurn((signal) =>
			postChat({ session_id: this.currentIdState, message: prompt }, signal)
		);
	}

	async regenerate() {
		if (!this.currentIdState || this.pendingState) return;
		const last = this.messagesState[this.messagesState.length - 1];
		if (!last || last.role !== 'assistant') return;
		this.messagesState = this.messagesState.slice(0, -1);
		await this.streamTurn((signal) => postChatSessionsIdRegenerate(this.currentIdState, signal));
	}

	stop() {
		this.liveRequest?.abort();
	}
}

/** The one state machine both Chat views render. */
export function createChatController(): ChatController {
	return new ChatState();
}
