// SPDX-License-Identifier: AGPL-3.0-only
import { readFileSync } from 'node:fs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { allowedApprovalChoices, storedBlockMap } from '../chatBlocks';
import { createChatController } from '../chatController.svelte';

function jsonResponse(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { 'content-type': 'application/json' }
	});
}

function sseResponse(frames: string[]): Response {
	const encoder = new TextEncoder();
	const stream = new ReadableStream<Uint8Array>({
		start(controller) {
			controller.enqueue(encoder.encode(frames.join('')));
			controller.close();
		}
	});
	return new Response(stream, {
		status: 200,
		headers: { 'content-type': 'text/event-stream' }
	});
}

function frame(value: unknown): string {
	return `data: ${JSON.stringify(value)}\n\n`;
}

function memoryStorage() {
	const data = new Map<string, string>();
	return {
		getItem: (key: string) => data.get(key) ?? null,
		setItem: (key: string, value: string) => void data.set(key, value),
		removeItem: (key: string) => void data.delete(key),
		clear: () => data.clear()
	};
}

beforeEach(() => {
	vi.stubGlobal('sessionStorage', memoryStorage());
});

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('approval choices and stored decisions', () => {
	it('never offers always and removes session for destructive tools', () => {
		expect(allowedApprovalChoices(['once', 'session', 'always', 'deny'])).toEqual([
			'once',
			'session',
			'deny'
		]);
		expect(allowedApprovalChoices(['once', 'session', 'always', 'deny'], 'destructive')).toEqual([
			'once',
			'deny'
		]);
	});

	it('keeps the stored decision line and collapses the approval card', () => {
		const blocks = storedBlockMap([
			{
				id: 'a1',
				type: 'approval',
				request_id: 'r1',
				title: 'Uninstall Immich',
				choices: ['once', 'deny']
			},
			{ id: 'a2', type: 'approval_answered', request_id: 'r1', choice: 'deny' }
		]);
		expect(blocks).toHaveLength(1);
		expect(blocks[0]).toMatchObject({ type: 'approval', requestId: 'r1', choice: 'deny' });
	});
});

const approvalCardSource = readFileSync(
	new URL('../ChatApprovalCard.svelte', import.meta.url).pathname,
	'utf8'
);

describe('ChatApprovalCard visible contract', () => {
	it('moves focus to Deny and leaves every choice reachable by keyboard', () => {
		expect(approvalCardSource).toMatch(/denyButton\?\.focus\(\)/);
		expect(approvalCardSource).toMatch(/bind:this=\{denyButton\}/);
		expect(approvalCardSource).toMatch(/if \(choice === 'deny'\)/);
		expect(approvalCardSource).toMatch(/<button[\s\S]*?type="button"/);
		expect(approvalCardSource).not.toMatch(/tabindex="-1"/);
		expect(approvalCardSource).not.toMatch(/key === 'Escape'|onkeydown/);
	});

	it('renders a terminal command in a monospace block', () => {
		expect(approvalCardSource).toMatch(/<pre class="tool-command">\{block\.command\}<\/pre>/);
		expect(approvalCardSource).toMatch(/\.tool-command\s*\{[\s\S]*?font-family:\s*var\(--font-mono\)/);
	});

	it('shows the Settings link when agent changes are off', () => {
		expect(approvalCardSource).toMatch(/\{#if block\.capabilityOff\}/);
		expect(approvalCardSource).toMatch(/Agent changes are off\./);
		expect(approvalCardSource).toMatch(/href=\{resolve\('\/settings\/ai'\)\}/);
		expect(approvalCardSource).toMatch(/Open Settings/);
	});
});

describe('chatController approval tracking', () => {
	it('keeps two requests by request_id and answers only the matching one', async () => {
		const calls: { url: string; body?: unknown }[] = [];
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					frame({ type: 'session', id: 's1' }),
					frame({ type: 'run_state', status: 'running', run_id: 'run-1' }),
					frame({
						type: 'approval',
						request_id: 'r1',
						run_id: 'run-1',
						title: 'Uninstall Immich',
						app: 'bloud-mcp',
						display: 'Bloud MCP',
						tier: 'destructive',
						effect: 'Removes Immich.',
						choices: ['once', 'deny']
					}),
					frame({
						type: 'approval',
						request_id: 'r2',
						run_id: 'run-1',
						title: 'Install Immich',
						app: 'bloud-mcp',
						display: 'Bloud MCP',
						tier: 'change',
						effect: 'Installs Immich.',
						choices: ['once', 'session', 'deny']
					})
				]);
			}
			if (url === '/api/chat/runs/run-1/approval') {
				const body = JSON.parse(String(init?.body ?? '{}'));
				calls.push({ url, body });
				return jsonResponse({ request_id: body.request_id, choice: body.choice });
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		const stream = chat.send('remove immich');
		await new Promise((resolve) => setTimeout(resolve, 0));

		expect(chat.blocks.filter((block) => block.type === 'approval')).toHaveLength(2);
		expect(chat.waitingForApproval).toBe(true);
		await chat.answerApproval('r2', 'session');
		expect(calls[0]).toEqual({
			url: '/api/chat/runs/run-1/approval',
			body: { request_id: 'r2', choice: 'session' }
		});
		expect(chat.blocks.find((block) => block.requestId === 'r1')?.choice).toBeUndefined();
		expect(chat.blocks.find((block) => block.requestId === 'r2')?.choice).toBe('session');
		chat.dispose();
		await stream.catch(() => {});
	});

	it('keeps the composer pending while an approval waits after the stream closes', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					frame({ type: 'session', id: 's1' }),
					frame({ type: 'run_state', status: 'waiting_for_approval', run_id: 'run-1' }),
					frame({
						type: 'approval',
						request_id: 'r1',
						run_id: 'run-1',
						title: 'Uninstall Immich',
						choices: ['once', 'deny']
					})
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('remove immich');

		expect(chat.waitingForApproval).toBe(true);
		expect(chat.pending).toBe(true);
		chat.dispose();
	});
});

