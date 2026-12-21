// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The address an external agent dials to reach the Bloud MCP endpoint.
 *
 * The endpoint is host-agent's own listener, not a routed app: it is not on
 * the public Traefik origin, and it serves plain http on the agent's port.
 * The instance address gives the host; the port and the path are the
 * listener's, and the port is the agent's default bind, the same 3000 the
 * port table forwards.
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