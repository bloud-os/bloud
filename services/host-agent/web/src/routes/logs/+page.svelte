<script lang="ts">
// SPDX-License-Identifier: AGPL-3.0-only
	import { goto } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { page } from '$app/state';
	import type { Pathname } from '$app/types';
	import Button from '$lib/components/Button.svelte';
	import Icon from '$lib/components/Icon.svelte';
	import {
		ALL_APPS,
		classifyLogLine,
		filterLogLines,
		highlightSegments,
		logAppChoices,
		mergeLogLines,
		selectedLogApp,
		visibleLogText
	} from '$lib/next/logs';
	import { allApps, homeLoading, select, useLogs } from '$lib/store';

	const installed = select(allApps);
	const appsLoading = select(homeLoading);
	const logs = useLogs();

	let query = $state('');
	let status = $state('');
	let streamEl = $state<HTMLDivElement | null>(null);

	const choices = $derived(logAppChoices(installed.current));
	const targetIds = $derived(choices.map((choice) => choice.id));
	const requested = $derived(page.url.searchParams.get('app'));
	const selected = $derived(selectedLogApp(requested, choices));
	const sources = $derived(selected === ALL_APPS ? targetIds : [selected]);
	const lines = $derived(mergeLogLines(sources.map((id) => logs.byApp[id]?.value ?? [])));
	const visible = $derived(filterLogLines(lines, query));
	const pending = $derived(
		appsLoading.current ||
			sources.some((id) => {
				const entry = logs.byApp[id];
				return !entry || entry.phase === 'idle' || (entry.phase === 'loading' && entry.value === null);
			})
	);
	const errorText = $derived(
		[
			...new Set(
				sources
					.map((id) => logs.byApp[id])
					.filter((entry) => entry?.phase === 'error')
					.map((entry) => entry?.error ?? '')
					.filter(Boolean)
			)
		].join(' ')
	);
	const scrollKey = $derived(
		`${selected}\u0000${query}\u0000${visible.length}\u0000${visible[visible.length - 1]?.line ?? ''}`
	);

	$effect(() => {
		if (appsLoading.current) return;
		logs.load(sources);
	});

	$effect(() => {
		if (streamEl && scrollKey !== '') streamEl.scrollTop = streamEl.scrollHeight;
	});

	function chooseApp(value: string) {
		const target =
			value === ALL_APPS ? '/logs' : `/logs?app=${encodeURIComponent(value)}`;
		void goto(resolve(target as Pathname), {
			replaceState: true,
			noScroll: true,
			keepFocus: true,
			state: page.state
		});
	}

	function handleAppChange(event: Event) {
		chooseApp((event.currentTarget as HTMLSelectElement).value);
	}

	function clearFilters() {
		query = '';
		chooseApp(ALL_APPS);
	}

	async function copyVisible() {
		if (visible.length === 0) {
			status = 'No log lines to copy.';
			return;
		}
		try {
			await navigator.clipboard.writeText(visibleLogText(visible));
			status = 'Log lines copied.';
		} catch {
			status = 'Copy failed. Select the text and copy it.';
		}
	}

	function downloadVisible() {
		if (visible.length === 0) {
			status = 'No log lines to download.';
			return;
		}
		const blob = new Blob([visibleLogText(visible)], { type: 'text/plain;charset=utf-8' });
		const url = URL.createObjectURL(blob);
		const anchor = document.createElement('a');
		anchor.href = url;
		anchor.download = 'bloud-logs.txt';
		document.body.appendChild(anchor);
		anchor.click();
		anchor.remove();
		URL.revokeObjectURL(url);
		status = 'Log file downloaded.';
	}
</script>

<svelte:head>
	<title>Logs · Bloud</title>
</svelte:head>

