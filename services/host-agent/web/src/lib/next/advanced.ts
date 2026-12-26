// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The Advanced page's view of the developer graph.
 *
 * The graph is the page's one read. It carries each installed app, its
 * containers, its system flag, and the live phase. This module folds that
 * payload into rows and health summaries so the markup has no classification
 * rules of its own.
 */
import type {
	developerGraph as DeveloperGraph,
	graphNode as GraphNode
} from '$lib/clients/generated/types';

export type Tone = 'ok' | 'warn' | 'bad' | 'neutral';

export interface StatusView {
	label: string;
	tone: Tone;
}

export interface AppEntry {
	id: string;
	displayName: string;
	status: StatusView;
	derived?: boolean;
	derivedReason?: string;
}

export interface ContainerEntry {
	id: string;
	label: string;
	status: StatusView;
}

export interface ServiceEntry {
	id: string;
	displayName: string;
	kind: 'System' | 'App';
	description: string;
	status: StatusView;
	containers: ContainerEntry[];
}

export interface HealthSummary {
	summary: string;
	note: string;
	tone: Tone;
}

export interface AdvancedView {
	connectionAddress: string;
	apps: AppEntry[];
	services: ServiceEntry[];
	appHealth: HealthSummary;
	serviceHealth: HealthSummary;
}

const SERVICE_COPY: Record<string, string> = {
	traefik: 'Sends each web address to the right app.',
	authentik: 'Single sign-on for every app.',
	'bloud-mcp': 'Gives an AI agent tools to reach this server.'
};

const DEFAULT_SERVICE_COPY = 'A service Bloud runs for you.';
const RETRYING_LABELS = new Set(['Stopped', 'Needs attention', 'Starting', 'Setting up…']);

/** State word to the status chip the list shows. A phase outranks stored status. */
const STATUS_VIEWS: Record<string, StatusView> = {
	running: { label: 'Running', tone: 'ok' },
	active: { label: 'Running', tone: 'ok' },
	healthy: { label: 'Running', tone: 'ok' },
	catalog: { label: 'Running', tone: 'ok' },
	failed: { label: 'Failed', tone: 'bad' },
	error: { label: 'Needs attention', tone: 'warn' },
	stopped: { label: 'Stopped', tone: 'warn' },
	uninstalling: { label: 'Removing', tone: 'warn' },
	installing: { label: 'Setting up…', tone: 'neutral' },
	starting: { label: 'Starting', tone: 'neutral' },
	queued: { label: 'Starting', tone: 'neutral' },
	configuring: { label: 'Starting', tone: 'neutral' },
	finalizing: { label: 'Starting', tone: 'neutral' },
	prestart: { label: 'Starting', tone: 'neutral' },
	poststart: { label: 'Starting', tone: 'neutral' },
	stopping: { label: 'Starting', tone: 'neutral' }
};

function capitalise(value: string): string {
	return value ? value.charAt(0).toUpperCase() + value.slice(1) : 'Unknown';
}

/** What a graph node reads as in a status chip. */
export function statusFor(node: GraphNode): StatusView {
	if (node.health === 'failed') return { label: 'Failed', tone: 'bad' };
	if (node.health === 'suspect') return { label: 'Needs attention', tone: 'warn' };
	const state = (node.phase || node.status || '').toLowerCase();
	return STATUS_VIEWS[state] ?? { label: capitalise(state), tone: 'neutral' };
}

function containerLabel(node: GraphNode, appId: string): string {
	if (node.displayName) return node.displayName;
	const prefix = `apps-${appId}`;
	if (!node.id.startsWith(prefix)) return node.id || appId;
	const short = node.id.slice(prefix.length).replace(/^-/, '');
	return short || appId;
}

/**
 * Child container nodes grouped by their app. The backend repeats the app node
 * as a single container for an app with no declared containers, so a node that
 * is its own parent is not a child.
 */
