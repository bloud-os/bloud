// SPDX-License-Identifier: AGPL-3.0-only
/**
 * Row primitives for the developer graph: the horizontal bands that sit above
 * the app group (connections) and below it (services), and the edge mapping.
 *
 * Split out of graphLayout.ts so that module keeps the box and group math.
 */

import type { Edge, Node } from '@xyflow/svelte';
import type { developerGraph as DeveloperGraph, graphNode as GraphNode } from '$lib/clients/generated/types';
import { EDGE_STYLE, edgeKind, showsLabel } from '$lib/graph/edgeKinds';

export const NODE_WIDTH = 170;
export const NODE_HEIGHT = 60;
/** Horizontal gap between nodes within a row (connections, services). */
const CONN_HGAP = 60;

/** The left x of a row of `count` nodes, centered over the app group. */
export function rowStartX(groupX: number, groupWidth: number, count: number): number {
	const totalWidth = count * NODE_WIDTH + (count - 1) * CONN_HGAP;
	return groupX + groupWidth / 2 - totalWidth / 2;
}

/** Map `rowNodes` to a horizontal row starting at `baseX`, all at `y`. */
export function nodeRow(
	rowNodes: GraphNode[],
	baseX: number,
	y: number,
	dataFor: (n: GraphNode) => Record<string, unknown>
): Node[] {
	return rowNodes.map((cn, i) => ({
		id: cn.id,
		type: 'app',
		position: { x: baseX + i * (NODE_WIDTH + CONN_HGAP), y },
		data: dataFor(cn)
	}));
}

const LABEL_STYLE =
	'font-size: 10px; color: var(--color-text); background: var(--color-bg);' +
	' padding: 2px 6px; border-radius: 3px;';

const FAILED_LABEL_STYLE = ' color: var(--color-error); font-weight: 600;';

/** A timestamp as the edge wording prints it: "2 days ago", empty when unusable. */
function ageText(iso: string | undefined, now: number): string {
	const at = Date.parse(iso ?? '');
	if (Number.isNaN(at)) return '';
	const seconds = Math.max(0, Math.floor((now - at) / 1000));
	if (seconds < 60) return 'just now';
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `${minutes} minute${minutes === 1 ? '' : 's'} ago`;
	const hours = Math.floor(minutes / 60);
	if (hours < 24) return `${hours} hour${hours === 1 ? '' : 's'} ago`;
	const days = Math.floor(hours / 24);
	return `${days} day${days === 1 ? '' : 's'} ago`;
}

const STATE_WORDING: Record<
	string,
	(applied: string, verified: string, reason?: string) => string
> = {
	verified: (_a, verified) => (verified ? `verified ${verified}` : 'verified'),
	unknown: (applied) => (applied ? `applied ${applied}, not verified` : 'not confirmed'),
	stale: (applied) => (applied ? `change pending, applied ${applied}` : 'change pending'),
	drifted: (_a, verified) =>
		verified ? `does not match, verified ${verified}` : 'does not match',
	failed: (_a, _v, reason) => (reason ? `failed: ${reason}` : 'failed')
};

/**
 * The wording for one edge state, with its own timestamp.
 *
 * Empty when the state is unknown to this client, so an unlabeled edge draws no
 * state and a newer backend state does not become a blank label.
 */
export function edgeStateText(
	state: string | undefined,
	appliedAt: string | undefined,
	verifiedAt: string | undefined,
	now: number,
	reason?: string
): string {
	const wording = STATE_WORDING[state ?? ''];
	return wording ? wording(ageText(appliedAt, now), ageText(verifiedAt, now), reason) : '';
}

/**
 * Every edge of the graph.
 *
 * One style for all of them, and no animation: an edge that marches is a
 * constant motion in the middle of a picture whose whole job is to be still
 * while the state readout beside it changes.
 */
export function buildEdges(graph: DeveloperGraph, now = Date.now()): Edge[] {
	return graph.edges.map((e, i) => {
		const kind = edgeKind(e.label);
		const labeled = showsLabel(kind);
		const state = labeled ? edgeStateText(e.state, e.appliedAt, e.verifiedAt, now, e.reason) : '';
		return {
			id: `e-${i}`,
			source: e.source,
			target: e.target,
			label: labeled ? (state ? `${e.label} · ${state}` : e.label) : undefined,
			// xyflow/svelte takes these as style strings, not objects: the renderer
			// writes them straight into a `style` attribute.
			style: `stroke: ${EDGE_STYLE.stroke}; stroke-width: ${EDGE_STYLE.width}px;`,
			// The label is an HTML div portalled over the canvas (not SVG text), so
			// it can carry a real background. It sits on top of lines constantly, and
			// the canvas color behind the words is what punches the stroke out instead
			// of leaving a word sitting on a line it then cannot be read through.
			//
			// Both colors are tokens, because the canvas they sit on is a token. A literal
			// canvas color is a label that turns white with black words the moment the
			// page goes dark, which is what `route`, `agentApi`, and `native-oidc` did.
			labelStyle: LABEL_STYLE + (e.state === 'failed' && state ? FAILED_LABEL_STYLE : ''),
		};
	});
}
