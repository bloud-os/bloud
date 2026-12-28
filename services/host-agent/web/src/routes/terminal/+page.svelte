<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * The next-look terminal page: one dense shell into an app container.
 *
 * The session uses the same WebSocket contract as AppTerminal:
 * `/api/apps/<app>/terminal` carries stdin and output in binary frames and
 * resize, exit, and error messages in text JSON frames. The browser session
 * cookie authenticates the request. The page holds no timers and closes the
 * socket and terminal on an app change, a new session, or unmount.
 */
	import { onMount } from 'svelte';
	import { replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { Pathname } from '$app/types';
	import type { ITheme, Terminal } from '@xterm/xterm';
	import type { FitAddon } from '@xterm/addon-fit';
	import '@xterm/xterm/css/xterm.css';
	import '../../lib/styles/next-terminal.css';
	import AppIcon from '$lib/components/AppIcon.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import EmptyState from '$lib/next/EmptyState.svelte';
	import StatusDot from '$lib/next/StatusDot.svelte';
	import {
		resolveTerminalApp,
		terminalAppQuery,
		terminalAppsFromGraph,
		terminalBufferText,
		terminalTabReleasesFocus,
		toolbarState,
		type TerminalPhase
	} from '$lib/next/terminalView';
	import { graphView, isAdmin, select, startGraphPoll, stopGraphPoll } from '$lib/store';
	import { theme } from '$lib/theme.svelte';

	interface TerminalFrame {
		type?: string;
		code?: number;
		message?: string;
	}

	const admin = select(isAdmin);
	// Derived so the session effect reads a boolean, not the store version: every
	// store event would otherwise tear down and reopen the shell socket.
	const adminReady = $derived(admin.current);
	const view = select(graphView);
	const payload = $derived(view.current.graph.payload);
	const loaded = $derived(view.current.loaded);
	const error = $derived(view.current.error);
	const apps = $derived(terminalAppsFromGraph(payload));
	const queryApp = $derived(page.url.searchParams.get('app') ?? '');
	const selected = $derived(resolveTerminalApp(queryApp, apps));
	const activeApp = $derived(apps.find((app) => app.catalog_id === selected));
	const titleName = $derived(activeApp?.display_name || selected);

	let phase = $state<TerminalPhase>('connecting');
	let errorText = $state('');
	let exitCode = $state<number | null>(null);
	let restartCount = $state(0);
	let copied = $state(false);
	const toolbar = $derived(toolbarState({ phase, error: errorText, exitCode }));

	let surface = $state<HTMLDivElement | undefined>(undefined);
	let term: Terminal | null = null;
	let fitAddon: FitAddon | null = null;
	let socket: WebSocket | null = null;
	let sessionGen = 0;
	let lastError = '';
	let sawExit = false;

	function cssToken(name: string): string {
		return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
	}

	/** The xterm palette reads the terminal theme tokens, so both schemes match. */
	function palette(): ITheme {
		return {
			background: cssToken('--color-terminal-bg'),
			foreground: cssToken('--color-terminal-text'),
			cursor: cssToken('--color-terminal-accent'),
			cursorAccent: cssToken('--color-terminal-bg'),
			selectionBackground: cssToken('--color-terminal-border')
		};
	}

	function socketURL(appName: string): string {
		const scheme = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
		return `${scheme}//${window.location.host}/api/apps/${encodeURIComponent(appName)}/terminal`;
	}

	function sendResize(): void {
		if (!socket || !term || socket.readyState !== WebSocket.OPEN) return;
		socket.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
	}

	function doFit(): void {
		if (!fitAddon || !term || !surface) return;
		if (surface.clientWidth === 0 || surface.clientHeight === 0) return;
		fitAddon.fit();
		sendResize();
	}

	function handleFrame(data: string): void {
		let frame: TerminalFrame;
		try {
			frame = JSON.parse(data);
		} catch {
			return;
		}
		if (frame.type === 'exit') {
			sawExit = true;
			exitCode = frame.code ?? 0;
			phase = 'ended';
			if (term) term.options.disableStdin = true;
			return;
		}
		if (frame.type === 'error') {
			lastError = frame.message ?? 'terminal error';
			errorText = lastError;
			phase = 'error';
			if (term) term.options.disableStdin = true;
		}
	}

	function attachSocket(ws: WebSocket, terminal: Terminal): void {
		ws.onopen = () => {
			if (socket !== ws) return;
			phase = 'connected';
			doFit();
		};
		ws.onmessage = (event) => {
			if (socket !== ws) return;
			if (typeof event.data === 'string') handleFrame(event.data);
			else terminal.write(new Uint8Array(event.data));
		};
		ws.onclose = () => {
			if (socket !== ws || sawExit) return;
			const reason =
				lastError ||
				(phase === 'connecting'
					? 'The terminal connection failed. Start a new session to continue.'
					: 'The connection closed. Start a new session to continue.');
			errorText = reason;
			phase = 'error';
			if (term) term.options.disableStdin = true;
		};
	}

	async function openSession(
		appName: string,
		surfaceEl: HTMLDivElement
	): Promise<() => void> {
		phase = 'connecting';
		exitCode = null;
		errorText = '';
		lastError = '';
		sawExit = false;
		copied = false;
		const generation = ++sessionGen;
		const [{ Terminal: XTerm }, { FitAddon: Fit }] = await Promise.all([
			import('@xterm/xterm'),
			import('@xterm/addon-fit')
		]);
		if (generation !== sessionGen) return () => {};
		const terminal = new XTerm({ cursorBlink: true, fontSize: 13, theme: palette() });
		const fit = new Fit();
		terminal.loadAddon(fit);
		terminal.open(surfaceEl);
		term = terminal;
		// Tab and Shift+Tab leave the terminal, so the keyboard can reach the page.
		terminal.attachCustomKeyEventHandler((event) => !terminalTabReleasesFocus(event));
		fitAddon = fit;
		requestAnimationFrame(doFit);
		const ws = new WebSocket(socketURL(appName));
		ws.binaryType = 'arraybuffer';
		socket = ws;
		terminal.onData((data) => {
			if (ws.readyState === WebSocket.OPEN) ws.send(new TextEncoder().encode(data));
		});
		attachSocket(ws, terminal);
		return () => {
			ws.onopen = null;
			ws.onmessage = null;
			ws.onclose = null;
			if (socket === ws) socket = null;
			ws.close();
			if (term === terminal) {
				terminal.dispose();
				term = null;
				fitAddon = null;
			}
		};
	}

	function closeSocket(): void {
		const ws = socket;
		if (!ws) return;
		ws.onopen = null;
		ws.onmessage = null;
		ws.onclose = null;
		socket = null;
		ws.close();
	}

	function switchApp(appId: string): void {
		if (!appId || appId === selected) return;
		const target = `/terminal${terminalAppQuery(appId)}`;
		replaceState(resolve(target as Pathname), page.state);
	}

	function startNewSession(): void {
		copied = false;
		restartCount += 1;
	}

	function clearOutput(): void {
		term?.clear();
		copied = false;
	}

	async function copyOutput(): Promise<void> {
		if (!term) return;
		const text = terminalBufferText(term.buffer.active);
		if (!text) return;
		try {
			await navigator.clipboard.writeText(text);
			copied = true;
		} catch {
			// Clipboard unavailable; the output stays on screen to select by hand.
		}
	}

	function endSession(): void {
		closeSocket();
		if (term) term.options.disableStdin = true;
		exitCode = null;
		errorText = '';
		phase = 'ended';
	}

	$effect(() => {
		const appName = selected;
		const surfaceEl = surface;
		const attempt = restartCount;
		if (!appName || !surfaceEl || !adminReady) return;
		let cancelled = false;
		let teardown: (() => void) | null = null;
		openSession(appName, surfaceEl).then((stop) => {
			if (cancelled || attempt !== restartCount) stop();
			else teardown = stop;
		});
		return () => {
			cancelled = true;
			sessionGen += 1;
			teardown?.();
		};
	});

	$effect(() => {
		const surfaceEl = surface;
		if (!surfaceEl) return;
		const observer = new ResizeObserver(() => doFit());
		observer.observe(surfaceEl);
		return () => observer.disconnect();
	});

	$effect(() => {
		// A scheme change repaints an open terminal with the new palette.
		void theme.resolved;
		if (term) term.options.theme = palette();
	});

	onMount(() => {
		startGraphPoll();
		return () => stopGraphPoll();
	});
</script>

<svelte:head>
	<title>Terminal · Bloud</title>
</svelte:head>

<div class="term-page">
	<div class="term-top">
		<a class="backlink" href={resolve('/advanced')}>
			<Icon name="chevron-left" size={15} />
			Advanced
		</a>
		<div class="term-crumb">
			<h1>Terminal</h1>
		</div>
		{#if adminReady && apps.length > 0}
			<div class="term-head-actions">
				<select
					class="term-select"
					id="terminal-app-select"
					data-testid="terminal-app-select"
					aria-label="Choose an app"
					value={selected}
					onchange={(event) => switchApp(event.currentTarget.value)}
				>
					{#each apps as app (app.catalog_id)}
						<option value={app.catalog_id}>{app.display_name}</option>
					{/each}
				</select>
				<span class="pill {toolbar.chipTone}" data-testid="terminal-status" role="status">
					<StatusDot tone={toolbar.chipTone} size={7} />
					{toolbar.chipLabel}
				</span>
				<a class="term-close" href={resolve('/advanced')}>Close</a>
			</div>
		{/if}
	</div>

	{#if !adminReady}
		<EmptyState
			title="Administrator access required"
			description="Only an administrator can open an app terminal."
		/>
	{:else if !loaded && !error}
		<EmptyState title="Loading apps" description="Bloud is reading the installed apps." />
	{:else if apps.length === 0}
		<EmptyState
			title={error ? 'Could not load the app list' : 'No installed app has a container'}
			description={error || 'Install an app that runs a container, then open a shell.'}
		/>
	{:else}
		<section class="term-card" aria-label="Terminal session">
			<div class="term-bar">
				<div class="term-title">
					<span class="ticon">
						<AppIcon appName={selected} displayName={titleName} size="sm" transparent />
					</span>
					<b>{titleName}</b>
					<span>container shell</span>
				</div>
				<div class="term-bar-actions">
					<button class="tbtn" type="button" onclick={startNewSession}>
						<Icon name="refresh" size={14} />
						<span>{toolbar.restartLabel}</span>
					</button>
					<button class="tbtn" type="button" onclick={clearOutput}>Clear</button>
					<button class="tbtn" type="button" onclick={() => void copyOutput()}>
						<Icon name="copy" size={14} />
						Copy output
					</button>
					{#if toolbar.showEnd}
						<button class="tbtn" type="button" onclick={endSession}>End session</button>
					{/if}
				</div>
			</div>
			<div class="term-surface" data-testid="terminal-surface" bind:this={surface}></div>
			{#if toolbar.showNotice}
				<div class="term-notice" role="status">
					<Icon name="info" size={16} />
					<span>{toolbar.notice}</span>
					<button class="tbtn" type="button" onclick={startNewSession}>New session</button>
				</div>
			{/if}
		</section>
	{/if}

	{#if copied}
		<span class="visually-hidden" role="status">Terminal output copied to the clipboard.</span>
	{/if}
</div>
