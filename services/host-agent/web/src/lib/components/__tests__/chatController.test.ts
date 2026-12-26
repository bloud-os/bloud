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

function toolCardFrames(): string[] {
	const started = {
		type: 'tool_started',
		tool_call_id: 'c1',
		tool: 'mcp__bloud__bloud_uninstall_app',
		name: 'mcp__bloud__bloud_uninstall_app',
		app: 'bloud-mcp',
		display: 'Bloud MCP',
		tier: 'destructive',
		effect: 'Removes Immich and its containers. Its data stays on disk.',
		command: 'ls'
	};
	const completed = {
		type: 'tool_completed',
		tool_call_id: 'c1',
		tool: 'mcp__bloud__bloud_uninstall_app',
		duration: 0.4
	};
	return [
		'data: {"type":"session","id":"s1"}\n\n',
		'data: {"type":"reasoning","text":"checking first"}\n\n',
		'data: {"type":"commentary","text":"Looking it up"}\n\n',
		`data: ${JSON.stringify(started)}\n\n`,
		`data: ${JSON.stringify(completed)}\n\n`,
		'data: {"type":"delta","text":"Done"}\n\n',
		'data: {"type":"done"}\n\n'
	];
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
		expect(chat.blocks).toEqual([]);
		expect(chat.pending).toBe(false);
	});

	it('trims the prompt, sends an idempotency key, and streams one answer', async () => {
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/chat/turns') {
				expect(init?.method).toBe('POST');
				expect(new Headers(init?.headers).get('Idempotency-Key')).toBeTruthy();
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					'data: {"type":"delta","text":"Hi"}\n\n',
					'data: {"type":"done"}\n\n'
				]);
			}
			if (url === '/api/chat/sessions') {
				return jsonResponse([]);
			}
			throw new Error(`unexpected request ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('  hello  ');

		const chatCall = fetchMock.mock.calls.find(([url]) => url === '/api/chat/turns');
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

	it('renders commentary, reasoning, and tool cards with app identity', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') return sseResponse(toolCardFrames());
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('remove immich');

		expect(chat.blocks.map((block) => block.type)).toEqual([
			'user',
			'reasoning',
			'commentary',
			'tool',
			'assistant'
		]);
		const tool = chat.blocks.find((block) => block.type === 'tool');
		expect(tool?.app).toBe('bloud-mcp');
		expect(tool?.display).toBe('Bloud MCP');
		expect(tool?.tier).toBe('destructive');
		expect(tool?.status).toBe('completed');
		expect(tool?.duration).toBe(0.4);
	});

});

describe('chatController multi-turn done output', () => {
	it('keeps done output for a later turn after an earlier assistant answer', async () => {
		let turns = 0;
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				turns++;
				if (turns === 1) {
					return sseResponse([
						'data: {"type":"session","id":"s1"}\n\n',
						'data: {"type":"delta","text":"First answer"}\n\n',
						'data: {"type":"done"}\n\n'
					]);
				}
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					'data: {"type":"commentary","text":"Checking"}\n\n',
					'data: {"type":"tool_started","tool_call_id":"c1",' +
						'"tool":"mcp__immich-mcp__search_photos","name":"mcp__immich-mcp__search_photos",' +
						'"app":"immich-mcp","display":"Immich MCP"}\n\n',
					'data: {"type":"done","output":"Second answer"}\n\n'
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('one');
		await chat.send('two');

		expect(
			chat.blocks.filter((block) => block.type === 'assistant').map((block) => block.text)
		).toEqual(['First answer', 'Second answer']);
	});
});

describe('chatController session refresh on ready', () => {
	it('refreshes sessions when refreshState first observes ready', async () => {
		let stateCalls = 0;
		let sessionCalls = 0;
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/state') {
				stateCalls++;
				return jsonResponse(stateCalls === 1 ? { state: 'starting' } : { state: 'ready' });
			}
			if (url === '/api/chat/sessions') {
				sessionCalls++;
				if (sessionCalls === 1) {
					return new Response(JSON.stringify({ error: 'starting' }), {
						status: 503,
						headers: { 'content-type': 'application/json' }
					});
				}
				return jsonResponse([{ id: 's1', title: 'Saved' }]);
			}
			throw new Error(`unexpected request ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		try {
			await chat.start();
			expect(chat.sessions).toEqual([]);

			await chat.refreshState();

			expect(chat.state?.state).toBe('ready');
			expect(chat.sessions.map((session) => session.id)).toEqual(['s1']);
		} finally {
			chat.dispose();
		}
	});
});

