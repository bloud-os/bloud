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
import { answerApproval, stopRun } from './chatApprovalActions';
import {
	clearCurrentRun,
	messageFor,
	rememberCurrentRun,
	restoreRun,
	streamTurn,
	type ChatRunHost
} from './chatRunFlow';
import { rememberRunId } from './chatStorage';
import type { ChatMessage } from '$lib/types';

export interface ChatController {
	readonly blocks: ChatBlock[];
	readonly messages: ChatMessage[];
	readonly sessions: ChatSession[];
	readonly currentId: string;
	readonly pending: boolean;
	readonly waitingForApproval: boolean;
	readonly answeringRequestId: string | null;
	readonly error: string | null;
	readonly streamText: string;
	readonly toolCalls: ChatBlock[];
	readonly state: chatStateResponse | null;
	readonly stateError: string | null;
	/** The block index carrying the "Copied" badge, or -1 for none. */
	copiedIndex: number;
	start(sessionId?: string): Promise<void>;
	refreshState(): Promise<void>;
	refreshSessions(): Promise<void>;
	switchSession(id: string): Promise<void>;
	newChat(): void;
	removeSession(id: string): Promise<void>;
	renameSession(id: string, title: string): Promise<void>;
	send(text: string): Promise<void>;
	stop(): Promise<void>;
	answerApproval(requestId: string, choice: string): Promise<void>;
	dispose(): void;
}

function newKey(): string {
	if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
		return crypto.randomUUID();
	}
	return `turn-${Date.now()}-${Math.random().toString(36).slice(2)}`;
}

class ChatState implements ChatController, ChatRunHost {
	private blocksState = $state<ChatBlock[]>([]);
	private sessionsState = $state<ChatSession[]>([]);
	private currentIdState = $state('');
	private pendingState = $state(false);
	private errorState = $state<string | null>(null);
	private copiedIndexState = $state(-1);
	private stateValue = $state<chatStateResponse | null>(null);
	private stateErrorValue = $state<string | null>(null);
	private answeringRequestState = $state<string | null>(null);
	private activeRunIdState = $state('');
	private toolSeq = 0;
	private blockSeq = 0;
	private stateTimer: ReturnType<typeof setTimeout> | null = null;
	private liveRequest: AbortController | null = null;
	private sessionsReady = false;
	private startupSessionId = '';

	get blocks(): ChatBlock[] {
		return this.blocksState;
	}

	setBlocks = (blocks: ChatBlock[]) => {
		this.blocksState = blocks;
	};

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
		return this.pendingState || this.waitingForApproval;
	}

	setPending = (value: boolean) => {
		this.pendingState = value;
	};

	get waitingForApproval(): boolean {
		return this.blocksState.some(
			(block) => block.type === 'approval' && !block.choice && !block.cancelled && !block.capabilityOff
		);
	}

	get answeringRequestId(): string | null {
		return this.answeringRequestState;
	}

	getAnswering = (): string | null => this.answeringRequestState;

	setAnswering = (value: string | null) => {
		this.answeringRequestState = value;
	};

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

	setCopiedIndex = (value: number) => {
		this.copiedIndexState = value;
	};

	getLiveRequest = (): AbortController | null => this.liveRequest;

	setLiveRequest = (value: AbortController | null) => {
		this.liveRequest = value;
	};

	getActiveRunId = (): string => this.activeRunIdState;

	setActiveRunId = (value: string) => {
		this.activeRunIdState = value;
	};

	async start(sessionId = '') {
		this.startupSessionId = sessionId;
		await this.refreshState();
		if (!this.sessionsReady) await this.refreshSessions();
	}

	private async maybeRestoreSession() {
		if (this.currentIdState || this.stateValue?.state !== 'ready' || !this.startupSessionId) return;
		await this.switchSession(this.startupSessionId);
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
			this.stateErrorValue = messageFor(e);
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
		this.startupSessionId = '';
		this.liveRequest?.abort();
		this.liveRequest = null;
		this.pendingState = false;
		this.answeringRequestState = null;
		this.currentIdState = id;
		this.copiedIndexState = -1;
		this.errorState = null;
		this.activeRunIdState = '';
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
			this.errorState = messageFor(e);
		}
		await restoreRun(this, id);
	}

	newChat() {
		void this.switchSession('');
	}

	async removeSession(id: string) {
		try {
			await delChatSessionsId(id);
		} catch (e) {
			this.errorState = messageFor(e);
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
			this.errorState = messageFor(e);
		}
	}

	appendBlock(block: ChatBlock, beforeId = '') {
		const i = beforeId ? this.blocksState.findIndex((b) => b.id === beforeId) : -1;
		const at = i < 0 ? this.blocksState.length : i;
		this.blocksState = [...this.blocksState.slice(0, at), block, ...this.blocksState.slice(at)];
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
		if (this.activeRunIdState) rememberRunId(id, this.activeRunIdState);
		if (!this.sessionsState.some((session) => session.id === id)) void this.refreshSessions();
	}

	allBlocks(): ChatBlock[] {
		return this.blocksState;
	}

	setError = (message: string | null) => {
		this.errorState = message;
	};

	reloadCurrent() {
		if (this.currentIdState) void this.switchSession(this.currentIdState);
	}

	nextId(prefix: string): string {
		if (prefix === 'tool') return `tool-${++this.toolSeq}`;
		return `${prefix}-${++this.blockSeq}`;
	}

	handleEvent(evt: ProxyEvent) {
		if (evt.run_id) rememberCurrentRun(this, evt.run_id);
		if (evt.type === 'approval_answered') this.answeringRequestState = null;
		handleChatEvent(this, evt);
		if (evt.type === 'done' || evt.type === 'error') {
			clearCurrentRun(this);
			this.answeringRequestState = null;
		}
	}

	async send(text: string) {
		const prompt = text.trim();
		if (!prompt || this.pending) return;
		if (this.stateValue && this.stateValue.state !== 'ready') return;
		this.appendBlock({
			id: `user-${++this.blockSeq}`,
			type: 'user',
			text: prompt
		});
		const key = newKey();
		await streamTurn(this, (signal) =>
			fetch('/api/chat/turns', {
				method: 'POST',
				headers: { 'Content-Type': 'application/json', 'Idempotency-Key': key },
				body: JSON.stringify({ session_id: this.currentIdState, message: prompt }),
				signal
			})
		);
	}

	stop() {
		return stopRun(this);
	}

	answerApproval(requestId: string, choice: string) {
		return answerApproval(this, requestId, choice);
	}
}

/** The one state machine both Chat views render. */
export function createChatController(): ChatController {
	return new ChatState();
}
