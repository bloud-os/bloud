// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import { buildEdges, edgeStateText } from '../graphRows';
import type { developerGraph as DeveloperGraph } from '$lib/clients/generated/types';

const NOW = Date.parse('2026-12-26T12:00:00Z');
const ago = (ms: number) => new Date(NOW - ms).toISOString();
const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

describe('edgeStateText', () => {
	it('words each state with its own timestamp', () => {
		expect(edgeStateText('verified', ago(3 * MINUTE), ago(2 * DAY), NOW)).toBe(
			'verified 2 days ago'
		);
		expect(edgeStateText('unknown', ago(3 * MINUTE), undefined, NOW)).toBe(
			'applied 3 minutes ago, not verified'
		);
		expect(edgeStateText('unknown', undefined, undefined, NOW)).toBe('not confirmed');
		expect(edgeStateText('stale', ago(3 * MINUTE), undefined, NOW)).toBe(
			'change pending, applied 3 minutes ago'
		);
		expect(edgeStateText('drifted', ago(3 * MINUTE), ago(2 * DAY), NOW)).toBe(
			'does not match, verified 2 days ago'
		);
		expect(edgeStateText('failed', ago(3 * MINUTE), undefined, NOW, 'connection refused')).toBe(
			'failed: connection refused'
		);
	});

	it('keeps a state name when its timestamp is empty or unreadable', () => {
		expect(edgeStateText('verified', ago(MINUTE), '', NOW)).toBe('verified');
		expect(edgeStateText('unknown', '', '', NOW)).toBe('not confirmed');
		expect(edgeStateText('stale', '', '', NOW)).toBe('change pending');
		expect(edgeStateText('drifted', '', '', NOW)).toBe('does not match');
		expect(edgeStateText('failed', '', '', NOW)).toBe('failed');
		expect(edgeStateText('unknown', 'not a date', undefined, NOW)).toBe('not confirmed');
	});

	it('uses singular units and just now for a fresh timestamp', () => {
		expect(edgeStateText('verified', undefined, ago(MINUTE), NOW)).toBe('verified 1 minute ago');
		expect(edgeStateText('verified', undefined, ago(HOUR), NOW)).toBe('verified 1 hour ago');
		expect(edgeStateText('verified', undefined, ago(DAY), NOW)).toBe('verified 1 day ago');
		expect(edgeStateText('verified', undefined, ago(10_000), NOW)).toBe('verified just now');
	});

	it('draws no state for an empty or unknown state', () => {
		expect(edgeStateText(undefined, ago(MINUTE), undefined, NOW)).toBe('');
		expect(edgeStateText('', ago(MINUTE), undefined, NOW)).toBe('');
	});
});

describe('buildEdges: state beside the label', () => {
	const graph: DeveloperGraph = {
		nodes: [],
		edges: [
			{
				source: 'jellyfin',
				target: 'authentik',
				label: 'sso',
				state: 'verified',
				verifiedAt: ago(2 * DAY)
			},
			{ source: 'traefik', target: 'jellyfin', label: 'proxy', state: 'failed' },
			{ source: 'a', target: 'b', label: '', state: 'stale', appliedAt: ago(3 * MINUTE) }
		]
	};
	const edges = buildEdges(graph, NOW);

	it('adds the state and age to a shown contract label', () => {
		expect(edges[0].label).toBe('sso · verified 2 days ago');
	});

	it('draws no state where the edge draws no label', () => {
		expect(edges[1].label).toBeUndefined();
		expect(edges[2].label).toBeUndefined();
	});

	it('marks a failed edge with the existing error token', () => {
		const failed = buildEdges(
			{
				nodes: [],
				edges: [{ source: 'a', target: 'b', label: 'mcp', state: 'failed' }]
			},
			NOW
		);
		expect(failed[0].label).toBe('mcp · failed');
		expect(failed[0].labelStyle).toContain('var(--color-error)');
		expect(failed[0].labelStyle).not.toMatch(/#[0-9A-Fa-f]{3,8}/);
	});

	it('shows the failure reason from the edge on a failed label', () => {
		const failed = buildEdges(
			{
				nodes: [],
				edges: [
					{
						source: 'a',
						target: 'b',
						label: 'mcp',
						state: 'failed',
						reason: 'connection refused'
					}
				]
			},
			NOW
		);
		expect(failed[0].label).toBe('mcp · failed: connection refused');
	});
});
