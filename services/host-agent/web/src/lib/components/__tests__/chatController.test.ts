// SPDX-License-Identifier: AGPL-3.0-only
import { afterEach, describe, expect, it, vi } from 'vitest';
import { createChatController } from '../chatController.svelte';

function jsonResponse(body: unknown): Response {
	return new Response(JSON.stringify(body), {
		status: 200,
		headers: { 'content-type': 'application/json' }
	});
}

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('chatController.send', () => {
	it('ignores an empty prompt and sends nothing', async () => {
		const fetchMock = vi.fn();
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('   ');

		expect(fetchMock).not.toHaveBeenCalled();
		expect(chat.messages).toEqual([]);
		expect(chat.pending).toBe(false);
	});

	it('trims the prompt and streams one answer', async () => {
		const encoder = new TextEncoder();
		const stream = new ReadableStream<Uint8Array>({
			start(controller) {
				controller.enqueue(
					encoder.encode(
						'data: {"type":"session","id":"s1"}\n\n' +
							'data: {"type":"delta","text":"Hi"}\n\n' +
							'data: {"type":"done"}\n\n'
					)
				);
				controller.close();
			}
		});
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/chat') {
				return new Response(stream, {
					status: 200,
					headers: { 'content-type': 'text/event-stream' }
				});
			}
			if (url === '/api/chat/sessions') {
				expect(init?.method).toBe('GET');
				return jsonResponse([]);
			}
			throw new Error(`unexpected request ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('  hello  ');

		const chatCall = fetchMock.mock.calls.find(([url]) => url === '/api/chat');
		expect(chatCall).toBeTruthy();
		expect(JSON.parse(String(chatCall?.[1]?.body))).toEqual({
			session_id: '',
			message: 'hello'
		});
		expect(chat.currentId).toBe('s1');
		expect(chat.messages).toEqual([
			{ role: 'user', content: 'hello' },
			{ role: 'assistant', content: 'Hi' }
		]);
		expect(chat.pending).toBe(false);
		expect(chat.streamText).toBe('');
	});

});

describe('chatController pending guard', () => {
	it('ignores a second send while a turn is in flight', async () => {
		const encoder = new TextEncoder();
		const holder: { controller: ReadableStreamDefaultController<Uint8Array> | null } = {
			controller: null
		};
		const stream = new ReadableStream<Uint8Array>({
			start(controller) {
				holder.controller = controller;
				controller.enqueue(encoder.encode('data: {"type":"session","id":"s1"}\n\n'));
			}
		});
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/chat') {
				return new Response(stream, {
					status: 200,
					headers: { 'content-type': 'text/event-stream' }
				});
			}
			if (url === '/api/chat/sessions') {
				expect(init?.method).toBe('GET');
				return jsonResponse([]);
			}
			throw new Error(`unexpected request ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		const first = chat.send('first');
		await Promise.resolve();
		expect(chat.pending).toBe(true);
		await chat.send('second');
		expect(fetchMock.mock.calls.filter(([url]) => url === '/api/chat')).toHaveLength(1);
		expect(chat.messages).toEqual([{ role: 'user', content: 'first' }]);

		holder.controller?.enqueue(encoder.encode('data: {"type":"done"}\n\n'));
		holder.controller?.close();
		await first;
		expect(chat.pending).toBe(false);
	});
});
