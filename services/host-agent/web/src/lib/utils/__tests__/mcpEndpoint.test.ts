// SPDX-License-Identifier: AGPL-3.0-only
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

import { describe, expect, it } from 'vitest';

import { MCP_ENDPOINT_PATH, mcpEndpointURL } from '../mcpEndpoint';

describe('mcpEndpointURL', () => {
	it('serves /mcp on the front door, keeping the instance scheme and host', () => {
		expect(mcpEndpointURL('http://localhost:8080')).toBe(
			`http://localhost:8080${MCP_ENDPOINT_PATH}`,
		);
		expect(mcpEndpointURL('https://bloud.example.com')).toBe(
			`https://bloud.example.com${MCP_ENDPOINT_PATH}`,
		);
		expect(mcpEndpointURL('https://bloud.example.com:8443')).toBe(
			`https://bloud.example.com:8443${MCP_ENDPOINT_PATH}`,
		);
	});

	it('renders nothing for an address that does not parse', () => {
		expect(mcpEndpointURL('not a url')).toBe('');
		expect(mcpEndpointURL('')).toBe('');
	});
});

// The panel copy must match the actual exposure: the endpoint shares the
// front-door origin with the dashboard, behind its bearer. Both the classic
// disclosure and the next-look header menu carry it.
describe('MCP panel copy', () => {
	const panels = ['McpConnectionPanel.svelte', 'ChatAgentMenu.svelte'].map((name) =>
		readFileSync(
			join(new URL('../../..', import.meta.url).pathname, 'lib/components', name),
			'utf8',
		),
	);

	it('says the endpoint is on the front door origin', () => {
		for (const panel of panels) {
			expect(panel).toContain('MCP endpoint');
			expect(panel).toContain('front door');
		}
	});
});
