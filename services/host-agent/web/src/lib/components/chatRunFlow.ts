// SPDX-License-Identifier: AGPL-3.0-only
/** Run recovery, stream parsing, and approval answers shared with the controller. */

import { getChatSessionsId } from '$lib/clients/generated/client';
import { storedBlockMap, type ChatBlock, type ProxyEvent } from './chatBlocks';
import {
	clearLastEventId,
	clearRunId,
	rememberLastEventId,
	rememberRunId,
	savedLastEventId,
	savedRunId
} from './chatStorage';
import { messageOf } from '$lib/utils/error';

export interface ChatRunHost {
	readonly currentId: string;
	readonly blocks: ChatBlock[];
	setBlocks(blocks: ChatBlock[]): void;
	appendBlock(block: ChatBlock): void;
	updateBlock(id: string, patch: Partial<ChatBlock>): void;
	finishStreaming(): void;
	setPending(value: boolean): void;
	setError(value: string | null): void;
	setAnswering(value: string | null): void;
	getAnswering(): string | null;
	setCopiedIndex(value: number): void;
	getLiveRequest(): AbortController | null;
	setLiveRequest(value: AbortController | null): void;
	getActiveRunId(): string;
	setActiveRunId(value: string): void;
	handleEvent(evt: ProxyEvent): void;
}

export function messageFor(e: unknown): string {
	return messageOf(
		e,
		'Something went wrong. Check that an AI provider is configured under Settings, then AI.'
	);
}

export async function responseError(res: Response): Promise<string> {
	return res
		.json()
		.then((body: { error?: string }) => body.error || `Request failed: ${res.status}`)
		.catch(() => `Request failed: ${res.status}`);
}

function approvalBlockFromStatus(approval: Record<string, unknown>, runId: string): ChatBlock {
	const requestId = String(approval.request_id ?? '');
	return {
		id: `approval-${requestId}`,
		type: 'approval',
		requestId,
		runId: String(approval.run_id ?? runId),
		title: approval.title as string | undefined,
		description: approval.description as string | undefined,
		preview: approval.preview as string | undefined,
		command: approval.command as string | undefined,
		effect: approval.effect as string | undefined,
		choices: approval.choices as string[] | undefined,
		app: approval.app as string | undefined,
		display: approval.display as string | undefined,
		icon: approval.icon as string | undefined,
		tool: approval.tool as string | undefined,
		name: approval.name as string | undefined,
		tier: approval.tier as string | undefined,
		capabilityOff: Boolean(approval.capability_off),
		reason: approval.reason as string | undefined
	};
}

function upsertApproval(host: ChatRunHost, block: ChatBlock) {
	const existing = block.requestId
		? host.blocks.find(
				(prev) => prev.type === 'approval' && prev.requestId === block.requestId
			)
		: undefined;
	if (existing) host.updateBlock(existing.id, block);
	else host.appendBlock(block);
}

async function reloadTranscript(host: ChatRunHost, sessionId: string) {
	try {
		const res = await getChatSessionsId(sessionId);
		if (host.currentId !== sessionId) return;
		const stored = res.blocks ?? res.messages ?? [];
		host.setBlocks(storedBlockMap(stored));
	} catch {
		// The existing transcript stays visible.
	}
}

type runStatusResult = { status?: Record<string, unknown>; notFound?: boolean };

async function loadRunStatus(runId: string): Promise<runStatusResult> {
	try {
		const res = await fetch(`/api/chat/runs/${encodeURIComponent(runId)}`);
		if (res.status === 404) return { notFound: true };
		if (!res.ok) return {};
		return { status: (await res.json()) as Record<string, unknown> };
	} catch {
		return {};
	}
}

function applyWaitingApproval(
	host: ChatRunHost,
	runId: string,
	approval: Record<string, unknown> | undefined
) {
	if (!approval || !approval.request_id) return false;
	const block = approvalBlockFromStatus(approval, runId);
	upsertApproval(host, block);
	host.setPending(true);
	if (block.capabilityOff) void attachRunStream(host, runId);
	return true;
}

