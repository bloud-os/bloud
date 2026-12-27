// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createChatController } from '../chatController.svelte';

function jsonResponse(body: unknown): Response {
	return new Response(JSON.stringify(body), {
		status: 200,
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

afterEach(() => {
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

describe('chatController error recovery', () => {
	it('keeps polling while error and becomes ready without a reload', async () => {
		vi.useFakeTimers();
		let stateCalls = 0;
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/state') {
				stateCalls++;
				if (stateCalls === 1) {
					return jsonResponse({ state: 'error', error: 'Hermes v0.23.6 is starting' });
				}
				return jsonResponse({ state: 'ready' });
			}
			if (url === '/api/chat/sessions') return jsonResponse([]);
			throw new Error(`unexpected request ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		try {
			await chat.start();
			expect(chat.state?.state).toBe('error');
			await vi.advanceTimersByTimeAsync(2000);
			expect(chat.state?.state).toBe('ready');
		} finally {
			chat.dispose();
		}
	});
});

describe('chatController reasoning reconciliation', () => {
	it('replaces a truncated reasoning preview with the full text from run.completed', async () => {
		const preview = 'p'.repeat(500);
		const full = `${preview} and the rest of the reasoning`;
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					`data: ${JSON.stringify({ type: 'reasoning', message_id: '7', text: preview })}\n\n`,
					`data: ${JSON.stringify({ type: 'reasoning', message_id: '7', text: full })}\n\n`,
					'data: {"type":"done"}\n\n'
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('think');

		const reasoning = chat.blocks.filter((block) => block.type === 'reasoning');
		expect(reasoning).toHaveLength(1);
		expect(reasoning[0].text).toBe(full);
	});

	it('merges a commentary event with the assistant text already streamed for it', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					'data: {"type":"delta","text":"Working on it."}\n\n',
					'data: {"type":"tool_started","tool_call_id":"c1","name":"terminal"}\n\n',
					'data: {"type":"commentary","text":"Working on it."}\n\n',
					'data: {"type":"done"}\n\n'
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('go');

		const types = chat.blocks.map((block) => block.type);
		expect(types.filter((type) => type === 'commentary')).toHaveLength(1);
		expect(types.filter((type) => type === 'assistant')).toHaveLength(0);
	});

	it('places reasoning that arrives after the answer above it', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					'data: {"type":"delta","text":"Answer"}\n\n',
					'data: {"type":"reasoning","message_id":"7","text":"thinking"}\n\n',
					'data: {"type":"done"}\n\n'
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('think');

		expect(chat.blocks.map((block) => block.type)).toEqual(['user', 'reasoning', 'assistant']);
	});
});

describe('chatController session switching', () => {
	it('ignores a slower response from a session the page already left', async () => {
		let release: (value: Response) => void = () => {};
		const slow = new Promise<Response>((resolve) => {
			release = resolve;
		});
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/sessions/s1') return slow;
			if (url === '/api/chat/sessions/s2') {
				return jsonResponse({
					session: { id: 's2' },
					blocks: [{ id: 'b2', type: 'assistant', text: 'second' }]
				});
			}
			throw new Error(`unexpected ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		const first = chat.switchSession('s1');
		await chat.switchSession('s2');
		release(jsonResponse({ session: { id: 's1' }, blocks: [{ id: 'b1', type: 'assistant', text: 'first' }] }));
		await first;

		expect(chat.currentId).toBe('s2');
		expect(chat.blocks.map((block) => block.text)).toEqual(['second']);
	});
});
