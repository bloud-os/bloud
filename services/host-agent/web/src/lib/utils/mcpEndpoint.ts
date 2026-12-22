// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The address an external agent dials to reach the Bloud MCP endpoint.
 *
 * The endpoint is host-agent's own listener, not a routed app: the base
 * Traefik config excludes /mcp from the public catch-all, and it serves
 * plain http on the agent's port. That is a documented local-only exception
 * to the public HTTPS origin: an agent can use it only from a machine that
 * can reach the Bloud machine's port 3000 directly. The instance address
 * gives the host; the port and the path are the listener's.
 */

/** The port host-agent's listener serves the /mcp endpoint on. */
export const MCP_AGENT_PORT = 3000;

/** The path the MCP endpoint serves. */
export const MCP_ENDPOINT_PATH = '/mcp';

/**
 * Renders the endpoint address from the instance's public URL: the same host,
 * the agent's port, plain http. An address that does not parse renders as the
 * empty string, and the panel shows no URL rather than a wrong one.
 */
export function mcpEndpointURL(publicURL: string): string {
	try {
		const u = new URL(publicURL);
		return `http://${u.hostname}:${MCP_AGENT_PORT}${MCP_ENDPOINT_PATH}`;
	} catch {
		return '';
	}
}