<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { onMount, tick } from 'svelte';
	import {
		Background,
		Controls,
		SvelteFlow,
		type Edge,
		type Node,
		type NodeTypes
	} from '@xyflow/svelte';
	import { layoutGraph } from '$lib/timeline/graphLayout';
	import { syncGraph } from '$lib/timeline/graphSync';
	import { theme } from '$lib/theme.svelte';
	import type { developerGraph as DeveloperGraph } from '$lib/clients/generated/types';
	import { graphView, isAdmin, select, startGraphPoll, stopGraphPoll } from '$lib/store';
	import AppNode from '$lib/graph/AppNode.svelte';
	import AppBox from '$lib/graph/AppBox.svelte';
	import AppGroup from '$lib/graph/AppGroup.svelte';
	import ContainerNode from '$lib/graph/ContainerNode.svelte';
	import AppTerminal from '$lib/components/AppTerminal.svelte';

	import '@xyflow/svelte/dist/style.css';

	/** Shared by the initial fit and the Controls fit button so the two agree. */
	const FIT_OPTIONS = { padding: 0.08, duration: 250 };

	/**
	 * The fit stops at a legible zoom instead of fitting the whole graph.
	 *
	 * Fitting the whole topology asks the canvas to draw too small to read. Measured
	 * on a 1280px desktop with six apps installed, fit-to-content landed on a 0.507
	 * scale, so the 17px node labels drew at 8.6px and the edge labels under 6px:
	 * the page becomes a texture rather than a diagram. No viewport is wide enough
	 * to hold this graph at a readable size, so the fit stops at a zoom the operator
	 * can read and the operator pans. Zooming out is still allowed, so the whole
	 * topology stays reachable as an overview. The Controls fit button honours the
	 * same floor.
	 */
	const LEGIBILITY_FLOOR = 0.85;

	const fitOptions = $derived({ ...FIT_OPTIONS, minZoom: LEGIBILITY_FLOOR });

	/** The canvas follows the palette the rest of the page already wears. */
	const colorMode = $derived(theme.resolved === 'dark' ? 'dark' : 'light');

	const nodeTypes: NodeTypes = {
		app: AppNode as any,
		appBox: AppBox as any,
		appGroup: AppGroup as any,
		container: ContainerNode as any
	};

	// The read is the store's: when it happens, whether one is in flight, what
	// failed. This page only projects what landed onto a canvas, which is the part
	// that genuinely belongs here: `layoutGraph` runs dagre, and dagre is in this
	// route's chunk precisely so that nobody on the home page downloads it.
	const view = select(graphView);

	let loaded = $derived(view.current.loaded);
	let error = $derived(view.current.error);
	const payload = $derived(view.current.graph.payload);

	let nodes = $state<Node[]>([]);
	let edges = $state<Edge[]>([]);

	/** The payload this canvas was last built from, compared by identity: the
	 *  poll hands over a fresh object every 500ms, and re-running dagre on
	 *  identical bytes is the most expensive way to change nothing. */
	let laidOut: DeveloperGraph | null = null;

	$effect(() => {
		const graph = payload;
		if (!graph || graph === laidOut) return;
		laidOut = graph;
		// Keep the node objects the canvas already has wherever nothing changed.
		// xyflow drops a node's measured size and handle bounds when it is handed
		// a new object, so replacing all of them on every poll re-measures the
		// whole canvas.
		const sync = syncGraph({ nodes, edges }, layoutGraph(graph));
		if (sync.changed) {
			nodes = sync.nodes;
			edges = sync.edges;
		}
	});

	onMount(() => {
		startGraphPoll();
		return () => stopGraphPoll();
	});

	// The terminal panel is an admin surface: the picker offers the user apps
	// that own at least one container, read from the graph this page already
	// polls. System apps stay on the diagram, but the picker hides them. A
	// non-admin never sees the toggle or the panel.
	const admin = select(isAdmin);

	let terminalOpen = $state(false);
	let toggleEl: HTMLButtonElement | null = $state(null);
	let drawerEl: HTMLElement | null = $state(null);

	// The drawer owns the keyboard the way the navigation drawer does: it takes
	// focus when it opens, Escape closes it, and the focus goes back to the
	// trigger that opened it, not to whatever the drawer covered.
	$effect(() => {
		if (!terminalOpen) return;
		tick().then(() => drawerEl?.focus());
		const closeOnEscape = (event: KeyboardEvent) => {
			if (event.key !== 'Escape') return;
			terminalOpen = false;
			toggleEl?.focus();
		};
		window.addEventListener('keydown', closeOnEscape);
		return () => window.removeEventListener('keydown', closeOnEscape);
	});

	const appsWithContainers = $derived.by(() => {
		const graph = payload;
		if (!graph) return [];
		const owners = new Set(
			graph.nodes
				.filter((node) => node.nodeType === 'container' && node.parentId)
				.map((node) => node.parentId as string)
		);
		return graph.nodes
			.filter((node) => node.nodeType === 'app' && !node.isSystem && owners.has(node.id))
			.map((node) => ({ catalog_id: node.id, display_name: node.displayName }));
	});

</script>

<svelte:head>
	<title>Developer · Bloud</title>
</svelte:head>