function containersByParent(nodes: GraphNode[]): Map<string, GraphNode[]> {
	const byParent = new Map<string, GraphNode[]>();
	for (const node of nodes) {
		if (node.nodeType !== 'container' || !node.parentId || node.parentId === node.id) continue;
		const siblings = byParent.get(node.parentId);
		if (siblings) siblings.push(node);
		else byParent.set(node.parentId, [node]);
	}
	return byParent;
}

function appEntry(node: GraphNode): AppEntry {
	return {
		id: node.id,
		displayName: node.displayName || node.id,
		status: statusFor(node),
		derived: node.derived,
		derivedReason: node.derivedReason
	};
}

function serviceEntry(node: GraphNode, children: GraphNode[]): ServiceEntry {
	const containers = children.map((child) => ({
		id: child.id,
		label: containerLabel(child, node.id),
		status: statusFor(child)
	}));
	return {
		id: node.id,
		displayName: node.displayName || node.id,
		kind: containers.length > 0 ? 'System' : 'App',
		description: SERVICE_COPY[node.id] ?? DEFAULT_SERVICE_COPY,
		status: statusFor(node),
		containers
	};
}

function appHealth(apps: AppEntry[]): HealthSummary {
	const total = apps.length;
	const running = apps.filter((app) => app.status.tone === 'ok').length;
	if (total === 0) return { summary: 'No apps installed', note: '', tone: 'neutral' };
	const summary = `${running} of ${total} ${total === 1 ? 'app is' : 'apps are'} running`;
	const troubled = apps.filter((app) => app.status.tone !== 'ok');
	if (troubled.length === 0) return { summary, note: ' · Everything is running.', tone: 'ok' };
	const names = troubled.map((app) => app.displayName).join(', ');
	const tone = troubled.some((app) => app.status.tone === 'bad') ? 'bad' : 'warn';
	const note = troubled.every((app) => RETRYING_LABELS.has(app.status.label))
		? ` · ${names} stopped and Bloud is trying again.`
		: ` · ${names} ${troubled.length === 1 ? 'needs' : 'need'} attention.`;
	return { summary, note, tone };
}

function serviceHealth(services: ServiceEntry[]): HealthSummary {
	const total = services.length;
	if (total === 0) {
		return { summary: 'No system services are installed', note: '', tone: 'neutral' };
	}
	const running = services.filter((service) => service.status.tone === 'ok').length;
	if (running === total) {
		return { summary: 'All system services are running', note: '', tone: 'ok' };
	}
	const tone = services.some((service) => service.status.tone === 'bad') ? 'bad' : 'warn';
	return {
		summary: `${running} of ${total} system services are running`,
		note: '',
		tone
	};
}

/** Split the developer graph into installed apps, system services, and health. */
export function buildAdvancedView(graph: DeveloperGraph): AdvancedView {
	const nodes = graph.nodes ?? [];
	const byParent = containersByParent(nodes);
	const appNodes = nodes.filter((node) => node.nodeType === 'app');
	const apps = appNodes.filter((node) => !node.isSystem).map(appEntry);
	const services = appNodes
		.filter((node) => node.isSystem)
		.map((node) => serviceEntry(node, byParent.get(node.id) ?? []));
	const connection = nodes.find((node) => node.nodeType === 'connection');
	return {
		connectionAddress: connection?.displayName ?? '',
		apps,
		services,
		appHealth: appHealth(apps),
		serviceHealth: serviceHealth(services)
	};
}

/** When the reconciler last finished a pass, in the page's own words. */
export function lastCheckText(iso: string | undefined, now: number): string {
	const at = Date.parse(iso ?? '');
	if (Number.isNaN(at)) return 'No check yet';
	const seconds = Math.max(0, Math.floor((now - at) / 1000));
	if (seconds < 60) return 'Last check just now';
	const minutes = Math.floor(seconds / 60);
	if (minutes < 60) return `Last check ${minutes} minute${minutes === 1 ? '' : 's'} ago`;
	const hours = Math.floor(minutes / 60);
	if (hours < 24) return `Last check ${hours} hour${hours === 1 ? '' : 's'} ago`;
	const days = Math.floor(hours / 24);
	return `Last check ${days} day${days === 1 ? '' : 's'} ago`;
}
