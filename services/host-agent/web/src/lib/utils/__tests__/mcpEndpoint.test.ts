// SPDX-License-Identifier: AGPL-3.0-only
import { readFileSync } from 'node:fs';
import { join } from 'node:path';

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
// The panel copy must match the actual exposure: the endpoint is direct-only on
// the agent port, speaks plain http, and is a local-only exception, not a
// public HTTPS surface. The contract reads the component source the same way
// the other component contracts do.
describe('MCP panel copy', () => {
	const panel = readFileSync(
		join(new URL('../../..', import.meta.url).pathname, 'lib/components/McpConnectionPanel.svelte'),
		'utf8',
	);

	it('says the endpoint is not on the public web origin', () => {
		expect(panel).toContain('not through the\n\t\t\t\t\tpublic web origin');
	});

	it('states the plain http agent-port exposure as a local-only exception', () => {
		expect(panel).toContain('plain http on the\n\t\t\t\t\tagent');
		expect(panel).toContain('local-only exception');
	});

	it('no longer claims the copied address is the loopback form', () => {
		expect(panel).not.toContain('loopback form');
	});
});