<div class="graph-container">
	<!-- The diagram is the whole page, so there is no title of its own to sit next
	     to. A page still has to have one: it is how a screen reader names where you
	     are when the route changes, and it is the first thing anyone navigating by
	     heading lands on. -->
	<h1 class="visually-hidden">System architecture</h1>

	<SvelteFlow
		{nodes}
		{edges}
		{nodeTypes}
		colorMode={colorMode}
		fitView
		fitViewOptions={fitOptions}
		nodesDraggable={false}
		nodesConnectable={false}
		elementsSelectable={false}
		panOnDrag
		zoomOnScroll
		zoomOnPinch
		zoomOnDoubleClick
		preventScrolling
		minZoom={0.2}
		maxZoom={2}
	>
		<Background />
		<Controls position="bottom-right" showLock={false} fitViewOptions={fitOptions} />
	</SvelteFlow>

	{#if !loaded && !error}
		<div class="canvas-note">Loading graph...</div>
	{:else if loaded && nodes.length === 0}
		<div class="canvas-note">No apps installed.</div>
	{/if}

	{#if error}
		<!-- A poll that fails while a good graph is on screen is a note at the top,
		     not a teardown: the last layout stays put and the next poll replaces it. -->
		<div class="canvas-error" role="status">
			{error}{#if view.current.stale} (showing the last good read){/if}
		</div>
	{/if}

	{#if admin.current}
		<button
			class="terminal-toggle"
			type="button"
			bind:this={toggleEl}
			onclick={() => (terminalOpen = !terminalOpen)}
		>
			{terminalOpen ? 'Close terminal' : 'Terminal'}
		</button>

		{#if terminalOpen}
			<!-- The drawer is an overlay: the graph stays mounted underneath, so the
			     panel never removes the diagram it sits next to. It takes focus on
			     open so a keyboard user lands in the panel they just asked for. -->
			<aside class="terminal-drawer" aria-label="App terminal" tabindex="-1" bind:this={drawerEl}>
				<AppTerminal apps={appsWithContainers} />
			</aside>
		{/if}
	{/if}
</div>

<style>
	.graph-container {
		height: calc(100dvh - 64px);
		position: relative;
		overflow: hidden;
	}

	@media (max-width: 900px) {
		/* Clear the NextShell top bar and the space it reserves for the fixed tab
		   bar. Without it the zoom controls and terminal drawer sit below the fold. */
		.graph-container {
			height: calc(100dvh - 56px - 84px);
		}
	}

	.graph-container :global(.svelte-flow__attribution) {
		display: none;
	}

	/* The zoom controls ship as a stack of white boxes with hairline borders and a
	   drop shadow, which is the card vocabulary: they read as four small objects
	   sitting on the diagram rather than as the diagram's own furniture. Same
	   treatment the panel got, taken further: no border, no shadow, and the glyphs
	   carry the affordance. */
	.graph-container :global(.svelte-flow__controls) {
		border: none;
		border-radius: 6px;
		background: transparent;
		box-shadow: none;
	}

	.graph-container :global(.svelte-flow__controls-button) {
		border: none;
		border-radius: 6px;
		background: color-mix(in srgb, var(--color-bg-elevated, #fff) 88%, transparent);
		color: var(--color-text-secondary, #57534e);
		fill: currentColor;
	}

	.graph-container :global(.svelte-flow__controls-button:hover) {
		background: var(--color-bg-elevated, #fff);
		color: var(--color-text, #1c1917);
	}

	/* Overlays, not replacements: the canvas and its controls stay mounted underneath,
	   so a poll never tears the view down. */
	.canvas-note {
		position: absolute;
		inset: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		color: var(--color-text-muted);
		font-size: 0.875rem;
		pointer-events: none;
	}

	.canvas-error {
		position: absolute;
		top: var(--space-md, 16px);
		left: 50%;
		transform: translateX(-50%);
		max-width: min(480px, calc(100% - 32px));
		padding: var(--space-sm, 8px) var(--space-md, 16px);
		font-size: 0.875rem;
		text-align: center;
		color: var(--color-error);
		background: var(--color-error-bg);
		border: 1px solid color-mix(in srgb, var(--color-error) 35%, transparent);
		border-radius: var(--radius-md, 8px);
		pointer-events: none;
	}

	/* The toggle and the drawer are the terminal's way in. They sit over the
	   canvas like the zoom controls do, and the drawer covers the right edge
	   of the graph without unmounting it. */
	.terminal-toggle {
		position: absolute;
		top: var(--space-md, 16px);
		right: var(--space-md, 16px);
		z-index: 10;
		padding: var(--space-xs, 4px) var(--space-md, 16px);
		font-size: 0.875rem;
		border: none;
		border-radius: 6px;
		background: color-mix(in srgb, var(--color-bg-elevated, #fff) 88%, transparent);
		color: var(--color-text-secondary, #57534e);
		cursor: pointer;
	}

	.terminal-toggle:hover {
		background: var(--color-bg-elevated, #fff);
		color: var(--color-text, #1c1917);
	}

	.terminal-drawer {
		position: absolute;
		top: 0;
		right: 0;
		bottom: 0;
		z-index: 9;
		width: min(560px, 100%);
		background: var(--color-bg-elevated, #fff);
		border-left: 1px solid var(--color-border);
		box-shadow: -8px 0 24px color-mix(in srgb, #000 12%, transparent);
	}
</style>
