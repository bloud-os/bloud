// SPDX-License-Identifier: AGPL-3.0-only
import { describe, expect, it } from 'vitest';
import type {
	developerGraph as DeveloperGraph,
	graphNode as GraphNode
} from '$lib/clients/generated/types';
import { buildAdvancedView, lastCheckText, statusFor } from '../advanced';

function node(id: string, overrides: Partial<GraphNode> = {}): GraphNode {
	return {
		id,
		displayName: id,
		status: 'running',
		isSystem: false,
		nodeType: 'app',
		...overrides
	};
}

function graph(nodes: GraphNode[], lastConverged = ''): DeveloperGraph {
	return {
		nodes,
		edges: [],
		orchestrator: lastConverged
			? { isConverging: false, lastConverged, loopStopped: false, queueDepth: 0, recentActivity: [] }
			: undefined
	};
}

describe('buildAdvancedView', () => {
	it('splits installed apps from system services using the graph flag', () => {
		const view = buildAdvancedView(
			graph([
				node('immich', { displayName: 'Immich' }),
				node('jellyfin', { displayName: 'Jellyfin', status: 'stopped' }),
				node('traefik', { displayName: 'Traefik', isSystem: true }),
				node('conn:local', { displayName: 'localhost:8080', nodeType: 'connection' }),
				node('external:1', { displayName: 'AI Model', nodeType: 'service', status: 'external' })
			])
		);

		expect(view.apps.map((app) => app.id)).toEqual(['immich', 'jellyfin']);
		expect(view.services.map((service) => service.id)).toEqual(['traefik']);
		expect(view.connectionAddress).toBe('localhost:8080');
	});

	it('attaches containers to their owning system service and tags a container-less app', () => {
		const view = buildAdvancedView(
			graph([
				node('authentik', { displayName: 'Authentik', isSystem: true }),
				node('apps-authentik-server', {
					displayName: 'server',
					nodeType: 'container',
					parentId: 'authentik',
					isSystem: true
				}),
				node('apps-authentik-redis', {
					displayName: 'redis',
					nodeType: 'container',
					parentId: 'authentik',
					isSystem: true,
					status: 'failed'
				}),
				node('bloud-mcp', { displayName: 'Bloud MCP', isSystem: true }),
				node('bloud-mcp', {
					displayName: 'Bloud MCP',
					nodeType: 'container',
					parentId: 'bloud-mcp',
					isSystem: true
				})
			])
		);

		const authentik = view.services.find((service) => service.id === 'authentik');
		expect(authentik?.kind).toBe('System');
		expect(authentik?.description).toBe('Single sign-on for every app.');
		expect(authentik?.containers.map((container) => container.label)).toEqual(['server', 'redis']);
		expect(authentik?.containers[1]?.status).toEqual({ label: 'Failed', tone: 'bad' });

		const mcp = view.services.find((service) => service.id === 'bloud-mcp');
		expect(mcp?.kind).toBe('App');
		expect(mcp?.containers).toEqual([]);
		expect(mcp?.description).toBe('Gives an AI agent tools to reach this server.');
	});
});

