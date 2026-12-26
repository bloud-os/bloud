// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { fromStoredBlock } from '../chatBlocks';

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
