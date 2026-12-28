// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { fromStoredBlock, groupTranscriptBlocks } from '../chatBlocks';

describe('fromStoredBlock', () => {
	it('maps stored tool identity and decision fields', () => {
		expect(
			fromStoredBlock({
				id: 'c1',
				type: 'tool',
				tool_call_id: 'c1',
				name: 'mcp__bloud__bloud_app_exec',
				tool: 'bloud_app_exec',
				app: 'bloud-mcp',
				display: 'Bloud MCP',
				tier: 'destructive',
				effect: 'Runs one command in the container for Immich.',
				command: 'ls',
				status: 'completed'
			})
		).toEqual({
			id: 'c1',
			type: 'tool',
			toolCallId: 'c1',
			name: 'mcp__bloud__bloud_app_exec',
			tool: 'bloud_app_exec',
			preview: undefined,
			app: 'bloud-mcp',
			display: 'Bloud MCP',
			icon: undefined,
			tier: 'destructive',
			effect: 'Runs one command in the container for Immich.',
			command: 'ls',
			status: 'completed',
			error: false,
			duration: undefined
		});
		expect(
			fromStoredBlock({ id: 'a1', type: 'approval_answered', request_id: 'r1', choice: 'once' })
		).toEqual({ id: 'a1', type: 'approval_answered', requestId: 'r1', choice: 'once' });
		expect(fromStoredBlock({ id: 'x', type: 'unknown' })).toBeNull();
	});
});

describe('groupTranscriptBlocks', () => {
	it('groups adjacent tool calls and keeps other blocks in order', () => {
		const items = groupTranscriptBlocks([
			{ id: 'u', type: 'user', text: 'check' },
			{ id: 't1', type: 'tool', name: 'a', status: 'completed' },
			{ id: 't2', type: 'tool', name: 'b', status: 'completed' },
			{ id: 'a', type: 'assistant', text: 'done' },
			{ id: 't3', type: 'tool', name: 'c', status: 'completed' }
		]);
		expect(items.map((item) => item.kind)).toEqual(['block', 'tool-group', 'block', 'tool-group']);
		expect(items[1]).toMatchObject({ id: 'tools-t1' });
		expect(items[1].kind === 'tool-group' && items[1].blocks.map((b) => b.id)).toEqual(['t1', 't2']);
		expect(items[3].kind === 'tool-group' && items[3].blocks.map((b) => b.id)).toEqual(['t3']);
	});
});