describe('buildAdvancedView descriptions and health', () => {
	it('falls back to a generic description for an unknown system service', () => {
		const view = buildAdvancedView(
			graph([node('mystery', { displayName: 'Mystery', isSystem: true })])
		);
		expect(view.services[0]?.description).toBe('A service Bloud runs for you.');
	});

	it('summarises health for apps and system services', () => {
		const view = buildAdvancedView(
			graph([
				node('immich', { displayName: 'Immich' }),
				node('jellyfin', { displayName: 'Jellyfin', status: 'stopped' }),
				node('traefik', { displayName: 'Traefik', isSystem: true }),
				node('authentik', { displayName: 'Authentik', isSystem: true, status: 'failed' })
			])
		);

		expect(view.appHealth).toEqual({
			summary: '1 of 2 apps are running',
			note: ' · Jellyfin stopped and Bloud is trying again.',
			tone: 'warn'
		});
		expect(view.serviceHealth).toEqual({
			summary: '1 of 2 system services are running',
			note: '',
			tone: 'bad'
		});
	});

	it('handles an empty graph', () => {
		const view = buildAdvancedView(graph([]));
		expect(view.connectionAddress).toBe('');
		expect(view.apps).toEqual([]);
		expect(view.services).toEqual([]);
		expect(view.appHealth).toEqual({
			summary: 'No apps installed',
			note: '',
			tone: 'neutral'
		});
		expect(view.serviceHealth).toEqual({
			summary: 'No system services are installed',
			note: '',
			tone: 'neutral'
		});
	});

	it('names a failed app as needing attention rather than as retrying', () => {
		const view = buildAdvancedView(
			graph([
				node('immich', { displayName: 'Immich' }),
				node('jellyfin', { displayName: 'Jellyfin', status: 'failed' })
			])
		);
		expect(view.appHealth).toEqual({
			summary: '1 of 2 apps are running',
			note: ' · Jellyfin needs attention.',
			tone: 'bad'
		});
	});
});

describe('statusFor', () => {
	it.each([
		[{ status: 'running' }, { label: 'Running', tone: 'ok' }],
		[{ status: 'stopped' }, { label: 'Stopped', tone: 'warn' }],
		[{ status: 'failed' }, { label: 'Failed', tone: 'bad' }],
		[{ status: 'error' }, { label: 'Needs attention', tone: 'warn' }],
		[{ status: 'installing' }, { label: 'Setting up…', tone: 'neutral' }],
		[{ phase: 'configuring' }, { label: 'Starting', tone: 'neutral' }],
		[{ phase: 'failed' }, { label: 'Failed', tone: 'bad' }],
		[{ status: 'unknown-state' }, { label: 'Unknown-state', tone: 'neutral' }],
		[{ status: '' }, { label: 'Unknown', tone: 'neutral' }]
	] as Array<[Partial<GraphNode>, { label: string; tone: string }]>)(
		'maps %o',
		(overrides, want) => {
			expect(statusFor(node('app', overrides))).toEqual(want);
		}
	);

	it('reads a failed health signal as failed even while a phase says otherwise', () => {
		expect(statusFor(node('svc', { status: 'external', health: 'failed' }))).toEqual({
			label: 'Failed',
			tone: 'bad'
		});
	});
});

describe('lastCheckText', () => {
	const NOW = Date.parse('2026-12-24T12:10:00Z');

	it('says when no check has landed', () => {
		expect(lastCheckText(undefined, NOW)).toBe('No check yet');
		expect(lastCheckText('not a date', NOW)).toBe('No check yet');
	});

	it('uses the largest whole unit that fits', () => {
		expect(lastCheckText(new Date(NOW - 20_000).toISOString(), NOW)).toBe('Last check just now');
		expect(lastCheckText(new Date(NOW - 60_000).toISOString(), NOW)).toBe('Last check 1 minute ago');
		expect(lastCheckText(new Date(NOW - 2 * 60_000).toISOString(), NOW)).toBe(
			'Last check 2 minutes ago'
		);
		expect(lastCheckText(new Date(NOW - 2 * 3_600_000).toISOString(), NOW)).toBe(
			'Last check 2 hours ago'
		);
		expect(lastCheckText(new Date(NOW - 25 * 3_600_000).toISOString(), NOW)).toBe(
			'Last check 1 day ago'
		);
	});
});

describe('buildAdvancedView derived apps', () => {
	it('keeps derived apps in the installed list with their reason', () => {
		const view = buildAdvancedView(
			graph([
				node('immich', { displayName: 'Immich' }),
				node('hermes', {
					displayName: 'Hermes',
					derived: true,
					derivedReason: 'while an inference endpoint is configured'
				})
			])
		);
		const hermes = view.apps.find((app) => app.id === 'hermes');
		expect(hermes?.derived).toBe(true);
		expect(hermes?.derivedReason).toBe('while an inference endpoint is configured');
	});
});