function activeRunStatus(status: string): boolean {
	return ['running', 'queued', 'waiting_for_approval', 'starting'].includes(status);
}

async function handleRunStatus(
	host: ChatRunHost,
	sessionId: string,
	runId: string,
	status: Record<string, unknown>
) {
	const approval = status?.approval as Record<string, unknown> | undefined;
	if (applyWaitingApproval(host, runId, approval)) return;
	const runStatus = String(status?.status ?? '');
	if (activeRunStatus(runStatus)) {
		host.setPending(true);
		void attachRunStream(host, runId);
		return;
	}
	clearRunId(sessionId);
	clearLastEventId(sessionId);
	host.setActiveRunId('');
	host.setPending(false);
	if (runStatus) await reloadTranscript(host, sessionId);
}

export async function restoreRun(host: ChatRunHost, sessionId: string) {
	if (host.currentId !== sessionId) return;
	const runId = savedRunId(sessionId);
	if (!runId) return;
	host.setActiveRunId(runId);
	const result = await loadRunStatus(runId);
	if (host.currentId !== sessionId) return;
	if (result.notFound) {
		clearRunId(sessionId);
		clearLastEventId(sessionId);
		host.setActiveRunId('');
		return;
	}
	if (!result.status) return;
	await handleRunStatus(host, sessionId, runId, result.status);
}

export function parseEvents(host: ChatRunHost, raw: string) {
	let eventId = '';
	for (const line of raw.split('\n')) {
		if (line.startsWith('id:')) eventId = line.slice(3).trim();
	}
	if (eventId && host.currentId) rememberLastEventId(host.currentId, eventId);
	for (const line of raw.split('\n')) {
		if (!line.startsWith('data:')) continue;
		try {
			host.handleEvent(JSON.parse(line.slice(5).trim()));
		} catch {
			// Ignore malformed frames; the next frame still renders.
		}
	}
}

export async function readStream(host: ChatRunHost, res: Response) {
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
			parseEvents(host, buf.slice(0, sep));
			buf = buf.slice(sep + 2);
			sep = buf.indexOf('\n\n');
		}
	}
}

export async function streamTurn(
	host: ChatRunHost,
	request: (signal: AbortSignal) => Promise<Response>
) {
	host.setError(null);
	host.setCopiedIndex(-1);
	host.setPending(true);
	const controller = new AbortController();
	host.setLiveRequest(controller);
	try {
		const res = await request(controller.signal);
		if (!res.ok || !res.body) {
			host.setError(await responseError(res));
			return;
		}
		await readStream(host, res);
	} catch (e) {
		if (!controller.signal.aborted) host.setError(messageFor(e));
	} finally {
		if (host.getLiveRequest() === controller) {
			host.finishStreaming();
			host.setPending(false);
			host.setLiveRequest(null);
		}
	}
}

export async function attachRunStream(host: ChatRunHost, runId: string) {
	if (host.getLiveRequest()) return;
	const controller = new AbortController();
	host.setLiveRequest(controller);
	host.setPending(true);
	host.setError(null);
	try {
		const headers: Record<string, string> = {};
		const last = savedLastEventId(host.currentId);
		if (last) headers['Last-Event-ID'] = last;
		const res = await fetch(`/api/chat/runs/${encodeURIComponent(runId)}/events`, {
			headers,
			signal: controller.signal
		});
		if (!res.ok || !res.body) {
			if (!controller.signal.aborted) host.setError(await responseError(res));
			return;
		}
		await readStream(host, res);
	} catch (e) {
		if (!controller.signal.aborted) host.setError(messageFor(e));
	} finally {
		if (host.getLiveRequest() === controller) {
			host.finishStreaming();
			host.setPending(false);
			host.setLiveRequest(null);
		}
	}
}

export function rememberCurrentRun(host: ChatRunHost, runId: string) {
	host.setActiveRunId(runId);
	if (host.currentId) rememberRunId(host.currentId, runId);
}

export function clearCurrentRun(host: ChatRunHost) {
	if (host.currentId) {
		clearRunId(host.currentId);
		clearLastEventId(host.currentId);
	}
	host.setActiveRunId('');
}
