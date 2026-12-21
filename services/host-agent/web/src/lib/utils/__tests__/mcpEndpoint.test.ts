// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';

import { MCP_AGENT_PORT, mcpEndpointURL } from '../mcpEndpoint';

describe('mcpEndpointURL', () => {
	it('keeps the instance host and moves the address to the agent listener', () => {
		expect(mcpEndpointURL('http://localhost:8080')).toBe(
			`http://localhost:${MCP_AGENT_PORT}/mcp`,
		);
		expect(mcpEndpointURL('https://bloud.example.com')).toBe(
			`http://bloud.example.com:${MCP_AGENT_PORT}/mcp`,
		);
	});

	it('drops a public scheme and port: the listener serves plain http on its own port', () => {
		expect(mcpEndpointURL('https://bloud.example.com:8443')).toBe(
			`http://bloud.example.com:${MCP_AGENT_PORT}/mcp`,
		);
	});

	it('renders nothing for an address that does not parse', () => {
		expect(mcpEndpointURL('not a url')).toBe('');
		expect(mcpEndpointURL('')).toBe('');
	});
});