<div class="logs-page">
	<div class="logs-top">
		<a class="backlink" href={resolve('/advanced')}>
			<Icon name="chevron-left" size={15} />
			Advanced
		</a>
		<h1>Logs</h1>

		<div class="logs-controls">
			<select class="log-select" aria-label="Filter by app" value={selected} onchange={handleAppChange}>
				<option value={ALL_APPS}>All apps</option>
				{#each choices as choice (choice.id)}
					<option value={choice.id}>{choice.label}</option>
				{/each}
			</select>

			<div class="log-search">
				<span class="search-icon" aria-hidden="true">
					<Icon name="search" size={15} />
				</span>
				<input
					class="log-input"
					type="search"
					placeholder="Search log lines"
					aria-label="Search log lines"
					autocomplete="off"
					bind:value={query}
				/>
			</div>

			<span class="control">
				<Button variant="ghost" size="sm" onclick={() => void copyVisible()}>Copy</Button>
			</span>
			<span class="control">
				<Button variant="ghost" size="sm" onclick={downloadVisible}>Download</Button>
			</span>
		</div>
	</div>

	<section class="raw-log-card" aria-label="Log lines">
		<!-- The log surface scrolls and stays focusable so the keyboard can scroll it. -->
		<!-- svelte-ignore a11y_no_noninteractive_tabindex -->
		<div
			class="raw-log"
			bind:this={streamEl}
			tabindex="0"
			role="log"
			aria-live="off"
			aria-label="Raw log lines"
		>
			{#if pending && lines.length === 0}
				<div class="raw-log-empty" role="status">
					<b>Loading logs…</b>
				</div>
			{:else if errorText && lines.length === 0}
				<div class="raw-log-empty" role="alert">
					<b>Could not load logs.</b>
					<span>{errorText}</span>
					<Button variant="ghost" size="sm" onclick={() => logs.reload()}>Try again</Button>
				</div>
			{:else if visible.length === 0}
				<div class="raw-log-empty">
					<b>No log lines match the query.</b>
					<span>Try a different app or search term.</span>
					<Button variant="ghost" size="sm" onclick={clearFilters}>Clear</Button>
				</div>
			{:else}
				{#each visible as line (line)}
					{@const tone = classifyLogLine(line.line)}
					<div class="raw-line" class:err={tone === 'error'} class:warn={tone === 'warn'}>
						{#each highlightSegments(line.line, query) as segment, segmentIndex (segmentIndex)}
							{#if segment.hit}
								<mark class="log-hit">{segment.text}</mark>
							{:else}
								{segment.text}
							{/if}
						{/each}
					</div>
				{/each}
			{/if}
		</div>
	</section>

	{#if status}
		<span class="visually-hidden" role="status">{status}</span>
	{/if}
</div>

<style>
	.logs-page {
		width: 100%;
		max-width: 1120px;
		margin: 0 auto;
		padding: 22px 24px 16px;
		font-family: var(--font-sans);
	}

	.logs-top {
		display: flex;
		align-items: center;
		gap: 10px;
		flex-wrap: wrap;
		margin-bottom: 8px;
	}

	.backlink {
		display: inline-flex;
		align-items: center;
		gap: 5px;
		flex: none;
		min-height: 32px;
		font-size: 12.5px;
		font-weight: 500;
		color: var(--color-text-muted);
		text-decoration: none;
	}

	.backlink:hover {
		color: var(--color-text);
	}

	h1 {
		margin: 0;
		font-family: var(--font-serif);
		font-weight: 500;
		font-size: 21px;
		letter-spacing: -0.015em;
		line-height: 1.1;
	}

	.logs-controls {
		display: flex;
		align-items: center;
		gap: 6px;
		flex-wrap: wrap;
		margin-left: auto;
	}

	.log-select {
		appearance: none;
		-webkit-appearance: none;
		height: 40px;
		min-height: 40px;
		width: auto;
		flex: 0 0 auto;
		min-width: 150px;
		padding: 0 30px 0 11px;
		border: 1px solid var(--color-border-strong);
		border-radius: 11px;
		background-color: var(--color-bg-elevated);
		background-image:
			linear-gradient(45deg, transparent 50%, var(--color-text-muted) 50%),
			linear-gradient(135deg, var(--color-text-muted) 50%, transparent 50%);
		background-position:
			calc(100% - 15px) 17px,
			calc(100% - 10px) 17px;
		background-size:
			5px 5px,
			5px 5px;
		background-repeat: no-repeat;
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 12.5px;
		cursor: pointer;
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.log-select:focus {
		outline: none;
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 3px var(--color-accent-softer);
	}

	.log-search {
		position: relative;
		display: flex;
		width: 240px;
		max-width: 100%;
	}

	.search-icon {
		position: absolute;
		left: 11px;
		top: 50%;
		transform: translateY(-50%);
		display: flex;
		color: var(--color-text-muted);
		pointer-events: none;
	}

	.log-input {
		width: 100%;
		height: 40px;
		min-height: 40px;
		padding: 0 11px 0 33px;
		border: 1px solid var(--color-border-strong);
		border-radius: 11px;
		background: var(--color-bg-elevated);
		color: var(--color-text);
		font-family: var(--font-sans);
		font-size: 12.5px;
		transition:
			border-color 0.18s,
			box-shadow 0.18s;
	}

	.log-input::placeholder {
		color: var(--color-text-muted);
	}

	.log-input:focus {
		outline: none;
		border-color: var(--color-accent-solid);
		box-shadow: 0 0 0 3px var(--color-accent-softer);
	}

	.log-input::-webkit-search-cancel-button {
		-webkit-appearance: none;
		appearance: none;
	}

	.control {
		display: flex;
		flex: none;
	}

	.raw-log-card {
		display: flex;
		flex-direction: column;
		height: calc(100vh - 150px);
		min-height: 460px;
		background: var(--color-bg-elevated);
		border: 1px solid var(--color-border);
		border-radius: 18px;
		box-shadow: var(--shadow-sm), var(--shadow-md);
		overflow: hidden;
	}

	.raw-log {
		flex: 1;
		min-height: 0;
		overflow: auto;
		padding: 7px 0;
		font-family: var(--font-mono);
		font-size: 11.5px;
		line-height: 1.55;
		color: var(--color-text-secondary);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.raw-line {
		padding: 0 12px;
		border-left: 2px solid transparent;
	}

	.raw-line:hover {
		background: var(--color-bg-subtle);
	}

	.raw-line.err {
		color: var(--color-error);
		border-left-color: color-mix(in srgb, var(--color-error) 45%, transparent);
		background: color-mix(in srgb, var(--color-error-bg) 45%, transparent);
	}

	.raw-line.warn {
		color: var(--color-warning);
	}

	.log-hit {
		padding: 0 1px;
		border-radius: 3px;
		background: color-mix(in srgb, var(--color-accent-solid) 16%, transparent);
		color: var(--color-text);
	}

	.raw-log-empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 8px;
		padding: 34px 20px;
		text-align: center;
		font-family: var(--font-sans);
		font-size: 13px;
		line-height: 1.45;
		color: var(--color-text-secondary);
	}

	.raw-log-empty b {
		font-size: 14px;
		font-weight: 600;
		color: var(--color-text);
	}

	.raw-log-empty span {
		overflow-wrap: anywhere;
	}

	.raw-log-empty :global(.btn) {
		margin-top: 4px;
	}

	@media (max-width: 900px) {
		.logs-page {
			padding: 16px 14px;
		}

		.logs-top {
			gap: 8px;
		}

		.backlink {
			min-height: 44px;
		}

		h1 {
			font-size: 19px;
		}

		.logs-controls {
			width: 100%;
			margin-left: 0;
		}

		.log-select {
			flex: 1 1 calc(50% - 3px);
			min-width: 0;
			height: 44px;
			min-height: 44px;
		}

		.log-search {
			flex: 1 1 100%;
			width: auto;
			min-width: 0;
		}

		.log-input {
			height: 44px;
			min-height: 44px;
		}

		.control {
			flex: 1;
		}

		.control :global(.btn) {
			width: 100%;
		}

		.raw-log-card {
			height: calc(100vh - 270px);
			min-height: 65vh;
			border-radius: 16px;
		}

		.raw-log {
			padding: 6px 0;
		}
	}
</style>
