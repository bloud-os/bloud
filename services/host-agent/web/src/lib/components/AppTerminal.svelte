<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
/**
 * A terminal into one installed app's container, on the Developer page.
 *
 * The session is the WebSocket the session manager serves at
 * `/api/apps/<app>/terminal`: binary frames carry stdin and output bytes,
 * and text JSON frames carry resize and exit or error messages. The browser
 * session cookie authenticates the request, so the URL carries no token.
 * The component holds no timers, and it closes the socket and disposes the
 * terminal when the app changes or the component unmounts.
 */
import { onMount } from 'svelte';
import type { Terminal } from '@xterm/xterm';
import type { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { isAdmin, select } from '$lib/store';
import { theme } from '$lib/theme.svelte';

/** One picker entry: the app the terminal execs into. */
interface TerminalApp {
	catalog_id: string;
	display_name: string;
}

interface Props {
	apps: TerminalApp[];
}

interface TerminalPalette {
	background: string;
	foreground: string;
}

interface TerminalFrame {
	type?: string;
	code?: number;
	message?: string;
}

let { apps }: Props = $props();

const admin = select(isAdmin);

/** The apps this picker offers: installed apps that own a container. */
const terminalApps = $derived(admin.current ? apps : []);

let selected = $state('');
/** One of `connecting`, `connected`, `closed`, or an error message. */
let status = $state('connecting');
let exitCode = $state<number | null>(null);

let surface = $state<HTMLDivElement | undefined>(undefined);
let term: Terminal | null = null;
let fitAddon: FitAddon | null = null;
let socket: WebSocket | null = null;
/** The last error frame, kept so a close after it still reads as that error. */
let lastError = '';
let sawExit = false;

/** The xterm palette follows the page scheme, so the panel reads in both. */
function palette(): TerminalPalette {
	return theme.resolved === 'dark'
		? { background: '#1c1917', foreground: '#e7e5e4' }
		: { background: '#ffffff', foreground: '#1c1917' };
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

/** The server's text JSON frames: an exit carries the code, an error the message. */
function handleFrame(data: string): void {
	let frame: TerminalFrame;
	try {
		frame = JSON.parse(data);
	} catch {
		return;
	}
	if (frame.type === 'exit') {
		sawExit = true;
		status = 'closed';
		exitCode = frame.code ?? 0;
	} else if (frame.type === 'error') {
		lastError = frame.message ?? 'terminal error';
		status = lastError;
	}
}

/** Connects the browser side of one session: output to the terminal, frames to
 *  the status line, and a close that reads as the last error or as closed. */
function attachSocket(ws: WebSocket): void {
	ws.onopen = () => {
		status = 'connected';
		doFit();
	};
	ws.onmessage = (event) => {
		if (typeof event.data === 'string') handleFrame(event.data);
		else term?.write(new Uint8Array(event.data));
	};
	ws.onclose = () => {
		if (sawExit) return;
		status = lastError || (status === 'connecting' ? 'terminal connection failed' : 'connection closed');
	};
}

/** Opens one session and returns the teardown that ends it.
 *
 * The xterm modules load on demand: they are a CommonJS package the server
 * cannot render, and the page only needs them once the operator opens a
 * session. */
async function openSession(appName: string): Promise<() => void> {
	status = 'connecting';
	exitCode = null;
	lastError = '';
	sawExit = false;

	const [{ Terminal: XTerm }, { FitAddon: Fit }] = await Promise.all([
		import('@xterm/xterm'),
		import('@xterm/addon-fit')
	]);

	term?.dispose();
	term = new XTerm({ cursorBlink: true, fontSize: 13, theme: palette() });
	fitAddon = new Fit();
	term.loadAddon(fitAddon);
	if (surface) term.open(surface);
	// The surface needs one layout pass before the fit addon can measure it.
	requestAnimationFrame(doFit);

	term.onData((data) => {
		if (socket && socket.readyState === WebSocket.OPEN) {
			socket.send(new TextEncoder().encode(data));
		}
	});

	socket = new WebSocket(socketURL(appName));
	socket.binaryType = 'arraybuffer';
	const ws = socket;
	attachSocket(ws);

	return () => {
		ws.onopen = null;
		ws.onmessage = null;
		ws.onclose = null;
		ws.close();
		if (socket === ws) socket = null;
		term?.dispose();
		term = null;
		fitAddon = null;
	};
}

$effect(() => {
	const appName = selected;
	if (!appName) return;
	// The session opens asynchronously; a change or an unmount that lands
	// before it finishes cancels it instead of leaving a stray socket.
	let cancelled = false;
	let teardown: (() => void) | null = null;
	openSession(appName).then((t) => {
		if (cancelled) t();
		else teardown = t;
	});
	return () => {
		cancelled = true;
		teardown?.();
	};
});

$effect(() => {
	// A scheme change repaints an open terminal with the new palette.
	void theme.resolved;
	if (term) term.options.theme = palette();
});

let observer: ResizeObserver | null = null;

onMount(() => {
	if (!selected && terminalApps.length > 0) selected = terminalApps[0].catalog_id;
	observer = new ResizeObserver(() => doFit());
	if (surface) observer.observe(surface);
	return () => {
		observer?.disconnect();
		observer = null;
	};
});

$effect(() => {
	// Keep the selection inside the list when the list changes.
	const list = terminalApps;
	if (list.length === 0) selected = '';
	else if (!list.some((app) => app.catalog_id === selected)) selected = list[0].catalog_id;
});
</script>

{#if admin.current}
	<div class="terminal-panel">
		{#if terminalApps.length === 0}
			<p class="terminal-drift">No installed app has a container.</p>
		{:else}
			<div class="terminal-controls">
				<label class="terminal-label" for="terminal-app-select">App</label>
				<select
					id="terminal-app-select"
					data-testid="terminal-app-select"
					bind:value={selected}
				>
					{#each terminalApps as app (app.catalog_id)}
						<option value={app.catalog_id}>{app.display_name}</option>
					{/each}
				</select>
			</div>

			<p class="terminal-drift" data-testid="terminal-drift-notice">
				The reconciler repairs container changes on the next pass.
			</p>

			<p class="terminal-status-line" role="status">
				<span data-testid="terminal-status">{status}</span>
				{#if exitCode !== null}
					<span class="terminal-exit">exit code {exitCode}</span>
				{/if}
			</p>

			<div class="terminal-surface" data-testid="terminal-surface" bind:this={surface}></div>
		{/if}
	</div>
{/if}

<style>
	.terminal-panel {
		display: flex;
		flex-direction: column;
		height: 100%;
		padding: var(--space-md, 16px);
		box-sizing: border-box;
		gap: var(--space-sm, 8px);
	}

	.terminal-controls {
		display: flex;
		align-items: center;
		gap: var(--space-sm, 8px);
	}

	.terminal-label {
		font-size: 0.875rem;
		color: var(--color-text-secondary);
	}

	.terminal-controls select {
		flex: 1;
		padding: var(--space-xs, 4px) var(--space-sm, 8px);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md, 8px);
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-size: 0.875rem;
	}

	.terminal-drift {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--color-text-muted);
	}

	.terminal-status-line {
		margin: 0;
		display: flex;
		gap: var(--space-sm, 8px);
		align-items: baseline;
		font-size: 0.8125rem;
	}

	.terminal-status-line :global([data-testid='terminal-status']) {
		color: var(--color-text-secondary);
	}

	.terminal-exit {
		color: var(--color-text-muted);
	}

	.terminal-surface {
		flex: 1;
		min-height: 0;
		border: 1px solid var(--color-border);
		border-radius: var(--radius-md, 8px);
		overflow: hidden;
	}

	.terminal-surface :global(.xterm) {
		height: 100%;
	}

	/* xterm.css paints the scroll viewport black under the theme, and the
	   sliver below the screen shows it. The theme already paints the content, so
	   the viewport stays transparent and the drawer shows through. */
	.terminal-surface :global(.xterm .xterm-viewport) {
		background-color: transparent;
	}
</style>