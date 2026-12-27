// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The chat SSE event reducer. It maps one validated proxy event onto the
 * controller's block list and service callbacks.
 */

import { findStoredTool, mergeToolPatch, type ChatBlock, type ProxyEvent } from './chatBlocks';

export interface ChatEventHost {
	allBlocks(): ChatBlock[];
	appendBlock(block: ChatBlock, beforeId?: string): void;
	updateBlock(id: string, patch: Partial<ChatBlock>): void;
	finishStreaming(): void;
	streamingAssistant(): ChatBlock;
	adoptSession(id: string): void;
	refreshSessions(): Promise<void>;
	setError(message: string): void;
	reloadCurrent(): void;
	nextId(prefix: string): string;
}

interface TurnTracker {
	start: number;
	active: boolean;
}

const turnTrackers = new WeakMap<ChatEventHost, TurnTracker>();

function turnTracker(host: ChatEventHost): TurnTracker {
	let tracker = turnTrackers.get(host);
	if (!tracker) {
		tracker = { start: 0, active: false };
		turnTrackers.set(host, tracker);
	}
	return tracker;
}

function startTurn(host: ChatEventHost) {
	const tracker = turnTracker(host);
	if (!tracker.active) {
		tracker.start = host.allBlocks().length;
		tracker.active = true;
	}
}

function onSession(host: ChatEventHost, evt: ProxyEvent) {
	if (evt.id) host.adoptSession(evt.id);
	const tracker = turnTracker(host);
	tracker.start = host.allBlocks().length;
	tracker.active = true;
}

function onDelta(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	const block = host.streamingAssistant();
	host.updateBlock(block.id, { text: (block.text ?? '') + (evt.text ?? '') });
}

function reconcileCommentary(host: ChatEventHost, evt: ProxyEvent): boolean {
	const text = (evt.text ?? '').trim();
	if (!text) return false;
	const turn = host.allBlocks().slice(turnTracker(host).start);
	// Hermes can stream a mid-turn comment as assistant deltas first and send
	// the commentary event after the stream block was closed by a tool call.
	// Match the last assistant block in the turn, streaming or not.
	const streamed = [...turn]
		.reverse()
		.find(
			(block) =>
				block.type === 'assistant' &&
				((block.text ?? '').trim() === text || block.streaming)
		);
	if (streamed && (streamed.text ?? '').trim() === text) {
		host.updateBlock(streamed.id, { type: 'commentary', streaming: false });
		return true;
	}
	const duplicate = [...turn]
		.reverse()
		.find((block) => block.type === 'commentary' && (block.text ?? '').trim() === text);
	return Boolean(duplicate);
}

function findReasoningBlock(host: ChatEventHost, evt: ProxyEvent): ChatBlock | undefined {
	const text = evt.text ?? '';
	const blocks = host.allBlocks();
	const byId = evt.message_id
		? blocks.find((block) => block.type === 'reasoning' && block.messageId === evt.message_id)
		: undefined;
	return (
		byId ??
		[...blocks]
			.reverse()
			.find(
				(block) =>
					block.type === 'reasoning' &&
					Boolean(block.text) &&
					(text === block.text || text.includes(block.text ?? ''))
			)
	);
}

function reconcileReasoning(host: ChatEventHost, evt: ProxyEvent): boolean {
	const existing = findReasoningBlock(host, evt);
	if (!existing) return false;
	host.updateBlock(existing.id, {
		text: evt.text ?? '',
		messageId: evt.message_id ?? existing.messageId
	});
	return true;
}

function onReasoning(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	if (reconcileReasoning(host, evt)) return;
	const block: ChatBlock = {
		id: host.nextId('reasoning'),
		type: 'reasoning',
		text: evt.text ?? '',
		messageId: evt.message_id
	};
	// Hermes can deliver reasoning after the answer streamed. Keep it above the answer.
	const assistant = host
		.allBlocks()
		.slice(turnTracker(host).start)
		.reverse()
		.find((candidate) => candidate.type === 'assistant');
	host.appendBlock(block, assistant?.id);
}

