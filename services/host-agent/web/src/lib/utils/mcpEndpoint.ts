// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The address an external agent dials to reach the Bloud MCP endpoint.
 *
 * The endpoint is served on the instance front door (`/mcp`), the same origin
 * a browser uses, behind its bearer. The instance address carries the scheme,
 * host, and port.
 */

/** The path the MCP endpoint serves. */
export const MCP_ENDPOINT_PATH = '/mcp';

/**
 * Renders the endpoint address from the instance's public URL. An address that
 * does not parse renders as the empty string, and the panel shows no URL rather
 * than a wrong one.
 */
export function mcpEndpointURL(publicURL: string): string {
	try {
		const u = new URL(publicURL);
		return `${u.protocol}//${u.host}${MCP_ENDPOINT_PATH}`;
	} catch {
		return '';
	}
}