function statusFetch(url: string): Response {
	if (url === '/api/chat/state') return jsonResponse({ state: 'ready' });
	if (url === '/api/chat/sessions') return jsonResponse([{ id: 's1', title: 'Mine' }]);
	if (url === '/api/chat/sessions/s1') {
		return jsonResponse({
			session: { id: 's1' },
			blocks: [{ id: 'u1', type: 'user', text: 'remove immich' }]
		});
	}
	if (url === '/api/chat/runs/run-1') {
		return jsonResponse({
			run_id: 'run-1',
			status: 'waiting_for_approval',
			approval: {
				request_id: 'r1',
				run_id: 'run-1',
				title: 'Uninstall Immich',
				description: 'remove app',
				effect: 'Removes Immich and its containers. Its data stays on disk.',
				choices: ['once', 'deny'],
				app: 'bloud-mcp',
				display: 'Bloud MCP',
				tier: 'destructive',
				command: 'rm -rf /tmp/x'
			}
		});
	}
	throw new Error(`unexpected ${url}`);
}

describe('chatController approval recovery and stop', () => {
	it('restores a pending approval from run status after reload', async () => {
		vi.stubGlobal('fetch', vi.fn(async (url: string) => statusFetch(url)));
		sessionStorage.setItem('bloud.chat.current', 's1');
		sessionStorage.setItem('bloud.chat.run.s1', 'run-1');
		const chat = createChatController();

		await chat.start();

		const approval = chat.blocks.find((block) => block.type === 'approval');
		expect(approval).toMatchObject({
			requestId: 'r1',
			title: 'Uninstall Immich',
			command: 'rm -rf /tmp/x',
			choices: ['once', 'deny']
		});
		expect(chat.waitingForApproval).toBe(true);
		expect(chat.pending).toBe(true);
		chat.dispose();
	});

	it('stop posts the stop route and marks the waiting card cancelled', async () => {
		const calls: string[] = [];
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					frame({ type: 'session', id: 's1' }),
					frame({ type: 'run_state', status: 'running', run_id: 'run-1' }),
					frame({
						type: 'approval',
						request_id: 'r1',
						run_id: 'run-1',
						title: 'Uninstall Immich',
						choices: ['once', 'deny']
					})
				]);
			}
			if (url === '/api/chat/runs/run-1/stop') {
				calls.push(url);
				return jsonResponse({ status: 'cancelled' });
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		const stream = chat.send('remove immich');
		await new Promise((resolve) => setTimeout(resolve, 0));

		await chat.stop();
		const approval = chat.blocks.find((block) => block.type === 'approval');
		expect(calls).toEqual(['/api/chat/runs/run-1/stop']);
		expect(approval?.cancelled).toBe(true);
		expect(chat.waitingForApproval).toBe(false);
		chat.dispose();
		await stream.catch(() => {});
	});
});


describe('chatController stop failure', () => {
	async function pendingChat(stopResponse: () => Promise<Response> | Response) {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					frame({ type: 'session', id: 's1' }),
					frame({ type: 'run_state', status: 'running', run_id: 'run-1' }),
					frame({
						type: 'approval',
						request_id: 'r1',
						run_id: 'run-1',
						title: 'Uninstall Immich',
						choices: ['once', 'deny']
					})
				]);
			}
			if (url === '/api/chat/runs/run-1/stop') return stopResponse();
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		const stream = chat.send('remove immich');
		await new Promise((resolve) => setTimeout(resolve, 0));
		return { chat, stream };
	}

	it('keeps the pending approval when the stop route rejects it', async () => {
		const { chat, stream } = await pendingChat(() =>
			jsonResponse({ error: 'the stop request failed' }, 503)
		);
		await chat.stop();
		const approval = chat.blocks.find((block) => block.type === 'approval');
		expect(approval?.cancelled).toBeUndefined();
		expect(chat.waitingForApproval).toBe(true);
		expect(chat.error).toBe('the stop request failed');
		chat.dispose();
		await stream.catch(() => {});
	});

	it('keeps the pending approval when the stop request cannot be sent', async () => {
		const { chat, stream } = await pendingChat(() => Promise.reject(new Error('network down')));
		await chat.stop();
		const approval = chat.blocks.find((block) => block.type === 'approval');
		expect(approval?.cancelled).toBeUndefined();
		expect(chat.waitingForApproval).toBe(true);
		expect(chat.error).toContain('network down');
		chat.dispose();
		await stream.catch(() => {});
	});
});