function onTextBlock(host: ChatEventHost, type: 'commentary' | 'reasoning', evt: ProxyEvent) {
	if (type === 'reasoning') {
		onReasoning(host, evt);
		return;
	}
	startTurn(host);
	if (reconcileCommentary(host, evt)) return;
	host.finishStreaming();
	host.appendBlock({
		id: host.nextId(type),
		type,
		text: evt.text ?? '',
		messageId: evt.message_id
	});
}

function onToolStarted(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	host.finishStreaming();
	applyTool(host, evt, 'running');
}

function onToolCompleted(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	applyTool(host, evt, evt.error ? 'error' : 'completed');
}

function applyTool(host: ChatEventHost, evt: ProxyEvent, status: string) {
	const existing = findStoredTool(host.allBlocks(), evt);
	const patch = mergeToolPatch(existing, evt, status);
	if (existing) {
		host.updateBlock(existing.id, patch);
		return;
	}
	host.appendBlock({ id: evt.tool_call_id || host.nextId('tool'), type: 'tool', ...patch });
}

function approvalPatch(evt: ProxyEvent) {
	return {
		requestId: evt.request_id,
		runId: evt.run_id,
		title: evt.title,
		description: evt.description,
		preview: evt.preview,
		command: evt.command,
		effect: evt.effect,
		choices: evt.choices,
		app: evt.app,
		display: evt.display,
		icon: evt.icon,
		tool: evt.tool,
		name: evt.name,
		tier: evt.tier,
		capabilityOff: evt.capability_off,
		reason: evt.reason
	};
}

function onApproval(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	host.finishStreaming();
	const existing = evt.request_id
		? host
				.allBlocks()
				.find((block) => block.type === 'approval' && block.requestId === evt.request_id)
		: undefined;
	if (existing) {
		host.updateBlock(existing.id, approvalPatch(evt));
		return;
	}
	host.appendBlock({
		id: `approval-${evt.request_id ?? host.nextId('approval')}`,
		type: 'approval',
		...approvalPatch(evt)
	});
}

function onApprovalAnswered(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	const target = host.allBlocks().find(
		(block) => block.type === 'approval' && block.requestId === evt.request_id
	);
	if (target) host.updateBlock(target.id, { choice: evt.choice });
}

function onDone(host: ChatEventHost, evt: ProxyEvent) {
	host.finishStreaming();
	if (evt.cancelled) {
		for (const block of host.allBlocks()) {
			if (block.type === 'approval' && !block.choice) {
				host.updateBlock(block.id, { cancelled: true });
			}
		}
	}
	const tracker = turnTracker(host);
	if (!tracker.active) {
		tracker.start = host.allBlocks().length;
	}
	const hasText = host
		.allBlocks()
		.slice(tracker.start)
		.some((block) => block.type === 'assistant' && block.text);
	if (evt.output && !hasText) {
		host.appendBlock({ id: host.nextId('assistant'), type: 'assistant', text: evt.output });
	}
	tracker.active = false;
	tracker.start = host.allBlocks().length;
	host.refreshSessions();
}

function onError(host: ChatEventHost, evt: ProxyEvent) {
	startTurn(host);
	host.finishStreaming();
	host.setError(evt.message ?? 'The assistant failed to answer.');
}

function onResync(host: ChatEventHost) {
	host.reloadCurrent();
}

type Handler = (host: ChatEventHost, evt: ProxyEvent) => void;

const HANDLERS: Record<string, Handler> = {
	session: onSession,
	delta: onDelta,
	commentary: (host, evt) => onTextBlock(host, 'commentary', evt),
	reasoning: (host, evt) => onTextBlock(host, 'reasoning', evt),
	tool_started: onToolStarted,
	tool_completed: onToolCompleted,
	approval: onApproval,
	approval_answered: onApprovalAnswered,
	done: onDone,
	error: onError,
	resync: onResync
};

export function handleChatEvent(host: ChatEventHost, evt: ProxyEvent) {
	const handler = HANDLERS[evt.type ?? ''];
	if (handler) handler(host, evt);
}