describe('chatController commentary reconciliation', () => {
	it('turns already-streamed commentary into one commentary block', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return sseResponse([
					'data: {"type":"session","id":"s1"}\n\n',
					'data: {"type":"delta","text":"Looking it up"}\n\n',
					'data: {"type":"commentary","text":"Looking it up"}\n\n',
					'data: {"type":"done"}\n\n'
				]);
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.send('look');

		expect(chat.blocks.map((block) => block.type)).toEqual(['user', 'commentary']);
		expect(chat.blocks[1].text).toBe('Looking it up');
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
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/turns') {
				return new Response(stream, {
					status: 200,
					headers: { 'content-type': 'text/event-stream' }
				});
			}
			return jsonResponse([]);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		const first = chat.send('first');
		await Promise.resolve();
		expect(chat.pending).toBe(true);
		await chat.send('second');
		expect(fetchMock.mock.calls.filter(([url]) => url === '/api/chat/turns')).toHaveLength(1);
		expect(chat.blocks.filter((block) => block.type === 'user').map((block) => block.text)).toEqual([
			'first'
		]);

		holder.controller?.enqueue(encoder.encode('data: {"type":"done"}\n\n'));
		holder.controller?.close();
		await first;
		expect(chat.pending).toBe(false);
	});
});

describe('chatController state and sessions', () => {
	it('blocks a turn while the service needs AI', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/state') return jsonResponse({ state: 'needs_ai' });
			throw new Error(`unexpected ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		await chat.refreshState();

		await chat.send('hello');

		expect(fetchMock.mock.calls.filter(([url]) => url === '/api/chat/turns')).toHaveLength(0);
		expect(chat.state?.state).toBe('needs_ai');
	});

	it('loads the stored transcript on switchSession', async () => {
		const fetchMock = vi.fn(async (url: string) => {
			if (url === '/api/chat/sessions/s1') {
				return jsonResponse({
					session: { id: 's1', title: 'Mine' },
					blocks: [
						{ id: '1', type: 'user', text: 'hello' },
						{ id: '2', type: 'reasoning', text: 'thinking' },
						{ id: '3', type: 'commentary', text: 'checking' },
						{
							id: 'c1',
							type: 'tool',
							tool_call_id: 'c1',
							name: 'mcp__immich-mcp__search_photos',
							tool: 'search_photos',
							app: 'immich-mcp',
							display: 'Immich MCP',
							preview: 'beach',
							status: 'completed'
						},
						{ id: '4', type: 'assistant', text: 'found it' }
					]
				});
			}
			throw new Error(`unexpected ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();

		await chat.switchSession('s1');

		expect(chat.currentId).toBe('s1');
		expect(chat.blocks.map((block) => block.type)).toEqual([
			'user',
			'reasoning',
			'commentary',
			'tool',
			'assistant'
		]);
		const tool = chat.blocks.find((block) => block.type === 'tool');
		expect(tool?.app).toBe('immich-mcp');
		expect(tool?.display).toBe('Immich MCP');
	});

	it('renames a session through the PATCH route', async () => {
		const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
			if (url === '/api/chat/sessions' && init?.method === 'GET') {
				return jsonResponse([{ id: 's1', title: 'Old' }]);
			}
			if (url === '/api/chat/sessions/s1' && init?.method === 'PATCH') {
				expect(JSON.parse(String(init.body))).toEqual({ title: 'New' });
				return jsonResponse({ session: { id: 's1', title: 'New' }, messages: [], blocks: [] });
			}
			throw new Error(`unexpected ${url}`);
		});
		vi.stubGlobal('fetch', fetchMock);
		const chat = createChatController();
		await chat.refreshSessions();

		await chat.renameSession('s1', 'New');

		expect(chat.sessions[0].title).toBe('New');
	});
});
